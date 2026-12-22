package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
	"golang.org/x/net/html"
)

// Both versions are synthetic pure fixtures. The second also recognizes
// explicitly marked headings in the new layout, ignoring unrelated h2s.
func repairHTMLFixture(t *testing.T) (al.Snapshot, DraftContract, *atomic.Int32) {
	t.Helper()
	r := std.Registry()
	calls := new(atomic.Int32)
	c := DraftContract{Description: "Extract the page heading", Inputs: al.Ports{"page": al.String}, Outputs: al.Ports{"title": al.String}, Allow: []string{"text.trim@1.0.0"}}
	for _, version := range []string{"1.0.0", "2.0.0"} {
		op := al.Spec{Name: "fixture.heading", Version: version, Inputs: al.Ports{"page": al.String}, Output: al.String, Effect: al.Pure}
		if e := r.Register(al.Func{Descriptor: op, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			if in["page"] == "denied" {
				return nil, al.Reject(al.Denied)
			}
			root, e := webdata.Parse(in["page"].(string))
			if e != nil {
				return nil, e
			}
			var matches []string
			webdata.Walk(root, func(n *html.Node) {
				if n.Type == html.ElementNode && (n.Data == "h1" || version == "2.0.0" && n.Data == "h2" && webdata.Attr(n, "data-role") == "title") && n.FirstChild != nil {
					matches = append(matches, n.FirstChild.Data)
				}
			})
			if len(matches) != 1 {
				return nil, al.Reject(al.Unavailable)
			}
			return matches[0], nil
		}}); e != nil {
			t.Fatal(e)
		}
		c.Allow = append(c.Allow, op.Key())
	}
	return r.Snapshot(), c, calls
}

func repairHTMLCase(id, page, want string) Scenario {
	return Scenario{ID: "id-" + id, Family: "family-" + id, Input: al.Inputs{"page": page}, Expected: al.Inputs{"title": want}, MaxSteps: 8}
}

func freezeHTMLReference(t *testing.T, s al.Snapshot, c DraftContract, version string) ([]byte, string) {
	t.Helper()
	ctx := t.Context()
	compiler := al.Compiler{Atoms: s}
	var obs []ReferenceObservation
	var sources []Scenario
	var traces []ReferenceTrace
	for i := 0; i < 4; i++ {
		label := fmt.Sprintf("sample-%s-%d", version, i)
		ex := repairHTMLCase(label, "<h1>  "+label+"  </h1>", label)
		if i == 3 {
			ex.Expected = al.Inputs{"title": "different"}
		}
		first, second := fmt.Sprintf("read%d", i), fmt.Sprintf("clean%d", i)
		key := "fixture.heading@" + version
		value, err := compiler.Invoke(ctx, key, ex.Input, al.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		output, err := compiler.Invoke(ctx, "text.trim@1.0.0", al.Inputs{"text": value}, al.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		tr := ReferenceTrace{ID: ex.ID, Family: ex.Family, Steps: []ReferenceStep{
			{ID: first, Use: key, Bindings: map[string]string{"page": "inputs.page"}},
			{ID: second, Use: "text.trim@1.0.0", Bindings: map[string]string{"text": "steps." + first}}},
			Outputs: map[string]string{"title": "steps." + second}}
		outcome := "failed"
		if output == ex.Expected["title"] {
			outcome = "succeeded"
			traces = append(traces, tr)
			sources = append(sources, ex)
		}
		obs = append(obs, ReferenceObservation{Outcome: outcome, Trace: tr})
	}
	work, err := BuildReferenceWorklist(ctx, s, c, obs, ReferenceWorklistOptions{MinCases: 3, MinFamilies: 3, MaxResults: 1})
	if err != nil || len(work) != 1 || work[0].CaseCount != 3 || work[0].Status != "review_only" {
		t.Fatal(work, err)
	}
	check := repairHTMLCase("check-"+version, "<h1> "+version+" </h1>", version)
	raw, pin, err := FreezeReferenceDraftWithSourceCases(ctx, s, c, traces, sources, []Scenario{check})
	if err != nil {
		t.Fatal(err)
	}
	f, err := OpenReferenceDraft(s, raw, pin)
	if err != nil || f.wire.PlanHash != work[0].PlanHash {
		t.Fatal(err)
	}
	return raw, pin
}

func TestReferenceRepairHTML(t *testing.T) {
	ctx := t.Context()
	s, c, calls := repairHTMLFixture(t)
	parent, parentPin := freezeHTMLReference(t, s, c, "1.0.0")
	regression := []Scenario{
		repairHTMLCase("original", "<h1> Normal </h1>", "Normal"),
		repairHTMLCase("changed", `<h2>Menu</h2><h2 data-role="title"> Counterexample </h2>`, "Counterexample"),
	}
	b, pin, err := RecordReferenceBreak(ctx, s, parent, parentPin, regression)
	if err != nil || b.Status != "pause_requested" || b.Parent.Failed != 1 || b.Parent.Correct != 1 || !slices.Equal(b.Counterexamples, []int{1}) {
		t.Fatal(b, err)
	}
	raw, err := json.Marshal(b)
	if err != nil || bytes.Contains(raw, []byte("Counterexample")) || bytes.Contains(raw, []byte("changed")) || bytes.Contains(raw, []byte("Normal")) {
		t.Fatal(string(raw), err)
	}
	var restored ReferenceBreak
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	candidate, candidatePin := freezeHTMLReference(t, s, c, "2.0.0")
	calls.Store(0)
	review, err := OpenReferenceRepair(ctx, s, parent, candidate, candidatePin, restored, pin, regression)
	if err != nil || calls.Load() != 4 {
		t.Fatal(err, calls.Load())
	}
	// No independent cases are constructed until both plans have been pinned,
	// reopened and compared on the counterexample and original layout.
	fresh := []Scenario{
		repairHTMLCase("separate", `<article><h2 data-role="title">  Solar </h2></article>`, "Solar"),
		repairHTMLCase("independent", "<section><h1>Lunar</h1></section>", "Lunar"),
	}
	out, err := review.Verify(ctx, fresh)
	if err != nil || calls.Load() != 8 || out.Regression.Improvements != 1 || out.Regression.Candidate.Correct != 2 || out.Fresh.Improvements != 1 ||
		out.Fresh.Candidate.Correct != 2 || out.Fresh.Candidate.Status != "draft" || out.Regression.Candidate.PlanHash != out.Fresh.Candidate.PlanHash ||
		out.Fresh.Incumbent.PlanHash != b.Parent.PlanHash || out.Fresh.Candidate.PlanHash == b.Parent.PlanHash {
		t.Fatal(out, err, calls.Load())
	}

	// Changing the labels of a reused input cannot make it independent.
	for _, previous := range []Scenario{regression[0], regression[1],
		repairHTMLCase("sample-1.0.0-0", "<h1>  sample-1.0.0-0  </h1>", ""),
		repairHTMLCase("sample-2.0.0-1", "<h1>  sample-2.0.0-1  </h1>", ""),
		repairHTMLCase("check-1.0.0", "<h1> 1.0.0 </h1>", ""),
		repairHTMLCase("check-2.0.0", "<h1> 2.0.0 </h1>", ""),
	} {
		for i := range 3 {
			reused := fresh[1]
			switch i {
			case 0:
				reused.ID = previous.ID
			case 1:
				reused.Family = previous.Family
			case 2:
				reused.Input = previous.Input
			}
			calls.Store(0)
			if got, e := review.Verify(ctx, []Scenario{fresh[0], reused}); !al.Is(e, al.Conflict) || got != (SplitDraftComparison{}) || calls.Load() != 0 {
				t.Fatal(i, got, e, calls.Load())
			}
		}
	}
	fresh[0].Expected = al.Inputs{"title": "wrong"}
	if out, e := review.Verify(ctx, fresh); !al.Is(e, al.Invalid) || out != (SplitDraftComparison{}) {
		t.Fatal(out, e)
	}
}

func TestReferenceRepairRejectsChangedEvidence(t *testing.T) {
	ctx := t.Context()
	s, c, calls := repairHTMLFixture(t)
	parent, parentPin := freezeHTMLReference(t, s, c, "1.0.0")
	known := repairHTMLCase("change", `<h2 data-role="title">Orange</h2>`, "Orange")
	b, pin, err := RecordReferenceBreak(ctx, s, parent, parentPin, []Scenario{known})
	if err != nil {
		t.Fatal(err)
	}
	candidate, candidatePin := freezeHTMLReference(t, s, c, "2.0.0")
	otherC := c
	otherC.Allow = append(slices.Clone(c.Allow), "text.rune_count@1.0.0")
	other, otherPin := freezeHTMLReference(t, s, otherC, "2.0.0")
	calls.Store(0)
	for _, tc := range []struct {
		raw    []byte
		digest string
	}{{candidate, parentPin}, {parent, parentPin}, {other, otherPin}} {
		if r, e := OpenReferenceRepair(ctx, s, parent, tc.raw, tc.digest, b, pin, []Scenario{known}); !al.Is(e, al.Conflict) || r != nil || calls.Load() != 0 {
			t.Fatal(e)
		}
	}
	for i := range 6 {
		row, record := known, b
		switch i {
		case 0:
			row.Expected = al.Inputs{"title": "another"}
		case 1:
			row.MaxSteps++
		case 2:
			row.ID = "other"
		case 3:
			row.Family = "other"
		case 4:
			row.Input = al.Inputs{"page": "<h1>different</h1>"}
		case 5:
			record.Counterexamples = []int{9}
		}
		if r, e := OpenReferenceRepair(ctx, s, parent, candidate, candidatePin, record, pin, []Scenario{row}); !al.Is(e, al.Conflict) || r != nil || calls.Load() != 0 {
			t.Fatal(i, e, calls.Load())
		}
	}
	for _, tc := range []struct {
		ex   Scenario
		code al.Code
	}{
		{repairHTMLCase("ok", "<h1>OK</h1>", "OK"), al.Invalid},
		{repairHTMLCase("denied", "denied", ""), al.Denied},
		{repairHTMLCase("unknown", "<h1>  sample-1.0.0-0  </h1>", ""), al.Conflict},
	} {
		if out, d, e := RecordReferenceBreak(ctx, s, parent, parentPin, []Scenario{tc.ex}); !al.Is(e, tc.code) || d != "" || out.Status != "" {
			t.Fatal(out, d, e)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, e := RecordReferenceBreak(canceled, s, parent, parentPin, []Scenario{known}); !al.Is(e, al.Canceled) {
		t.Fatal(e)
	}
	unfixed := repairHTMLCase("missing", "<p>Unrecognized</p>", "Unrecognized")
	broken, d, e := RecordReferenceBreak(ctx, s, parent, parentPin, []Scenario{unfixed})
	if e != nil {
		t.Fatal(e)
	}
	if r, e := OpenReferenceRepair(ctx, s, parent, candidate, candidatePin, broken, d, []Scenario{unfixed}); !al.Is(e, al.Invalid) || r != nil {
		t.Fatal(e)
	}
}
