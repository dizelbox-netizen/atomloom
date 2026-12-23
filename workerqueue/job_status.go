package workerqueue

import (
	"encoding/json"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

// JobStatus is a payload-free projection of one exact job in a committed snapshot.
type JobStatus struct {
	Status      Status     `json:"status"`
	Attempt     int        `json:"attempt"`
	MaxAttempts int        `json:"max_attempts"`
	Code        al.Code    `json:"code,omitempty"`
	Timing      string     `json:"timing,omitempty"`
	Deadline    *time.Time `json:"deadline,omitempty"`
}

// InspectJobStatus reports one known ID without opening a writer or advancing
// state. A zero as-of leaves the timing classification absent.
func InspectJobStatus(state al.State, id string, at time.Time) (JobStatus, error) {
	var zero JobStatus
	if !validID(id) || !at.IsZero() && (at.UTC().Year() < 1 || at.UTC().Year() > 9999) {
		return zero, al.Reject(al.Invalid)
	}
	if _, err := InspectState(state); err != nil {
		return zero, err
	}
	var index manifest
	if json.Unmarshal(state.Data[stateKey], &index) != nil {
		return zero, al.Reject(al.Conflict)
	}
	if !slices.Contains(index.IDs, id) {
		return zero, al.Reject(al.Unavailable)
	}
	if len(state.Data[jobPrefix+id]) > 2<<20 {
		return zero, al.Reject(al.Conflict)
	}
	r, e := readJob(state, id)
	if e != nil {
		return zero, al.Reject(al.Conflict)
	}
	return inspectKnownRecordStatus(r, at)
}

// inspectKnownRecordStatus assumes the caller checked membership and readJob.
func inspectKnownRecordStatus(r record, at time.Time) (JobStatus, error) {
	var zero JobStatus
	out := JobStatus{Status: r.Status, Attempt: r.Attempt, MaxAttempts: r.MaxAttempts}
	conflict := func() (JobStatus, error) { return zero, al.Reject(al.Conflict) }
	switch r.Status {
	case Queued:
		if r.Attempt != 0 || r.Error != "" || !r.Due.IsZero() || !r.LeaseUntil.IsZero() || !r.TerminalAt.IsZero() {
			return conflict()
		}
	case Running:
		if r.Attempt < 1 || r.Error != "" || !r.Due.IsZero() || r.LeaseUntil.IsZero() || !r.TerminalAt.IsZero() {
			return conflict()
		}
		deadline := r.LeaseUntil.UTC()
		out.Deadline = &deadline
		if !at.IsZero() {
			out.Timing = "lease_expired"
			if at.Before(deadline) {
				out.Timing = "lease_active"
			}
		}
	case Retrying:
		if r.Attempt < 1 || r.Attempt >= r.MaxAttempts || r.Error == "" || r.Due.IsZero() || !r.LeaseUntil.IsZero() || !r.TerminalAt.IsZero() {
			return conflict()
		}
		deadline := r.Due.UTC()
		out.Deadline = &deadline
		out.Code = al.CodeOf(al.Reject(r.Error))
		if !at.IsZero() {
			out.Timing = "retry_due"
			if at.Before(deadline) {
				out.Timing = "retry_waiting"
			}
		}
	case Succeeded, Rejected, Canceled:
		if !r.Due.IsZero() || !r.LeaseUntil.IsZero() || r.TerminalAt.IsZero() {
			return conflict()
		}
		if r.Status == Succeeded && (r.Attempt < 1 || r.Error != "") {
			return conflict()
		}
		if r.Status == Rejected {
			if r.Error == "" {
				return conflict()
			}
			out.Code = al.CodeOf(al.Reject(r.Error))
		}
	default:
		return conflict()
	}
	if out.Deadline != nil && (out.Deadline.Year() < 1 || out.Deadline.Year() > 9999) {
		return conflict()
	}
	return out, nil
}
