package textdsl_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func draftTestPin(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func TestDeriveOutputDraftCaption(t *testing.T) {
	root := "../examples/caption-timing-summary/"
	raw, e := os.ReadFile(root + "flow.loom")
	if e != nil {
		t.Fatal(e)
	}
	input, e := os.ReadFile(root + "input.json")
	if e != nil {
		t.Fatal(e)
	}
	value, e := al.Decode(input)
	if e != nil {
		t.Fatal(e)
	}
	row := value.(al.Inputs)
	atoms := std.Registry().Snapshot()
	compile := func(b []byte) *al.Plan {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument(b, al.Compiler{Atoms: atoms})
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	p := compile(raw)
	req := textdsl.OutputDraftRequest{ExpectedSource: draftTestPin(raw), ExpectedPlan: p.Hash(), Name: "caption_overlap_only", Output: "overlap_count"}
	draft, e := textdsl.DeriveOutputDraft(t.Context(), atoms, raw, req)
	if e != nil || draft.RetainedSteps != 3 || draft.RemovedSteps != 6 || draft.RetainedInputs != 2 || draft.RemovedInputs != 1 || draft.Output != "overlap_count" {
		t.Fatal(draft, e)
	}
	if draft.SourcePlan != p.Hash() || draft.SourceSHA256 != req.ExpectedSource || draft.DraftPlan == draft.SourcePlan || strings.Contains(draft.Formula, "short_gap_ms") {
		t.Fatal(draft)
	}
	repeat, e := textdsl.DeriveOutputDraft(t.Context(), atoms, raw, req)
	if e != nil || repeat != draft {
		t.Fatal("nondeterministic draft", e)
	}
	text := compile([]byte(draft.Formula))
	portable := compile(text.Canonical())
	if text.Hash() != draft.DraftPlan || portable.Hash() != draft.DraftPlan || text.FormulaName() != req.Name ||
		!reflect.DeepEqual(text.Inputs(), al.Ports{"srt": al.String, "witness_limit": al.Int}) ||
		!reflect.DeepEqual(text.Outputs(), al.Ports{"overlap_count": al.Int}) {
		t.Fatal(draft)
	}
	var dense strings.Builder
	for i := 1; i <= 512; i++ {
		fmt.Fprintf(&dense, "%d\n00:00:00,000 --> 00:00:01,000\nSynthetic note\n\n", i)
	}
	for _, tc := range []struct {
		srt   string
		count int64
	}{{row["srt"].(string), 4}, {dense.String(), 130816}} {
		full, e := p.Run(t.Context(), al.Inputs{"srt": tc.srt, "witness_limit": int64(2), "short_gap_ms": int64(200)})
		if e != nil || full["overlap_count"] != tc.count {
			t.Fatal(e)
		}
		for _, q := range []*al.Plan{text, portable} {
			got, e := q.Run(t.Context(), al.Inputs{"srt": tc.srt, "witness_limit": int64(2)})
			if e != nil || !reflect.DeepEqual(got, al.Inputs{"overlap_count": tc.count}) {
				t.Fatal(got, e)
			}
		}
	}
}

func TestDeriveOutputDraftRetainsAfterAndDoesNotDispatch(t *testing.T) {
	var r al.Registry
	var called []string
	for _, key := range []string{"fixture.check", "fixture.report", "fixture.dropped", "fixture.read"} {
		s := al.Spec{Name: key, Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Pure}
		if key == "fixture.read" {
			s.Effect = al.Read
			s.Capabilities = []string{"fixture.read"}
		}
		if e := r.Register(al.Func{Descriptor: s, Apply: func(_ context.Context, m al.Inputs) (any, error) {
			called = append(called, key)
			if key == "fixture.dropped" {
				return nil, al.Reject(al.Failed)
			}
			return m["value"], nil
		}}); e != nil {
			t.Fatal(e)
		}
	}
	atoms := r.Snapshot()
	c := al.Compiler{Atoms: atoms}
	raw := []byte(`loom 1;
formula authored;
input approved:bool;
input amount:int64;
input other:int64;
# Report first in textual order, but AFTER admits the guard before execution.
let report = fixture.report@1.0.0(value=$inputs.amount) after guard;
let optional = fixture.dropped@1.0.0(value=$inputs.other);
assert guard when $inputs.approved then fixture.check@1.0.0(value=9223372036854775807);
output visible = $steps.report;
output discarded = $steps.optional;
output literal = {"ref":"steps.optional"};
output direct = $inputs.amount;
`)
	compile := func(src []byte) *al.Plan {
		t.Helper()
		p, e := textdsl.CompileWorkflowDocument(src, c)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	p := compile(raw)
	want := textdsl.OutputDraftRequest{ExpectedSource: draftTestPin(raw), ExpectedPlan: p.Hash(), Name: "picked", Output: "visible"}
	for _, tc := range []struct {
		source []byte
		change func(*textdsl.OutputDraftRequest)
		code   al.Code
	}{
		{append(append([]byte{}, raw...), '#'), func(*textdsl.OutputDraftRequest) {}, al.Conflict},
		{raw, func(q *textdsl.OutputDraftRequest) { q.ExpectedPlan = strings.Repeat("0", 64) }, al.Conflict},
		{raw, func(q *textdsl.OutputDraftRequest) { q.Output = "direct" }, al.Invalid},
		{raw, func(q *textdsl.OutputDraftRequest) { q.Output = "literal" }, al.Invalid},
		{raw, func(q *textdsl.OutputDraftRequest) { q.Output = "unknown" }, al.Invalid},
		{raw, func(q *textdsl.OutputDraftRequest) { q.Name = "authored" }, al.Conflict},
		{raw, func(q *textdsl.OutputDraftRequest) { q.Name = "bad.name" }, al.Invalid},
		{p.Canonical(), func(q *textdsl.OutputDraftRequest) { q.ExpectedSource = draftTestPin(p.Canonical()) }, al.Invalid},
	} {
		req := want
		tc.change(&req)
		if got, e := textdsl.DeriveOutputDraft(t.Context(), atoms, tc.source, req); !al.Is(e, tc.code) || got != (textdsl.OutputDraft{}) || len(called) != 0 {
			t.Fatal(got, e, called)
		}
	}
	bundle := append([]byte("loom bundle 1; entry {"), raw...)
	bundle = append(bundle, '}')
	q := want
	q.ExpectedSource = draftTestPin(bundle)
	if got, e := textdsl.DeriveOutputDraft(t.Context(), atoms, bundle, q); !al.Is(e, al.Invalid) || got != (textdsl.OutputDraft{}) {
		t.Fatal(got, e)
	}
	effect := []byte(strings.Replace(string(raw), "fixture.dropped@", "fixture.read@", 1))
	q = want
	q.ExpectedSource = draftTestPin(effect)
	if got, e := textdsl.DeriveOutputDraft(t.Context(), atoms, effect, q); !al.Is(e, al.Denied) || got != (textdsl.OutputDraft{}) || len(called) != 0 {
		t.Fatal(got, e, called)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if got, e := textdsl.DeriveOutputDraft(ctx, atoms, raw, want); !al.Is(e, al.Canceled) || got != (textdsl.OutputDraft{}) {
		t.Fatal(got, e)
	}
	result, e := textdsl.DeriveOutputDraft(t.Context(), atoms, raw, want)
	if e != nil || len(called) != 0 || result.RetainedSteps != 2 || result.RemovedSteps != 1 || result.RetainedInputs != 2 || result.RemovedInputs != 1 {
		t.Fatal(result, e, called)
	}
	d, e := textdsl.Parse([]byte(result.Formula))
	if e != nil || len(d.Steps) != 2 || d.Steps[0].ID != "report" || d.Steps[1].ID != "guard" ||
		!reflect.DeepEqual(d.Steps[0].Depends, []string{"guard"}) ||
		!strings.Contains(result.Formula, "9223372036854775807") || strings.Contains(result.Formula, "other") {
		t.Fatal(result.Formula, e)
	}
	derived := compile([]byte(result.Formula))
	in := al.Inputs{"approved": false, "amount": int64(17)}
	if got, e := derived.Run(t.Context(), in); got != nil || !al.Is(e, al.Invalid) || len(called) != 0 {
		t.Fatal(got, e, called)
	}
	in["approved"] = true
	got, e := derived.Run(t.Context(), in)
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"visible": int64(17)}) ||
		!reflect.DeepEqual(called, []string{"fixture.check", "fixture.report"}) {
		t.Fatal(got, e, called)
	}
	in["other"] = int64(0)
	if got, e := p.Run(t.Context(), in); got != nil || !al.Is(e, al.Failed) {
		t.Fatal(got, e)
	}
}
