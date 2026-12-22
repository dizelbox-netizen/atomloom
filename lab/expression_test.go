package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func quoteExpressionFixtures(flat bool) (ExpressionGoal, []Scenario, []Scenario, []Scenario) {
	g := ExpressionGoal{
		Inputs: al.Ports{"base": al.Money, "fee": al.Money, "units": al.Int}, Output: al.Money,
		Allow:    []string{"money.subtract@1.0.0", "money.multiply@1.0.0", "money.compare@1.0.0", "money.add@1.0.0", "integer.add@1.0.0"},
		MaxCalls: 4, MaxStates: 4096, MaxCandidates: 128,
	}
	money := func(currency string, minor int64) al.Inputs { return al.Inputs{"currency": currency, "minor": minor} }
	ex := func(id, currency string, b, f, n, perEach, perOrder int64) Scenario {
		expected := perEach
		if flat {
			expected = perOrder
		}
		return Scenario{ID: id, Family: "family-" + id,
			Input: al.Inputs{"base": money(currency, b), "fee": money(currency, f), "units": n}, Expected: al.Inputs{"result": money(currency, expected)}}
	}
	train := []Scenario{
		ex("train-1", "USD", 7, 3, 4, 40, 31),
		ex("train-2", "EUR", 12, -2, 3, 30, 34),
	}
	validation := []Scenario{
		ex("validation-1", "JPY", 3, 2, 0, 0, 2),
		ex("validation-2", "RUB", 17, 5, 2, 44, 39),
	}
	holdout := []Scenario{ex("holdout-1", "USD", 9007199254740992, 1, 3, 27021597764222979, 27021597764222977)}
	if flat {
		holdout = append(holdout, ex("holdout-2", "EUR", 3074457345618258602, 1, 3, 0, math.MaxInt64))
	} else {
		holdout = append(holdout, ex("holdout-2", "EUR", 4611686018427387904, -1, 2, math.MaxInt64-1, 0))
	}
	return g, train, validation, holdout
}

func expressionCountingSnapshot(t *testing.T, g ExpressionGoal, calls *atomic.Int64, drift bool) al.Snapshot {
	t.Helper()
	stock := std.Registry().Snapshot()
	c := al.Compiler{Atoms: stock}
	var r al.Registry
	for _, key := range g.Allow {
		spec, ok := stock.Lookup(key)
		if !ok {
			t.Fatal(key)
		}
		if drift && key == "money.add@1.0.0" {
			spec.Inputs = al.Ports{"fee": al.Money, "main": al.Money}
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return c.Invoke(ctx, key, in, al.Limits{})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return r.Snapshot()
}

func TestExpressionSelectsDifferentTopologiesFromSameTypedGoal(t *testing.T) {
	ctx := context.Background()
	stock := std.Registry().Snapshot()
	const add, mul = "money.add@1.0.0", "money.multiply@1.0.0"
	var drafts []ExpressionDraft
	for _, flat := range []bool{false, true} {
		g, train, validation, holdout := quoteExpressionFixtures(flat)
		d, err := SynthesizeExpression(ctx, stock, g, train, validation)
		if err != nil || d.Calls != 2 || len(d.Document.Steps) != 2 {
			t.Fatalf("flat=%t: expected the shortest two-call expression, got %+v (%v)", flat, d, err)
		}
		drafts = append(drafts, d)
		want := []string{add, mul}
		if flat {
			want[0], want[1] = want[1], want[0]
		}
		for i, step := range d.Document.Steps {
			if step.Use != want[i] || step.Control != nil {
				t.Fatalf("flat=%t: wrong observed topology: %+v", flat, d.Document)
			}
		}
		var calls atomic.Int64
		s := expressionCountingSnapshot(t, g, &calls, false)
		a, pin, err := FreezeExpression(s, g, d)
		if err != nil || bytes.Contains(a, []byte("family-")) || bytes.Contains(a, []byte("holdout-")) {
			t.Fatalf("artifact not detached: %s (%v)", a, err)
		}
		f, err := OpenExpression(s, a, pin)
		if err != nil || calls.Load() != 0 || f.PlanHash() != d.PlanHash {
			t.Fatalf("open changed the plan or invoked it: %v calls=%d", err, calls.Load())
		}
		m, err := f.Verify(ctx, holdout)
		if err != nil || m != (ExpressionScore{Cases: 2, Correct: 2}) || calls.Load() != 4 {
			t.Fatalf("flat=%t: bad frozen holdout score %+v calls=%d (%v)", flat, m, calls.Load(), err)
		}
		encoded, err := json.Marshal(m)
		if err != nil || string(encoded) != `{"cases":2,"correct":2,"wrong":0,"missing":0,"violations":0}` {
			t.Fatalf("report should contain counts only: %s (%v)", encoded, err)
		}
		raw2, pin2, err := FreezeExpression(s, g, d)
		if err != nil || !bytes.Equal(a, raw2) || pin != pin2 || calls.Load() != 4 {
			t.Fatalf("holdout changed artifact or invoked alternative during export: %v", err)
		}
		g.Allow = slices.Clone(g.Allow)
		slices.Reverse(g.Allow)
		reordered, err := SynthesizeExpression(ctx, stock, g, train, validation)
		if err != nil {
			t.Fatal(err)
		}
		got, gotPin, err := FreezeExpression(s, g, reordered)
		if err != nil || !bytes.Equal(got, a) || gotPin != pin {
			t.Fatalf("allowlist order changed rank/canonical artifact: %v", err)
		}
		perturbed := slices.Clone(holdout)
		perturbed[1].Expected = maps.Clone(holdout[1].Expected)
		real := holdout[1].Expected["result"].(al.Inputs)
		wrong := maps.Clone(real)
		wrong["minor"] = real["minor"].(int64) - 1
		perturbed[1].Expected["result"] = wrong
		calls.Store(0)
		if m, err := f.Verify(ctx, perturbed); err != nil || m != (ExpressionScore{Cases: 2, Correct: 1, Wrong: 1}) || calls.Load() != 4 {
			t.Fatalf("failed holdout should score only the frozen tree: %+v calls=%d (%v)", m, calls.Load(), err)
		}
	}
	for i, d := range drafts {
		p, err := al.Compile(stock, d.Document)
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, otherHoldout := quoteExpressionFixtures(i == 0)
		if out, err := p.Run(ctx, otherHoldout[1].Input); !al.Is(err, al.Invalid) || out != nil {
			t.Fatalf("the other operation order should overflow before terminal output, got %#v (%v)", out, err)
		}
	}
}

func TestExpressionFiniteBackwardCoverageIncludesAllTreeShapes(t *testing.T) {
	ctx := context.Background()
	// With four distinct int64 leaves and precisely one binary operation
	// available, all 4! leaf permutations and Catalan(3)=5 ordered binary
	// tree shapes must be represented at the minimum cost of three calls.
	g := ExpressionGoal{
		Inputs: al.Ports{"a": al.Int, "b": al.Int, "c": al.Int, "d": al.Int},
		Output: al.Int, Allow: []string{"integer.add@1.0.0"}, MaxCalls: 3, MaxStates: 4096, MaxCandidates: 128,
	}
	c, err := expressionSpec(std.Registry().Snapshot(), g)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	err = walkExpressions(ctx, g, c, func(term *expressionTerm, rank expressionRank) (bool, error) {
		if rank.calls != 3 {
			t.Fatalf("covered four proper leaves at invalid cost: %+v", rank)
		}
		key, err := json.Marshal(expressionDocument(g, term))
		if err != nil || seen[string(key)] {
			t.Fatalf("duplicate structural candidate: %s (%v)", key, err)
		}
		seen[string(key)] = true
		return false, nil
	})
	if !al.Is(err, al.Unavailable) || len(seen) != 120 {
		t.Fatalf("incomplete exact search: %d candidates, %v", len(seen), err)
	}
}

func TestExpressionDeterministicLimitsAndStrictSplits(t *testing.T) {
	ctx := context.Background()
	g, train, validation, holdout := quoteExpressionFixtures(false)
	var calls atomic.Int64
	s := expressionCountingSnapshot(t, g, &calls, false)
	for _, tc := range []struct {
		edit func(*ExpressionGoal)
		code al.Code
	}{
		{func(g *ExpressionGoal) { g.MaxCalls = 1 }, al.Unavailable},
		{func(g *ExpressionGoal) { g.MaxStates = 1 }, al.Limit},
		{func(g *ExpressionGoal) { g.MaxCandidates = 1 }, al.Limit},
		{func(g *ExpressionGoal) { g.MaxCalls = 5 }, al.Limit},
		{func(g *ExpressionGoal) { g.MaxStates = 4097 }, al.Limit},
		{func(g *ExpressionGoal) { g.MaxCandidates = 129 }, al.Limit},
		{func(g *ExpressionGoal) { g.MaxCandidates = 0 }, al.Invalid},
		{func(g *ExpressionGoal) { g.Inputs = al.Ports{"bad.port": al.Int, "ok": al.Int} }, al.Invalid},
		{func(g *ExpressionGoal) { g.Allow = append(g.Allow, "money.add") }, al.Invalid},
		{func(g *ExpressionGoal) { g.Allow = append(g.Allow, "money.add@1.0.0") }, al.Invalid},
		{func(g *ExpressionGoal) { g.Allow = append(g.Allow, "money.add@1.1.0") }, al.Version},
	} {
		modified := g
		modified.Allow = slices.Clone(g.Allow)
		tc.edit(&modified)
		if _, err := SynthesizeExpression(ctx, s, modified, train, validation); !al.Is(err, tc.code) {
			t.Fatalf("goal %+v: want %s, got %v", modified, tc.code, err)
		}
	}
	for _, tc := range []struct {
		mutate func([]Scenario) []Scenario
		code   al.Code
	}{
		{func(x []Scenario) []Scenario { return x[:1] }, al.Invalid},
		{func(x []Scenario) []Scenario { return make([]Scenario, 25) }, al.Limit},
		{func(x []Scenario) []Scenario { x[1].Family = x[0].Family; return x }, al.Invalid},
		{func(x []Scenario) []Scenario { x[1].Input = x[0].Input; return x }, al.Conflict},
		{func(x []Scenario) []Scenario { x[1].Expected = al.Inputs{}; return x }, al.Invalid},
		{func(x []Scenario) []Scenario { x[1].Expected = al.Inputs{"result": int64(1)}; return x }, al.Invalid},
		{func(x []Scenario) []Scenario {
			x[1].Input = al.Inputs{"huge": strings.Repeat("x", 1<<20), "a": 1, "b": 2}
			return x
		}, al.Limit},
		{func(x []Scenario) []Scenario { x[1].Family = train[0].Family; return x }, al.Conflict},
	} {
		bad := tc.mutate(slices.Clone(validation))
		calls.Store(0)
		if _, err := SynthesizeExpression(ctx, s, g, train, bad); !al.Is(err, tc.code) || calls.Load() != 0 {
			t.Fatalf("invalid validation must fail before selection (%s), got %v calls=%d", tc.code, err, calls.Load())
		}
	}

	d, err := SynthesizeExpression(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	a, pin, err := FreezeExpression(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	f, err := OpenExpression(s, a, pin)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range []func(*Scenario){
		func(x *Scenario) { x.ID = train[0].ID },
		func(x *Scenario) { x.Family = validation[0].Family },
		func(x *Scenario) { x.Input = train[0].Input },
	} {
		bad := slices.Clone(holdout)
		fn(&bad[0])
		calls.Store(0)
		if _, err := f.Verify(ctx, bad); !al.Is(err, al.Conflict) || calls.Load() != 0 {
			t.Fatalf("overlapping holdout was scored: %v calls=%d", err, calls.Load())
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := SynthesizeExpression(canceled, s, g, train, validation); !al.Is(err, al.Canceled) {
		t.Fatalf("selection ignored cancellation: %v", err)
	}
	if _, err := f.Verify(canceled, holdout); !al.Is(err, al.Canceled) {
		t.Fatalf("holdout ignored cancellation: %v", err)
	}
	if _, err := OpenExpression(s, a, strings.Repeat("0", 64)); !al.Is(err, al.Conflict) {
		t.Fatalf("wrong trusted pin: %v", err)
	}
	changed := append([]byte(" "), a...)
	if _, err := OpenExpression(s, changed, chainDigest(changed)); !al.Is(err, al.Invalid) {
		t.Fatalf("pinned but noncanonical artifact: %v", err)
	}
	drift := expressionCountingSnapshot(t, g, &calls, true)
	if _, err := OpenExpression(drift, a, pin); !al.Is(err, al.Conflict) || calls.Load() != 0 {
		t.Fatalf("descriptor change not rejected without dispatch: %v calls=%d", err, calls.Load())
	}
	var wire expressionArtifact
	if err := json.Unmarshal(a, &wire); err != nil {
		t.Fatal(err)
	}
	wire.SearchStates++
	bad, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenExpression(s, bad, chainDigest(bad)); !al.Is(err, al.Conflict) {
		t.Fatalf("false rank metadata did not cause conflict: %v", err)
	}
	d.Document.Outputs["result"] = al.Ref("inputs.base")
	if _, _, err := FreezeExpression(s, g, d); !al.Is(err, al.Conflict) {
		t.Fatalf("document replacement did not cause conflict: %v", err)
	}
}

func TestExpressionRejectsEffectsBeforeSelection(t *testing.T) {
	var r al.Registry
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "only.read", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.read"}},
		Apply:      func(context.Context, al.Inputs) (any, error) { t.Fatal("read operation dispatched"); return nil, nil },
	}); err != nil {
		t.Fatal(err)
	}
	g, train, validation, _ := quoteExpressionFixtures(false)
	g.Allow = []string{"only.read@1.0.0"}
	if _, err := SynthesizeExpression(context.Background(), r.Snapshot(), g, train, validation); !al.Is(err, al.Denied) {
		t.Fatalf("read should be denied before reaching type search: %v", err)
	}
}
