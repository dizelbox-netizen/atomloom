package jobs

import al "github.com/dizelbox-netizen/atomloom"

// ScheduleReport describes current committed metadata; AsOf controls eligibility
// calculation only, never which committed snapshot is selected.
type ScheduleReport struct {
	Schema int   `json:"schema"`
	AsOf   int64 `json:"as_of"`
	ScheduleProjection
	LastOutcome string `json:"last_outcome"`
}

// InspectCommittedReport uses one detached snapshot and does not consult the
// runner's store or execute any operation.
func (r *Runner) InspectCommittedReport(state al.State, asOf int64) (ScheduleReport, error) {
	var zero ScheduleReport
	if asOf < 0 || asOf > lastScheduleSecond {
		return zero, al.Reject(al.Invalid)
	}
	record, e := r.readCommittedRecord(state)
	if e != nil {
		return zero, e
	}
	projection, e := r.projectCommitted(record, asOf)
	if e != nil {
		return zero, e
	}
	outcome := "succeeded"
	if record.Error != "" {
		outcome = "failed"
	}
	return ScheduleReport{Schema: 1, AsOf: asOf, ScheduleProjection: projection, LastOutcome: outcome}, nil
}
