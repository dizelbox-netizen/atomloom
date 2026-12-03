package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type watchlistCycleSource struct {
	mu      sync.Mutex
	seen    map[string]bool
	missing string
}

func (s *watchlistCycleSource) Candles(ctx context.Context, ticker string, minutes int, from, until time.Time) ([]moex.Candle, error) {
	s.mu.Lock()
	s.seen[ticker] = true
	s.mu.Unlock()
	if ticker == s.missing {
		return nil, fmt.Errorf("unavailable fixture")
	}
	return (workflowTestSource{}).Candles(ctx, ticker, minutes, from, until)
}

func TestAutomaticCycleScansConfiguredWatchlistWithOneMissingInstrument(t *testing.T) {
	stocks, err := loadStocks("config.json")
	if err != nil || len(stocks) < 2 {
		t.Fatalf("cannot test multi-instrument universe: %v", err)
	}
	source := &watchlistCycleSource{seen: make(map[string]bool), missing: stocks[0].Ticker}
	br := &workflowTestBroker{cash: 10000}
	engine := newExecutionTestEngine(EngineConfig{}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	engine.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	engine.Cycle(context.Background(), source, mandatoryChoiceIndicator{strategy.Hold}, stocks, 1, 2, 0, 0)
	cycle := engine.CycleObservation()
	if cycle.State != "completed" || cycle.Quotes != len(stocks) || cycle.InvalidPrices != 1 || br.requests != 0 {
		t.Fatalf("unexpected automatic cycle: %+v, submissions %d", cycle, br.requests)
	}
	for _, stock := range stocks {
		if !source.seen[stock.Ticker] {
			t.Errorf("no market data request for %s", stock.Ticker)
		}
	}
	if len(source.seen) != len(stocks) {
		t.Fatalf("evaluated %d distinct symbols for %d configured rows", len(source.seen), len(stocks))
	}
}

func TestWatchlistHistoryLoadSurvivesCompletedCycle(t *testing.T) {
	br := &workflowTestBroker{cash: 10000}
	engine := newExecutionTestEngine(EngineConfig{}, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
	engine.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	at := time.Now()
	other := behaviorFixturePassport(at)
	other.Ticker = "VTBR"
	engine.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at), "VTBR": other})
	owner, cancel := context.WithCancel(context.Background())
	defer cancel()
	resume := make(chan struct{})
	entered := make(chan struct{})
	source := &behaviorHistoryFake{fn: func(ctx context.Context, symbol string, interval int, from, through time.Time) ([]moex.Candle, error) {
		if interval != 1440 {
			return (workflowTestSource{}).Candles(ctx, symbol, interval, from, through)
		}
		close(entered)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-resume:
			return historyFixture(at, 20), ctx.Err()
		}
	}}
	engine.Cycle(owner, source, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("daily history was never requested")
	}
	close(resume)
	waitHistory(t, &engine.behHistory)
	engine.behHistory.mu.Lock()
	_, outside := engine.behHistory.records["VTBR"]
	record := engine.behHistory.records["SBER"]
	engine.behHistory.mu.Unlock()
	if outside {
		t.Fatal("unconfigured symbol scheduled a history read")
	}
	if record.info.Issue != "" || record.info.Rows != 20 {
		t.Fatalf("completed cycle discarded daily history: issue=%q rows=%d", record.info.Issue, record.info.Rows)
	}
	if engine.CycleObservation().State != "completed" || br.requests != 0 {
		t.Fatal("unexpected order or incomplete cycle")
	}
}
