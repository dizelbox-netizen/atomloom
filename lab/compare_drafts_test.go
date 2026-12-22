package lab

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestCompareDrafts(t *testing.T) {
	ctx := context.Background()
	var suffixCalls atomic.Int64
	r := std.Registry()
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.suffix", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			suffixCalls.Add(1)
			text := in["text"].(string)
			if text == "error" {
				return nil, al.Reject(al.Invalid)
			}
			if text == "correct" {
				return text, nil
			}
			return text + "!", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	c := DraftContract{Description: "compare locally", Inputs: al.Ports{"x": al.String}, Outputs: al.Ports{"y": al.String}, Allow: []string{"text.trim@1.0.0", "fixture.suffix@1.0.0"}}
	old := []byte(draftFixture)
	next := []byte(`{"schema":1,"name":"comparison_candidate","inputs":{"x":"string"},"steps":[{"id":"trim","use":"text.trim@1.0.0","with":{"text":{"ref":"inputs.x"}}},{"id":"suffix","use":"fixture.suffix@1.0.0","with":{"text":{"ref":"steps.trim"}}}],"outputs":{"y":{"ref":"steps.suffix"}}}`)
	caseFor := func(id, value, expected string) Scenario {
		return Scenario{ID: id, Input: al.Inputs{"x": value}, Expected: al.Inputs{"y": expected}}
	}
	cases := []Scenario{
		caseFor("private-case-1", " correct ", "correct"),
		caseFor("private-case-2", " old ", "old"),
		caseFor("private-case-3", " new ", "new!"),
		caseFor("private-case-4", " error ", "error"),
		caseFor("private-case-5", " both-wrong ", "different"),
	}
	got, err := CompareDrafts(ctx, r.Snapshot(), c, old, next, cases)
	if err != nil || got.Status != "draft_comparison" || got.Cases != 5 || got.OutputDisagreements != 3 || got.ExecutionDisagreements != 1 ||
		got.Regressions != 2 || got.Improvements != 1 ||
		got.Incumbent.StaticSteps != 1 || got.Incumbent.Correct != 3 || got.Incumbent.Wrong != 2 || got.Incumbent.Failed != 0 ||
		got.Candidate.StaticSteps != 2 || got.Candidate.Correct != 2 || got.Candidate.Wrong != 2 || got.Candidate.Failed != 1 ||
		got.Candidate.Status != "draft" || got.Incumbent.Status != "draft" || got.Candidate.PlanHash == got.Incumbent.PlanHash {
		t.Fatal(got, err)
	}
	again, err := CompareDrafts(ctx, r.Snapshot(), c, old, next, cases)
	if err != nil || again != got {
		t.Fatal(again, err)
	}
	beforeCalls := suffixCalls.Load()
	measured, err := CompareDraftsMeasured(ctx, r.Snapshot(), c, old, next, cases)
	if err != nil || measured.Comparison != got || measured.PairedSuccesses != 4 ||
		measured.Incumbent.NativeCalls != 4 || measured.Candidate.NativeCalls != 8 ||
		measured.Incumbent.StepBudgetUsed != 4 || measured.Candidate.StepBudgetUsed != 8 || suffixCalls.Load()-beforeCalls != int64(len(cases)) {
		t.Fatalf("paired counters included a failed pair or changed the oracle: %+v, %v", measured, err)
	}
	raw, _ := json.Marshal(got)
	for _, private := range []string{"private-case", "both-wrong", "different"} {
		if strings.Contains(string(raw), private) {
			t.Fatal(string(raw))
		}
	}
	limited := cases[:1]
	limited[0].MaxSteps = 1
	got, err = CompareDrafts(ctx, r.Snapshot(), c, old, next, limited)
	if err != nil || got.Candidate.Failed != 1 || got.Regressions != 1 {
		t.Fatal(got, err)
	}
}

func TestCompareDraftsValidatesBothBeforeExecuting(t *testing.T) {
	ctx := context.Background()
	r := std.Registry()
	var called atomic.Int32
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.count", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) { called.Add(1); return in["text"], nil },
	}); e != nil {
		t.Fatal(e)
	}
	c, cases := draftFixtureCases()
	c.Allow = append(c.Allow, "fixture.count@1.0.0")
	old := []byte(strings.Replace(draftFixture, "text.trim@1.0.0", "fixture.count@1.0.0", 1))
	unapproved := []byte(strings.Replace(draftFixture, "text.trim@1.0.0", "text.rune_count@1.0.0", 1))
	for _, tc := range []struct {
		proposal []byte
		set      []Scenario
		code     al.Code
	}{
		{unapproved, cases, al.Denied},
		{[]byte(strings.Repeat(" ", MaxDraftBytes+1)), cases, al.Limit},
		{[]byte(draftFixture), make([]Scenario, MaxDraftCases+1), al.Limit},
		{[]byte(draftFixture), append(cases, cases...), al.Invalid},
		{[]byte(draftFixture), []Scenario{{ID: "payload", Input: al.Inputs{"x": "secret"}, Expected: al.Inputs{"y": "secret"}, Allowed: []string{"unwanted"}}}, al.Invalid},
	} {
		got, e := CompareDrafts(ctx, r.Snapshot(), c, old, tc.proposal, tc.set)
		if !al.Is(e, tc.code) || got != (DraftComparison{}) || called.Load() != 0 {
			t.Fatal(e, got, called.Load())
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, e := CompareDrafts(canceled, r.Snapshot(), c, old, []byte(draftFixture), cases); !al.Is(e, al.Canceled) || got != (DraftComparison{}) || called.Load() != 0 {
		t.Fatal(got, e, called.Load())
	}
}

func TestPairedReplayReviewsWholeBundle(t *testing.T) {
	ctx := context.Background()
	r := std.Registry()
	var calls atomic.Int32
	if e := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.reviewed", Version: "1.0.0", Inputs: al.Ports{"text": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return strings.TrimSpace(in["text"].(string)), nil
		}}); e != nil {
		t.Fatal(e)
	}
	c, cases := draftFixtureCases()
	c.Allow = append(c.Allow, "fixture.reviewed@1.0.0", "object.get_string@1.0.0")
	source := `loom bundle 1;
def local.normalize@1.0.0 {
 loom 1;
 formula normalize;
 input x: string;
 let result = fixture.reviewed@1.0.0(text = $inputs.x);
 output clean = $steps.result;
}
entry {
 loom 1;
 formula candidate;
 input x: string;
 let record = local.normalize@1.0.0(x = $inputs.x);
 let y = object.get_string@1.0.0(object = $steps.record, field = "clean");
 output y = $steps.y;
}`
	p, e := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: r.Snapshot()})
	if e != nil {
		t.Fatal(e)
	}
	wire, e := p.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	for _, candidate := range [][]byte{[]byte(source), wire} {
		got, e := CompareDrafts(ctx, r.Snapshot(), c, []byte(draftFixture), candidate, cases)
		if e != nil || got.Candidate.PlanHash != p.Hash() || got.Candidate.Correct != len(cases) ||
			got.Incumbent.Correct != len(cases) || got.OutputDisagreements != 0 || got.Candidate.StaticSteps != 2 {
			t.Fatalf("valid comparison %+v %v", got, e)
		}
	}
	good := calls.Load()
	bad := []string{
		strings.Replace(source, "fixture.reviewed@1.0.0", "text.rune_count@1.0.0", 1),
		source + `
def local.unused@1.0.0 {
 loom 1;
 formula unused;
 let i = text.rune_count@1.0.0(text = "not approved");
 output x = $steps.i;
}`,
		strings.Replace(source, "let result = fixture.reviewed@1.0.0(text = $inputs.x);",
			`if result when true then fixture.reviewed@1.0.0 else text.rune_count@1.0.0(text = $inputs.x);`, 1),
	}
	for _, candidate := range bad {
		got, e := CompareDrafts(ctx, r.Snapshot(), c, wire, []byte(candidate), cases)
		if !al.Is(e, al.Denied) || got != (DraftComparison{}) || calls.Load() != good {
			t.Fatalf("disallowed candidate executed: %+v %v calls=%d", got, e, calls.Load())
		}
	}
}
