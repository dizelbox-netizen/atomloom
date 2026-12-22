package process

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func prefixTestLimits() PrefixLimits {
	return PrefixLimits{Steps: 128, Bytes: 4096, Retries: 3, TimeoutMS: 5000}
}

func prefixTestPlan(t *testing.T, name string, before func(context.Context, string) error) *al.Plan {
	t.Helper()
	var r al.Registry
	f := al.New(name, al.Ports{"n": al.Int})
	in := al.Ref("inputs.n")
	for i, step := range []string{"first", "second", "third"} {
		spec := al.Spec{Name: "fixture." + step, Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"n": al.Int}, Output: al.Int}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if before != nil {
				if err := before(ctx, step); err != nil {
					return nil, err
				}
			}
			n := in["n"].(int64)
			if i < 2 {
				n++
			}
			return n, nil
		}}); err != nil {
			t.Fatal(err)
		}
		in = f.Add(step, spec.Key(), al.Args{"n": in})
	}
	f.Outputs["n"] = in
	p, err := al.Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPrefixCheckpointLifecycleAndDetachedMetadata(t *testing.T) {
	h := PrefixHost{DB: &al.Memory{}}
	ctx := context.Background()
	calls := map[string]int{}
	p := prefixTestPlan(t, "prefix", func(_ context.Context, step string) error { calls[step]++; return nil })
	input := al.Inputs{"n": int64(math.MaxInt64 - 2)}
	s, err := h.Start(ctx, "sample", p, input, prefixTestLimits())
	if err != nil || s.Revision != 1 || s.Completed != 0 || s.Total != 3 || s.Done || len(calls) != 0 {
		t.Fatalf("bad nonexecuting Start: %+v %v calls=%v", s, err, calls)
	}
	input["n"] = int64(1)
	meta, _ := json.Marshal(s)
	if !bytes.Equal(meta, []byte(`{"id":"sample","plan_sha256":"`+p.Hash()+`","revision":1,"completed":0,"total":3,"done":false}`)) {
		t.Fatalf("metadata unexpectedly exposed private state: %s", meta)
	}
	if v, err := h.Result("sample"); !al.Is(err, al.Unavailable) || v != nil {
		t.Fatalf("partial result escaped: %#v %v", v, err)
	}
	for i := 1; i <= 3; i++ {
		prev := s
		s, err = h.Advance(ctx, "sample", s.Revision, p)
		if err != nil || s.Revision != prev.Revision+1 || s.Completed != i || s.Done != (i == 3) {
			t.Fatalf("advance %d did not commit exactly one step: %+v %v", i, s, err)
		}
		if _, err := h.Advance(ctx, "sample", prev.Revision, p); !al.Is(err, al.Conflict) {
			t.Fatalf("stale revision accepted: %v", err)
		}
	}
	if _, err := h.Advance(ctx, "sample", s.Revision, p); !al.Is(err, al.Conflict) {
		t.Fatalf("terminal plan executed again: %v", err)
	}
	for _, name := range []string{"first", "second", "third"} {
		if calls[name] != 1 {
			t.Fatalf("replayed committed atom %s: %v", name, calls)
		}
	}
	for range 2 {
		out, err := h.Result("sample")
		if err != nil || out["n"] != int64(math.MaxInt64) {
			t.Fatalf("no exact detached result: %#v %v", out, err)
		}
		out["n"] = int64(-1)
	}
	r, err := h.get("sample")
	if err != nil || len(r.Input) != 0 || len(r.Checkpoint.Results) != 0 || r.Checkpoint.Binding != "" ||
		r.Checkpoint.Steps != 3 || r.Checkpoint.Bytes <= 3*19 {
		t.Fatalf("final result not separated from private prefix or wrong accounting: %+v %v", r, err)
	}
	if actual, err := h.Status("sample"); err != nil || actual != s {
		t.Fatalf("status read changed revision: %+v %v", actual, err)
	}
}

func TestPrefixCheckpointFailureAndCancellationDoNotCommit(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"parent canceled", "atom canceled", "atom invalid", "time expires"} {
		t.Run(mode, func(t *testing.T) {
			h := PrefixHost{DB: &al.Memory{}}
			calls := 0
			parent, cancel := context.WithCancel(ctx)
			defer cancel()
			limits := prefixTestLimits()
			if mode == "time expires" {
				limits.TimeoutMS = 40
			}
			p := prefixTestPlan(t, "prefix", func(inner context.Context, step string) error {
				calls++
				if step != "second" {
					return nil
				}
				switch mode {
				case "parent canceled":
					cancel()
				case "atom canceled":
					return al.Reject(al.Canceled)
				case "atom invalid":
					return al.Reject(al.Invalid)
				case "time expires":
					<-inner.Done()
				}
				return nil
			})
			start, err := h.Start(ctx, "sample", p, al.Inputs{"n": int64(1)}, limits)
			if err != nil {
				t.Fatal(err)
			}
			before, err := h.Advance(ctx, "sample", start.Revision, p)
			if err != nil || before.Completed != 1 {
				t.Fatalf("fixture did not yield: %+v %v", before, err)
			}
			different := prefixTestPlan(t, "other", func(context.Context, string) error { t.Fatal("wrong plan invoked"); return nil })
			if _, err := h.Advance(ctx, "sample", before.Revision, different); !al.Is(err, al.Version) {
				t.Fatalf("plan drift not rejected before dispatch: %v", err)
			}
			want := al.Canceled
			if mode == "atom invalid" {
				want = al.Invalid
			}
			if _, err := h.Advance(parent, "sample", before.Revision, p); !al.Is(err, want) {
				t.Fatalf("want real stop (%s), got %v", want, err)
			}
			if after, err := h.Status("sample"); err != nil || after != before || calls != 2 {
				t.Fatalf("failed advance changed state or replayed earlier work: %+v %v calls=%d", after, err, calls)
			}
			if r, err := h.get("sample"); err != nil || r.Checkpoint.Steps != 1 || len(r.Checkpoint.Results) != 1 {
				t.Fatalf("failed attempt changed durable counters: %+v %v", r, err)
			}
		})
	}
}

func TestPrefixCheckpointCASAllowsOnlyOneCommit(t *testing.T) {
	h := PrefixHost{DB: &al.Memory{}}
	ctx := context.Background()
	entered, release := make(chan struct{}, 2), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	p := prefixTestPlan(t, "prefix", func(ctx context.Context, name string) error {
		if name != "first" {
			t.Errorf("unexpected atom in first advance: %s", name)
		}
		entered <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return al.Reject(al.Canceled)
		}
	})
	start, err := h.Start(ctx, "sample", p, al.Inputs{"n": int64(1)}, prefixTestLimits())
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 2)
	for range 2 {
		go func() { _, err := h.Advance(ctx, "sample", start.Revision, p); result <- err }()
	}
	for range 2 {
		select {
		case <-entered:
		case err := <-result:
			t.Fatalf("expected overlapping pure work before commit: %v", err)
		}
	}
	once.Do(func() { close(release) })
	commits, stale := 0, 0
	for range 2 {
		switch err := <-result; {
		case err == nil:
			commits++
		case al.Is(err, al.Conflict):
			stale++
		default:
			t.Fatal(err)
		}
	}
	after, err := h.Status("sample")
	if err != nil || commits != 1 || stale != 1 || after.Completed != 1 || after.Revision != start.Revision+1 {
		t.Fatalf("commits: %d, stale: %d, status %+v, %v", commits, stale, after, err)
	}
}

func TestPrefixCheckpointFixedBudgetsAndFinalAtomicity(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"steps", "final output bytes"} {
		t.Run(name, func(t *testing.T) {
			h := PrefixHost{DB: &al.Memory{}}
			p := prefixTestPlan(t, "prefix", nil)
			l := prefixTestLimits()
			if name == "steps" {
				l.Steps = 2
			} else {
				l.Bytes = 3 // all step results fit, but {"n":3} does not
			}
			s, err := h.Start(ctx, "sample", p, al.Inputs{"n": int64(1)}, l)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				s, err = h.Advance(ctx, "sample", s.Revision, p)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err = h.Advance(ctx, "sample", s.Revision, p); !al.Is(err, al.Limit) {
				t.Fatalf("sliced execution reset %s budget: %v", name, err)
			}
			if cur, err := h.Status("sample"); err != nil || cur != s || cur.Done || cur.Completed != 2 {
				t.Fatalf("final step was published separately from its output: %+v %v", cur, err)
			}
			if out, err := h.Result("sample"); !al.Is(err, al.Unavailable) || out != nil {
				t.Fatalf("failed final result was exposed: %#v %v", out, err)
			}
		})
	}
	var r al.Registry
	fn := al.New("retry-budget", al.Ports{"n": al.Int})
	in := al.Ref("inputs.n")
	calls := map[string]int{}
	for _, id := range []string{"first", "second"} {
		a := al.Func{
			Descriptor: al.Spec{Name: "fixture." + id, Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, p al.Inputs) (any, error) {
				calls[id]++
				if calls[id] == 1 {
					return nil, al.Reject(al.Temporary)
				}
				return p["n"], nil
			},
		}
		if err := r.Register(a); err != nil {
			t.Fatal(err)
		}
		in = fn.Block(id, a.Spec().Key(), al.Args{"n": in}, al.Control{Op: "retry", Attempts: 2})
	}
	fn.Outputs["n"] = in
	p, err := al.Compile(r.Snapshot(), fn)
	if err != nil {
		t.Fatal(err)
	}
	h := PrefixHost{DB: &al.Memory{}}
	limit := prefixTestLimits()
	limit.Retries = 0
	if _, err := h.Start(ctx, "sample", p, al.Inputs{"n": int64(1)}, limit); !al.Is(err, al.Invalid) {
		t.Fatalf("zero must not implicitly enable default retries: %v", err)
	}
	limit.Retries = 1
	s, err := h.Start(ctx, "sample", p, al.Inputs{"n": int64(1)}, limit)
	if err != nil {
		t.Fatal(err)
	}
	s, err = h.Advance(ctx, "sample", s.Revision, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Advance(ctx, "sample", s.Revision, p); !al.Is(err, al.Limit) || calls["first"] != 2 || calls["second"] != 1 {
		t.Fatalf("retry budget reset or wrong attempts: %v calls=%v", err, calls)
	}
	if durable, err := h.get("sample"); err != nil || durable.Status != s || durable.Checkpoint.Retries != 1 {
		t.Fatalf("retry budget was not durable: %+v %v", durable, err)
	}
}

func TestPrefixCheckpointZeroStepAndEmptyMap(t *testing.T) {
	ctx := context.Background()
	h := PrefixHost{DB: &al.Memory{}}
	f := al.New("empty", al.Ports{"n": al.Int})
	f.Outputs["n"] = al.Ref("inputs.n")
	p, err := al.Compile(al.Snapshot{}, f)
	if err != nil {
		t.Fatal(err)
	}
	init, err := h.Start(ctx, "empty", p, al.Inputs{"n": int64(math.MaxInt64)}, prefixTestLimits())
	if err != nil || init.Total != 0 || init.Done {
		t.Fatalf("nonexecuting Start failed: %+v %v", init, err)
	}
	complete, err := h.Advance(ctx, "empty", init.Revision, p)
	if err != nil || !complete.Done || complete.Completed != 0 {
		t.Fatalf("zero-step output did not commit: %+v %v", complete, err)
	}
	if out, err := h.Result("empty"); err != nil || out["n"] != int64(math.MaxInt64) {
		t.Fatalf("exact zero-step output lost: %#v %v", out, err)
	}
	var r al.Registry
	identity := al.Func{
		Descriptor: al.Spec{Name: "fixture.item", Version: "1.0.0", Inputs: al.Ports{"item": al.Object}, Output: al.Object, Effect: al.Pure},
		Apply:      func(context.Context, al.Inputs) (any, error) { t.Fatal("empty map called atom"); return nil, nil },
	}
	if err = r.Register(identity); err != nil {
		t.Fatal(err)
	}
	f = al.New("empty-map", al.Ports{"rows": al.Records})
	empty := f.Block("map", identity.Spec().Key(), al.Args{"items": al.Ref("inputs.rows")}, al.Control{Op: "map", Workers: 1, Batch: 1})
	f.Outputs["rows"] = f.Block("second", identity.Spec().Key(), al.Args{"items": empty}, al.Control{Op: "map", Workers: 1, Batch: 1})
	p, err = al.Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	limits := prefixTestLimits()
	limits.Steps = 1
	init, err = h.Start(ctx, "map", p, al.Inputs{"rows": []any{}}, limits)
	if err != nil {
		t.Fatal(err)
	}
	mid, err := h.Advance(ctx, "map", init.Revision, p)
	if err != nil || mid.Completed != 1 {
		t.Fatalf("empty map checkpoint failed: %+v %v", mid, err)
	}
	if r, err := h.get("map"); err != nil || r.Checkpoint.Steps != 0 {
		t.Fatalf("empty map cannot be required to charge a native call: %+v %v", r, err)
	}
	if out, err := h.Advance(ctx, "map", mid.Revision, p); err != nil || !out.Done {
		t.Fatalf("empty map checkpoint did not resume: %+v %v", out, err)
	}
}

func TestPrefixCheckpointRejectsEffectsBeforeDispatch(t *testing.T) {
	var r al.Registry
	read := al.Func{
		Descriptor: al.Spec{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.read"}},
		Apply:      func(context.Context, al.Inputs) (any, error) { t.Fatal("effectful atom called"); return nil, nil },
	}
	if err := r.Register(read); err != nil {
		t.Fatal(err)
	}
	child := al.New("child", al.Ports{"n": al.Int})
	child.Outputs["n"] = child.Add("read", read.Spec().Key(), al.Args{"n": al.Ref("inputs.n")})
	parent := al.New("parent", al.Ports{"n": al.Int})
	parent.Outputs["result"] = parent.Add("parent", "child@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	p, err := (al.Compiler{Atoms: r.Snapshot(), Formulas: map[string]al.Formula{"child@1.0.0": child}, Allow: map[al.Effect]bool{al.Read: true}}).Compile(parent)
	if err != nil {
		t.Fatal(err)
	}
	h := PrefixHost{DB: &al.Memory{}}
	ctx := context.Background()
	if _, err = h.Start(ctx, "sample", p, al.Inputs{"n": int64(1)}, prefixTestLimits()); !al.Is(err, al.Denied) {
		t.Fatalf("effect permission leaked to prefix host: %v", err)
	}
	if _, err = h.Status("sample"); !al.Is(err, al.Unavailable) {
		t.Fatalf("failed start published a record: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	p = prefixTestPlan(t, "prefix", nil)
	if _, err = h.Start(canceled, "sample", p, nil, prefixTestLimits()); !al.Is(err, al.Canceled) {
		t.Fatalf("parent cancellation ignored: %v", err)
	}
	if _, err = h.Advance(canceled, "sample", 1, p); !al.Is(err, al.Canceled) {
		t.Fatalf("parent cancellation was not checked before store lookup: %v", err)
	}
	if _, err = h.Start(ctx, "sample", p, al.Inputs{"n": strings.Repeat("x", maxPrefixInputBytes)}, prefixTestLimits()); !al.Is(err, al.Limit) {
		t.Fatalf("input budget ignored: %v", err)
	}
}
