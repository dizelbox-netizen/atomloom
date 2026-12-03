package trades

import (
	"testing"
	"time"
)

func outcomePolicyNativeFixture(t *testing.T, at time.Time) Trade {
	t.Helper()
	tr := learningFixture("native", at)
	tr.CashFlow = NewLifecycleCash(tr.Ticker, false, 0, 0)
	entry, _ := time.Parse(time.RFC3339Nano, tr.EntryTime)
	for i, e := range []LifecycleCashEvent{cashTestEvent(true, 10, 100, .5, entry), cashTestEvent(false, 10, 110, .5, at)} {
		e.OrderID = []string{"declared-entry", "declared-exit"}[i]
		e.RequestedShares, e.CumulativeShares, e.CumulativeNotional = e.Shares, e.Shares, float64(e.Shares)*e.Price
		if err := tr.CashFlow.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	tr.PnLPctBasis = LifecycleNotionalReturn
	return tr
}

// Existing AR1 APIs only: these tests also execute on the retained pre-fix code.
func TestOutcomePolicyLegacyMetadataCannotTrain(t *testing.T) {
	at := time.Now().Add(-time.Minute)
	tr := outcomePolicyNativeFixture(t, at)
	if reason := LearningOutcomeExclusion(tr, at); reason != "" {
		t.Fatal("invalid native positive control", reason)
	}
	tr.CashFlow, tr.PnLPctBasis = nil, ""
	if reason := LearningOutcomeExclusion(tr, at); reason == "" {
		t.Fatal("legacy metadata without executions entered current learning")
	}
}

func TestOutcomePolicyFutureConflictCannotRewritePastAdmission(t *testing.T) {
	at := time.Now().Add(-time.Minute)
	tr := outcomePolicyNativeFixture(t, at)
	future := CopyTrade(tr)
	future.PnL++
	future.ExitTime = at.Add(time.Hour).Format(time.RFC3339Nano)
	rows, report := PrepareLearningOutcomes([]Trade{tr, future}, at)
	if len(rows) != 1 || rows[0].PnL != 99 || report.Excluded["outcome_not_available"] != 1 || report.Excluded["conflicting_identity"] != 0 {
		t.Fatal("future label changed past identity group", rows, report)
	}
}

func TestOutcomePolicyOneExecutionCannotBecomeIndependentTrades(t *testing.T) {
	at := time.Now().Add(-time.Minute)
	first := outcomePolicyNativeFixture(t, at)
	second := CopyTrade(first)
	second.ID = "renamed-copy"
	rows, report := PrepareLearningOutcomes([]Trade{first, second}, at)
	if len(rows) != 0 || report.Excluded["conflicting_execution_source"] != 2 {
		t.Fatal("one execution counted as independent outcomes", report)
	}
}

func TestOutcomePolicyLegacyReproductionDoesNotChangeCurrentAdmission(t *testing.T) {
	at := time.Now().Add(-time.Minute)
	tr := outcomePolicyNativeFixture(t, at)
	tr.CashFlow, tr.PnLPctBasis = nil, ""
	old, report := PrepareLearningOutcomesVersion([]Trade{tr}, at, LegacyLearningPolicyVersion)
	current, currentReport := PrepareLearningOutcomes([]Trade{tr}, at)
	if len(old) != 1 || report.PolicyVersion != 1 || len(current) != 0 || currentReport.PolicyVersion != 2 {
		t.Fatal("legacy replay became current authority")
	}
	if reason := LearningOutcomeExclusionVersion(tr, at, 999); reason != "unsupported_outcome_policy" {
		t.Fatal("unknown policy admitted", reason)
	}
}

func TestOutcomePolicyTradeClockMustMatchCapturedExecution(t *testing.T) {
	at := time.Now().Add(-time.Minute)
	tr := outcomePolicyNativeFixture(t, at)
	first, _ := time.Parse(time.RFC3339Nano, tr.EntryTime)
	tr.EntryTime = first.Add(-time.Second).Format(time.RFC3339Nano)
	if got := LearningOutcomeExclusion(tr, at); got != "execution_time_mismatch" {
		t.Fatal("entry clock detached from captured source", got)
	}
}
