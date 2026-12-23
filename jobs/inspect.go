package jobs

import (
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

const lastScheduleSecond = 253402300799

// ScheduleProjection projects the currently committed snapshot at a caller's
// explicit as-of time; it is not a historical snapshot lookup, scheduler
// liveness check, claim, or authorization to execute any slot.
type ScheduleProjection struct {
	Ticks        int64  `json:"ticks"`
	Succeeded    int64  `json:"succeeded"`
	Failed       int64  `json:"failed"`
	LastSlot     int64  `json:"last_slot"`
	NextDue      int64  `json:"next_due"`
	EligibleSlot *int64 `json:"eligible_slot"`
	Coalesced    int64  `json:"coalesced"`
}

// InspectCommitted only reads the supplied detached snapshot. The runner is
// used for the validated schedule binding; its store is not consulted.
func (r *Runner) InspectCommitted(state al.State, asOf int64) (ScheduleProjection, error) {
	var zero ScheduleProjection
	if asOf < 0 || asOf > lastScheduleSecond {
		return zero, al.Reject(al.Invalid)
	}
	record, e := r.readCommittedRecord(state)
	if e != nil {
		return zero, e
	}
	return r.projectCommitted(record, asOf)
}

func (r *Runner) projectCommitted(record Record, asOf int64) (ScheduleProjection, error) {
	every := int64(r.spec.Every / time.Second)
	preview, e := process.PlanIntervalSlots(record.NextDue, asOf, every, "skip", 1)
	if e != nil {
		return ScheduleProjection{}, e
	}
	out := ScheduleProjection{Ticks: record.Ticks, Succeeded: record.Succeeded, Failed: record.Failed, LastSlot: record.LastSlot, NextDue: record.NextDue, Coalesced: preview.Skipped}
	if len(preview.Due) > 0 {
		out.EligibleSlot = &preview.Due[0]
	}
	return out, nil
}

// readCommittedRecord decodes one supplied committed snapshot and checks its closed wire shape.
func (r *Runner) readCommittedRecord(state al.State) (Record, error) {
	var zero Record
	raw, ok := state.Data["jobs/v1/"+r.spec.ID]
	if !ok {
		return zero, al.Reject(al.Unavailable)
	}
	if len(raw) == 0 || len(raw) > maxObject+(4<<10) {
		return zero, al.Reject(al.Conflict)
	}
	record, e := r.decodeRecord(raw)
	if e != nil {
		return zero, e
	}
	value, e := al.Decode(raw)
	fields, ok := value.(al.Inputs)
	if e != nil || !ok {
		return zero, al.Reject(al.Conflict)
	}
	var errorPresent bool
	for k, v := range fields {
		switch k {
		case "job", "binding", "state", "last_result":
		case "worker":
			if r.route == nil || record.Worker == nil {
				return zero, al.Reject(al.Conflict)
			}
		case "next_due", "last_slot", "ticks", "succeeded", "failed":
			if _, ok := v.(int64); !ok {
				return zero, al.Reject(al.Conflict)
			}
		case "error":
			code, ok := v.(string)
			if !ok || code == "" || al.CodeOf(al.Reject(al.Code(code))) != al.Code(code) || record.Failed == 0 {
				return zero, al.Reject(al.Conflict)
			}
			errorPresent = true
		default:
			return zero, al.Reject(al.Conflict)
		}
	}
	want := 9
	if record.Worker != nil {
		want++
	}
	if errorPresent {
		want++
	}
	every := int64(r.spec.Every / time.Second)
	if len(fields) != want || record.Ticks < 1 || record.LastSlot < 0 || record.LastSlot > lastScheduleSecond ||
		record.NextDue != record.LastSlot+every || (!errorPresent && record.Succeeded == 0) {
		return zero, al.Reject(al.Conflict)
	}
	return record, nil
}
