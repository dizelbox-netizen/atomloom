package trades

import (
	"reflect"
	"testing"
	"time"
)

func contextAdmissionFixture(t *testing.T) Trade {
	t.Helper()
	at := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	d, err := SealEntryDecision(EntryDecision{At: at, Ticker: "SBER", Buy: true, ReferencePrice: 100, Ind: []float64{.5}})
	if err != nil {
		t.Fatal(err)
	}
	return syntheticOutcomeCash(Trade{ID: "fixture", Ticker: "SBER", Qty: 10, EntryPrice: 100, ExitPrice: 99,
		EntryTime: at.Add(time.Second).Format(time.RFC3339Nano), ExitTime: at.Add(time.Hour).Format(time.RFC3339Nano),
		PnL: -11, PnLPct: -1.1, Commission: 1, CommissionSource: "broker", ContextSource: "snapshot", Ind: []float64{.5}, EntryDecision: d})
}

func TestContextAdmissionRequiresConsistentOriginalDecision(t *testing.T) {
	cases := []struct {
		name, reason string
		mutate       func(*Trade)
	}{
		{"original", "", func(*Trade) {}},
		{"standalone", "missing_entry_decision", func(tr *Trade) { tr.EntryDecision = nil }},
		{"empty source", "missing_entry_snapshot", func(tr *Trade) { tr.ContextSource = "" }},
		{"replay", "missing_entry_snapshot", func(tr *Trade) { tr.ContextSource = "raw-replay" }},
		{"mixed", "invalid_entry_decision", func(tr *Trade) { tr.EntryDecisionIssue = "multiple_entry_decisions" }},
		{"damage", "invalid_entry_decision", func(tr *Trade) { tr.EntryDecision.ID = "broken" }},
		{"features", "invalid_entry_decision", func(tr *Trade) { tr.Ind[0] = -.5 }},
		{"identity", "invalid_entry_decision", func(tr *Trade) { tr.Ticker = "GAZP" }},
		{"direction", "invalid_entry_decision", func(tr *Trade) { tr.IsShort = true }},
		{"time", "invalid_entry_decision", func(tr *Trade) { tr.EntryTime = "2026-09-01T09:59:59Z" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := contextAdmissionFixture(t)
			tc.mutate(&tr)
			if got := ContextLearningExclusion(tr); got != tc.reason {
				t.Fatalf("got %q want %q", got, tc.reason)
			}
		})
	}
}

func TestContextAdmissionMissingProofDoesNotEraseFinancialLoss(t *testing.T) {
	tr := contextAdmissionFixture(t)
	tr.EntryDecision = nil
	exit, _ := time.Parse(time.RFC3339Nano, tr.ExitTime)
	list, report := PrepareLearningOutcomes([]Trade{tr}, exit)
	if len(list) != 1 || list[0].PnL != -11 || report.Accepted != 1 || ContextLearningExclusion(list[0]) != "missing_entry_decision" {
		t.Fatal("financial and contextual admission were conflated")
	}
}

func TestContextAdmissionAccountsForEveryInputWithoutMutation(t *testing.T) {
	a := contextAdmissionFixture(t)
	b, c := CopyTrade(a), CopyTrade(a)
	b.EntryDecision = nil
	c.ContextSource, c.EntryDecision = "raw-replay", nil
	list := []Trade{a, b, c}
	before := []Trade{CopyTrade(a), CopyTrade(b), CopyTrade(c)}
	r := AssessEntryContexts(list)
	if r.PolicyVersion != ContextLearningPolicyVersion || r.InputRecords != 3 || r.Accepted != 1 || r.Excluded["missing_entry_decision"] != 1 || r.Excluded["missing_entry_snapshot"] != 1 || !reflect.DeepEqual(list, before) {
		t.Fatalf("incomplete report or changed source: %+v", r)
	}
}
