package lab

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestReviewDraftsLeaveOneFamilyOut(t *testing.T) {
	var registry al.Registry
	calls := map[int64]int{}
	var stop context.CancelFunc
	c := DraftContract{Description: "review fixture", Inputs: al.Ports{"x": al.Int}, Outputs: al.Ports{"ok": al.Bool}}
	candidates := []FamilyReviewCandidate{}
	for _, name := range []string{"p", "q", "tie", "fail"} {
		key := "fixture." + name + "@1.0.0"
		e := registry.Register(al.Func{Descriptor: al.Spec{Name: "fixture." + name, Version: "1.0.0", Inputs: c.Inputs, Output: al.Bool, Effect: al.Pure}, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			x := in["x"].(int64)
			calls[x]++
			if stop != nil {
				stop()
			}
			if name == "fail" {
				return nil, al.Reject(al.Invalid)
			}
			return name == "p" && x <= 3 || name == "q" && x > 3 || name == "tie" && x <= 3, nil
		}})
		if e != nil {
			t.Fatal(e)
		}
		c.Allow = append(c.Allow, key)
		f := al.New("fixture", c.Inputs)
		f.Outputs["ok"] = f.Add("check", key, al.Args{"x": al.Ref("inputs.x")})
		p, e := al.Compile(registry.Snapshot(), f)
		if e != nil {
			t.Fatal(e)
		}
		candidates = append(candidates, FamilyReviewCandidate{p.Canonical(), p.Hash()})
	}
	ctx := t.Context()
	s := registry.Snapshot()
	cases := []Scenario{}
	for i, family := range []string{"private-a", "private-a", "private-a", "private-b", "private-c"} {
		cases = append(cases, Scenario{ID: "private-" + string(rune('1'+i)), Family: family,
			Input: al.Inputs{"x": int64(i + 1)}, Expected: al.Inputs{"ok": true}})
	}
	stale := []FamilyReviewCandidate{candidates[0], candidates[1]}
	stale[1].ExpectedPlan = strings.Repeat("0", 64)
	bracket := append([]Scenario(nil), cases...)
	bracket[4].Input = al.Inputs{"x": int(1)}
	same := append([]Scenario(nil), cases...)
	same[2].Input = al.Inputs{"x": int64(1)}
	dupe := append([]Scenario(nil), cases...)
	dupe[4].ID = dupe[0].ID
	expensive := append([]Scenario(nil), cases...)
	for i := range expensive {
		expensive[i].MaxSteps = 10000
	}
	for _, tc := range []struct {
		candidates []FamilyReviewCandidate
		cases      []Scenario
		code       al.Code
	}{
		{stale, cases, al.Conflict}, {candidates[:2], bracket, al.Conflict},
		{candidates[:2], same, al.Conflict}, {candidates[:2], dupe, al.Invalid},
		{candidates[:2], expensive, al.Limit},
	} {
		out, e := ReviewDraftsLeaveOneFamilyOut(ctx, s, c, tc.candidates, tc.cases)
		if !al.Is(e, tc.code) || out.Folds != nil || len(calls) != 0 {
			t.Fatal(out, e, calls)
		}
	}
	pooled, e := CompareDrafts(ctx, s, c, candidates[0].Document, candidates[1].Document, cases)
	if e != nil || pooled.Incumbent.Correct != 3 || pooled.Candidate.Correct != 2 {
		t.Fatal(pooled, e)
	}
	clear(calls)
	out, e := ReviewDraftsLeaveOneFamilyOut(ctx, s, c, candidates[:2], cases)
	want := FamilyReview{"review_only", 2, 5, 25, []FamilyReviewFold{
		{0, 2, 3, "evaluated", candidates[1].ExpectedPlan, 2, 0, 3, 0},
		{1, 4, 1, "evaluated", candidates[0].ExpectedPlan, 3, 0, 1, 0},
		{2, 4, 1, "evaluated", candidates[0].ExpectedPlan, 3, 0, 1, 0},
	}}
	if e != nil || !reflect.DeepEqual(out, want) {
		t.Fatal(out, e)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), "fixture.") {
		t.Fatal(string(raw))
	}
	clear(calls)
	out, e = ReviewDraftsLeaveOneFamilyOut(ctx, s, c, []FamilyReviewCandidate{candidates[0], candidates[2]}, cases)
	if e != nil || out.Evaluations != 20 {
		t.Fatal(out, e)
	}
	for _, row := range out.Folds {
		if row.Status != "ambiguous" || row.SelectedPlan != "" || row.HeldWrong != 0 {
			t.Fatal(row)
		}
	}
	for _, n := range calls {
		if n != 4 {
			t.Fatal(calls)
		}
	}
	clear(calls)
	out, e = ReviewDraftsLeaveOneFamilyOut(ctx, s, c, []FamilyReviewCandidate{candidates[0], candidates[3]}, cases)
	if e != nil || out.Evaluations != 25 {
		t.Fatal(out, e)
	}
	for _, row := range out.Folds {
		if row.SelectedPlan != candidates[0].ExpectedPlan {
			t.Fatal(row)
		}
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop = cancel
	out, e = ReviewDraftsLeaveOneFamilyOut(cancelCtx, s, c, candidates[:2], cases)
	if !al.Is(e, al.Canceled) || out.Folds != nil {
		t.Fatal(out, e)
	}
}
