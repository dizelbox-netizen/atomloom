package atomloom_test

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const measureNative = "measure.fixture@1.0.0"

func measureRegistry(t *testing.T) (*al.Registry, *atomic.Int64) {
	t.Helper()
	var r al.Registry
	var calls atomic.Int64
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "measure.fixture", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
		Apply: func(_ context.Context, args al.Inputs) (any, error) {
			calls.Add(1)
			return args["n"], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	return &r, &calls
}

func measuredPair(n al.Expr, inputs al.Ports, cached bool) al.Formula {
	f := al.New("measure_pair", inputs)
	for _, id := range []string{"first", "second"} {
		args := al.Args{"n": n}
		if cached {
			f.Outputs[id] = f.Block(id, measureNative, args, al.Control{Op: "cache"})
		} else {
			f.Outputs[id] = f.Add(id, measureNative, args)
		}
	}
	return f
}

func measuredJSONLength(t *testing.T, v any) int64 {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return int64(len(b))
}

func TestMeasureCountsExactCacheAndOrdinaryExecution(t *testing.T) {
	r, calls := measureRegistry(t)
	snapshot := r.Snapshot()
	run := func(cached bool) *al.Plan {
		t.Helper()
		p, err := al.Compile(snapshot, measuredPair(al.Ref("inputs.n"), al.Ports{"n": al.Int}, cached))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ordinary, cached := run(false), run(true)
	const n = int64(math.MaxInt64)
	in, result := al.Inputs{"n": n}, al.Inputs{"first": n, "second": n}
	charged := 2*int64(len(strconv.FormatInt(n, 10))) + measuredJSONLength(t, result)
	for _, tc := range []struct {
		plan          *al.Plan
		native, cache int64
	}{
		{ordinary, 2, 0},
		{cached, 1, 1},
		{cached, 1, 1}, // The same compiled plan starts with a fresh measured run.
	} {
		before := calls.Load()
		got, err := tc.plan.Measure(context.Background(), in, al.Limits{})
		want := al.RunStats{
			StepBudgetUsed: 2, NativeCalls: tc.native, CacheHits: tc.cache, OutputByteBudgetUsed: charged,
		}
		if err != nil || got != want || calls.Load()-before != tc.native {
			t.Fatalf("measure = %+v %v actual calls=%d; want %+v", got, err, calls.Load()-before, want)
		}
		raw, err := json.Marshal(got)
		if err != nil || bytes.Contains(raw, []byte(strconv.FormatInt(n, 10))) || bytes.Contains(raw, []byte("first")) {
			t.Fatalf("stats wire contained a formula value or name: %s %v", raw, err)
		}
		var fields map[string]int64
		if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 4 ||
			fields["step_budget_used"] != 2 || fields["native_calls"] != tc.native ||
			fields["cache_hits"] != tc.cache || fields["output_byte_budget_used"] != charged {
			t.Fatalf("unexpected stats shape %s %v", raw, err)
		}
		ordinaryResult, err := tc.plan.Run(context.Background(), in)
		if err != nil || ordinaryResult["first"] != n || ordinaryResult["second"] != n {
			t.Fatalf("ordinary run changed after Measure: %+v %v", ordinaryResult, err)
		}
	}
}

func TestMeasureNestedParallelCounters(t *testing.T) {
	r, calls := measureRegistry(t)
	composed := map[string]al.Formula{
		"measure.negative@1.0.0": measuredPair(al.Value(int64(math.MinInt64)), al.Ports{}, true),
		"measure.positive@1.0.0": measuredPair(al.Value(int64(math.MaxInt64)), al.Ports{}, true),
	}
	outer := al.New("parallel_measure", al.Ports{})
	outer.Outputs["pair"] = outer.Block("both", "measure.negative@1.0.0", al.Args{}, al.Control{
		Op: "parallel", Workers: 2, Cases: map[string]string{"high": "measure.positive@1.0.0"},
	})
	p, err := (al.Compiler{Atoms: r.Snapshot(), Formulas: composed}).Compile(outer)
	if err != nil {
		t.Fatal(err)
	}
	// Distinct branch inputs avoid relying on singleflight behavior for
	// simultaneous cache misses. Each branch has its own deterministic hit.
	const lo, hi = int64(math.MinInt64), int64(math.MaxInt64)
	negative, positive := al.Inputs{"first": lo, "second": lo}, al.Inputs{"first": hi, "second": hi}
	joined := al.Inputs{"pair": al.Inputs{"main": negative, "high": positive}}
	charged := 2*int64(len(strconv.FormatInt(lo, 10))+len(strconv.FormatInt(hi, 10))) +
		measuredJSONLength(t, negative) + measuredJSONLength(t, positive) + measuredJSONLength(t, joined)
	got, err := p.Measure(context.Background(), al.Inputs{}, al.Limits{Workers: 2})
	want := al.RunStats{StepBudgetUsed: 6, NativeCalls: 2, CacheHits: 2, OutputByteBudgetUsed: charged}
	if err != nil || got != want || calls.Load() != 2 {
		t.Fatalf("nested parallel measurement = %+v %v calls=%d; want %+v", got, err, calls.Load(), want)
	}
}

type forbiddenMeasureClock struct{}

func (forbiddenMeasureClock) Now() time.Time { panic("measurement cannot call a supplied clock") }
func (forbiddenMeasureClock) Sleep(context.Context, time.Duration) error {
	panic("measurement cannot call a supplied clock")
}

func TestMeasureRejectsAuthorityAndFailureReturnsZeroCounters(t *testing.T) {
	r, calls := measureRegistry(t)
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "measure.read", Version: "1.0.0", Effect: al.Read, Capabilities: []string{"fixture.read"}, Inputs: al.Ports{"n": al.Int}, Output: al.Int},
		Apply: func(context.Context, al.Inputs) (any, error) {
			t.Fatal("measurement dispatched read capability")
			return nil, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	nested := al.New("nested_with_read_alternate", al.Ports{"n": al.Int})
	nested.Outputs["result"] = nested.Block("choose", measureNative, al.Args{
		"n": al.Ref("inputs.n"), "when": al.Value(true),
	}, al.Control{Op: "if", Cases: map[string]string{"else": "measure.read@1.0.0"}})
	outer := al.New("measure_denied", al.Ports{"n": al.Int})
	outer.Outputs["result"] = outer.Add("nested", "measure.nested@1.0.0", al.Args{"n": al.Ref("inputs.n")})
	compiler := al.Compiler{
		Atoms: r.Snapshot(), Formulas: map[string]al.Formula{"measure.nested@1.0.0": nested}, Allow: map[al.Effect]bool{al.Read: true},
	}
	effectful, err := compiler.Compile(outer)
	if err != nil {
		t.Fatal(err)
	}
	in := al.Inputs{"n": int64(7)}
	zero := al.RunStats{}
	if got, err := effectful.Measure(context.Background(), in, al.Limits{}); got != zero || !al.Is(err, al.Denied) || calls.Load() != 0 {
		t.Fatalf("measured plan ignored hidden effect authority: %+v %v", got, err)
	}
	pure, err := al.Compile(r.Snapshot(), measuredPair(al.Ref("inputs.n"), al.Ports{"n": al.Int}, true))
	if err != nil {
		t.Fatal(err)
	}
	for _, limits := range []al.Limits{
		{Checkpoint: &al.Checkpoint{}},
		{Guard: &al.Guard{}},
		{Simulate: map[string]func(context.Context, al.Inputs) (any, error){}},
		{OnStep: func(string, int, int) { t.Fatal("measurement dispatched OnStep") }},
		{OnSimulation: func(al.Event) { t.Fatal("measurement dispatched OnSimulation") }},
		{Clock: forbiddenMeasureClock{}},
		{Jitter: func(time.Duration) time.Duration { t.Fatal("measurement dispatched Jitter"); return 0 }},
	} {
		got, err := pure.Measure(context.Background(), in, limits)
		if got != zero || !al.Is(err, al.Denied) || calls.Load() != 0 {
			t.Fatalf("measurement ignored forbidden external host state: %+v %v", got, err)
		}
	}
	if got, err := pure.Measure(context.Background(), al.Inputs{"n": "wrong kind"}, al.Limits{}); got != zero || !al.Is(err, al.Invalid) || calls.Load() != 0 {
		t.Fatalf("measured validation emitted data or invoked a target: %+v %v", got, err)
	}
	if got, err := pure.Measure(context.Background(), in, al.Limits{Steps: 1}); got != zero || !al.Is(err, al.Limit) || calls.Load() != 1 {
		t.Fatalf("partially executed limited run emitted stats or incorrect calls: %+v %v calls=%d", got, err, calls.Load())
	}
	// The second hit can be accounted internally, but a final output byte
	// budget exhaustion must still return no partial successful measurement.
	if got, err := pure.Measure(context.Background(), in, al.Limits{Bytes: 2}); got != zero || !al.Is(err, al.Limit) || calls.Load() != 2 {
		t.Fatalf("output budget failure leaked stats: %+v %v calls=%d", got, err, calls.Load())
	}
}
