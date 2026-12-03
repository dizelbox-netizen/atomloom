package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func stockPortfolioFixture(t *testing.T) (*researchstore.Store, *stockResearchReport) {
	t.Helper()
	store, raw, stocks, p, settings := stockIsolationFixture(t)
	r := runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, runStockDiagnostic)
	if r.Error != "" || r.SelectionReceipt == nil {
		t.Fatal(r.Error)
	}
	return store, r
}
func portfolioBudget() stockPortfolioBudget {
	return stockPortfolioBudget{MaxRuns: 9, Deadline: time.Now().Add(time.Minute)}
}

func TestStockPortfolioNineArmsUseOneContinuousCapital(t *testing.T) {
	store, selection := stockPortfolioFixture(t)
	calls := 0
	r := runStockPortfolioReplay(store, selection.SelectionReceipt, portfolioBudget(), stockIsolationSet, func(s *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		if p.Initial != 10000000 || len(stocks) != 1 || len(stocks[0].Candles) != 456 || stocks[0].WarmupBars != 240 {
			t.Fatalf("arm changed shared capital or continuous period: %v %d/%d", p.Initial, len(stocks[0].Candles), stocks[0].WarmupBars)
		}
		return runBasketRecordedExperiment(s, raw, ind, stocks, p)
	})
	if r.Error != "" || calls != 9 || len(r.Runs) != 9 || r.ValidatedOOS || r.LiveAuthorized {
		t.Fatalf("replay: %+v", r)
	}
	for _, arm := range r.Runs {
		if arm.Measurement.Error != "" || arm.Measurement.Metrics == nil || arm.Measurement.Metrics.Initial != 10000000 || len(arm.Measurement.DailyDays) != 6 {
			t.Fatal("missing measurement")
		}
		if arm.Arm == "cash" && (arm.Measurement.Metrics.EquityPnL != 0 || arm.Measurement.Metrics.Turnover != 0 || len(arm.Measurement.Positions) != 0) {
			t.Fatal("cash baseline fabricated returns")
		}
		if arm.Arm == "candidate" && (arm.Policy == nil || arm.Policy.Info().Origin.AttemptID != selection.SelectionReceipt.ID || arm.Measurement.Metrics.Trades != 0) {
			t.Fatal("frozen forbid not replayed")
		}
	}
	ids, e := store.List(30)
	if e != nil || len(ids) != 19 {
		t.Fatalf("records=%d %v", len(ids), e)
	}
}

func TestStockPortfolioCachedAndUncachedPolicyKeepIncompleteMarks(t *testing.T) {
	store, selection := stockPortfolioFixture(t)
	source, e := loadStockPortfolioSource(store, selection.SelectionReceipt)
	if e != nil {
		t.Fatal(e)
	}
	ind := stockIsolationSet()
	stocks, p, e := prepareBasketExperiment(source.parts["declaration"], ind, source.stocks, source.params)
	if e != nil {
		t.Fatal(e)
	}
	p.ResearchProfile = nil
	p.RequireResearchProfile = false
	cache := precomputeDeclaredBasketSignals(store, source.parts["declaration"], ind, stocks, p)
	if cache.InputError != "" {
		t.Fatal(cache.InputError)
	}
	policy, e := backtest.RegisterBasketEntryPolicy(stocks, p, source.origin, source.selection.Windows.DevelopmentEnd, source.selection.Windows.End, false, []backtest.BasketEntryRule{{Ticker: "A", MinScoreAdd: .1}})
	if e != nil {
		t.Fatal(e)
	}
	p.EntryPolicy = policy
	uncached := runBasketRecordedExperiment(store, source.parts["declaration"], stockIsolationSet(), stocks, p)
	p.Signals = cache
	cached := runBasketRecordedExperiment(store, source.parts["declaration"], stockIsolationSet(), stocks, p)
	if cached.Full.InputError != "" || uncached.Full.InputError != "" || len(cached.Trades) == 0 || cached.Cash != uncached.Cash || !reflect.DeepEqual(cached.Trades, uncached.Trades) || !reflect.DeepEqual(cached.Accounting, uncached.Accounting) || !reflect.DeepEqual(cached.EntryPolicy, uncached.EntryPolicy) {
		t.Fatalf("policy parity errors=%q/%q positions=%d trades=%d cash=%.12f/%.12f marks=%.12f equalTrades=%v equalAccounting=%v equalAudit=%v", cached.Full.InputError, uncached.Full.InputError, len(cached.Positions), len(cached.Trades), cached.Cash, uncached.Cash, cached.Accounting.OpenMarkedNetPnL, reflect.DeepEqual(cached.Trades, uncached.Trades), reflect.DeepEqual(cached.Accounting, uncached.Accounting), reflect.DeepEqual(cached.EntryPolicy, uncached.EntryPolicy))
	}
	// Construct a separate known unfinished lifecycle by stopping the engineering
	// tape at its first actual fill. This is not a market-data selection rule.
	cut := -1
	for _, event := range cached.EntryEvents {
		if event.Reason == "filled" {
			cut = event.ExecutionBar + 1
			break
		}
	}
	if cut <= stocks[0].WarmupBars {
		t.Fatal("fixture has no execution beyond warmup")
	}
	partial := append([]backtest.BasketStock(nil), stocks...)
	partial[0].Candles = partial[0].Candles[:cut]
	p.Signals = nil
	p.EntryPolicy = nil
	p.EntryPolicy, e = backtest.RegisterBasketEntryPolicy(partial, p, source.origin, source.selection.Windows.DevelopmentEnd, source.selection.Windows.End, false, []backtest.BasketEntryRule{{Ticker: "A", MinScoreAdd: .1}})
	if e != nil {
		t.Fatal(e)
	}
	open := runBasketRecordedExperiment(store, source.parts["declaration"], stockIsolationSet(), partial, p)
	if open.Full.InputError != "" || len(open.Positions) != 1 || len(open.Trades) != 0 || open.Accounting.OpenMarkedNetPnL == 0 || open.Full.Capital-p.Initial == open.Accounting.ClosedNetPnL {
		t.Fatal("incomplete position/equity discarded")
	}
}

func TestStockPortfolioWrongReceiptBudgetAndStrategyRejectBeforeExecution(t *testing.T) {
	store, selection := stockPortfolioFixture(t)
	calls := 0
	blocked := func(s *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		return runBasketRecordedExperiment(s, raw, ind, stocks, p)
	}
	ref := *selection.SelectionReceipt
	ref.TerminalHash = strings.Repeat("0", 64)
	for _, test := range []struct {
		ref     *backtest.BasketAttempt
		budget  stockPortfolioBudget
		factory func() *strategy.Set
	}{
		{&ref, portfolioBudget(), stockIsolationSet},
		{selection.SelectionReceipt, stockPortfolioBudget{MaxRuns: 8, Deadline: time.Now().Add(time.Minute)}, stockIsolationSet},
		{selection.SelectionReceipt, stockPortfolioBudget{MaxRuns: 9, Deadline: time.Now().Add(-time.Minute)}, stockIsolationSet},
		{selection.SelectionReceipt, portfolioBudget(), func() *strategy.Set { return strategy.NewSet(strategy.SetConfig{}) }},
	} {
		r := runStockPortfolioReplay(store, test.ref, test.budget, test.factory, blocked)
		if r.Error == "" || calls != 0 || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "REJECTED" {
			t.Fatal("invalid replay reached execution", r.Error)
		}
	}
}

func TestStockPortfolioReturnedResultMutationCannotBecomeMeasurement(t *testing.T) {
	store, selection := stockPortfolioFixture(t)
	r := runStockPortfolioReplay(store, selection.SelectionReceipt, portfolioBudget(), stockIsolationSet, func(s *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		r := runBasketRecordedExperiment(s, raw, ind, stocks, p)
		r.Full.Capital++
		return r
	})
	if r.Error == "" || r.Attempt.State != "REJECTED" || len(r.Runs) != 9 {
		t.Fatal("rejected arms dropped or accepted")
	}
	for _, arm := range r.Runs {
		if arm.Measurement.Error == "" || arm.Measurement.Metrics != nil {
			t.Fatal("corrupt arm measured")
		}
	}
}

func TestStockPortfolioProductionResearchReservesAndRunsComparison(t *testing.T) {
	store, raw, stocks, p, settings := stockIsolationFixture(t)
	settings.PortfolioReplay = true
	settings.MaxTrials = 23
	r := runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, runStockDiagnostic)
	if r.Error == "" || r.Development != nil {
		t.Fatal("unbudgeted portfolio work admitted")
	}
	settings.MaxTrials = 24
	r = runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, runStockDiagnostic)
	if r.Error != "" || r.Portfolio == nil || r.Portfolio.Error != "" || len(r.Portfolio.Runs) != 9 || len(r.Rules) != 1 || r.Rules[0].PortfolioAttempt != r.Portfolio.Attempt.ID {
		t.Fatalf("production path did not run portfolio: %+v", r)
	}
}

func TestStockPortfolioEngineeringEvidence(t *testing.T) {
	root := os.Getenv("SP1_EVIDENCE_ROOT")
	if root == "" {
		t.Skip("explicit isolated evidence directory required")
	}
	_, raw, stocks, p, settings := stockIsolationFixture(t)
	manifest, e := os.ReadFile(filepath.Join(root, "go-source.json"))
	if e != nil {
		t.Fatal(e)
	}
	archive, e := os.ReadFile(filepath.Join(root, "go-source.tar.gz"))
	if e != nil {
		t.Fatal(e)
	}
	store, e := researchstore.Open(filepath.Join(root, "registry"), manifest, archive, researchstore.Hash(manifest))
	if e != nil {
		t.Fatal(e)
	}
	settings.PortfolioReplay = true
	settings.MaxTrials = 24
	result := runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, runStockDiagnostic)
	if result.Error != "" || result.Portfolio == nil || result.Portfolio.Error != "" {
		t.Fatalf("evidence control: %+v", result)
	}
	bad := runStockPortfolioReplay(store, result.SelectionReceipt, stockPortfolioBudget{MaxRuns: 8, Deadline: time.Now().Add(time.Minute)}, stockIsolationSet, runBasketRecordedExperiment)
	if bad.Error == "" {
		t.Fatal("bad budget accepted")
	}
	ids, e := store.List(50)
	if e != nil || len(ids) != 20 {
		t.Fatalf("missing records %d %v", len(ids), e)
	}
	states := map[string]researchstore.Inspection{}
	for _, id := range ids {
		st, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		states[id] = st
	}
	encoded, e := json.Marshal(map[string]interface{}{"schema": "sp1-engineering-controls-v1", "synthetic": true, "financial_results": nil, "live_authorized": false, "declared_go_code_id": store.CodeID(), "result": result, "budget_rejected": bad, "inspections": states})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("SP1_EVIDENCE=" + string(encoded))
}
