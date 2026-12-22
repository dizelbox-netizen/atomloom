package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/lab"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestCompareDraftsCLIDetails(t *testing.T) {
	p := "../../examples/draft-comparison"
	files := []string{filepath.Join(p, "contract.json"), filepath.Join(p, "incumbent.json"),
		filepath.Join(p, "candidate.json"), filepath.Join(p, "cases.json")}
	s := std.Registry().Snapshot()
	got, err := compareDraftsCommand(t.Context(), s, append([]string{"compare-drafts", "--details"}, files...))
	detail, ok := got.(lab.DetailedDraftComparison)
	if err != nil || !ok || len(detail.Differences) != 4 {
		t.Fatalf("bad detail result %#v %v", got, err)
	}
	for i, row := range detail.Differences {
		if row.CaseIndex != i {
			t.Fatalf("case indexes not zero-based: %#v", detail.Differences)
		}
	}
	if v := detail.Differences[0].IncumbentWrongOutputs; len(v) != 1 || v[0] != "adjusted" {
		t.Fatalf("unexpected field names: %#v", v)
	}
	if detail.Differences[3].Incumbent != "correct" || detail.Differences[3].Candidate != "failed" {
		t.Fatalf("expected exact-max result to separate failed and correct: %#v", detail.Differences[3])
	}
	b, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"increase-required", "exact-max", "quantity", "9223372036854775807", "\"expected\""} {
		if strings.Contains(string(b), forbidden) {
			t.Fatalf("detail includes forbidden data: %s", forbidden)
		}
	}
	plain, err := compareDraftsCommand(t.Context(), s, append([]string{"compare-drafts"}, files...))
	if err != nil || plain != detail.Comparison {
		t.Fatalf("aggregate contract changed: %#v %v", plain, err)
	}
}

func TestCompareDraftsCLIRejectsIncompatibleModeBeforeRead(t *testing.T) {
	s := std.Registry().Snapshot()
	for _, rest := range [][]string{
		{"--measure", "--details", "not-found", "candidate", "cases"},
		{"--details", "--details", "not-found", "candidate", "cases"},
		{"not-found", "incumbent", "candidate", "--details"},
		{"--details", "--measure", "not-found", "incumbent", "candidate", "cases"},
	} {
		got, err := compareDraftsCommand(t.Context(), s, append([]string{"compare-drafts"}, rest...))
		if got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("must reject flags before trying missing files: %#v %v", got, err)
		}
	}
}
