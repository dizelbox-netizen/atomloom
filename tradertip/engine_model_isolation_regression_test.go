package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/model"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func experienceIsolationTrades(t *testing.T, win bool) []trades.Trade {
	t.Helper()
	out := make([]trades.Trade, 12)
	for i := range out {
		tr := trades.Trade{ID: fmt.Sprintf("isolation-%t-%d", win, i), Ticker: "SBER", Qty: 100,
			EntryTime: "2026-09-03T10:00:00+03:00", ExitTime: "2026-09-03T12:00:00+03:00",
			EntryPrice: 100, ExitPrice: 101, PnL: 100, PnLPct: 1, Win: true,
			ContextSource: "snapshot", CommissionSource: "broker", Ind: fillVec(.5),
			EntryStrats: make([]float64, strategy.NStrategies), Regime: "тренд"}
		if !win {
			tr.ExitPrice, tr.PnL, tr.PnLPct, tr.Win = 99, -100, -1, false
		}
		out[i] = syntheticRecordedTradeDecision(t, tr)
	}
	return out
}

func experienceIsolationQuote() Quote {
	return Quote{Ticker: "SBER", Price: 100, Raw: strategy.Buy, Score: .4,
		Indicators: fillVec(.5), Strats: make([]float64, strategy.NStrategies), Regime: "тренд"}
}

func TestExperienceIsolationRegressionExternalRebuild(t *testing.T) {
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	e.SetModel(an)
	at := time.Date(2026, 9, 3, 13, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	before := []Quote{experienceIsolationQuote()}
	e.applyModelToQuotes(before, at)
	an.Rebuild(experienceIsolationTrades(t, false))
	after := []Quote{experienceIsolationQuote()}
	e.applyModelToQuotes(after, at)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("research rebuild changed the installed inference version")
	}
}

func TestExperienceIsolationRegressionGetterRebuild(t *testing.T) {
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e := NewEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	e.SetModel(an)
	at := time.Date(2026, 9, 3, 13, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	before := []Quote{experienceIsolationQuote()}
	e.applyModelToQuotes(before, at)
	e.Model().Rebuild(experienceIsolationTrades(t, false))
	after := []Quote{experienceIsolationQuote()}
	e.applyModelToQuotes(after, at)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("UI getter exposed mutable inference state")
	}
}

func TestExperienceIsolationRegressionBrokerHold(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	if err := e.checkEntryRelease(time.Now(), Action{Ticker: "A", IsBuy: true}); err == nil || !strings.Contains(err.Error(), "independent full-profile release") {
		t.Fatal("a configured experience model bypassed independent release", err)
	}
}

func TestExperienceIsolationRegressionDetachHold(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	e.SetModel(nil)
	if err := e.checkEntryRelease(time.Now(), Action{Ticker: "A", IsBuy: true}); err == nil {
		t.Fatal("detaching a research model silently authorized new entries")
	}
}

func TestExperienceIsolationRegressionFillDoesNotTrain(t *testing.T) {
	store, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, "", &fakeBroker{}, store)
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	tr := experienceIsolationTrades(t, true)[0]
	entry, _ := time.Parse(time.RFC3339, tr.EntryTime)
	exit, _ := time.Parse(time.RFC3339, tr.ExitTime)
	e.fillMu.Lock()
	e.fixtureNativeFill("SBER", true, tr.Qty, tr.EntryPrice, 0, "entry", tr.EntryDecision.Strategy, tr.EntryStrats, entry, true, tr.EntryDecision)
	e.fixtureNativeFill("SBER", false, tr.Qty, tr.ExitPrice, 0, "exit", "", nil, exit, true, nil)
	e.fillMu.Unlock()
	all, err := store.All()
	if err != nil || len(all) != 1 {
		t.Fatal("financial outcome missing", err)
	}
	if n := an.Info(nil).Trades; n != 0 {
		t.Fatal("execution path synchronously trained the researcher", n)
	}
	check, _ := model.NewAnalyzer("")
	check.Rebuild(all)
	if check.Info(nil).Trades != 1 {
		t.Fatal("test outcome did not satisfy research admission")
	}
}
