package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func referenceDraftTestFixture() (DraftContract, []ReferenceTrace, []Scenario) {
	c := DraftContract{Description: "Normalize document title and count its code points",
		Inputs: al.Ports{"title": al.String}, Outputs: al.Ports{"normalized": al.String, "count": al.Int},
		Allow: []string{"text.trim@1.0.0", "text.rune_count@1.0.0"}}
	traces := make([]ReferenceTrace, 3)
	for i := range traces {
		traces[i] = ReferenceTrace{ID: fmt.Sprintf("private-case-%d", i), Family: fmt.Sprintf("private-family-%d", i),
			Steps: []ReferenceStep{
				{ID: "private-clean", Use: "text.trim@1.0.0", Bindings: map[string]string{"text": "inputs.title"}},
				{ID: "private-count", Use: "text.rune_count@1.0.0", Bindings: map[string]string{"text": "steps.private-clean"}},
			}, Outputs: map[string]string{"normalized": "steps.private-clean", "count": "steps.private-count"}}
	}
	holdout := []Scenario{
		{ID: "check-astral", Family: "independent-astral", Input: al.Inputs{"title": "  雪🧪  "}, Expected: al.Inputs{"normalized": "雪🧪", "count": int64(2)}},
		{ID: "check-blank", Family: "independent-blank", Input: al.Inputs{"title": " \t "}, Expected: al.Inputs{"normalized": "", "count": int64(0)}},
	}
	return c, traces, holdout
}

func TestInferReferenceDraft(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	c, traces, holdout := referenceDraftTestFixture()
	f, report, e := InferReferenceDraft(ctx, s, c, traces, holdout)
	if e != nil || report.Status != "draft" || report.Cases != 2 {
		t.Fatalf("%+v %v", report, e)
	}
	if len(f.Steps) != 2 || f.Name != "reference_draft" || f.Steps[0].ID != "step1" || f.Steps[1].ID != "step2" {
		t.Fatalf("wrong shape %+v", f)
	}
	raw, e := json.Marshal(f)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(raw), "private-") || strings.Contains(string(raw), "\"value\"") ||
		strings.Contains(string(raw), "雪") || strings.Contains(string(raw), "check-blank") {
		t.Fatal("emitted private metadata or oracle, or emitted a literal")
	}
	p, e := al.Compile(s, f)
	if e != nil || p.Hash() != report.PlanHash {
		t.Fatalf("plan %v %v", p, e)
	}
	reportAgain, e := CheckDraft(ctx, s, c, raw, holdout)
	if e != nil || reportAgain != report {
		t.Fatalf("checker parity: %+v %v", reportAgain, e)
	}
	for i := range traces {
		traces[i].ID = fmt.Sprint(i)
		traces[i].Family = fmt.Sprintf("new-family-%d", i)
		clean, count := fmt.Sprintf("altClean%d", i), fmt.Sprintf("altCount%d", i)
		traces[i].Steps[0].ID = clean
		traces[i].Steps[1].ID = count
		traces[i].Steps[1].Bindings["text"] = "steps." + clean
		traces[i].Outputs["normalized"] = "steps." + clean
		traces[i].Outputs["count"] = "steps." + count
	}
	next, r, e := InferReferenceDraft(ctx, s, c, traces, holdout)
	if e != nil || !reflect.DeepEqual(next, f) || r != report {
		t.Fatalf("source alias changes leaked into plan: %+v %+v %v", next, r, e)
	}
}

func TestInferReferenceDraftRejectsInvalidLineageOrOracle(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	for _, tc := range []struct {
		name string
		edit func(*DraftContract, *[]ReferenceTrace, *[]Scenario)
		code al.Code
	}{
		{"too few traces", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) { *traces = (*traces)[:2] }, al.Invalid},
		{"same family", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[1].Family = (*traces)[0].Family
		}, al.Invalid},
		{"duplicate trace id", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) { (*traces)[1].ID = (*traces)[0].ID }, al.Invalid},
		{"duplicate step id", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[0].Steps[1].ID = (*traces)[0].Steps[0].ID
		}, al.Invalid},
		{"previous typed step only", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[0].Steps[0].Bindings["text"] = "steps.private-count"
		}, al.Invalid},
		{"no self refs", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[0].Steps[0].Bindings["text"] = "steps.private-clean"
		}, al.Invalid},
		{"no type confusion", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[0].Outputs["count"] = "inputs.title"
		}, al.Invalid},
		{"no literal", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[0].Steps[0].Bindings["text"] = "literal"
		}, al.Invalid},
		{"unknown binding", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[0].Steps[0].Bindings = map[string]string{"extra": "inputs.title"}
		}, al.Invalid},
		{"disagreement", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[1].Steps[1].Bindings["text"] = "inputs.title"
		}, al.Conflict},
		{"forbidden key", func(c *DraftContract, _ *[]ReferenceTrace, _ *[]Scenario) { c.Allow = c.Allow[:1] }, al.Denied},
		{"id leakage", func(_ *DraftContract, traces *[]ReferenceTrace, holdout *[]Scenario) {
			(*holdout)[0].ID = (*traces)[0].ID
		}, al.Conflict},
		{"family leakage", func(_ *DraftContract, traces *[]ReferenceTrace, holdout *[]Scenario) {
			(*holdout)[0].Family = (*traces)[0].Family
		}, al.Conflict},
		{"wrong oracle", func(_ *DraftContract, _ *[]ReferenceTrace, holdout *[]Scenario) {
			(*holdout)[0].Expected["count"] = int64(3)
		}, al.Invalid},
		{"missing holdout", func(_ *DraftContract, _ *[]ReferenceTrace, holdout *[]Scenario) { *holdout = nil }, al.Invalid},
		{"steps bound", func(_ *DraftContract, traces *[]ReferenceTrace, _ *[]Scenario) {
			(*traces)[0].Steps = make([]ReferenceStep, referenceMaxSteps+1)
		}, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, traces, holdout := referenceDraftTestFixture()
			tc.edit(&c, &traces, &holdout)
			f, report, e := InferReferenceDraft(ctx, s, c, traces, holdout)
			if !al.Is(e, tc.code) || f.Name != "" || report.Status != "" {
				t.Fatalf("formula=%+v report=%+v error=%v want %s", f, report, e, tc.code)
			}
		})
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	c, traces, holdout := referenceDraftTestFixture()
	if _, _, e := InferReferenceDraft(ctx, s, c, traces, holdout); !al.Is(e, al.Canceled) {
		t.Fatalf("canceled: %v", e)
	}
}

func TestInferReferenceDraftPreservesOrderedSameTypePorts(t *testing.T) {
	ctx := context.Background()
	s := std.Registry().Snapshot()
	contract := DraftContract{
		Description: "Join an ordered label and suffix",
		Inputs:      al.Ports{"prefix": al.String, "suffix": al.String},
		Outputs:     al.Ports{"joined": al.String},
		Allow:       []string{"text.concat@1.0.0"},
	}
	makeTraces := func() []ReferenceTrace {
		traces := make([]ReferenceTrace, 3)
		for i := range traces {
			step := fmt.Sprintf("localJoin%d", i)
			traces[i] = ReferenceTrace{
				ID: fmt.Sprintf("trace-%d", i), Family: fmt.Sprintf("source-%d", i),
				Steps: []ReferenceStep{{
					ID: step, Use: "text.concat@1.0.0",
					Bindings: map[string]string{"left": "inputs.prefix", "right": "inputs.suffix"},
				}},
				Outputs: map[string]string{"joined": "steps." + step},
			}
		}
		return traces
	}
	holdout := []Scenario{{
		ID: "test-orientation", Family: "independent",
		Input:    al.Inputs{"prefix": "north/", "suffix": "south"},
		Expected: al.Inputs{"joined": "north/south"},
	}}
	formula, report, err := InferReferenceDraft(ctx, s, contract, makeTraces(), holdout)
	if err != nil || report.Status != "draft" || report.Cases != 1 {
		t.Fatalf("ordered references: %+v %v", report, err)
	}
	if len(formula.Steps) != 1 || formula.Steps[0].ID != "step1" {
		t.Fatalf("source step names were not normalized: %+v", formula)
	}
	for _, tc := range []struct {
		name, left, right string
		failedOutput      string
	}{
		{"swapped", "inputs.suffix", "inputs.prefix", "southnorth/"},
		{"repeated", "inputs.prefix", "inputs.prefix", "north/north/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			traces := makeTraces()
			traces[1].Steps[0].Bindings = map[string]string{"left": tc.left, "right": tc.right}
			f, r, err := InferReferenceDraft(ctx, s, contract, traces, holdout)
			if !al.Is(err, al.Conflict) || f.Name != "" || r.Status != "" {
				t.Fatalf("one dissenting trace: formula=%+v report=%+v error=%v", f, r, err)
			}
			for i := range traces {
				traces[i].Steps[0].Bindings = map[string]string{"left": tc.left, "right": tc.right}
			}
			f, r, err = InferReferenceDraft(ctx, s, contract, traces, holdout)
			if !al.Is(err, al.Invalid) || f.Name != "" || r.Status != "" {
				t.Fatalf("unanimous wrong orientation: formula=%+v report=%+v error=%v", f, r, err)
			}
			counterfactual := append([]Scenario(nil), holdout...)
			counterfactual[0].Expected = al.Inputs{"joined": tc.failedOutput}
			_, r, err = InferReferenceDraft(ctx, s, contract, traces, counterfactual)
			if err != nil || r.Status != "draft" || r.PlanHash == report.PlanHash {
				t.Fatalf("counterfactual plan not independently distinguishable: report=%+v error=%v", r, err)
			}
		})
	}
}
