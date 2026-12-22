package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestTuneIntLiteralAndIndependentSplit(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	old := []byte(`{"schema":1,"name":"report","inputs":{"samples":"array"},"steps":[{"id":"count","use":"metrics.threshold_count@1.0.0","with":{"samples":{"ref":"inputs.samples"},"threshold":{"value":5}}}],"outputs":{"counts":{"ref":"steps.count"}}}`)
	f, e := al.Parse(old)
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	pin := p.Hash()
	c := DraftContract{Description: "tune synthetic report", Inputs: al.Ports{"samples": al.Array}, Outputs: al.Ports{"counts": al.Object}, Allow: []string{"metrics.threshold_count@1.0.0"}}
	example := func(id, family string, good int64, values ...int64) Scenario {
		a := make([]any, len(values))
		for i, v := range values {
			a[i] = v
		}
		return Scenario{ID: id, Family: family, Input: al.Inputs{"samples": a},
			Expected: al.Inputs{"counts": al.Inputs{"good": good, "total": int64(len(values))}}}
	}
	cal := []Scenario{example("cal", "calibrate", 2, 5, 7, 9)}
	loc := IntLiteralLocation{Step: "count", Port: "threshold"}
	values := []int64{9, 5, 7, math.MaxInt64}
	got, e := TuneIntLiteral(ctx, s, c, old, pin, loc, values, cal)
	if e != nil || got.Status != "review_only" || got.TrialCount != 4 || got.Selected == nil || got.Selected.Value != 7 || got.Trials[3].Value != math.MaxInt64 {
		t.Fatal(got, e)
	}
	if !bytes.Equal(bytes.Replace(p.Canonical(), []byte(`"value":5`), []byte(`"value":7`), 1), got.Document) {
		t.Fatal(string(got.Document))
	}
	split, e := CompareDraftsSplit(ctx, s, c, old, got.Document, pin, []Scenario{example("previous", "regression", 2, 6, 7, 8)}, []Scenario{example("fresh", "holdout", 1, 7, math.MaxInt64)})
	if e != nil || split.Regression.Improvements != 1 || split.Fresh.Candidate.Correct != 1 {
		t.Fatal(split, e)
	}
	twice, e := TuneIntLiteral(ctx, s, c, old, pin, loc, []int64{7, math.MaxInt64, 5, 9}, cal)
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(twice)
	if e != nil || !bytes.Equal(a, b) {
		t.Fatal(e)
	}
	tied, e := TuneIntLiteral(ctx, s, c, old, pin, loc, []int64{7, 8}, cal)
	if e != nil || tied.Status != "ambiguous" || tied.Document != nil || tied.Selected != nil {
		t.Fatal(tied, e)
	}
	for _, bad := range []struct {
		p      string
		l      IntLiteralLocation
		values []int64
		code   al.Code
	}{
		{"bad", loc, values, al.Conflict},
		{pin, IntLiteralLocation{Step: "count", Port: "samples"}, values, al.Invalid},
		{pin, loc, []int64{7, 7}, al.Invalid},
		{pin, loc, make([]int64, MaxIntLiteralTrials+1), al.Limit},
	} {
		got, e := TuneIntLiteral(ctx, s, c, old, bad.p, bad.l, bad.values, cal)
		if !al.Is(e, bad.code) || got.Document != nil || got.Trials != nil {
			t.Fatal(got, e)
		}
	}
}

func TestTuneIntLiteralPreflightAndCounts(t *testing.T) {
	var r al.Registry
	calls := 0
	desc := al.Spec{Name: "fixture.identity", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}
	apply := func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }
	if e := r.Register(al.Func{Descriptor: desc, Apply: apply}); e != nil {
		t.Fatal(e)
	}
	s := r.Snapshot()
	old := []byte(`{"schema":1,"name":"example","inputs":{},"steps":[{"id":"step","use":"fixture.identity@1.0.0","with":{"n":{"value":0}}}],"outputs":{"y":{"ref":"steps.step"}}}`)
	f, e := al.Parse(old)
	if e != nil {
		t.Fatal(e)
	}
	p, e := al.Compile(s, f)
	if e != nil {
		t.Fatal(e)
	}
	c := DraftContract{Description: "count", Inputs: al.Ports{}, Outputs: al.Ports{"y": al.Int}, Allow: []string{"fixture.identity@1.0.0"}}
	locate := IntLiteralLocation{Step: "step", Port: "n"}
	cases := []Scenario{{ID: "one", Input: al.Inputs{}, Expected: al.Inputs{"y": int64(1)}}}
	if _, e := TuneIntLiteral(context.Background(), s, c, old, "stale", locate, []int64{1, 2}, cases); !al.Is(e, al.Conflict) || calls != 0 {
		t.Fatal(e, calls)
	}
	if got, e := TuneIntLiteral(context.Background(), s, c, old, p.Hash(), locate, []int64{1, 2}, cases); e != nil || got.Selected == nil || calls != 3 {
		t.Fatal(got, e, calls)
	}
}

func TestTuneIntLiteralFlatOnly(t *testing.T) {
	ctx := context.Background()
	var r al.Registry
	calls := 0
	if err := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.identity", Version: "1.0.0", Inputs: al.Ports{"n": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) { calls++; return in["n"], nil }}); err != nil {
		t.Fatal(err)
	}
	s := r.Snapshot()
	c := DraftContract{Description: "boundary", Inputs: al.Ports{}, Outputs: al.Ports{"y": al.Int}, Allow: []string{"fixture.identity@1.0.0"}}
	cases := []Scenario{{ID: "one", Input: al.Inputs{}, Expected: al.Inputs{"y": int64(1)}}}
	g, e := newDraftGate(ctx, s, c, cases)
	if e != nil {
		t.Fatal(e)
	}
	entry := []byte("loom 1; formula example; let step = fixture.identity@1.0.0(n = 0); output y = $steps.step;")
	p, e := g.compileTuningFlat(ctx, s, entry)
	if e != nil {
		t.Fatal(e)
	}
	jsonBundle, e := json.Marshal(map[string]any{"schema": 1, "entry": json.RawMessage(p.Canonical()), "definitions": map[string]any{"local.unused@1.0.0": json.RawMessage(p.Canonical())}})
	if e != nil {
		t.Fatal(e)
	}
	textBundle := []byte("loom bundle 1; def local.unused@1.0.0 { " + string(entry) + " } entry { " + string(entry) + " }")
	loc := IntLiteralLocation{Step: "step", Port: "n"}
	for _, wire := range [][]byte{textBundle, jsonBundle} {
		original, e := g.compileComparedDocument(ctx, s, wire)
		if e != nil {
			t.Fatal("expected valid comparison bundle", e)
		}
		if got, e := TuneIntLiteral(ctx, s, c, wire, original.Hash(), loc, []int64{1}, cases); !al.Is(e, al.Invalid) || got.Document != nil || calls != 0 {
			t.Fatal(got, e, calls)
		}
	}
	for _, wire := range [][]byte{entry, p.Canonical()} {
		if got, e := TuneIntLiteral(ctx, s, c, wire, p.Hash(), loc, []int64{1}, cases); e != nil || got.Selected == nil {
			t.Fatal(got, e)
		}
	}
}
