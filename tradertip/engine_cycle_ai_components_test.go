package main

import (
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func TestCycleDecisionRecordsActualAIComponents(t *testing.T) {
	configured := map[string]bool{
		strategy.AIStrategyName: true, strategy.AIProgName: true, strategy.AI2StrategyName: true,
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: configured})
	provider := func(string) strategy.Result {
		t.Fatal("report preparation must never run a provider")
		return strategy.Result{}
	}
	set.SetAISignal(provider)
	set.SetAIProgSignal(provider)
	set.SetAI2Signal(provider)
	set.SetAI2ProgSignal(provider)
	quote := Quote{
		Ticker: "BSPB", Price: 100,
		StratsMap:   map[string]float64{strategy.AIStrategyName: 0.4, strategy.AIProgName: 0},
		StratsFired: map[string]bool{strategy.AIStrategyName: false},
		ProviderIssues: []strategy.ProviderIssue{{
			Source: strategy.AIProgName, Code: "provider_source_unavailable", Detail: "источник прогноза недоступен",
		}},
	}
	at := time.Now()
	builder := newCycleDecisionBuilder([]Quote{quote}, at, set.ActiveProviderNames()...)
	quote.StratsMap[strategy.AIStrategyName] = 0.8
	items := builder.complete(at).Symbols[0].AIComponents
	want := []struct {
		name, status string
		signal       strategy.Signal
		issue        string
	}{
		{strategy.AIStrategyName, "evaluated", strategy.Hold, ""},
		{strategy.AIProgName, "unavailable", "", "источник прогноза недоступен"},
		{strategy.AI2StrategyName, "not_evaluated", "", ""},
		{strategy.AI2ProgName, "not_configured", "", ""},
	}
	if len(items) != len(want) {
		t.Fatalf("expected four components: %+v", items)
	}
	for i, row := range items {
		if row.Name != want[i].name || row.Status != want[i].status || row.Signal != want[i].signal ||
			row.Issue != want[i].issue || (row.Score != nil) != (i == 0) {
			t.Fatalf("wrong component at %d: %+v", i, row)
		}
	}
	if *items[0].Score != 0.4 {
		t.Fatal("report aliased mutable scores")
	}
	quote.StratsFired[strategy.AIStrategyName] = true
	if row := newCycleDecisionBuilder([]Quote{quote}, at).complete(at).Symbols[0].AIComponents[0]; row.Signal != strategy.Buy {
		t.Fatalf("actual provider signal not retained: %+v", row)
	}
	if row := newCycleDecisionBuilder([]Quote{quote, quote}, at).complete(at).Symbols[0]; row.AIComponents != nil {
		t.Fatalf("ambiguous observations cannot be attributed: %+v", row.AIComponents)
	}
}
