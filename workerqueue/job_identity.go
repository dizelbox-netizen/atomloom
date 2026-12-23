package workerqueue

import (
	"encoding/hex"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// JobIdentityMatch describes a match in one committed snapshot, not a lease.
type JobIdentityMatch struct {
	Status  Status `json:"status"`
	Attempt int    `json:"attempt"`
}

// MatchJobIdentity compares caller-supplied pins and does not reveal stored
// payload or identity. Settled jobs retain their pins but not canonical inputs.
func MatchJobIdentity(s al.State, id, plan, task string) (JobIdentityMatch, error) {
	var zero JobIdentityMatch
	if !validIdentityPin(plan) || !validIdentityPin(task) {
		return zero, al.Reject(al.Invalid)
	}
	v, e := InspectJobStatus(s, id, time.Time{})
	if e != nil {
		return zero, e
	}
	r, e := readJob(s, id)
	if e != nil {
		return zero, e
	}
	return matchKnownRecordIdentity(r, v, plan, task)
}

func validIdentityPin(s string) bool {
	if len(s) != 64 {
		return false
	}
	raw, e := hex.DecodeString(s)
	return e == nil && hex.EncodeToString(raw) == s
}

// matchKnownRecordIdentity assumes membership, readJob and status checks.
func matchKnownRecordIdentity(r record, v JobStatus, plan, task string) (JobIdentityMatch, error) {
	var zero JobIdentityMatch
	if r.PlanHash != plan || r.TaskHash != task {
		return zero, al.Reject(al.Conflict)
	}
	switch v.Status {
	case Queued, Running, Retrying:
		if len(r.Formula) == 0 || len(r.Formula) > maxProposal || len(r.Inputs) == 0 || len(r.Inputs) > maxInput || task != fingerprint("atomloom/workerqueue/task/v1", r.Job, plan, r.Formula, r.Inputs, r.MaxAttempts) {
			return zero, al.Reject(al.Conflict)
		}
	default:
		if len(r.Formula) != 0 || len(r.Inputs) != 0 {
			return zero, al.Reject(al.Conflict)
		}
	}
	return JobIdentityMatch{v.Status, v.Attempt}, nil
}
