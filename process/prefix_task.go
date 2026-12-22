package process

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const taskPrefixIdentity = "atomloom:prefix-task:v1\x00"

// PrefixTaskStatus contains no nonce, inputs, intermediate values or outcome.
// The digest is a logical task identity, not an approval or authentication.
type PrefixTaskStatus struct {
	PrefixStatus
	TaskSHA256 string `json:"task_sha256"`
}

type PrefixTaskResult struct {
	PrefixTaskStatus
	Result al.Inputs `json:"result"`
}

func (r prefixRecord) taskHash() (string, error) {
	// JSON struct order is part of the v1 digest. The validated normalized
	// input object is embedded as JSON, not as an encoded string.
	v := struct {
		ID      string          `json:"id"`
		Plan    string          `json:"plan_sha256"`
		Input   json.RawMessage `json:"input"`
		Limits  PrefixLimits    `json:"limits"`
		Workers int             `json:"workers"`
		Nonce   string          `json:"nonce"`
	}{r.Status.ID, r.Status.PlanSHA256, r.Input, r.Limits.PrefixLimits, max(1, r.Limits.Workers), r.TaskNonce}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", al.Reject(al.Invalid)
	}
	h := sha256.New()
	h.Write([]byte(taskPrefixIdentity))
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (r prefixRecord) validTaskRecord() bool {
	if r.Schema == 1 {
		return r.TaskSHA256 == "" && r.TaskNonce == ""
	}
	if r.Schema != 2 || !prefixHashValid(r.TaskSHA256) {
		return false
	}
	if r.Status.Done {
		return r.TaskNonce == ""
	}
	if !prefixHashValid(r.TaskNonce) || len(r.Input) == 0 || len(r.Input) > maxPrefixInputBytes {
		return false
	}
	expected, e := r.taskHash()
	return e == nil && expected == r.TaskSHA256
}

func (r prefixRecord) matchTask(expected string) error {
	if r.Schema != 2 {
		return al.Reject(al.Denied)
	}
	if r.TaskSHA256 != expected {
		return al.Reject(al.Conflict)
	}
	return nil
}

func preparePrefixTask(ctx context.Context, id string, p *al.Plan, in al.Inputs, limits PrefixLimits, workers int, nonce string) (prefixRecord, error) {
	if !prefixHashValid(nonce) {
		return prefixRecord{}, al.Reject(al.Invalid)
	}
	r, e := preparePrefixStart(ctx, id, p, in, limits, workers)
	if e != nil {
		return prefixRecord{}, e
	}
	// For this opt-in profile, seal the normalized typed object, rather than
	// any caller-specific JSON marshaler spelling used before validation.
	normalized, e := prefixObject(r.Input)
	if e != nil {
		return prefixRecord{}, e
	}
	r.Input, e = json.Marshal(normalized)
	if e != nil {
		return prefixRecord{}, al.Reject(al.Invalid)
	}
	if len(r.Input) > maxPrefixInputBytes {
		return prefixRecord{}, al.Reject(al.Limit)
	}
	r.Schema, r.TaskNonce = 2, nonce
	r.TaskSHA256, e = r.taskHash()
	if e != nil {
		return prefixRecord{}, e
	}
	if ctx.Err() != nil {
		return prefixRecord{}, al.Reject(al.Canceled)
	}
	return r, nil
}

func (r prefixRecord) taskStatus() PrefixTaskStatus {
	return PrefixTaskStatus{PrefixStatus: r.Status, TaskSHA256: r.TaskSHA256}
}

// ReviewPrefixTask validates exact typed inputs, pure compiled plan and fixed
// budgets without dispatch or store access. Caller supplies a fresh opaque
// 32-byte nonce encoded as 64 lowercase hex; freshness is not verified.
func ReviewPrefixTask(ctx context.Context, id string, p *al.Plan, in al.Inputs, limits PrefixLimits, workers int, nonce string) (PrefixTaskStatus, error) {
	r, e := preparePrefixTask(ctx, id, p, in, limits, workers, nonce)
	if e != nil {
		return PrefixTaskStatus{}, e
	}
	// A review is not a created checkpoint; revision zero means not started.
	r.Status.Revision = 0
	return r.taskStatus(), nil
}

// StartTask atomically freezes the revalidated task at revision one. A failed
// start does not upgrade a legacy record or overwrite an existing task.
func (h PrefixHost) StartTask(ctx context.Context, id string, p *al.Plan, in al.Inputs, limits PrefixLimits, workers int, nonce, expectedTask string) (PrefixTaskStatus, error) {
	if h.DB == nil || !prefixHashValid(expectedTask) {
		return PrefixTaskStatus{}, al.Reject(al.Invalid)
	}
	r, e := preparePrefixTask(ctx, id, p, in, limits, workers, nonce)
	if e != nil {
		return PrefixTaskStatus{}, e
	}
	if r.TaskSHA256 != expectedTask {
		return PrefixTaskStatus{}, al.Reject(al.Conflict)
	}
	if e = h.commitStart(ctx, r); e != nil {
		return PrefixTaskStatus{}, e
	}
	return r.taskStatus(), nil
}

// AdvanceTask commits at most one top-level boundary and requires the exact
// logical task before executing. Competing advances may repeat pure work.
func (h PrefixHost) AdvanceTask(ctx context.Context, id string, revision uint64, p *al.Plan, expectedTask string) (PrefixTaskStatus, error) {
	if revision == 0 || !prefixHashValid(expectedTask) {
		return PrefixTaskStatus{}, al.Reject(al.Invalid)
	}
	v, e := h.advancePrefix(ctx, id, revision, p, expectedTask)
	if e != nil {
		return PrefixTaskStatus{}, e
	}
	return PrefixTaskStatus{PrefixStatus: v, TaskSHA256: expectedTask}, nil
}

func (h PrefixHost) getTask(id, expectedPlan, expectedTask string) (prefixRecord, error) {
	if !prefixHashValid(expectedPlan) || !prefixHashValid(expectedTask) {
		return prefixRecord{}, al.Reject(al.Invalid)
	}
	r, e := h.get(id)
	if e != nil {
		return prefixRecord{}, e
	}
	if e = r.matchTask(expectedTask); e != nil {
		return prefixRecord{}, e
	}
	if r.Status.PlanSHA256 != expectedPlan {
		return prefixRecord{}, al.Reject(al.Conflict)
	}
	return r, nil
}

func (h PrefixHost) TaskStatus(id, expectedPlan, expectedTask string) (PrefixTaskStatus, error) {
	r, e := h.getTask(id, expectedPlan, expectedTask)
	if e != nil {
		return PrefixTaskStatus{}, e
	}
	return r.taskStatus(), nil
}

// TaskResult binds plan, task and final revision on one private snapshot,
// before decoding the result. The trusted store/CLI remains the trust boundary.
func (h PrefixHost) TaskResult(id, expectedPlan, expectedTask string, revision uint64) (PrefixTaskResult, error) {
	if revision == 0 {
		return PrefixTaskResult{}, al.Reject(al.Invalid)
	}
	r, e := h.getTask(id, expectedPlan, expectedTask)
	if e != nil {
		return PrefixTaskResult{}, e
	}
	if r.Status.Revision != revision {
		return PrefixTaskResult{}, al.Reject(al.Conflict)
	}
	if !r.Status.Done {
		return PrefixTaskResult{}, al.Reject(al.Unavailable)
	}
	v, e := prefixObject(r.Result)
	if e != nil {
		return PrefixTaskResult{}, al.Reject(al.Conflict)
	}
	return PrefixTaskResult{PrefixTaskStatus: r.taskStatus(), Result: v}, nil
}
