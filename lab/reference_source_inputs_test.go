package lab

import (
	"bytes"
	"context"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestFrozenReferenceSourceInputs(t *testing.T) {
	ctx := context.Background()
	snapshot := std.Registry().Snapshot()
	c, traces, checks := referenceDraftTestFixture()
	sources := make([]Scenario, len(traces))
	for i, tr := range traces {
		title := " private-value-" + string(rune('A'+i)) + " "
		sources[i] = Scenario{ID: tr.ID, Family: tr.Family, Input: al.Inputs{"title": title}, Expected: al.Inputs{"normalized": "unused", "count": int64(0)}}
	}
	raw, pin, err := FreezeReferenceDraftWithSourceCases(ctx, snapshot, c, traces, sources, checks)
	if err != nil || !bytes.Contains(raw, []byte(`"schema":2`)) || bytes.Contains(raw, []byte("private-value")) || bytes.Contains(raw, []byte("unused")) {
		t.Fatal(err)
	}
	reversed := slices.Clone(sources)
	slices.Reverse(reversed)
	same, pin2, err := FreezeReferenceDraftWithSourceCases(ctx, snapshot, c, traces, reversed, checks)
	if err != nil || !bytes.Equal(raw, same) || pin != pin2 {
		t.Fatal(err)
	}
	f, err := OpenReferenceDraft(snapshot, raw, pin)
	if err != nil {
		t.Fatal(err)
	}
	fresh := Scenario{ID: "fresh-new", Family: "fresh-family", Input: al.Inputs{"title": " valid "}, Expected: al.Inputs{"normalized": "valid", "count": int64(5)}}
	copyCase := fresh
	copyCase.Input = sources[0].Input
	if got, e := f.Verify(ctx, []Scenario{copyCase}); !al.Is(e, al.Conflict) || got != (DraftReport{}) {
		t.Fatal(got, e)
	}
	if got, e := f.Verify(ctx, []Scenario{fresh}); e != nil || got.Cases != 1 {
		t.Fatal(got, e)
	}
	sourceLen := len(sources)
	for _, tc := range []struct {
		sources []Scenario
		code    al.Code
	}{
		{nil, al.Invalid}, {sources[:sourceLen-1], al.Invalid},
		{append(slices.Clone(sources), sources[0]), al.Invalid},
	} {
		a, p, e := FreezeReferenceDraftWithSourceCases(ctx, snapshot, c, traces, tc.sources, checks)
		if a != nil || p != "" || !al.Is(e, tc.code) {
			t.Fatal(e)
		}
	}
	adjacent := slices.Clone(sources)
	adjacent[0].Input = checks[0].Input
	if _, _, e := FreezeReferenceDraftWithSourceCases(ctx, snapshot, c, traces, adjacent, checks); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	adjacent = slices.Clone(sources)
	adjacent[0].Input = adjacent[1].Input
	if _, _, e := FreezeReferenceDraftWithSourceCases(ctx, snapshot, c, traces, adjacent, checks); !al.Is(e, al.Conflict) {
		t.Fatal(e)
	}
	adjacent = slices.Clone(sources)
	adjacent[0].Family = "mismatch"
	if _, _, e := FreezeReferenceDraftWithSourceCases(ctx, snapshot, c, traces, adjacent, checks); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	downgraded := bytes.Replace(raw, []byte(`"schema":2`), []byte(`"schema":1`), 1)
	if _, e := OpenReferenceDraft(snapshot, downgraded, chainDigest(downgraded)); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	old, oldPin, e := FreezeReferenceDraft(ctx, snapshot, c, traces, checks)
	if e != nil || bytes.Contains(old, []byte("source_inputs")) {
		t.Fatal(e)
	}
	if oldFrozen, e := OpenReferenceDraft(snapshot, old, oldPin); e != nil || oldFrozen == nil {
		t.Fatal(e)
	}
}
