package atomloom

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testCacheAtom(version string, effect Effect, output Kind, fn func(context.Context, Inputs) (any, error)) Func {
	s := Spec{Name: "fixture.value", Version: version, Inputs: Ports{"value": Object}, Effect: effect, Output: output}
	if effect != Pure {
		s.Capabilities = []string{"fixture.value"}
	}
	return Func{Descriptor: s, Apply: fn}
}

func cacheRegistered(t *testing.T, atoms ...Func) *Registry {
	t.Helper()
	var r Registry
	for _, a := range atoms {
		if err := r.Register(a); err != nil {
			t.Fatal(err)
		}
	}
	return &r
}

func TestControlCacheExactKeysAndFreshExecutions(t *testing.T) {
	calls := map[string]int{}
	makeAtom := func(version string) Func {
		return testCacheAtom(version, Pure, Object, func(_ context.Context, i Inputs) (any, error) {
			calls[version]++
			value := i["value"].(Inputs)
			n := value["n"]
			value["n"] = int64(-1) // a handler's detached input does not poison later calls
			return Inputs{"n": n, "version": version}, nil
		})
	}
	r := cacheRegistered(t, makeAtom("1.0.0"), makeAtom("2.0.0"))
	c := Compiler{Atoms: r.Snapshot()}
	const document = `{
		"schema":1,"name":"memo","inputs":{},"steps":[
			{"id":"first","use":"fixture.value@1.0.0","with":{"value":{"value":{"a":null,"n":9007199254740992}}},"control":{"op":"cache"}},
			{"id":"hit","use":"fixture.value@1.0.0","with":{"value":{"value":{"n":9007199254740992,"a":null}}},"control":{"op":"cache"}},
			{"id":"different","use":"fixture.value@1.0.0","with":{"value":{"value":{"a":null,"n":9007199254740993}}},"control":{"op":"cache"}},
			{"id":"missing","use":"fixture.value@1.0.0","with":{"value":{"value":{"n":9007199254740992}}},"control":{"op":"cache"}},
			{"id":"version","use":"fixture.value@2.0.0","with":{"value":{"value":{"a":null,"n":9007199254740992}}},"control":{"op":"cache"}},
			{"id":"ordinary","use":"fixture.value@1.0.0","with":{"value":{"value":{"a":null,"n":9007199254740992}}}}
		],"outputs":{"first":{"ref":"steps.first"},"hit":{"ref":"steps.hit"},"different":{"ref":"steps.different"},"version":{"ref":"steps.version"}}
	}`
	p, err := c.CompileJSON([]byte(document))
	if err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ {
		out, err := p.Run(context.Background(), nil)
		if err != nil || calls["1.0.0"] != 4*run || calls["2.0.0"] != run {
			t.Fatalf("run %d: got %#v, calls %v, err %v", run, out, calls, err)
		}
		a, b := out["first"].(Inputs), out["hit"].(Inputs)
		a["n"] = int64(-2)
		if b["n"] != int64(9007199254740992) ||
			out["different"].(Inputs)["n"] != int64(9007199254740993) ||
			out["version"].(Inputs)["version"] != "2.0.0" {
			t.Fatalf("lost exact typed keys or detached output: %#v", out)
		}
	}
}

func TestControlCachePureAtomOnlyAndStrictSchema(t *testing.T) {
	found := false
	for _, op := range Operators() {
		if op.Name == "cache" {
			found = true
			if len(op.With) != 0 || len(op.Required) != 0 || len(op.Optional) != 0 {
				t.Fatalf("cache discovery adds knobs: %+v", op)
			}
		}
	}
	if !found {
		t.Fatal("cache missing from discovery")
	}
	never := func(context.Context, Inputs) (any, error) { t.Fatal("compile invoked a target"); return nil, nil }
	r := cacheRegistered(t,
		testCacheAtom("1.0.0", Pure, Object, never),
		testCacheAtom("2.0.0", Read, Object, never),
		testCacheAtom("3.0.0", Write, Object, never),
		testCacheAtom("4.0.0", External, Object, never),
	)
	child := New("child", Ports{"value": Object})
	child.Outputs["value"] = Ref("inputs.value")
	c := Compiler{Atoms: r.Snapshot(), Formulas: map[string]Formula{"child@1.0.0": child}, Allow: map[Effect]bool{Read: true, Write: true, External: true}}
	for _, tc := range []struct {
		op, control string
		code        Code
	}{
		{"fixture.value@2.0.0", `{"op":"cache"}`, Denied},
		{"fixture.value@3.0.0", `{"op":"cache"}`, Denied},
		{"fixture.value@4.0.0", `{"op":"cache"}`, Denied},
		{"child@1.0.0", `{"op":"cache"}`, Denied},
		{"fixture.value@9.0.0", `{"op":"cache"}`, Version},
		{"fixture.value@1.0.0", `{"op":"cache","cases":{}}`, Invalid},
		{"fixture.value@1.0.0", `{"op":"cache","attempts":0}`, Invalid},
		{"fixture.value@1.0.0", `{"op":"cache","timeout_ms":1}`, Invalid},
		{"fixture.value@1.0.0", `{"op":"cache","ttl":null}`, Invalid},
	} {
		raw := fmt.Sprintf(`{"schema":1,"name":"memo","inputs":{},"steps":[{"id":"x","use":%q,"with":{"value":{"value":{}}},"control":%s}],"outputs":{"out":{"ref":"steps.x"}}}`, tc.op, tc.control)
		if _, err := c.CompileJSON([]byte(raw)); !Is(err, tc.code) {
			t.Fatalf("%s %s: want %s, got %v", tc.op, tc.control, tc.code, err)
		}
	}
}

func TestControlCacheHitLimitsAndCheckpointColdResume(t *testing.T) {
	calls := 0
	r := cacheRegistered(t, testCacheAtom("1.0.0", Pure, Object, func(_ context.Context, i Inputs) (any, error) {
		calls++
		return i["value"], nil
	}))
	c := Compiler{Atoms: r.Snapshot()}
	f := New("repeat", Ports{"value": Object})
	for _, id := range []string{"first", "second"} {
		f.Outputs[id] = f.Block(id, "fixture.value@1.0.0", Args{"value": Ref("inputs.value")}, Control{Op: "cache"})
	}
	p, err := c.Compile(f)
	if err != nil {
		t.Fatal(err)
	}
	in := Inputs{"value": Inputs{"n": int64(42)}} // each call emits 8 encoded bytes
	for _, limits := range []Limits{{Steps: 1}, {Bytes: 15}} {
		calls = 0
		seen := 0
		limits.OnStep = func(string, int, int) { seen++ }
		if _, err := p.Execute(context.Background(), in, limits); !Is(err, Limit) || calls != 1 || seen != 1 {
			t.Fatalf("hit bypassed logical limits: %v calls=%d steps=%d (limits %+v)", err, calls, seen, limits)
		}
	}
	calls = 0
	cp := new(Checkpoint)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := p.Execute(ctx, in, Limits{Checkpoint: cp, OnStep: func(string, int, int) { cancel() }}); !Is(err, Canceled) || calls != 1 || len(cp.Results) != 1 {
		t.Fatalf("first execution: %v calls=%d checkpoint=%d", err, calls, len(cp.Results))
	}
	if out, err := p.Execute(context.Background(), in, Limits{Checkpoint: cp}); err != nil || calls != 2 ||
		out["second"].(Inputs)["n"] != int64(42) {
		t.Fatalf("resume reused an old memo value: %v calls=%d out=%#v", err, calls, out)
	}
}

func TestControlCachePrivateCopiesAndNoFailedEntries(t *testing.T) {
	var r Registry
	calls := 0
	var status Code
	var cancel context.CancelFunc
	backing := Inputs{"number": int64(7), "rows": []any{Inputs{"count": int64(13)}}}
	atom := testCacheAtom("1.0.0", Pure, Object, func(_ context.Context, i Inputs) (any, error) {
		calls++
		delete(i, "value")
		if cancel != nil {
			cancel()
		}
		if status == Invalid {
			return "not an object", nil
		}
		if status != "" {
			return nil, Reject(status)
		}
		return backing, nil
	})
	if err := r.Register(atom); err != nil {
		t.Fatal(err)
	}
	b := target{b: r.Snapshot().items[atom.Spec().Key()]}
	run := execution{limits: Limits{Steps: 20, Bytes: MaxBytes}}
	in := Inputs{"value": Inputs{"n": int64(7)}}
	ctx := context.Background()
	status = Temporary
	if _, err := run.callCached(ctx, b, in); !Is(err, Temporary) || len(run.cache.entries) != 0 {
		t.Fatalf("temporary error leaked into cache: %v", err)
	}
	status = Invalid
	if _, err := run.callCached(ctx, b, in); !Is(err, Invalid) || len(run.cache.entries) != 0 {
		t.Fatalf("wrong output kind leaked into cache: %v", err)
	}
	status = ""
	cut, stop := context.WithCancel(ctx)
	cancel = stop
	defer stop()
	if _, err := run.callCached(cut, b, in); !Is(err, Canceled) || len(run.cache.entries) != 0 {
		t.Fatalf("canceled result leaked into cache: %v", err)
	}
	// Like the normal call path, a handler error precedes a simultaneous
	// cancellation. Neither a canceled value nor an error is memoized.
	rejected, stopRejected := context.WithCancel(ctx)
	defer stopRejected()
	cancel, status = stopRejected, Temporary
	if _, err := run.callCached(rejected, b, in); !Is(err, Temporary) || len(run.cache.entries) != 0 {
		t.Fatalf("handler error precedence or failed-entry check changed: %v", err)
	}
	cancel, status = nil, ""
	first, err := run.callCached(ctx, b, in)
	if err != nil || calls != 5 {
		t.Fatalf("unexpected uncached result %v (calls %d)", err, calls)
	}
	first.(Inputs)["rows"].([]any)[0].(Inputs)["count"] = int64(1)
	backing["rows"].([]any)[0].(Inputs)["count"] = int64(2)
	for range 2 {
		hit, err := run.callCached(ctx, b, in)
		if err != nil || calls != 5 || hit.(Inputs)["rows"].([]any)[0].(Inputs)["count"] != int64(13) {
			t.Fatalf("cached value leaked alias: %#v (%v), calls=%d", hit, err, calls)
		}
		hit.(Inputs)["rows"].([]any)[0].(Inputs)["count"] = int64(3)
	}
	if _, err := run.callCached(cut, b, in); !Is(err, Canceled) || calls != 5 {
		t.Fatalf("canceled hit returned a memo value or ran: %v calls=%d", err, calls)
	}
}

func TestControlCacheNestedParallelAndStorageBounds(t *testing.T) {
	var calls atomic.Int64
	r := cacheRegistered(t, testCacheAtom("1.0.0", Pure, Object, func(_ context.Context, i Inputs) (any, error) {
		calls.Add(1)
		return i["value"], nil
	}))
	args := Args{"value": Ref("inputs.value")}
	child := New("child", Ports{"value": Object})
	child.Outputs["got"] = child.Block("hit", "fixture.value@1.0.0", args, Control{Op: "cache"})
	parent := New("parallel-cache", Ports{"value": Object})
	parent.Outputs["warm"] = parent.Block("warm", "fixture.value@1.0.0", args, Control{Op: "cache"})
	parent.Outputs["branches"] = parent.Block("branches", "child@1.0.0", args, Control{
		Op: "parallel", Workers: 8, Cases: map[string]string{"first": "child@1.0.0", "second": "child@1.0.0", "third": "child@1.0.0"},
	}, "warm")
	p, err := (Compiler{Atoms: r.Snapshot(), Formulas: map[string]Formula{"child@1.0.0": child}}).Compile(parent)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Execute(context.Background(), Inputs{"value": Inputs{"n": int64(9007199254740993)}}, Limits{Workers: 8})
	if err != nil || calls.Load() != 1 {
		t.Fatalf("parallel calls were not hits: %v calls=%d", err, calls.Load())
	}
	for _, branch := range out["branches"].(Inputs) {
		if n := branch.(Inputs)["got"].(Inputs)["n"]; n != int64(9007199254740993) {
			t.Fatalf("parallel cached branch lost value: %v", n)
		}
	}
	ctx := context.Background()
	var entries, payload executionCache
	for i := range cacheMaxEntries + 1 {
		entries.put(ctx, cacheKey{"fixture.value@1.0.0", fmt.Sprint(i)}, []byte("null"))
	}
	if len(entries.entries) != cacheMaxEntries {
		t.Fatalf("entry cap mismatch: %d", len(entries.entries))
	}
	first := cacheKey{"atom", "[1]"}
	exact := []byte(strings.Repeat("x", cacheMaxBytes-len(first.atom)-len(first.input)))
	payload.put(ctx, first, exact)
	exact[0] = 'z'
	payload.put(ctx, cacheKey{"atom", "[2]"}, []byte("null"))
	if b, hit := payload.get(first); !hit || b[0] != 'x' || payload.bytes != cacheMaxBytes || len(payload.entries) != 1 {
		t.Fatalf("payload cap mismatch or nonprivate storage: hit=%t bytes=%d entries=%d", hit, payload.bytes, len(payload.entries))
	}
}

func TestControlCacheParallelColdMisses(t *testing.T) {
	var calls atomic.Int64
	bothInvoked := make(chan struct{})
	atom := testCacheAtom("1.0.0", Pure, Object, func(ctx context.Context, in Inputs) (any, error) {
		if calls.Add(1) == 2 {
			close(bothInvoked)
		}
		select {
		case <-ctx.Done():
			return nil, Reject(Canceled)
		case <-bothInvoked:
			return in["value"], nil
		}
	})
	r := cacheRegistered(t, atom)
	b := target{b: r.Snapshot().items[atom.Spec().Key()]}
	run := execution{limits: Limits{Steps: 3, Bytes: 64}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	in := Inputs{"value": Inputs{"n": int64(42)}}
	finished := make(chan error, 2)
	for range 2 {
		go func() {
			out, err := run.callCached(ctx, b, in)
			if err == nil && out.(Inputs)["n"] != int64(42) {
				err = fmt.Errorf("bad exact output: %#v", out)
			}
			finished <- err
		}()
	}
	for range 2 {
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
	}
	out, err := run.callCached(ctx, b, in)
	if err != nil || calls.Load() != 2 || len(run.cache.entries) != 1 || out.(Inputs)["n"] != int64(42) {
		t.Fatalf("want two independent cold misses followed by one warm hit: %#v (%v) calls=%d entries=%d", out, err, calls.Load(), len(run.cache.entries))
	}
}

func TestControlCacheZeroPortsAndNullResult(t *testing.T) {
	var r Registry
	calls := 0
	if err := r.Register(Func{
		Descriptor: Spec{Name: "fixture.empty", Version: "1.0.0", Inputs: Ports{}, Output: Null, Effect: Pure},
		Apply: func(_ context.Context, inputs Inputs) (any, error) {
			calls++
			if inputs == nil || len(inputs) != 0 {
				t.Fatalf("expected a detached empty typed input object, got %#v", inputs)
			}
			return nil, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	f := New("zero", Ports{})
	for _, id := range []string{"first", "second"} {
		f.Outputs[id] = f.Block(id, "fixture.empty@1.0.0", Args{}, Control{Op: "cache"})
	}
	p, err := Compile(r.Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Run(context.Background(), nil)
	first, firstPresent := out["first"]
	second, secondPresent := out["second"]
	if err != nil || calls != 1 || !firstPresent || !secondPresent || first != nil || second != nil {
		t.Fatalf("zero-port/null hit failed: %#v (%v) calls=%d", out, err, calls)
	}
}
