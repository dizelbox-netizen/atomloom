package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestResearchReleaseRejectsAllForecastSourcesBeforeBroker(t *testing.T) {
	for _, source := range []string{strategy.AIStrategyName, strategy.AIProgName, strategy.AI2StrategyName, strategy.AI2ProgName} {
		t.Run(source, func(t *testing.T) {
			b := validSnapshotBroker()
			e := recoveryEngine(t, "", b, nil)
			a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, Strategy: source}, time.Now())
			if err := e.place(context.Background(), a, nil); err == nil || !strings.Contains(err.Error(), "independent full-profile release") || b.buys+b.sells != 0 {
				t.Fatal("research forecast reached broker without full profile release", err)
			}
		})
	}
}

func TestResearchReleaseCompositeCannotHideForecastContribution(t *testing.T) {
	b := validSnapshotBroker()
	e := recoveryEngine(t, "", b, nil)
	for i := strategy.NStrategies - 4; i < strategy.NStrategies; i++ {
		values := make([]float64, strategy.NStrategies)
		values[i] = .1
		for _, a := range []Action{{Strats: values}, {EntryDecision: &trades.EntryDecision{Strats: values}}} {
			if err := e.checkEntryRelease(time.Now(), a); err == nil {
				t.Fatal("composite vector hid research model contribution", i)
			}
		}
	}
	if err := e.checkEntryRelease(time.Now(), Action{AIDriven: true}); err == nil {
		t.Fatal("AI flag without a named strategy bypassed release")
	}
}

func TestResearchReleasePreservesLongExitAndInheritedShortCover(t *testing.T) {
	for _, held := range []int{10, -10} {
		e, b, _ := exitPreflightFixture(t)
		e.ledger["A"].qty, b.positions[0].Qty = held, held
		a := Action{Ticker: "A", Shares: 5, Price: 100, Strategy: strategy.AI2ProgName, AIDriven: true}
		if held < 0 {
			a.IsBuy, a.Cover = true, true
		}
		if err := e.place(context.Background(), a, nil); err != nil || b.buys+b.sells != 1 {
			t.Fatal("release gate suppressed an independently bounded reduction", err)
		}
	}
}

func TestResearchReleasePreparationMatchesSubmissionHold(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	q := clientFreshnessQuote(time.Now())
	q.Strategy = strategy.AIProgName
	out := prepList([]Quote{q}, 10000, e, time.Now())
	if len(out) != 1 || out[0].Ready || out[0].EnterOK || out[0].BuyBudget != 0 || len(out[0].Gates) != 1 || out[0].Gates[0].Name != "independent_release" {
		t.Fatal("preparation advertised a research forecast as executable", out)
	}
}
