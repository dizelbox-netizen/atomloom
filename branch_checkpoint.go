package atomloom

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// BranchCheckpoint is private host state for one finished direct branch of
// the current top-level parallel step. It is not an external resume token.
type BranchCheckpoint struct {
	Binding string          `json:"binding"`
	Value   json.RawMessage `json:"value"`
	Steps   int64           `json:"steps"`
	Bytes   int64           `json:"bytes"`
	Retries int64           `json:"retries"`
}

// BranchJournal belongs to one run. Saved is a read-only snapshot for the
// next step. Save calls are serialized within an advance. A host must commit
// each result against the unchanged prefix and clear all saved branches
// atomically when committing the joined step. Use a trusted private store.
type BranchJournal struct {
	RunID string
	Saved map[string]BranchCheckpoint
	Save  func(context.Context, string, BranchCheckpoint) error
}

// AdvanceCheckpoint executes at most one new top-level step of a pure plan.
// It returns nil outputs while more steps remain. On error the supplied
// checkpoint remains unchanged, but completed branches may have been saved.
// Reload the journal from storage before trying again. The caller owns the
// transaction that publishes a completed step and, if final, its outputs.
func (p *Plan) AdvanceCheckpoint(ctx context.Context, in Inputs, l Limits, j BranchJournal) (Inputs, error) {
	if err := p.RequirePure(); err != nil {
		return nil, err
	}
	if l.Guard != nil || l.Simulate != nil || l.OnSimulation != nil || l.OnStep != nil {
		return nil, Reject(Denied)
	}
	if l.Checkpoint == nil || j.Save == nil || len(j.RunID) == 0 || len(j.RunID) > 128 || !utf8.ValidString(j.RunID) {
		return nil, Reject(Invalid)
	}
	dst := l.Checkpoint
	index := len(dst.Results)
	if index > len(p.order) || index == len(p.order) && index != 0 {
		return nil, Reject(Conflict)
	}
	if len(j.Saved) != 0 && (index == len(p.order) || p.blocks[p.order[index].ID].ctrl.Op != "parallel") {
		return nil, Reject(Conflict)
	}
	cp := *dst
	cp.Results = slices.Clone(cp.Results)
	l.Checkpoint = &cp
	out, err := p.executePlan(ctx, in, l, executionOptions{journal: &j})
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, Reject(Canceled)
	}
	*dst = cp
	return out, nil
}

// Descendants share the branch's counters, including nested parallel
// workers. Subtracting global counter samples would charge concurrent siblings.
type branchCounters struct{ steps, bytes, retries atomic.Int64 }
type branchScope struct{ owner *execution }

func (r *execution) branchUsage(ctx context.Context) *branchCounters {
	if r.journal == nil {
		return nil
	}
	u, _ := ctx.Value(branchScope{r}).(*branchCounters)
	return u
}

// The binding catches accidental substitution in trusted storage. It is
// not authentication and does not make caller-provided journals safe.
func (b BranchCheckpoint) binding(root, name string) string {
	return digest([]any{root, name, b.Value, b.Steps, b.Bytes, b.Retries})
}

func branchValue(t target, raw json.RawMessage) (any, error) {
	value, err := Decode(raw)
	if err != nil || !Matches(t.b.spec.Output, value) {
		return nil, Reject(Conflict)
	}
	if t.plan != nil {
		obj := value.(Inputs)
		if len(obj) != len(t.plan.view.Outputs) {
			return nil, Reject(Conflict)
		}
		for name, kind := range t.plan.view.Outputs {
			if v, ok := obj[name]; !ok || !Matches(kind, v) {
				return nil, Reject(Conflict)
			}
		}
	}
	return value, nil
}

func (r *execution) resumeParallel(ctx context.Context, x block, path string, in Inputs) (Inputs, error) {
	j, l := r.journal, r.limits
	root := digest([]any{"parallel/v1", j.RunID, l.Checkpoint, path, l.Workers, l.Steps, l.Bytes, l.Retries, l.Timeout})
	if root == "" || len(j.Saved) > len(x.targets) {
		return nil, Reject(Conflict)
	}
	out := Inputs{}
	// Validate and reserve the complete recovered budget before dispatching
	// any sibling. A stored value cannot create fresh headroom on restart.
	for name, b := range j.Saved {
		t, ok := x.targets[name]
		if !ok || b.Binding == "" || b.Binding != b.binding(root, name) ||
			b.Steps < 1 || b.Steps > int64(l.Steps)-r.steps.Load() ||
			b.Bytes < int64(len(b.Value)) || b.Bytes > int64(l.Bytes)-r.bytes.Load() ||
			b.Retries < 0 || b.Retries >= b.Steps || b.Retries > int64(l.Retries)-r.retries.Load() {
			return nil, Reject(Conflict)
		}
		v, err := branchValue(t, b.Value)
		if err != nil {
			return nil, err
		}
		r.steps.Add(b.Steps)
		r.bytes.Add(b.Bytes)
		r.retries.Add(b.Retries)
		out[name] = v
	}
	names := slices.Sorted(maps.Keys(x.targets))
	missing := slices.DeleteFunc(names, func(k string) bool { _, ok := out[k]; return ok })
	var mu sync.Mutex
	err := r.pool(ctx, len(missing), x.ctrl.Workers, 0, func(ctx context.Context, i int) error {
		name := missing[i]
		var usage branchCounters
		value, err := r.call(context.WithValue(ctx, branchScope{r}, &usage), x.targets[name], path+"."+name, in)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return Reject(Invalid)
		}
		b := BranchCheckpoint{Value: raw, Steps: usage.steps.Load(), Bytes: usage.bytes.Load(), Retries: usage.retries.Load()}
		b.Binding = b.binding(root, name)
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil {
			return Reject(Canceled)
		}
		if err := j.Save(ctx, name, b); err != nil {
			return err
		}
		out[name] = value
		return nil
	})
	return out, err
}
