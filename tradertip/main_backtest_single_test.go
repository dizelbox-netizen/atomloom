package main

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type singleCycleControl struct{ calls *int }

func (s singleCycleControl) Signal(prices []float64) (strategy.Signal, string) {
	if s.calls != nil {
		*s.calls++
	}
	switch len(prices) {
	case 1, 4:
		return strategy.Buy, "control"
	case 2, 5:
		return strategy.Sell, "control"
	}
	return strategy.Hold, ""
}
func (singleCycleControl) ResearchDefinition() ([]byte, error) {
	return []byte(`{"schema":"single-cycle-control-v1","buy":[1,4],"sell":[2,5]}`), nil
}

func singleResearchFixture(t *testing.T, count int) ([]byte, backtest.BasketStock, backtest.BasketParams) {
	t.Helper()
	raw, stocks, p := basketRequestFixture(t)
	var d basketResearchDeclaration
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	d.Liquidity.EntryPriceBoundPct = 0
	raw, _ = json.Marshal(d)
	stock := stocks[0]
	first := stock.Candles[0]
	stock.Candles = nil
	for i := 0; i < count; i++ {
		bar := first
		bar.Begin = first.Begin.Add(time.Duration(i) * time.Minute)
		stock.Candles = append(stock.Candles, bar)
	}
	p.Cost = execution.CostModel{CommissionPct: .001}
	return raw, stock, p
}

func TestSingleBacktestSharedDeclaredLifecycleByHand(t *testing.T) {
	raw, stock, p := singleResearchFixture(t, 3)
	var kernel *backtest.BasketResult
	result := runSingleBasketWith(singleCycleControl{}, stock, p, 0, func(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		kernel = runBasketDeclaredExperiment(raw, ind, stocks, p)
		return kernel
	})
	if result.Full.InputError != "" || len(result.Trades) != 1 {
		t.Fatalf("declared single lifecycle failed: %+v", result)
	}
	tr := result.Trades[0]
	// 10 shares at100; entry fee1, exit fee1; unchanged market price =>9998.
	if tr.EntryTime != 1 || tr.ExitTime != 2 || tr.Financials == nil || tr.Financials.Shares != 10 || tr.Financials.EntryNotional != 1000 || math.Abs(tr.Financials.Commission-2) > 1e-9 || math.Abs(tr.Financials.NetPnL+2) > 1e-9 || math.Abs(result.Full.Capital-9998) > 1e-8 {
		t.Fatalf("manual lot/fees/cash or subsequent execution differs: trade=%+v finances=%+v report=%+v", tr, tr.Financials, result.Full)
	}
	if kernel.Accounting.ReconciliationResidual != 0 || len(kernel.Positions) != 0 || kernel.Cash != result.Full.Capital {
		t.Fatal("shared engine reconciliation lost")
	}
	if result.Full.Research == nil || !result.Full.Research.BindingsConsistent || result.Full.Research.EconomicsValidated || result.Full.Research.ExecutionAuthorized || result.Full.Research.LiveAuthorized {
		t.Fatal("research binding lost or promoted")
	}
}

func TestSingleBacktestChronologicalSplitKeepsCashAndFutureSeparate(t *testing.T) {
	raw, stock, p := singleResearchFixture(t, 6)
	before := append([]moex.Candle(nil), stock.Candles...)
	var lengths []int
	var windows []*backtest.BasketEvaluationWindow
	run := func(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		lengths = append(lengths, len(stocks[0].Candles))
		windows = append(windows, p.EvaluationWindow)
		return runBasketDeclaredExperiment(raw, ind, stocks, p)
	}
	result := runSingleBasketWith(singleCycleControl{}, stock, p, .5, run)
	if result.Full.InputError != "" || result.OOS.InputError != "" || !reflect.DeepEqual(lengths, []int{3, 6}) || windows[0] != nil || windows[1] == nil || windows[1].From != stock.Candles[3].Begin || windows[1].Until != stock.Candles[5].Begin.Add(time.Minute) {
		t.Fatalf("split boundary: %+v lengths=%v windows=%v", result, lengths, windows)
	}
	if len(result.Trades) != 1 || len(result.OOSTrades) != 1 || result.Trades[0].EntryTime != 1 || result.OOSTrades[0].EntryTime != 4 || result.OOSTrades[0].ExitTime != 5 || math.Abs(result.Full.Capital-9998) > 1e-8 || math.Abs(result.OOS.Capital-9998) > 1e-8 {
		t.Fatalf("cash/positions crossed evaluation periods: %+v", result)
	}
	if result.Full.Research.DataID == result.OOS.Research.DataID || result.Full.Research.ConfigID == result.OOS.Research.ConfigID {
		t.Fatal("split reused full-history data/config binding")
	}
	if !reflect.DeepEqual(before, stock.Candles) || p.EvaluationWindow != nil {
		t.Fatal("caller source/config changed")
	}
	for i := 3; i < 6; i++ {
		stock.Candles[i].Open = 50
		stock.Candles[i].High = 50
		stock.Candles[i].Low = 50
		stock.Candles[i].Close = 50
	}
	changed := runSingleBasketWith(singleCycleControl{}, stock, p, .5, run)
	if !reflect.DeepEqual(result.Full, changed.Full) || !reflect.DeepEqual(result.Trades, changed.Trades) {
		t.Fatal("held-out prices altered development")
	}
}

func TestSingleBacktestRejectsInvalidSplitBeforeAnyRunner(t *testing.T) {
	_, stock, p := singleResearchFixture(t, 6)
	for _, value := range []float64{-.1, 1, math.NaN(), math.Inf(1), .99} {
		calls := 0
		result := runSingleBasketWith(singleCycleControl{}, stock, p, value, func(interface{}, []backtest.BasketStock, backtest.BasketParams) *backtest.BasketResult {
			calls++
			return &backtest.BasketResult{}
		})
		if result.Full.InputError == "" || calls != 0 {
			t.Fatalf("invalid split evaluated: %v", value)
		}
	}
	for _, name := range []string{"clock", "window", "cache", "ai"} {
		t.Run(name, func(t *testing.T) {
			input, params := stock, p
			switch name {
			case "clock":
				input.IntervalMinutes = 0
			case "window":
				params.EvaluationWindow = &backtest.BasketEvaluationWindow{}
			case "cache":
				params.Signals = &backtest.SignalCache{}
			case "ai":
				input.AI = []float64{1}
			}
			calls := 0
			result := runSingleBasketWith(singleCycleControl{}, input, params, .5, func(interface{}, []backtest.BasketStock, backtest.BasketParams) *backtest.BasketResult {
				calls++
				return &backtest.BasketResult{}
			})
			if result.Full.InputError == "" || calls != 0 {
				t.Fatal("conflicting/unknown split was silently repaired")
			}
		})
	}
}

func TestSingleBacktestStopsAfterRejectedDevelopment(t *testing.T) {
	_, stock, p := singleResearchFixture(t, 6)
	calls := 0
	expectedError := backtest.RejectBasketResearch(p, "fixture source rejected").Full.InputError
	result := runSingleBasketWith(singleCycleControl{}, stock, p, .5, func(_ interface{}, _ []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		return backtest.RejectBasketResearch(p, "fixture source rejected")
	})
	if calls != 1 || result.Full.InputError != expectedError || !strings.Contains(result.OOS.InputError, "not started") || len(result.OOSTrades) != 0 {
		t.Fatalf("development rejection not preserved or held-out started: calls=%d full=%q expected=%q held=%q", calls, result.Full.InputError, expectedError, result.OOS.InputError)
	}
}

func TestSingleBacktestMissingDeclarationUsesRegisteredBoundary(t *testing.T) {
	_, stock, p := singleResearchFixture(t, 3)
	calls := 0
	result := runSingleBasketExperiment(singleCycleControl{&calls}, stock, p, 0)
	if result.Full.InputError == "" || calls != 0 || len(result.Trades) != 0 {
		t.Fatal("application single path bypassed registered research preflight")
	}
}

func TestSingleBacktestMetadataFailuresNeverEvaluate(t *testing.T) {
	for _, name := range []string{"lot-missing", "lot-mismatch", "off-grid", "missing-metadata", "current-only"} {
		t.Run(name, func(t *testing.T) {
			raw, stock, p := singleResearchFixture(t, 3)
			var d basketResearchDeclaration
			if err := json.Unmarshal(raw, &d); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "lot-missing":
				stock.Lot = 0
			case "lot-mismatch":
				stock.Lot = 10
			case "off-grid":
				stock.Candles[0].High = 100.01
				stock.Candles[0].Close = 100.005
			case "missing-metadata":
				d.Metadata = map[string][]json.RawMessage{}
			case "current-only":
				at := stock.Candles[0].Begin
				current, err := marketmeta.Current([]byte(`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",1,0.01]]}}`), "A", at.Add(-time.Hour), at.Add(time.Hour))
				if err != nil {
					t.Fatal(err)
				}
				d.Metadata = map[string][]json.RawMessage{"A": {current.Artifact()}}
			}
			raw, _ = json.Marshal(d)
			calls := 0
			result := runSingleBasketWith(singleCycleControl{&calls}, stock, p, 0, func(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
				return runBasketDeclaredExperiment(raw, ind, stocks, p)
			})
			if result.Full.InputError == "" || calls != 0 || len(result.Trades) != 0 {
				t.Fatalf("invalid historical instrument accepted: %+v calls=%d", result, calls)
			}
		})
	}
}

func TestSingleBacktestCopiesPhysicalTapesAndCutsAtClosedPrefix(t *testing.T) {
	_, stock, p := singleResearchFixture(t, 4)
	at := stock.Candles[0].Begin
	stock.IntervalMinutes = 5
	for i := range stock.Candles {
		stock.Candles[i].Begin = at.Add(time.Duration(i*5) * time.Minute)
	}
	for i := 0; i < 22; i++ {
		bar := stock.Candles[0]
		bar.Begin = at.Add(time.Duration(i) * time.Minute)
		stock.ExecutionCandles = append(stock.ExecutionCandles, bar)
	}
	p.Liquidity = &backtest.BasketLiquidity{ExecutionIntervalMinutes: 1}
	originalSignals, originalTape := append([]moex.Candle(nil), stock.Candles...), append([]moex.Candle(nil), stock.ExecutionCandles...)
	var sizes []int
	result := runSingleBasketWith(singleCycleControl{}, stock, p, .5, func(_ interface{}, sources []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		sizes = append(sizes, len(sources[0].ExecutionCandles))
		sources[0].Candles[0].Close = 999
		sources[0].ExecutionCandles[0].Close = 999
		return &backtest.BasketResult{Full: backtest.Report{Capital: 10000}}
	})
	if result.Full.InputError != "" || !reflect.DeepEqual(sizes, []int{10, 20}) || !reflect.DeepEqual(stock.Candles, originalSignals) || !reflect.DeepEqual(stock.ExecutionCandles, originalTape) {
		t.Fatal("physical tape crossed evaluation cutoff or caller slices were shared")
	}
}
