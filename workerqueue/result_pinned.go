package workerqueue

import al "github.com/dizelbox-netizen/atomloom"

// PinnedJobResult is the successful result from a caller-pinned committed
// job. It is neither an execution attestation nor an authorization.
type PinnedJobResult struct {
	Job     string    `json:"job"`
	Status  Status    `json:"status"`
	Attempt int       `json:"attempt"`
	Result  al.Inputs `json:"result"`
}

// InspectPinnedResult verifies identity and returns a validated result from
// the same trusted private snapshot. It never obtains a lock or starts work.
func InspectPinnedResult(state al.State, id, plan, task string) (PinnedJobResult, error) {
	var zero PinnedJobResult
	bound, e := MatchJobIdentity(state, id, plan, task)
	if e != nil {
		return zero, e
	}
	switch bound.Status {
	case Queued, Running, Retrying:
		return zero, al.Reject(al.Temporary)
	case Rejected, Canceled:
		return zero, al.Reject(al.Unavailable)
	case Succeeded:
	default:
		return zero, al.Reject(al.Conflict)
	}
	checked, e := InspectResult(state, id)
	if e != nil {
		return zero, e
	}
	return PinnedJobResult{Job: checked.Job, Status: checked.Status, Attempt: bound.Attempt, Result: checked.Result}, nil
}
