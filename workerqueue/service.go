package workerqueue

import (
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// JobPin is an exact caller-provided identity, not an authorization or result.
type JobPin struct {
	Job        string `json:"job"`
	PlanSHA256 string `json:"plan_sha256"`
	TaskSHA256 string `json:"task_sha256"`
}

// ValidateDedicated checks the complete owner-private state for a sole route.
// The only non-queue keys permitted are the caller's fixed service keys. The
// admissions are in journal order; only the last can still be nonterminal.
// No queue can exist before its first admitted job, and pruning is forbidden.
func (r *ScheduledRoute) ValidateDedicated(state al.State, pins []JobPin, serviceKeys ...string) ([]JobStatus, error) {
	if r == nil || r.queue == nil || len(pins) > maxJobs {
		return nil, al.Reject(al.Invalid)
	}
	bad := func() ([]JobStatus, error) { return nil, al.Reject(al.Conflict) }
	expected := map[string]bool{}
	for _, k := range serviceKeys {
		expected[k] = true
	}
	if len(pins) == 0 {
		for k := range state.Data {
			if !expected[k] {
				return bad()
			}
		}
		return []JobStatus{}, nil
	}
	q := r.queue
	m, e := q.readManifest(state)
	if e != nil || m.Retired != 0 || len(m.IDs) != len(pins) || q.validateScheduledIndex(state, m) != nil {
		return bad()
	}
	expected[stateKey] = true
	out := make([]JobStatus, 0, len(pins))
	for i, p := range pins {
		if p.Job != m.IDs[i] || !validID(p.Job) || p.PlanSHA256 != r.plan || !validIdentityPin(p.TaskSHA256) {
			return bad()
		}
		if expected[jobPrefix+p.Job] {
			return bad()
		}
		expected[jobPrefix+p.Job] = true
		rec, e := readJob(state, p.Job)
		if e != nil || rec.MaxAttempts != r.attempts || rec.Error != "" && al.CodeOf(al.Reject(rec.Error)) != rec.Error {
			return bad()
		}
		status, e := inspectKnownRecordStatus(rec, time.Time{})
		if e != nil {
			return bad()
		}
		if _, e = matchKnownRecordIdentity(rec, status, p.PlanSHA256, p.TaskSHA256); e != nil {
			return bad()
		}
		if i < len(pins)-1 && !slices.Contains([]Status{Succeeded, Rejected, Canceled}, status.Status) {
			return bad()
		}
		out = append(out, status)
	}
	for k := range state.Data {
		if !expected[k] {
			return bad()
		}
	}
	return out, nil
}
