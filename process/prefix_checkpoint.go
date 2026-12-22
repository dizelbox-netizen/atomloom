package process

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxPrefixTopSteps    = 128
	maxPrefixInputBytes  = 256 << 10
	maxPrefixOutputBytes = 1 << 20
	maxPrefixRecordBytes = 2 << 20
	maxPrefixTimeoutMS   = 30_000
	maxPrefixSteps       = 100_000
	maxPrefixRetries     = 32
	maxPrefixWorkers     = 128
)

// PrefixLimits are immutable across advances. TimeoutMS is a per-advance
// deadline, not a wall-clock deadline across process restarts. All values
// must be positive: zero is not used to request the runtime's defaults.
type PrefixLimits struct {
	Steps     int `json:"steps"`
	Bytes     int `json:"bytes"`
	Retries   int `json:"retries"`
	TimeoutMS int `json:"timeout_ms"`
}

func (l PrefixLimits) validate() error {
	if l.Steps < 1 || l.Bytes < 1 || l.Retries < 1 || l.TimeoutMS < 1 {
		return al.Reject(al.Invalid)
	}
	if l.Steps > maxPrefixSteps || l.Bytes > maxPrefixOutputBytes || l.Retries > maxPrefixRetries || l.TimeoutMS > maxPrefixTimeoutMS {
		return al.Reject(al.Limit)
	}
	return nil
}

// PrefixStatus contains only detached metadata, never input, output,
// checkpoint values, or a token that carries execution authority.
type PrefixStatus struct {
	ID         string `json:"id"`
	PlanSHA256 string `json:"plan_sha256"`
	Revision   uint64 `json:"revision"`
	Completed  int    `json:"completed"`
	Total      int    `json:"total"`
	Done       bool   `json:"done"`
}

// Omit the single-worker default so existing records and closed wire
// profiles retain their exact encoding. Larger budgets require opt-in.
type prefixBudget struct {
	PrefixLimits
	Workers int `json:"workers,omitempty"`
}

type prefixRecord struct {
	Schema     int                            `json:"schema"`
	Status     PrefixStatus                   `json:"status"`
	Limits     prefixBudget                   `json:"limits"`
	Input      json.RawMessage                `json:"input,omitempty"`
	Checkpoint al.Checkpoint                  `json:"checkpoint"`
	Result     json.RawMessage                `json:"result,omitempty"`
	Pending    map[string]al.BranchCheckpoint `json:"pending,omitempty"`
	TaskSHA256 string                         `json:"task_sha256,omitempty"`
	TaskNonce  string                         `json:"task_nonce,omitempty"`
}

// PrefixHost coordinates a single pure plan in a trusted private Store. Each
// top-level step commits as a unit. Finished parallel branches may be saved
// privately until that step commits. Concurrent or interrupted advances
// may duplicate uncommitted pure work, but only one revision can commit.
// This is not a worker service or a checkpoint-import interface.
type PrefixHost struct{ DB al.Store }

func prefixKey(id string) string { return "prefix-checkpoint/v1/" + id }

func prefixHashValid(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	for _, c := range hash {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func prefixRead(state al.State, id string) (prefixRecord, error) {
	var r prefixRecord
	raw, exists := state.Data[prefixKey(id)]
	if !exists {
		return r, al.Reject(al.Unavailable)
	}
	if len(raw) > maxPrefixRecordBytes {
		return r, al.Reject(al.Conflict)
	}
	if json.Unmarshal(raw, &r) != nil {
		return prefixRecord{}, al.Reject(al.Conflict)
	}
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(raw, canonical) {
		return prefixRecord{}, al.Reject(al.Conflict)
	}
	v, cp := r.Status, r.Checkpoint
	if (r.Schema != 1 && r.Schema != 2) || v.ID != id || !prefixHashValid(v.PlanSHA256) || v.Total < 0 || v.Total > maxPrefixTopSteps ||
		v.Completed < 0 || v.Completed > v.Total || v.Revision == 0 ||
		r.Limits.Workers < 0 || r.Limits.Workers == 1 || r.Limits.Workers > maxPrefixWorkers ||
		r.Limits.validate() != nil || cp.Steps < 0 || cp.Steps > int64(r.Limits.Steps) ||
		cp.Bytes < 0 || cp.Bytes > int64(r.Limits.Bytes) || cp.Retries < 0 || cp.Retries > int64(r.Limits.Retries) {
		return prefixRecord{}, al.Reject(al.Conflict)
	}
	if !r.validPending() || !r.validTaskRecord() {
		return prefixRecord{}, al.Reject(al.Conflict)
	}
	if v.Done {
		expectedRevision := max(v.Total, 1) + 1
		if v.Completed != v.Total || v.Revision != uint64(expectedRevision) || len(r.Result) == 0 ||
			len(r.Result) > r.Limits.Bytes || len(r.Input) != 0 || cp.Binding != "" || len(cp.Results) != 0 {
			return prefixRecord{}, al.Reject(al.Conflict)
		}
	} else {
		if v.Revision != uint64(v.Completed+1) || (v.Total != 0 && v.Completed == v.Total) ||
			len(r.Input) == 0 || len(r.Input) > maxPrefixInputBytes || len(r.Result) != 0 ||
			len(cp.Results) != v.Completed || (v.Completed > 0 && !prefixHashValid(cp.Binding)) ||
			(v.Completed == 0 && (cp.Binding != "" || cp.Steps != 0 || cp.Bytes != 0 || cp.Retries != 0)) {
			return prefixRecord{}, al.Reject(al.Conflict)
		}
	}
	return r, nil
}

func prefixPut(state *al.State, r prefixRecord) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return al.Reject(al.Invalid)
	}
	if len(raw) > maxPrefixRecordBytes {
		return al.Reject(al.Limit)
	}
	state.Data[prefixKey(r.Status.ID)] = raw
	return nil
}

func prefixObject(raw []byte) (al.Inputs, error) {
	v, err := al.Decode(raw)
	if err != nil {
		return nil, err
	}
	in, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	return in, nil
}

// Start validates and freezes the supplied inputs without invoking any atom.
// The compiled plan must be supplied again on each advance; only its identity
// is stored.
func (h PrefixHost) Start(ctx context.Context, id string, p *al.Plan, in al.Inputs, limits PrefixLimits) (PrefixStatus, error) {
	return h.StartWithWorkers(ctx, id, p, in, limits, 1)
}

// StartWithWorkers freezes a per-advance concurrency ceiling (1..128).
// Parallel branches and nested calls share the slots. Individual completed
// branches can survive a crash before the join. Advance cannot raise the budget.
func (h PrefixHost) StartWithWorkers(ctx context.Context, id string, p *al.Plan, in al.Inputs, limits PrefixLimits, workers int) (PrefixStatus, error) {
	if h.DB == nil {
		return PrefixStatus{}, al.Reject(al.Invalid)
	}
	r, err := preparePrefixStart(ctx, id, p, in, limits, workers)
	if err != nil {
		return PrefixStatus{}, err
	}
	if err = h.commitStart(ctx, r); err != nil {
		return PrefixStatus{}, err
	}
	return r.Status, nil
}

func preparePrefixStart(ctx context.Context, id string, p *al.Plan, in al.Inputs, limits PrefixLimits, workers int) (prefixRecord, error) {
	if ctx == nil || !waitID(id) {
		return prefixRecord{}, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return prefixRecord{}, al.Reject(al.Canceled)
	}
	if err := limits.validate(); err != nil {
		return prefixRecord{}, err
	}
	if workers < 1 {
		return prefixRecord{}, al.Reject(al.Invalid)
	}
	if workers > maxPrefixWorkers {
		return prefixRecord{}, al.Reject(al.Limit)
	}
	if err := checkPurePlan(p); err != nil {
		return prefixRecord{}, err
	}
	total := len(p.Explain().Nodes)
	if total > maxPrefixTopSteps {
		return prefixRecord{}, al.Reject(al.Limit)
	}
	if in == nil {
		in = al.Inputs{}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return prefixRecord{}, al.Reject(al.Invalid)
	}
	if len(raw) > maxPrefixInputBytes {
		return prefixRecord{}, al.Reject(al.Limit)
	}
	frozen, err := prefixObject(raw)
	if err != nil {
		return prefixRecord{}, err
	}
	if err = p.ValidateInputs(frozen); err != nil {
		return prefixRecord{}, err
	}
	r := prefixRecord{Schema: 1, Status: PrefixStatus{ID: id, PlanSHA256: p.Hash(), Revision: 1, Total: total},
		Limits: prefixBudget{PrefixLimits: limits}, Input: raw}
	if workers > 1 {
		r.Limits.Workers = workers
	}
	return r, nil
}

func (h PrefixHost) commitStart(ctx context.Context, r prefixRecord) error {
	return h.DB.Update(func(state *al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if _, exists := state.Data[prefixKey(r.Status.ID)]; exists {
			return al.Reject(al.Conflict)
		}
		return prefixPut(state, r)
	})
}

func (h PrefixHost) get(id string) (prefixRecord, error) {
	if h.DB == nil || !waitID(id) {
		return prefixRecord{}, al.Reject(al.Invalid)
	}
	var r prefixRecord
	err := h.DB.View(func(state al.State) error {
		var err error
		r, err = prefixRead(state, id)
		return err
	})
	return r, err
}

// Status is read-only and exposes only detached aggregate state.
func (h PrefixHost) Status(id string) (PrefixStatus, error) {
	r, err := h.get(id)
	if err != nil {
		return PrefixStatus{}, err
	}
	if r.Schema != 1 {
		return PrefixStatus{}, al.Reject(al.Denied)
	}
	return r.Status, nil
}

// Result returns an independently decoded result only after a final commit.
// It never executes the plan or updates counters.
func (h PrefixHost) Result(id string) (al.Inputs, error) {
	r, err := h.get(id)
	if err != nil {
		return nil, err
	}
	if r.Schema != 1 {
		return nil, al.Reject(al.Denied)
	}
	if !r.Status.Done {
		return nil, al.Reject(al.Unavailable)
	}
	return prefixObject(r.Result)
}

// PinnedPrefixResult carries metadata and the final output from one validated
// private snapshot. It does not identify input values or distinguish stores.
type PinnedPrefixResult struct {
	PrefixStatus
	Result al.Inputs `json:"result"`
}

// ResultPinned reads the committed result after checking its exact plan and
// revision. A matching unfinished checkpoint does not disclose any values.
func (h PrefixHost) ResultPinned(id, expectedPlan string, expectedRevision uint64) (PinnedPrefixResult, error) {
	if !prefixHashValid(expectedPlan) || expectedRevision == 0 {
		return PinnedPrefixResult{}, al.Reject(al.Invalid)
	}
	r, err := h.get(id)
	if err != nil {
		return PinnedPrefixResult{}, err
	}
	if r.Schema != 1 {
		return PinnedPrefixResult{}, al.Reject(al.Denied)
	}
	if r.Status.PlanSHA256 != expectedPlan || r.Status.Revision != expectedRevision {
		return PinnedPrefixResult{}, al.Reject(al.Conflict)
	}
	if !r.Status.Done {
		return PinnedPrefixResult{}, al.Reject(al.Unavailable)
	}
	result, err := prefixObject(r.Result)
	if err != nil {
		return PinnedPrefixResult{}, al.Reject(al.Conflict)
	}
	return PinnedPrefixResult{PrefixStatus: r.Status, Result: result}, nil
}

// Advance resumes at most one new top-level step. If this is the last step,
// it commits the complete final output in the same transaction. A real
// timeout, cancellation or step error never intentionally advances revision.
func (h PrefixHost) Advance(ctx context.Context, id string, revision uint64, p *al.Plan) (PrefixStatus, error) {
	return h.advancePrefix(ctx, id, revision, p, "")
}

func (h PrefixHost) advancePrefix(ctx context.Context, id string, revision uint64, p *al.Plan, expectedTask string) (PrefixStatus, error) {
	if ctx == nil {
		return PrefixStatus{}, al.Reject(al.Invalid)
	}
	if ctx.Err() != nil {
		return PrefixStatus{}, al.Reject(al.Canceled)
	}
	r, err := h.get(id)
	if err != nil {
		return PrefixStatus{}, err
	}
	if expectedTask == "" {
		if r.Schema != 1 {
			return PrefixStatus{}, al.Reject(al.Denied)
		}
	} else if err := r.matchTask(expectedTask); err != nil {
		return PrefixStatus{}, err
	}
	if r.Status.Done || r.Status.Revision != revision {
		return PrefixStatus{}, al.Reject(al.Conflict)
	}
	if err := checkPurePlan(p); err != nil {
		return PrefixStatus{}, err
	}
	if r.Status.PlanSHA256 != p.Hash() || r.Status.Total != len(p.Explain().Nodes) {
		return PrefixStatus{}, al.Reject(al.Version)
	}
	input, err := prefixObject(r.Input)
	if err != nil {
		return PrefixStatus{}, err
	}

	sliceCtx, stopSlice := context.WithTimeout(ctx, time.Duration(r.Limits.TimeoutMS)*time.Millisecond)
	defer stopSlice()
	cp := r.Checkpoint
	used := maps.Clone(r.Pending)
	if used == nil {
		used = make(map[string]al.BranchCheckpoint)
	}
	out, runErr := p.AdvanceCheckpoint(sliceCtx, input, al.Limits{
		Checkpoint: &cp, Workers: max(1, r.Limits.Workers), Steps: r.Limits.Steps, Bytes: r.Limits.Bytes, Retries: r.Limits.Retries,
		Timeout: time.Duration(r.Limits.TimeoutMS) * time.Millisecond,
	}, al.BranchJournal{
		RunID: id, Saved: r.Pending,
		Save: func(ctx context.Context, name string, branch al.BranchCheckpoint) error {
			if err := h.saveBranch(ctx, r, name, branch); err != nil {
				return err
			}
			used[name] = branch
			return nil
		},
	})
	if sliceCtx.Err() != nil {
		return PrefixStatus{}, al.Reject(al.Canceled)
	}
	if runErr != nil {
		return PrefixStatus{}, runErr
	}
	if len(cp.Results)-r.Status.Completed != min(1, r.Status.Total) ||
		(out != nil) != (len(cp.Results) == r.Status.Total) {
		return PrefixStatus{}, al.Reject(al.Conflict)
	}

	next := r
	next.Status.Revision++
	next.Status.Completed = len(cp.Results)
	next.Checkpoint = cp
	next.Pending = nil
	if out != nil {
		result, err := json.Marshal(out)
		if err != nil {
			return PrefixStatus{}, al.Reject(al.Invalid)
		}
		if len(result) > r.Limits.Bytes {
			return PrefixStatus{}, al.Reject(al.Limit)
		}
		next.Input, next.Result = nil, result
		next.TaskNonce = ""
		next.Status.Done = true
		next.Checkpoint.Binding, next.Checkpoint.Results = "", nil
	}
	err = h.DB.Update(func(state *al.State) error {
		if sliceCtx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		current, err := prefixRead(*state, id)
		if err != nil {
			return err
		}
		if !current.samePrefix(r) || !maps.EqualFunc(current.Pending, used, sameBranch) {
			return al.Reject(al.Conflict)
		}
		return prefixPut(state, next)
	})
	if err != nil {
		return PrefixStatus{}, err
	}
	return next.Status, nil
}

// The public revision counts top-level steps. Private branch commits must
// compare the entire immutable base and merge with each other, not overwrite
// siblings that completed after this advance read its snapshot.
func (r prefixRecord) samePrefix(other prefixRecord) bool {
	a, b := r.Checkpoint, other.Checkpoint
	return r.Schema == other.Schema && r.TaskSHA256 == other.TaskSHA256 && r.TaskNonce == other.TaskNonce &&
		r.Status == other.Status && r.Limits == other.Limits && bytes.Equal(r.Input, other.Input) &&
		a.Binding == b.Binding && a.Steps == b.Steps && a.Bytes == b.Bytes && a.Retries == b.Retries &&
		slices.EqualFunc(a.Results, b.Results, func(x, y json.RawMessage) bool { return bytes.Equal(x, y) })
}

func sameBranch(a, b al.BranchCheckpoint) bool {
	return a.Binding == b.Binding && a.Steps == b.Steps && a.Bytes == b.Bytes &&
		a.Retries == b.Retries && bytes.Equal(a.Value, b.Value)
}

func (r prefixRecord) validPending() bool {
	if len(r.Pending) == 0 {
		return true
	}
	if r.Status.Done || r.Status.Completed >= r.Status.Total || len(r.Pending) > 129 {
		return false
	}
	steps := int64(r.Limits.Steps) - r.Checkpoint.Steps
	size := int64(r.Limits.Bytes) - r.Checkpoint.Bytes
	retries := int64(r.Limits.Retries) - r.Checkpoint.Retries
	for name, b := range r.Pending {
		if !waitID(name) || !prefixHashValid(b.Binding) || len(b.Value) == 0 ||
			b.Steps < 1 || b.Steps > steps || b.Bytes < int64(len(b.Value)) || b.Bytes > size ||
			b.Retries < 0 || b.Retries >= b.Steps || b.Retries > retries {
			return false
		}
		steps -= b.Steps
		size -= b.Bytes
		retries -= b.Retries
	}
	return true
}

var branchAlreadySaved = errors.New("identical branch already committed")

func (h PrefixHost) saveBranch(ctx context.Context, base prefixRecord, name string, b al.BranchCheckpoint) error {
	err := h.DB.Update(func(state *al.State) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		current, err := prefixRead(*state, base.Status.ID)
		if err != nil {
			return err
		}
		if !current.samePrefix(base) {
			return al.Reject(al.Conflict)
		}
		if old, ok := current.Pending[name]; ok {
			if !sameBranch(old, b) {
				return al.Reject(al.Conflict)
			}
			return branchAlreadySaved
		}
		if current.Pending == nil {
			current.Pending = make(map[string]al.BranchCheckpoint)
		}
		current.Pending[name] = b
		if !current.validPending() {
			return al.Reject(al.Limit)
		}
		return prefixPut(state, current)
	})
	if errors.Is(err, branchAlreadySaved) {
		return nil
	}
	return err
}
