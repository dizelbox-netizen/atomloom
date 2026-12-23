package atomloom

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"
)

// PreviewParallelTraceEvent contains only compiled identities and monotonic
// elapsed time for an actual parallel control branch. Paths contain compiled
// step IDs, never the runtime effect path (which can include input digests).
// Group IDs distinguish repeated/nested instances in this one invocation.
type PreviewParallelTraceEvent struct {
	Type         string   `json:"type"`
	Seq          int      `json:"seq"`
	Group        int      `json:"group"`
	ParentGroup  int      `json:"parent_group,omitempty"`
	ParentBranch string   `json:"parent_branch,omitempty"`
	Path         []string `json:"path,omitempty"`
	Branches     []string `json:"branches,omitempty"`
	Branch       string   `json:"branch,omitempty"`
	NS           *int64   `json:"ns,omitempty"`
	OK           *bool    `json:"ok,omitempty"`
}

const (
	PreviewParallelTraceMaxEvents = 256
	PreviewParallelTraceMaxBytes  = 32 << 10
	previewParallelTraceMaxDepth  = 32
	// Reserve enough for Studio's per-event run ID and NDJSON framing.
	previewParallelTraceWireOverhead = 64
)

// PreviewParallelTraceSummary is a distinct receipt from top-level
// logical completion events. Complete is false on failure or lost metadata.
type PreviewParallelTraceSummary struct {
	Events    int  `json:"events"`
	Complete  bool `json:"complete"`
	Truncated bool `json:"truncated"`
}

type previewParallelTrace struct {
	mu        sync.Mutex
	origin    time.Time
	events    chan<- PreviewParallelTraceEvent
	group     int
	count     int
	bytes     int
	expected  int
	starts    int
	ends      int
	failed    bool
	truncated bool
}

type previewParallelScope struct {
	path   []string
	group  int
	branch string
}
type previewParallelScopeKey struct{}

func parallelScope(ctx context.Context) previewParallelScope {
	value, _ := ctx.Value(previewParallelScopeKey{}).(previewParallelScope)
	return value
}

// ExecutePreviewParallel runs one capability-free pure plan, preserving normal
// outputs and the caller's existing trusted top-level OnStep observer. The
// optional branch metadata channel is caller-owned and must remain open until
// this method returns. Sending metadata is nonblocking and loss is explicit.
// No effect hooks, checkpoints, custom clocks or simulation are permitted.
func (p *Plan) ExecutePreviewParallel(ctx context.Context, in Inputs, l Limits, events chan<- PreviewParallelTraceEvent) (Inputs, PreviewParallelTraceSummary, error) {
	if events == nil {
		return nil, PreviewParallelTraceSummary{}, Reject(Invalid)
	}
	if err := p.RequirePure(); err != nil {
		return nil, PreviewParallelTraceSummary{}, err
	}
	if l.Checkpoint != nil || l.Guard != nil || l.Simulate != nil || l.OnSimulation != nil || l.Clock != nil || l.Jitter != nil {
		return nil, PreviewParallelTraceSummary{}, Reject(Denied)
	}
	t := &previewParallelTrace{origin: time.Now(), events: events}
	out, err := p.executePlan(ctx, in, l, executionOptions{parallelTrace: t})
	t.mu.Lock()
	defer t.mu.Unlock()
	return out, PreviewParallelTraceSummary{
		Events:    t.count,
		Complete:  err == nil && !t.truncated && !t.failed && t.starts == t.expected && t.ends == t.expected,
		Truncated: t.truncated,
	}, err
}

func (t *previewParallelTrace) stepContext(ctx context.Context, id string) context.Context {
	scope := parallelScope(ctx)
	if len(scope.path) >= previewParallelTraceMaxDepth {
		t.mu.Lock()
		t.truncated = true
		t.mu.Unlock()
		return ctx
	}
	scope.path = append(slices.Clone(scope.path), id)
	return context.WithValue(ctx, previewParallelScopeKey{}, scope)
}

func (t *previewParallelTrace) offerLocked(event PreviewParallelTraceEvent) bool {
	if t.truncated {
		return false
	}
	event.Seq = t.count + 1
	raw, err := json.Marshal(event)
	if err != nil || t.count >= PreviewParallelTraceMaxEvents ||
		t.bytes+len(raw)+previewParallelTraceWireOverhead > PreviewParallelTraceMaxBytes {
		t.truncated = true
		return false
	}
	select {
	case t.events <- event:
		t.count++
		t.bytes += len(raw) + previewParallelTraceWireOverhead
		return true
	default:
		t.truncated = true
		return false
	}
}

// groupEvent occurs before workers enter and records the expected target set.
func (t *previewParallelTrace) groupEvent(ctx context.Context, names []string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.truncated {
		return 0
	}
	scope := parallelScope(ctx)
	t.group++
	id := t.group
	if !t.offerLocked(PreviewParallelTraceEvent{
		Type: "parallel_group", Group: id, ParentGroup: scope.group, ParentBranch: scope.branch,
		Path: slices.Clone(scope.path), Branches: slices.Clone(names),
	}) {
		return 0
	}
	t.expected += len(names)
	return id
}

// A start is captured inside the chosen worker, not when arranging the
// pool. The same real monotonic epoch is shared by all nested workers.
func (t *previewParallelTrace) branchStart(ctx context.Context, group int, branch string) context.Context {
	if group == 0 {
		return ctx
	}
	t.mu.Lock()
	ns := time.Since(t.origin).Nanoseconds()
	if ns < 0 || ns > 1<<53-1 {
		t.truncated = true
	} else if t.offerLocked(PreviewParallelTraceEvent{Type: "parallel_start", Group: group, Branch: branch, NS: &ns}) {
		t.starts++
	}
	t.mu.Unlock()
	scope := parallelScope(ctx)
	scope.group, scope.branch = group, branch
	return context.WithValue(ctx, previewParallelScopeKey{}, scope)
}

func (t *previewParallelTrace) branchEnd(group int, branch string, err error) {
	if group == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ns := time.Since(t.origin).Nanoseconds()
	if ns < 0 || ns > 1<<53-1 {
		t.truncated = true
		return
	}
	ok := err == nil
	if !ok {
		t.failed = true
	}
	if t.offerLocked(PreviewParallelTraceEvent{Type: "parallel_end", Group: group, Branch: branch, NS: &ns, OK: &ok}) {
		t.ends++
	}
}
