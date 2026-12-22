package jobs

import al "github.com/dizelbox-netizen/atomloom"

// ResultReceipt identifies one successful current slot and its detached result.
// It is not a history lookup, delivery acknowledgment, or execution permission.
type ResultReceipt struct {
	Slot   int64 `json:"slot"`
	Tick   int64 `json:"tick"`
	Result any   `json:"result"`
}

// CommittedResult uses only the passed snapshot. It never consults the runner's store.
func (r *Runner) CommittedResult(state al.State, expectedSlot, expectedTick int64) (ResultReceipt, error) {
	var zero ResultReceipt
	if expectedSlot < 0 || expectedSlot > lastScheduleSecond || expectedTick < 1 {
		return zero, al.Reject(al.Invalid)
	}
	record, e := r.readCommittedRecord(state)
	if e != nil {
		return zero, e
	}
	if record.LastSlot != expectedSlot || record.Ticks != expectedTick {
		return zero, al.Reject(al.Conflict)
	}
	// Tick advances on failures, but retains the previous LastResult.
	if record.Error != "" {
		return zero, al.Reject(al.Unavailable)
	}
	kind, ok := r.plan.Explain().Outputs["result"]
	if !ok {
		return zero, al.Reject(al.Unavailable)
	}
	if !al.Matches(kind, record.LastResult) {
		return zero, al.Reject(al.Conflict)
	}
	return ResultReceipt{Slot: record.LastSlot, Tick: record.Ticks, Result: record.LastResult}, nil
}
