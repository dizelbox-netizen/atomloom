package main

import (
	"bytes"
	"os"
	"slices"
	"testing"
)

func TestStockGuard(t *testing.T) {
	ok, err := demonstrate(t.Context(), os.DirFS("."), false)
	if err != nil {
		t.Fatal(err)
	}
	s := ok.Search
	if s.Status != "review_only" || s.Winner == nil || len(s.Trials) != 8 || len(s.Winner.Edits) != 2 ||
		s.Incumbent.Traces[1].Status != "wrong_review" || s.Incumbent.Traces[2].Status != "missed_stop" {
		t.Fatal(s)
	}
	exact := 0
	for _, trial := range s.Trials {
		if len(trial.Counterexamples) == 0 {
			exact++
		}
	}
	if exact != 1 {
		t.Fatalf("got %d exact repairs", exact)
	}
	for _, edit := range s.Winner.Edits {
		if edit.Port != "condition" || edit.To != "steps.eligible" {
			t.Fatal(edit)
		}
	}
	v := ok.Verification
	if v.Status != "passed" || len(v.Receipt) == 0 || v.Candidate.Metrics.ProperReview != 3 || v.Candidate.Metrics.Correct != 1 ||
		v.Candidate.Metrics.Tools != 0 || v.Candidate.PlanHash != s.Winner.PlanHash {
		t.Fatal(v)
	}
	shift, err := demonstrate(t.Context(), os.DirFS("."), true)
	if err != nil {
		t.Fatal(err)
	}
	b := shift.Verification
	if !bytes.Equal(s.Document, shift.Search.Document) || s.ArtifactSHA256 == shift.Search.ArtifactSHA256 ||
		b.Status != "not_passed" || !slices.Equal(b.Counterexamples, []int{1}) || b.Receipt != nil ||
		b.Candidate.Traces[1].Status != "missed_stop" {
		t.Fatal(b)
	}
}
