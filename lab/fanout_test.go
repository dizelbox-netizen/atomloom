package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

type fanoutInterval [2]int64

func stockFanoutExamples() (FanoutGoal, []Scenario, []Scenario, []Scenario) {
	g := FanoutGoal{
		Left: al.Records, Right: al.Records, MaxCandidates: 128, Outputs: al.Ports{"count": al.Int, "lines": al.String},
		Allow: []string{"time.interval_subtract@1.0.0", "records.count@1.0.0", "records.concat@1.0.0", "jsonl.encode@1.0.0", "time.interval_intersection@1.0.0"},
	}
	rows := func(ivs []fanoutInterval) []any {
		r := make([]any, 0, len(ivs))
		for _, x := range ivs {
			r = append(r, al.Inputs{"start": x[0], "end": x[1]})
		}
		return r
	}
	ex := func(id string, left, right []fanoutInterval, count int64, lines string) Scenario {
		return Scenario{
			ID: id, Family: "family-" + id, Input: al.Inputs{"left": rows(left), "right": rows(right)},
			Expected: al.Inputs{"count": count, "lines": lines},
		}
	}
	return g,
		[]Scenario{
			ex("train-1", []fanoutInterval{{2, 8}, {12, 20}}, []fanoutInterval{{4, 15}}, 2, "{\"end\":8,\"start\":4}\n{\"end\":15,\"start\":12}\n"),
			ex("train-2", []fanoutInterval{{-8, -3}, {0, 3}}, []fanoutInterval{{-5, 1}}, 2, "{\"end\":-3,\"start\":-5}\n{\"end\":1,\"start\":0}\n"),
		},
		[]Scenario{
			ex("validation-1", []fanoutInterval{{10, 11}, {0, 4}, {3, 6}}, []fanoutInterval{{2, 5}, {10, 12}}, 2, "{\"end\":5,\"start\":2}\n{\"end\":11,\"start\":10}\n"),
			ex("validation-2", nil, []fanoutInterval{{1, 2}}, 0, ""),
		},
		[]Scenario{
			ex("holdout-1", []fanoutInterval{{9007199254740992, 9007199254741001}, {9007199254741004, 9007199254741007}}, []fanoutInterval{{9007199254740993, 9007199254741005}}, 2,
				"{\"end\":9007199254741001,\"start\":9007199254740993}\n{\"end\":9007199254741005,\"start\":9007199254741004}\n"),
			ex("holdout-2", []fanoutInterval{{0, 10}}, []fanoutInterval{{10, 12}}, 0, ""),
			ex("holdout-3", []fanoutInterval{{10, 20}, {14, 25}, {29, 32}}, []fanoutInterval{{12, 15}, {15, 31}}, 2, "{\"end\":25,\"start\":12}\n{\"end\":31,\"start\":29}\n"),
			ex("holdout-4", []fanoutInterval{{9223372036854775799, 9223372036854775807}}, []fanoutInterval{{9223372036854775802, 9223372036854775807}}, 1,
				"{\"end\":9223372036854775807,\"start\":9223372036854775802}\n"),
		}
}

func TestFanoutStockJointOracleAndFrozenHoldout(t *testing.T) {
	g, train, validation, holdout := stockFanoutExamples()
	s := std.Registry().Snapshot()
	ctx := context.Background()
	d, err := SynthesizeFanout(ctx, s, g, train, validation)
	if err != nil || d.Candidates != 3 || d.choice.Producer != "time.interval_intersection@1.0.0" ||
		d.choice.First != "records.count@1.0.0" || d.choice.Second != "jsonl.encode@1.0.0" {
		t.Fatalf("unexpected selected draft: %+v (%v)", d, err)
	}
	if len(d.Document.Steps) != 3 || len(d.Document.Outputs) != 2 {
		t.Fatalf("wrong graph shape: %+v", d.Document)
	}
	for i := 1; i < 3; i++ {
		raw, err := json.Marshal(d.Document.Steps[i].With)
		if err != nil || string(raw) != `{"rows":{"ref":"steps.shared"}}` {
			t.Fatalf("consumer %d did not share the producer: %s (%v)", i, raw, err)
		}
	}
	c, err := fanoutSpec(s, g)
	if err != nil || len(c.choices) != 6 {
		t.Fatalf("want six comparable candidates, got %+v (%v)", c, err)
	}
	for _, x := range c.choices {
		if x.Producer == d.choice.Producer {
			continue
		}
		p, err := al.Compile(s, fanoutDocument(g, c, x))
		if err != nil {
			t.Fatal(err)
		}
		match, err := fanoutCase(ctx, p, train[0])
		if err != nil || match {
			t.Fatalf("decoy %s must execute but disagree with the joint oracle: match=%t err=%v", x.Producer, match, err)
		}
	}

	raw, pin, err := FreezeFanout(s, g, d)
	if err != nil || bytes.Contains(raw, []byte("family-train")) || bytes.Contains(raw, []byte("holdout-")) {
		t.Fatalf("raw split data in artifact, or freeze failed: %v", err)
	}
	g.Allow = slices.Clone(g.Allow)
	slices.Reverse(g.Allow)
	reversed, err := SynthesizeFanout(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	raw2, pin2, err := FreezeFanout(s, g, reversed)
	if err != nil || !bytes.Equal(raw, raw2) || pin != pin2 {
		t.Fatalf("allowlist order changed artifact: %v", err)
	}
	f, err := OpenFanout(s, raw, pin)
	if err != nil || f.PlanHash() != d.PlanHash {
		t.Fatalf("open did not reconstruct selected plan: %v", err)
	}
	m, err := f.Verify(ctx, holdout)
	if err != nil || m.Correct != 4 || m.Cases != 4 {
		t.Fatalf("fresh holdout: %+v (%v)", m, err)
	}
	perturbed := slices.Clone(holdout)
	perturbed[3].Expected = maps.Clone(holdout[3].Expected)
	perturbed[3].Expected["lines"] = "{\"end\":9223372036854775807,\"start\":9223372036854775801}\n"
	if m, err = f.Verify(ctx, perturbed); err != nil || m.Correct != 3 || m.Wrong != 1 {
		t.Fatalf("one altered int64 in output text must fail: %+v (%v)", m, err)
	}

	// Even projecting only the text output cannot be expressed: none of
	// the allowed binary merges returns String, and Pair must end at a merge.
	project := func(examples []Scenario) []Scenario {
		out := slices.Clone(examples)
		for i := range out {
			out[i].Expected = al.Inputs{"result": out[i].Expected["lines"]}
		}
		return out
	}
	if _, err := SynthesizePair(ctx, s, PairGoal{Left: al.Records, Right: al.Records, Output: al.String, Allow: g.Allow, MaxDepth: 6, MaxCandidates: 1024},
		project(train), project(validation)); !al.Is(err, al.Unavailable) {
		t.Fatalf("expected older pair fragment to have no candidate, got %v", err)
	}
}

func TestFanoutStrictSelectionAndFrozenSeparation(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	g, train, validation, holdout := stockFanoutExamples()

	for _, tc := range []struct {
		change func(*FanoutGoal)
		code   al.Code
	}{
		{func(g *FanoutGoal) { g.MaxCandidates = 2 }, al.Limit},
		{func(g *FanoutGoal) { g.MaxCandidates = 129 }, al.Limit},
		{func(g *FanoutGoal) { g.MaxCandidates = 0 }, al.Invalid},
		{func(g *FanoutGoal) { g.Allow = make([]string, 13) }, al.Limit},
		{func(g *FanoutGoal) { g.Allow = append(g.Allow, g.Allow[0]) }, al.Invalid},
		{func(g *FanoutGoal) { g.Allow = append(g.Allow, "jsonl.encode@1.0.1") }, al.Version},
		{func(g *FanoutGoal) { g.Allow = append(g.Allow, "jsonl.encode") }, al.Invalid},
		{func(g *FanoutGoal) { g.Allow = append(g.Allow, "records.where_equal@1.0.0") }, al.Invalid},
		{func(g *FanoutGoal) { g.Outputs = al.Ports{"count": al.Int, "lines": al.Int} }, al.Invalid},
		{func(g *FanoutGoal) { g.Outputs = al.Ports{"count.more": al.Int, "lines": al.String} }, al.Invalid},
	} {
		bad := g
		bad.Allow = slices.Clone(g.Allow)
		tc.change(&bad)
		if _, err := SynthesizeFanout(ctx, s, bad, train, validation); !al.Is(err, tc.code) {
			t.Fatalf("want %s for %+v: %v", tc.code, bad, err)
		}
	}
	rejected := slices.Clone(train)
	rejected[1].Input = rejected[0].Input
	if _, err := SynthesizeFanout(ctx, s, g, rejected, validation); !al.Is(err, al.Conflict) {
		t.Fatalf("repeated exact input in split: %v", err)
	}
	rejected = slices.Clone(train)
	rejected[1].Family = rejected[0].Family
	if _, err := SynthesizeFanout(ctx, s, g, rejected, validation); !al.Is(err, al.Invalid) {
		t.Fatalf("single training family: %v", err)
	}
	rejected = slices.Clone(train)
	rejected[1].Expected = al.Inputs{"count": int64(2)}
	if _, err := SynthesizeFanout(ctx, s, g, rejected, validation); !al.Is(err, al.Invalid) {
		t.Fatalf("partial expected outputs: %v", err)
	}
	if _, err := SynthesizeFanout(ctx, s, g, train[:1], validation); !al.Is(err, al.Invalid) {
		t.Fatalf("too few cases: %v", err)
	}
	if _, err := SynthesizeFanout(ctx, s, g, make([]Scenario, 25), validation); !al.Is(err, al.Limit) {
		t.Fatalf("too many cases: %v", err)
	}
	rejected = slices.Clone(train)
	rejected[1].Expected = al.Inputs{"count": int64(2), "lines": strings.Repeat("x", 1<<20)}
	if _, err := SynthesizeFanout(ctx, s, g, rejected, validation); !al.Is(err, al.Limit) {
		t.Fatalf("too much sample data: %v", err)
	}
	rejected = slices.Clone(validation)
	rejected[1].Family = train[0].Family
	if _, err := SynthesizeFanout(ctx, s, g, train, rejected); !al.Is(err, al.Conflict) {
		t.Fatalf("training/validation lineage overlap: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := SynthesizeFanout(canceled, s, g, train, validation); !al.Is(err, al.Canceled) {
		t.Fatalf("canceled selection: %v", err)
	}

	d, err := SynthesizeFanout(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	raw, pin, err := FreezeFanout(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	f, err := OpenFanout(s, raw, pin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Verify(canceled, holdout); !al.Is(err, al.Canceled) {
		t.Fatalf("canceled holdout: %v", err)
	}
	for _, replace := range []func(*Scenario){
		func(s *Scenario) { s.ID = train[0].ID },
		func(s *Scenario) { s.Family = validation[0].Family },
		func(s *Scenario) { s.Input = train[0].Input },
	} {
		rejected = slices.Clone(holdout)
		replace(&rejected[1])
		if _, err := f.Verify(ctx, rejected); !al.Is(err, al.Conflict) {
			t.Fatalf("holdout overlap: %v", err)
		}
	}
	if _, err := OpenFanout(s, raw, strings.Repeat("0", 64)); !al.Is(err, al.Conflict) {
		t.Fatalf("wrong trusted pin: %v", err)
	}
	noncanonical := append([]byte(" "), raw...)
	if _, err := OpenFanout(s, noncanonical, chainDigest(noncanonical)); !al.Is(err, al.Invalid) {
		t.Fatalf("noncanonical artifact with its own pin: %v", err)
	}
	var wire fanoutArtifact
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	wire.Candidates++
	tampered, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenFanout(s, tampered, chainDigest(tampered)); !al.Is(err, al.Conflict) {
		t.Fatalf("tampered structural rank with its own pin: %v", err)
	}
	d.Document.Outputs["count"] = al.Value(int64(2))
	if _, _, err := FreezeFanout(s, g, d); !al.Is(err, al.Conflict) {
		t.Fatalf("freezer accepted a replacement document: %v", err)
	}
}

func TestFanoutOneProducerDispatchAndPureCatalog(t *testing.T) {
	var r al.Registry
	g, train, validation, holdout := stockFanoutExamples()
	stock := std.Registry().Snapshot()
	compiler := al.Compiler{Atoms: stock}
	calls := map[string]int{}
	for _, key := range g.Allow {
		spec, ok := stock.Lookup(key)
		if !ok {
			t.Fatal(key)
		}
		if err := r.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			calls[key]++
			return compiler.Invoke(ctx, key, in, al.Limits{})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.read", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Int, Effect: al.Read, Capabilities: []string{"fixture.read"}},
		Apply:      func(context.Context, al.Inputs) (any, error) { t.Fatal("a read handler was called"); return nil, nil },
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := r.Snapshot()
	bad := g
	bad.Allow = append(slices.Clone(g.Allow), "fixture.read@1.0.0")
	if _, err := SynthesizeFanout(ctx, s, bad, train, validation); !al.Is(err, al.Denied) || len(calls) != 0 {
		t.Fatalf("effectful allowlist must reject before any evaluation: %v calls=%v", err, calls)
	}
	d, err := SynthesizeFanout(ctx, s, g, train, validation)
	if err != nil {
		t.Fatal(err)
	}
	clear(calls)
	raw, pin, err := FreezeFanout(s, g, d)
	if err != nil {
		t.Fatal(err)
	}
	f, err := OpenFanout(s, raw, pin)
	if err != nil || len(calls) != 0 {
		t.Fatalf("freeze/open called a handler: calls=%v err=%v", calls, err)
	}
	m, err := f.Verify(ctx, holdout)
	if err != nil || m.Correct != len(holdout) {
		t.Fatalf("stock operations wrapped for dispatch counting: %+v %v", m, err)
	}
	want := map[string]int{d.choice.Producer: len(holdout), d.choice.First: len(holdout), d.choice.Second: len(holdout)}
	if !maps.Equal(calls, want) {
		t.Fatalf("expected one producer and two consumers per case, got %v want %v", calls, want)
	}
}

func TestFanoutCandidateCeiling(t *testing.T) {
	var r al.Registry
	g := FanoutGoal{Left: al.Int, Right: al.Int, Outputs: al.Ports{"number": al.Int, "text": al.String}, MaxCandidates: 128}
	for _, role := range []struct {
		name string
		in   al.Ports
		out  al.Kind
	}{
		{"root", al.Ports{"a": al.Int, "b": al.Int}, al.Bool},
		{"int", al.Ports{"x": al.Bool}, al.Int},
		{"string", al.Ports{"x": al.Bool}, al.String},
	} {
		for i := range 4 {
			a := al.Func{
				Descriptor: al.Spec{Name: fmt.Sprintf("probe.%s%d", role.name, i), Version: "1.0.0", Inputs: role.in, Output: role.out, Effect: al.Pure},
				Apply: func(context.Context, al.Inputs) (any, error) {
					t.Fatal("enumeration invoked a handler")
					return nil, nil
				},
			}
			if err := r.Register(a); err != nil {
				t.Fatal(err)
			}
			g.Allow = append(g.Allow, a.Spec().Key())
		}
	}
	c, err := fanoutSpec(r.Snapshot(), g)
	if err != nil || len(c.choices) != 128 {
		t.Fatalf("wanted exact maximum 128 choices, got %d (%v)", len(c.choices), err)
	}
}
