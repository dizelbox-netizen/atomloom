package model

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"tradertip/internal/trades"
)

func TestOldTrainingPolicyCannotRestoreRecommendations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	a, _ := NewAnalyzer(path)
	a.Rebuild([]trades.Trade{mkWin("SBER")})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(data, &checkpoint); err != nil {
		t.Fatal(err)
	}
	delete(checkpoint, "trainingPolicyVersion")
	legacy, _ := json.Marshal(checkpoint)
	if err = os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	restored, _ := NewAnalyzer(path)
	if !restored.Info(nil).NeedsRebuild || restored.nTr != 0 || restored.Bias(Features{Ticker: "SBER"}) != 0 {
		t.Fatal("old admission policy restored live recommendations")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(legacy) {
		t.Fatal("legacy checkpoint was overwritten during inspection")
	}
	restored.Rebuild([]trades.Trade{mkWin("SBER")})
	current, _ := NewAnalyzer(path)
	if current.Info(nil).NeedsRebuild || current.nTr != 1 || current.Info(nil).TrainingPolicyVersion != trainingPolicyVersion {
		t.Fatal("current training policy did not round-trip")
	}
}

func TestLearningRejectsUnconfirmedCostsInBothPaths(t *testing.T) {
	for _, source := range []string{"", "estimated", "estimated_or_unknown", "unknown", "broker"} {
		for _, fee := range []float64{0, 2, -1, math.NaN()} {
			for _, batch := range []bool{false, true} {
				tr := mkWin("SBER")
				tr.CommissionSource, tr.Commission = source, fee
				if source == "broker" && fee >= 0 {
					tr.PnL, tr.PnLPct = 1000-fee, (1000-fee)/200
					tr = syntheticOutcomeCash(tr)
				}
				a, _ := NewAnalyzer("")
				before := *a.net
				if batch {
					a.Rebuild([]trades.Trade{tr})
				} else {
					a.Learn(tr, FeaturesFromTrade(tr))
				}
				want := 0
				if source == "broker" && fee >= 0 {
					want = 1
				}
				if a.nTr != want || (want == 0 && *a.net != before) {
					t.Fatalf("source=%q fee=%v batch=%v accepted=%d want=%d", source, fee, batch, a.nTr, want)
				}
				if want == 0 && source != "broker" && fee >= 0 && a.training.Excluded["unconfirmed_commission"] != 1 {
					t.Fatal("missing exclusion reason")
				}
			}
		}
	}
}
