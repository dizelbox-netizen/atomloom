package lab

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func pairFixture(t *testing.T) (al.Snapshot, PairGoal, []Scenario, []Scenario, []Scenario) {
	t.Helper()
	r := new(al.Registry)
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "sample.double", Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				v := in["value"].(int64)
				if v > math.MaxInt64/2 || v < math.MinInt64/2 {
					return nil, al.Reject(al.Invalid)
				}
				return v * 2, nil
			}},
		{Descriptor: al.Spec{Name: "sample.subtract", Version: "1.0.0", Inputs: al.Ports{"a": al.Int, "b": al.Int}, Output: al.Int, Effect: al.Pure},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				a, b := in["a"].(int64), in["b"].(int64)
				if (b > 0 && a < math.MinInt64+b) || (b < 0 && a > math.MaxInt64+b) {
					return nil, al.Reject(al.Invalid)
				}
				return a - b, nil
			}},
		{Descriptor: al.Spec{Name: "sample.write", Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Write, Capabilities: []string{"test.write"}},
			Apply: func(_ context.Context, _ al.Inputs) (any, error) { t.Fatal("effect target invoked"); return nil, nil }},
	} {
		if err := r.Register(a); err != nil {
			t.Fatal(err)
		}
	}
	row := func(id string, l, r, w int64) Scenario {
		return Scenario{ID: id, Family: "family-" + id, Input: al.Inputs{"left": l, "right": r}, Expected: al.Inputs{"result": w}}
	}
	return r.Snapshot(), PairGoal{Left: al.Int, Right: al.Int, Output: al.Int, Allow: []string{"sample.subtract@1.0.0", "sample.double@1.0.0"}, MaxDepth: 4, MaxCandidates: 64},
		[]Scenario{row("t1", 4, 1, 7), row("t2", -3, 9, -15)}, []Scenario{row("v1", 0, -8, 8)}, []Scenario{row("h1", -7, 3, -17), row("h2", 100, 0, 200)}
}

func TestSynthesizePair(t *testing.T) {
	ctx := context.Background()
	s, g, train, valid, hold := pairFixture(t)
	d, err := SynthesizePair(ctx, s, g, train, valid)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.LeftOperations, []string{"sample.double@1.0.0"}) || len(d.RightOperations) != 0 ||
		d.Merge != "sample.subtract@1.0.0" || d.MergeLeftPort != "a" || d.MergeRightPort != "b" ||
		len(d.Document.Steps) != 2 || d.Candidates <= 2 || len(d.excluded) != 3 {
		t.Fatalf("wrong shape: %+v", d)
	}
	flipped := g
	flipped.Allow = []string{g.Allow[1], g.Allow[0]}
	d2, err := SynthesizePair(ctx, s, flipped, train, valid)
	if err != nil || !reflect.DeepEqual(d, d2) {
		t.Fatalf("not deterministic: %+v %v", d2, err)
	}
	m, err := VerifyPair(ctx, s, g, d, hold)
	if err != nil || m.Cases != 2 || m.Correct != 2 || m.Wrong != 0 {
		t.Fatalf("holdout: %+v %v", m, err)
	}
	badDraft := d
	badDraft.MergeLeftPort, badDraft.MergeRightPort = d.MergeRightPort, d.MergeLeftPort
	if _, err = pairPlan(s, g, badDraft); !al.Is(err, al.Conflict) {
		t.Fatalf("tampered bind: %v", err)
	}
	wrong := append([]Scenario(nil), hold...)
	wrong[0].Expected = al.Inputs{"result": int64(-16)}
	m, err = VerifyPair(ctx, s, g, d, wrong)
	if err != nil || m.Correct != 1 || m.Wrong != 1 {
		t.Fatalf("wrong handling: %+v %v", m, err)
	}
}

func TestPairRejectsBoundsEffectsAndOverlaps(t *testing.T) {
	ctx := context.Background()
	s, g, train, valid, hold := pairFixture(t)
	d, err := SynthesizePair(ctx, s, g, train, valid)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*Scenario)
	}{
		{"id", func(ex *Scenario) { ex.ID = train[0].ID }},
		{"family", func(ex *Scenario) { ex.Family = train[0].Family }},
		{"input", func(ex *Scenario) { ex.Input = al.Inputs{"left": 4, "right": 1} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ex := hold[0]
			tc.edit(&ex)
			if _, e := VerifyPair(ctx, s, g, d, []Scenario{ex}); !al.Is(e, al.Conflict) {
				t.Fatalf("holdout overlap: %v", e)
			}
			if _, e := SynthesizePair(ctx, s, g, train, []Scenario{ex}); !al.Is(e, al.Conflict) {
				t.Fatalf("validation overlap: %v", e)
			}
		})
	}
	bad := g
	bad.MaxCandidates = 2
	if _, e := SynthesizePair(ctx, s, bad, train, valid); !al.Is(e, al.Limit) {
		t.Fatalf("budget: %v", e)
	}
	bad = g
	bad.MaxDepth = 1
	if _, e := SynthesizePair(ctx, s, bad, train, valid); !al.Is(e, al.Unavailable) {
		t.Fatalf("fully exhausted: %v", e)
	}
	bad = g
	bad.Allow = append(append([]string(nil), g.Allow...), "sample.write@1.0.0")
	if _, e := SynthesizePair(ctx, s, bad, train, valid); !al.Is(e, al.Denied) {
		t.Fatalf("effect: %v", e)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := SynthesizePair(ctx, s, g, train, valid); !al.Is(e, al.Canceled) {
		t.Fatalf("cancel: %v", e)
	}
}

func TestPairUsesBothArms(t *testing.T) {
	s, g, train, validation, holdout := pairFixture(t)
	g.MaxDepth = 3
	for _, split := range [][]Scenario{train, validation, holdout} {
		for i := range split {
			left, right := split[i].Input["left"].(int64), split[i].Input["right"].(int64)
			split[i].Expected = al.Inputs{"result": 2*left - 2*right}
		}
	}
	d, err := SynthesizePair(context.Background(), s, g, train, validation)
	if err != nil || len(d.LeftOperations) != 1 || len(d.RightOperations) != 1 || len(d.Document.Steps) != 3 {
		t.Fatalf("two transformed arms: %+v %v", d, err)
	}
	m, err := VerifyPair(context.Background(), s, g, d, holdout)
	if err != nil || m.Correct != len(holdout) || m.Bytes == 0 {
		t.Fatalf("two-arm holdout: %+v %v", m, err)
	}
}
