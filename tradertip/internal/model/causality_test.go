package model

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestEntryVectorCannotReadOverlappingTradeOutcome(t *testing.T) {
	a, _ := NewAnalyzer("")
	f := Features{Ticker: "SBER", Ind: indVector(0.2)}
	entry := a.vec(f)
	// This position was open at the target entry. Its eventual result must not
	// appear when the same saved entry features are encoded at target close.
	a.stats.Learn(trades.Trade{Ticker: "SBER", PnL: 100, PnLPct: 5,
		EntryTime: "2026-09-01T10:00:00+03:00", ExitTime: "2026-09-01T15:00:00+03:00"})
	if atClose := a.vecUnlocked(f); atClose != entry {
		t.Fatalf("entry features changed after another position closed: EV %v -> %v, WR %v -> %v",
			entry[idxGlobalEV], atClose[idxGlobalEV], entry[idxWinRate], atClose[idxWinRate])
	}
}

func TestOnlineLearningUsesThePersistedEntryVector(t *testing.T) {
	a, _ := NewAnalyzer("")
	first := mkWin("SBER")
	first.EntryTime, first.ExitTime = "2026-09-03T10:00:00+03:00", "2026-09-03T15:00:00+03:00"
	target := mkLoss("SBER")
	target.EntryTime, target.ExitTime = "2026-09-03T11:00:00+03:00", "2026-09-03T16:00:00+03:00"
	first, target = syntheticModelDecision(first), syntheticModelDecision(target)
	// Capture target features while first is still open, then learn both closes.
	entryVector := refVec(FeaturesFromTrade(target))
	a.Learn(first, FeaturesFromTrade(first))
	reference := *a.net
	reference.trainOne(entryVector, outcomeLabel(target.PnLPct), learnRate)
	a.Learn(target, FeaturesFromTrade(target))
	if *a.net != reference || a.nTr != 2 {
		t.Fatal("online update did not use the saved entry vector")
	}
}

func TestRebuildOverlappingTradesUsesOnlyEntrySnapshots(t *testing.T) {
	long := mkWin("SBER")
	long.EntryTime, long.ExitTime = "2026-09-03T10:00:00+03:00", "2026-09-03T16:00:00+03:00"
	short := mkLoss("SBER")
	short.EntryTime, short.ExitTime = "2026-09-03T11:00:00+03:00", "2026-09-03T12:00:00+03:00"
	long, short = syntheticModelDecision(long), syntheticModelDecision(short)
	want := newMLP()
	for epoch := 0; epoch < rebuildEpochs; epoch++ {
		for _, tr := range []trades.Trade{short, long} {
			want.trainOne(refVec(FeaturesFromTrade(tr)), outcomeLabel(tr.PnLPct), learnRate)
		}
	}
	a, _ := NewAnalyzer("")
	a.Rebuild([]trades.Trade{long, short})
	if *a.net != *want {
		t.Fatal("rebuild used mutable outcome aggregates or the wrong label order")
	}
	before := a.Info(nil).Training.DatasetSHA256
	a.Rebuild([]trades.Trade{short, long})
	if *a.net != *want || before != a.Info(nil).Training.DatasetSHA256 {
		t.Fatal("permuting input changed dataset identity or fitted weights")
	}
}

func TestTrainingEligibilityIsSharedByBatchAndOnline(t *testing.T) {
	cases := []struct {
		name, reason string
		change       func(*trades.Trade)
	}{
		{"dispute", "accounting_issue", func(tr *trades.Trade) { tr.AccountingIssue = "unknown fill" }},
		{"missing ID", "missing_identity", func(tr *trades.Trade) { tr.ID = "" }},
		{"legacy context", "missing_entry_snapshot", func(tr *trades.Trade) { tr.ContextSource = "" }},
		{"reconstructed context", "missing_entry_snapshot", func(tr *trades.Trade) { tr.ContextSource = "raw-replay" }},
		{"missing entry", "invalid_time", func(tr *trades.Trade) { tr.EntryTime = "" }},
		{"missing exit", "invalid_time", func(tr *trades.Trade) { tr.ExitTime = "" }},
		{"exit before entry", "invalid_time", func(tr *trades.Trade) { tr.ExitTime = "2026-09-01T10:00:00Z" }},
		{"future exit", "outcome_not_available", func(tr *trades.Trade) { tr.ExitTime = "2999-01-01T00:00:00Z" }},
		{"nan label", "invalid_outcome", func(tr *trades.Trade) { tr.PnLPct = math.NaN() }},
		{"inconsistent signs", "invalid_outcome", func(tr *trades.Trade) { tr.PnLPct = -1 }},
		{"missing indicators", "incomplete_features", func(tr *trades.Trade) { tr.Ind = nil }},
		{"old strategy vector", "incomplete_features", func(tr *trades.Trade) { tr.EntryStrats = []float64{1} }},
		{"nan indicator", "invalid_features", func(tr *trades.Trade) { tr.Ind[0] = math.NaN() }},
		{"infinite filter", "invalid_features", func(tr *trades.Trade) { tr.EntryRvol = math.Inf(1) }},
		{"nan nonfeature", "invalid_outcome", func(tr *trades.Trade) { tr.RMultiple = math.NaN() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := mkWin("SBER")
			tc.change(&tr)
			for _, batch := range []bool{false, true} {
				a, _ := NewAnalyzer("")
				before := *a.net
				if batch {
					a.Rebuild([]trades.Trade{tr})
				} else {
					a.Learn(tr, FeaturesFromTrade(tr))
				}
				info := a.Info(nil)
				if *a.net != before || info.Trades != 0 || info.Training.Excluded[tc.reason] != 1 || info.Training.InputRecords != 1 {
					t.Fatalf("batch=%v: invalid sample was not explained/excluded: %+v", batch, info)
				}
			}
		})
	}
}

func TestOnlineLearningRejectsChangedEntryFeaturesAndDuplicates(t *testing.T) {
	a, _ := NewAnalyzer("")
	tr := mkWin("SBER")
	f := FeaturesFromTrade(tr)
	f.Vol++
	a.Learn(tr, f)
	if a.nTr != 0 || a.Info(nil).Training.Excluded["entry_features_mismatch"] != 1 {
		t.Fatal("close-time feature override was accepted")
	}
	a.Learn(tr, FeaturesFromTrade(tr))
	before := *a.net
	a.Learn(tr, FeaturesFromTrade(tr))
	if a.nTr != 1 || *a.net != before || a.Info(nil).Training.Excluded["duplicate"] != 1 {
		t.Fatal("replayed close trained a second time")
	}
	tr.Ind[0] = -1
	if a.history[0].Ind[0] == -1 {
		t.Fatal("caller mutation changed retained training evidence")
	}
}

func TestConflictingTrainingIdentityIsQuarantinedAndHoldSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	a, _ := NewAnalyzer(path)
	tr := mkWin("SBER")
	a.Rebuild([]trades.Trade{tr})
	conflict := copyTrade(tr)
	conflict.PnL, conflict.PnLPct = -100, -1
	a.Learn(conflict, FeaturesFromTrade(conflict))
	b, _ := NewAnalyzer(path)
	if !b.Info(nil).NeedsRebuild || b.Bias(FeaturesFromTrade(tr)) != 0 || b.NetEdge(FeaturesFromTrade(tr)) != 0 {
		t.Fatal("conflicting identity did not hold recommendations across restart")
	}
	b.Rebuild([]trades.Trade{tr, conflict})
	if b.nTr != 0 || b.Info(nil).Training.Excluded["conflicting_identity"] != 2 {
		t.Fatal("one version of a conflicting record was arbitrarily trusted")
	}
}

func TestLegacyFeatureSchemaRequiresRebuildWithoutOverwritingSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	netData, _ := newMLP().marshal()
	legacy, _ := json.Marshal(map[string]any{"net": json.RawMessage(netData), "nTr": 100})
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	a, _ := NewAnalyzer(path)
	tr := mkWin("SBER")
	a.Learn(tr, FeaturesFromTrade(tr))
	if !a.Info(nil).NeedsRebuild || a.nTr != 0 || a.NetEdge(FeaturesFromTrade(tr)) != 0 {
		t.Fatal("unversioned weights were activated")
	}
	unchanged, _ := os.ReadFile(path)
	if string(legacy) != string(unchanged) {
		t.Fatal("constructor or rejected online update overwrote legacy checkpoint")
	}
	a.Rebuild([]trades.Trade{tr})
	b, _ := NewAnalyzer(path)
	if b.Info(nil).NeedsRebuild || b.nTr != 1 {
		t.Fatal("explicit rebuild did not migrate schema")
	}
}

func TestCheckpointRestoresRegimeHistoryAndDuplicateProtection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	a, _ := NewAnalyzer(path)
	tr := mkWin("SBER")
	a.Rebuild([]trades.Trade{tr})
	b, _ := NewAnalyzer(path)
	now := time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)
	if a.stats.RegimeBias("SBER", "тренд", now) != b.stats.RegimeBias("SBER", "тренд", now) || !reflect.DeepEqual(a.Info(nil).Training, b.Info(nil).Training) {
		t.Fatal("restart changed statistics or dataset provenance")
	}
	before := *b.net
	b.Learn(tr, FeaturesFromTrade(tr))
	if *b.net != before || b.nTr != 1 {
		t.Fatal("restart forgot an already learned trade")
	}
}

func TestModelCheckpointWriteFailureIsVisible(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "file-not-directory")
	if err := os.WriteFile(parent, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	a, _ := NewAnalyzer(filepath.Join(parent, "model.json"))
	a.Rebuild([]trades.Trade{mkWin("SBER")})
	if a.Info(nil).PersistenceError != "checkpoint_write_failed" {
		t.Fatal("save error silently lost")
	}
}

func TestFeaturesUseMoscowEntryWeekday(t *testing.T) {
	tr := mkWin("SBER")
	tr.EntryTime = "2026-09-06T22:00:00Z" // Sunday UTC, Monday in Moscow.
	tr.ExitTime = "2026-09-06T23:00:00Z"
	tr = syntheticModelDecision(tr)
	if FeaturesFromTrade(tr).Weekday != time.Monday {
		t.Fatal("weekday depends on timestamp serialization timezone")
	}
}

func TestNonfiniteInferenceIsNeutral(t *testing.T) {
	a, _ := NewAnalyzer("")
	var list []trades.Trade
	for i := 0; i < minNetTrades; i++ {
		tr := mkWin("SBER")
		tr.ID = fmt.Sprint(i)
		tr = syntheticOutcomeCash(tr)
		list = append(list, tr)
	}
	a.Rebuild(list)
	f := FeaturesFromTrade(list[0])
	f.Ind = []float64{math.NaN()}
	if a.NetEdge(f) != 0 || a.Bias(f) != 0 {
		t.Fatal("invalid observation produced a recommendation")
	}
}

func TestLeaveOneOutMatchesRecomputedMean(t *testing.T) {
	list := []trades.Trade{mkWin("SBER"), mkWin("SBER"), mkLoss("SBER")}
	var all stat
	for _, tr := range list {
		all.add(tr)
	}
	for i, tr := range list {
		var other stat
		for j, candidate := range list {
			if i != j {
				other.add(candidate)
			}
		}
		if got, want := all.evWithout(tr), other.evPct(); math.Abs(got-want) > 1e-12 {
			t.Fatalf("exclude %d: EV=%v, recomputed=%v", i, got, want)
		}
	}
}

func TestStatsWinIsStrictlyPositiveNetPnL(t *testing.T) {
	var s stat
	s.add(trades.Trade{PnL: 0, PnLPct: 0, Win: true})
	s.add(trades.Trade{PnL: -100, PnLPct: -1, Win: true})
	s.add(trades.Trade{PnL: 100, PnLPct: 1, Win: false})
	if s.Wins != 1 || s.winRate() != 1.0/3 {
		t.Fatalf("cached Win flag or breakeven inflated wins: %+v", s)
	}
}

func TestStatBiasUsesPercentagePointUnits(t *testing.T) {
	now := time.Date(2026, 9, 3, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	st := NewStats()
	for i := 0; i < 10; i++ {
		tr := mkWin("SBER")
		tr.PnLPct = 1 // one percentage point, not a fractional return of 1.0
		st.Learn(tr)
	}
	want := math.Tanh(1.0/2.0) * 0.5 // 2 percentage-point scale, N/(N+10)
	if got := st.Bias("SBER"); math.Abs(got-want) > 1e-12 {
		t.Fatalf("statistical bias treats percentage points as fractional returns: %v, want %v", got, want)
	}
	if got := st.RegimeBias("SBER", "тренд", now); math.Abs(got-want) > 1e-12 {
		t.Fatalf("regime bias uses incorrect units: %v, want %v", got, want)
	}
}
