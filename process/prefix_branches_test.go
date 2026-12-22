package process

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"reflect"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

// Each direct branch calls a subformula. The first branch includes a cache
// hit, a transient failure and two nested parallel calls. All their logical
// costs (but no part of the slow sibling) belong to that branch.
type branchFixture struct {
	cached, retried, parts, slow atomic.Int32
	beforeFast, beforeSlow       func(context.Context) error
}

func (f *branchFixture) plan(t *testing.T) *al.Plan {
	t.Helper()
	var registry al.Registry
	ports := al.Ports{"n": al.Int}
	for _, name := range []string{"cached", "retried", "part", "slow"} {
		spec := al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: ports, Output: al.Int, Effect: al.Pure}
		if err := registry.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			switch name {
			case "cached":
				f.cached.Add(1)
				if f.beforeFast != nil {
					if err := f.beforeFast(ctx); err != nil {
						return nil, err
					}
				}
			case "retried":
				if f.retried.Add(1) == 1 {
					return nil, al.Reject(al.Temporary)
				}
			case "part":
				f.parts.Add(1)
			case "slow":
				f.slow.Add(1)
				if f.beforeSlow != nil {
					if err := f.beforeSlow(ctx); err != nil {
						return nil, err
					}
				}
			}
			return in["n"], nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	args := al.Args{"n": al.Ref("inputs.n")}
	fast := al.New("fast", ports)
	for _, id := range []string{"a", "b"} {
		fast.Outputs[id] = fast.Block(id, "fixture.cached@1.0.0", args, al.Control{Op: "cache"})
	}
	fast.Outputs["c"] = fast.Block("c", "fixture.retried@1.0.0", args, al.Control{Op: "retry", Attempts: 2})
	fast.Outputs["pair"] = fast.Block("pair", "fixture.part@1.0.0", args, al.Control{Op: "parallel", Workers: 2, Cases: map[string]string{"extra": "fixture.part@1.0.0"}})
	slow := al.New("slow", ports)
	slow.Outputs["n"] = slow.Add("n", "fixture.slow@1.0.0", args)
	parent := al.New("pair", ports)
	parent.Outputs["both"] = parent.Block("join", "local.fast@1.0.0", args, al.Control{Op: "parallel", Workers: 2, Cases: map[string]string{"slow": "local.slow@1.0.0"}})
	plan, err := (al.Compiler{Atoms: registry.Snapshot(), Formulas: map[string]al.Formula{
		"local.fast@1.0.0": fast, "local.slow@1.0.0": slow,
	}}).Compile(parent)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func branchInput() al.Inputs { return al.Inputs{"n": int64(math.MaxInt64)} }

func branchReference(t *testing.T) (al.Inputs, PrefixLimits) {
	t.Helper()
	var fresh branchFixture
	out, measured, err := fresh.plan(t).ExecuteMeasured(t.Context(), branchInput(), al.Limits{Workers: 3})
	if err != nil || measured.StepBudgetUsed != 9 || measured.CacheHits != 1 || fresh.cached.Load() != 1 || fresh.parts.Load() != 2 || fresh.retried.Load() != 2 {
		t.Fatalf("reference: %+v %v", measured, err)
	}
	return out, PrefixLimits{Steps: int(measured.StepBudgetUsed), Bytes: int(measured.OutputByteBudgetUsed), Retries: 1, TimeoutMS: 5000}
}

// A transaction may already be durable when the caller loses its reply.
type afterPrefixWrite struct {
	al.Store
	after func() error
}

func (s afterPrefixWrite) Update(fn func(*al.State) error) error {
	if err := s.Store.Update(fn); err != nil {
		return err
	}
	return s.after()
}

func TestPrefixCheckpointLostBranchAcknowledgement(t *testing.T) {
	want, exact := branchReference(t)
	for _, count := range []int{1, 2} {
		t.Run(map[int]string{1: "one", 2: "all"}[count], func(t *testing.T) {
			ctx := t.Context()
			host := PrefixHost{DB: new(al.Memory)}
			var first branchFixture
			plan := first.plan(t)
			s, err := host.Start(ctx, "sample", plan, branchInput(), exact)
			if err != nil {
				t.Fatal(err)
			}
			writes := 0
			lost := PrefixHost{DB: afterPrefixWrite{host.DB, func() error {
				writes++
				if writes == count {
					return al.Reject(al.Unavailable)
				}
				return nil
			}}}
			if _, err := lost.Advance(ctx, "sample", s.Revision, plan); !al.Is(err, al.Unavailable) {
				t.Fatal(err)
			}
			r, err := host.get("sample")
			if err != nil || r.Status != s || len(r.Pending) != count || r.Checkpoint.Steps != 0 || len(r.Checkpoint.Results) != 0 {
				t.Fatalf("partial join leaked: %+v %v", r, err)
			}
			if out, err := host.Result("sample"); out != nil || !al.Is(err, al.Unavailable) {
				t.Fatal(out, err)
			}
			var rest branchFixture
			done, err := host.Advance(ctx, "sample", s.Revision, rest.plan(t))
			if err != nil || !done.Done || done.Revision != 2 || rest.cached.Load() != 0 || rest.parts.Load() != 0 || rest.retried.Load() != 0 || int(rest.slow.Load()) != 2-count {
				t.Fatalf("unexpected repeat: %+v %v fast=%d slow=%d", done, err, rest.cached.Load(), rest.slow.Load())
			}
			got, err := host.Result("sample")
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal(got, err)
			}
			assertBranchAccounting(t, host, exact)
			if err := host.saveBranch(ctx, r, "main", r.Pending["main"]); !al.Is(err, al.Conflict) {
				t.Fatalf("stale branch write: %v", err)
			}
		})
	}
}

func assertBranchAccounting(t *testing.T, h PrefixHost, limits PrefixLimits) {
	t.Helper()
	rec, err := h.get("sample")
	if err != nil || !rec.Status.Done || rec.Checkpoint.Steps != int64(limits.Steps) || rec.Checkpoint.Bytes != int64(limits.Bytes) ||
		rec.Checkpoint.Retries != 1 || len(rec.Pending) != 0 || len(rec.Input) != 0 || len(rec.Checkpoint.Results) != 0 {
		t.Fatalf("wrong final budget or retained partial data: %+v %v", rec, err)
	}
}

func TestPrefixCheckpointBranchBudgetAndCancellation(t *testing.T) {
	_, exact := branchReference(t)
	for _, mode := range []string{"steps", "bytes", "canceled", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			h := PrefixHost{DB: new(al.Memory)}
			limits := exact
			want := al.Limit
			switch mode {
			case "steps":
				limits.Steps--
			case "bytes":
				limits.Bytes--
			case "timeout":
				limits.TimeoutMS = 200
				want = al.Canceled
			case "canceled":
				want = al.Canceled
			}
			parent, cancel := context.WithCancel(ctx)
			defer cancel()
			var first branchFixture
			first.beforeSlow = func(ctx context.Context) error {
				if mode == "canceled" {
					cancel()
				}
				if mode == "timeout" {
					<-ctx.Done()
				}
				return nil
			}
			plan := first.plan(t)
			s, err := h.Start(ctx, "sample", plan, branchInput(), limits)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.Advance(parent, "sample", s.Revision, plan); !al.Is(err, want) {
				t.Fatal(err)
			}
			r, err := h.get("sample")
			if err != nil || r.Status != s || r.Pending["main"].Steps != 7 || r.Pending["main"].Retries != 1 {
				t.Fatal(r, err)
			}
			var rest branchFixture
			done, err := h.Advance(ctx, "sample", s.Revision, rest.plan(t))
			if rest.cached.Load() != 0 || rest.parts.Load() != 0 || rest.retried.Load() != 0 {
				t.Fatal("repeated saved work")
			}
			if want == al.Limit {
				if !al.Is(err, al.Limit) || rest.slow.Load() != 0 {
					t.Fatalf("budget reset: %+v %v calls=%d", done, err, rest.slow.Load())
				}
			} else if err != nil || !done.Done || rest.slow.Load() != 1 {
				t.Fatal(done, err)
			}
		})
	}
}

func TestPrefixCheckpointRejectsMismatchedPendingBeforeDispatch(t *testing.T) {
	_, limits := branchReference(t)
	ctx := t.Context()
	h := PrefixHost{DB: new(al.Memory)}
	var first branchFixture
	first.beforeSlow = func(context.Context) error { return al.Reject(al.Temporary) }
	p := first.plan(t)
	if _, err := h.Start(ctx, "sample", p, branchInput(), limits); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Advance(ctx, "sample", 1, p); !al.Is(err, al.Temporary) {
		t.Fatal(err)
	}
	rec, err := h.get("sample")
	if err != nil || len(rec.Pending) != 1 {
		t.Fatal(rec, err)
	}
	for _, mode := range []string{"run", "name", "value", "counter", "overflow", "inputs", "workers", "timeout", "duplicate", "empty"} {
		t.Run(mode, func(t *testing.T) {
			bad := rec
			b := rec.Pending["main"]
			name := "main"
			switch mode {
			case "run":
				bad.Status.ID = "other"
			case "name":
				name = "unknown"
			case "value":
				b.Value = json.RawMessage(`{"missing":true}`)
			case "counter":
				b.Steps--
			case "overflow":
				b.Bytes = math.MaxInt64
			case "inputs":
				bad.Input = json.RawMessage(`{"n":1}`)
			case "workers":
				bad.Limits.Workers = 3
			case "timeout":
				bad.Limits.TimeoutMS--
			case "duplicate":
				b.Value = json.RawMessage(`{"n":1,"n":2}`)
			case "empty":
				b.Value = nil
			}
			bad.Pending = map[string]al.BranchCheckpoint{name: b}
			if err := h.DB.Update(func(s *al.State) error { return prefixPut(s, bad) }); err != nil {
				t.Fatal(err)
			}
			var next branchFixture
			if _, err := h.Advance(ctx, bad.Status.ID, 1, next.plan(t)); !al.Is(err, al.Conflict) || next.slow.Load() != 0 || next.cached.Load() != 0 {
				t.Fatal(err)
			}
		})
	}
}

func TestPrefixCheckpointConcurrentBranchesMergeAndCommitOnce(t *testing.T) {
	_, limits := branchReference(t)
	h := PrefixHost{DB: new(al.Memory)}
	ctx := t.Context()
	var initial branchFixture
	s, err := h.StartWithWorkers(ctx, "sample", initial.plan(t), branchInput(), limits, 3)
	if err != nil {
		t.Fatal(err)
	}
	// Both competing advances have read the same empty record. Each saves
	// a different branch before the blocked siblings are allowed to finish.
	waiting := make(chan struct{}, 2)
	ready := make(chan struct{})
	release := make(chan struct{})
	block := func(ctx context.Context) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return al.Reject(al.Canceled)
		}
	}
	saved := make(chan struct{}, 2)
	both := PrefixHost{DB: afterPrefixWrite{h.DB, func() error {
		select {
		case saved <- struct{}{}:
		default:
		}
		return nil
	}}}
	var a, b branchFixture
	synchronize := func(ctx context.Context) error {
		waiting <- struct{}{}
		select {
		case <-ready:
			return nil
		case <-ctx.Done():
			return al.Reject(al.Canceled)
		}
	}
	a.beforeFast = synchronize
	b.beforeSlow = synchronize
	a.beforeSlow = block
	b.beforeFast = block
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, f := range []*branchFixture{&a, &b} {
		p := f.plan(t)
		go func() { <-start; _, err := both.Advance(ctx, "sample", s.Revision, p); results <- err }()
	}
	close(start)
	for range 2 {
		select {
		case <-waiting:
		case e := <-results:
			t.Fatalf("could not start concurrent calls: %v", e)
		}
	}
	close(ready)
	for range 2 {
		select {
		case <-saved:
		case e := <-results:
			t.Fatalf("unexpected early completion: %v", e)
		}
	}
	r, err := h.get("sample")
	if err != nil || len(r.Pending) != 2 || r.Status != s {
		t.Fatal(r, err)
	}
	duplicate := r.Pending["main"]
	duplicate.Value = bytes.Clone(duplicate.Value)
	duplicate.Value[0] = '['
	if err := h.saveBranch(ctx, r, "main", duplicate); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	close(release)
	e1, e2 := <-results, <-results
	if !(e1 == nil && al.Is(e2, al.Conflict) || e2 == nil && al.Is(e1, al.Conflict)) {
		t.Fatal(e1, e2)
	}
	assertBranchAccounting(t, h, limits)
}
