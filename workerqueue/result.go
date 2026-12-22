package workerqueue

import (
	"bytes"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

// JobResult exposes one terminal successful computation without its lifetime,
// assignment, source formula, or any queue configuration.
type JobResult struct {
	Job    string    `json:"job"`
	Status Status    `json:"status"`
	Result al.Inputs `json:"result"`
}

// ReadResult retrieves an exact successful result through a read-only Store
// view. The owner must supply the complete job ID; there is no discovery or
// alternate result source.
func ReadResult(store al.Store, id string) (JobResult, error) {
	if store == nil || !validID(id) {
		return JobResult{}, al.Reject(al.Invalid)
	}
	var out JobResult
	e := store.View(func(state al.State) error {
		var e error
		out, e = InspectResult(state, id)
		return e
	})
	if e != nil {
		return JobResult{}, e
	}
	return out, nil
}

// InspectResult projects one result from a trusted private Store snapshot.
// Output types were validated by Finish; terminal records do not retain
// their formula. Re-check the canonical exact JSON and successful receipt
// shape before returning the stored object.
func InspectResult(state al.State, id string) (JobResult, error) {
	if !validID(id) {
		return JobResult{}, al.Reject(al.Invalid)
	}
	raw, ok := state.Data[stateKey]
	if !ok {
		return JobResult{}, al.Reject(al.Unavailable)
	}
	var index manifest
	if len(raw) > 8<<10 || json.Unmarshal(raw, &index) != nil || len(index.IDs) > maxJobs {
		return JobResult{}, al.Reject(al.Conflict)
	}
	matches := 0
	for _, listed := range index.IDs {
		if listed == id {
			matches++
		}
	}
	if matches == 0 {
		return JobResult{}, al.Reject(al.Unavailable)
	}
	if matches != 1 {
		return JobResult{}, al.Reject(al.Conflict)
	}
	if len(state.Data[jobPrefix+id]) > 2<<20 {
		return JobResult{}, al.Reject(al.Conflict)
	}
	r, e := readJob(state, id)
	if e != nil {
		return JobResult{}, al.Reject(al.Conflict)
	}
	switch r.Status {
	case Queued, Running, Retrying:
		return JobResult{}, al.Reject(al.Temporary)
	case Rejected, Canceled:
		return JobResult{}, al.Reject(al.Unavailable)
	case Succeeded:
	default:
		return JobResult{}, al.Reject(al.Conflict)
	}
	if r.Attempt == 0 || r.Error != "" || len(r.Result) == 0 || len(r.Result) > maxOutput ||
		len(r.History) == 0 || r.Token != "" || r.Node != "" || !r.Due.IsZero() || !r.LeaseUntil.IsZero() ||
		!absentResultPayload(r.Formula) || !absentResultPayload(r.Inputs) {
		return JobResult{}, al.Reject(al.Conflict)
	}
	last := r.History[len(r.History)-1].Receipt
	if last.Job != id || last.Attempt != r.Attempt || last.Status != Succeeded || last.Error != "" || !last.Due.IsZero() {
		return JobResult{}, al.Reject(al.Conflict)
	}
	v, e := al.Decode(r.Result)
	out, ok := v.(al.Inputs)
	if e != nil || !ok {
		return JobResult{}, al.Reject(al.Conflict)
	}
	canonical, e := json.Marshal(out)
	if e != nil || !bytes.Equal(r.Result, canonical) {
		return JobResult{}, al.Reject(al.Conflict)
	}
	return JobResult{id, Succeeded, out}, nil
}

func absentResultPayload(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(raw, []byte("null"))
}
