package trades

import (
	"math"
	"testing"
	"time"
)

func learningFixture(id string, at time.Time) Trade {
	return syntheticOutcomeCash(Trade{ID: id, Ticker: "A", Qty: 10, EntryPrice: 100, ExitPrice: 110, EntryTime: at.Add(-time.Hour).Format(time.RFC3339Nano), ExitTime: at.Format(time.RFC3339Nano), PnL: 99, PnLPct: 9.9, Commission: 1, CommissionSource: "broker", Win: true})
}

func TestLearningOutcomeRejectsUncertainCostsIdentityAndFuture(t *testing.T) {
	now := time.Now()
	base := learningFixture("one", now.Add(-time.Minute))
	for _, kind := range []string{"accounting", "fees", "identity", "quantity", "nonfinite", "future", "time order"} {
		t.Run(kind, func(t *testing.T) {
			tr := base
			switch kind {
			case "accounting":
				tr.AccountingIssue = "disputed"
			case "fees":
				tr.CommissionSource = "estimated"
			case "identity":
				tr.ID = ""
			case "quantity":
				tr.Qty = 0
			case "nonfinite":
				tr.PnL = math.NaN()
			case "future":
				tr.ExitTime = now.Add(time.Hour).Format(time.RFC3339Nano)
			case "time order":
				tr.EntryTime = now.Format(time.RFC3339Nano)
			}
			if LearningOutcomeExclusion(tr, now) == "" {
				t.Fatal("unverified outcome admitted")
			}
		})
	}
	base.Commission = 0
	base.PnL, base.PnLPct = 100, 10
	base = syntheticOutcomeCash(base)
	if reason := LearningOutcomeExclusion(base, now); reason != "" {
		t.Fatalf("confirmed zero fee rejected: %s", reason)
	}
}

func TestLearningDatasetRejectsAllConflictingIDsAndIsReproducible(t *testing.T) {
	now := time.Now()
	a := learningFixture("a", now.Add(-2*time.Minute))
	b := learningFixture("b", now.Add(-time.Minute))
	other := a
	other.PnL = 50
	list, r := PrepareLearningOutcomes([]Trade{a, b, other, b}, now)
	if len(list) != 1 || list[0].ID != "b" || r.Excluded["conflicting_identity"] != 2 || r.Excluded["duplicate"] != 1 {
		t.Fatalf("identity admission: %+v %+v", list, r)
	}
	_, r1 := PrepareLearningOutcomes([]Trade{a, b}, now)
	_, r2 := PrepareLearningOutcomes([]Trade{b, a}, now)
	if r1.DatasetSHA256 != r2.DatasetSHA256 {
		t.Fatal("input order changed dataset version")
	}
}
