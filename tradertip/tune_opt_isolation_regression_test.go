package main

import (
	"encoding/json"
	"math"
	"testing"
	"time"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

func TestOptIsolationTrainingSliceExcludesValidation(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	cs := make([]moex.Candle, 4)
	for i := range cs {
		cs[i] = moex.Candle{Begin: at.AddDate(0, 0, i), Open: 100, High: 100, Low: 100, Close: 100, Volume: 100}
	}
	f := wfFold{OptStart: "2026-01-13", OptEnd: "2026-01-14", ValStart: "2026-01-15", ValEnd: "2026-01-15"}
	s := optFoldSlice([]backtest.BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, f, 1)
	if len(s) != 1 || len(s[0].Candles) != 3 || s[0].WarmupBars != 1 {
		t.Fatalf("validation included in development simulation: %+v", s)
	}
}

func TestOptIsolationDatesUseGlobalOutcomeClock(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	c := func(d int) moex.Candle { return moex.Candle{Begin: at.AddDate(0, 0, d)} }
	s := []backtest.BasketStock{{Ticker: "A", IntervalMinutes: 1, Candles: []moex.Candle{c(0), c(2)}}, {Ticker: "B", IntervalMinutes: 1, Candles: []moex.Candle{c(1), c(3)}}}
	ec := &evalCtx{dayTimes: optDayOfTimes(s)}
	if got := ec.dayOf(backtest.Trade{Ticker: "B", EntryTime: 1, ExitTime: 1}); got != "2026-01-13" {
		t.Fatalf("global outcome date = %q", got)
	}
}

func TestOptIsolationUnknownDateIsNotFutureValidation(t *testing.T) {
	ec := &evalCtx{dayTimes: optDayOfTimes(nil)}
	if got := ec.dayOf(backtest.Trade{Ticker: "A", EntryTime: 7, ExitTime: 8}); got != "" {
		t.Fatalf("invalid index became invented future date: %q", got)
	}
}

func TestOptIsolationEmptyFoldsDoNotRetainOldTestPnL(t *testing.T) {
	stable, tested := optWalkForward(defaultOptCfg(), nil, []wfFold{{}, {ValStart: "2026-01-15", ValEnd: "2026-01-15"}}, []optRes{{Valid: true, TestPnL: 12345}}, nil)
	if len(stable) != 0 || len(tested) != 1 || tested[0].TestPnL != 0 || !tested[0].WFInsufficient {
		t.Fatalf("missing fold retained prior pnl or passed: %+v %+v", stable, tested)
	}
}

func TestOptIsolationUndefinedProfitFactorIsSerializable(t *testing.T) {
	raw, err := json.Marshal(optRes{PF: math.Inf(1)})
	if err != nil {
		t.Fatalf("undefined PF prevents report persistence: %v", err)
	}
	var result map[string]interface{}
	if json.Unmarshal(raw, &result) != nil || result["pf"] != nil || result["pfState"] == "" {
		t.Fatal("undefined PF not explicitly nullable")
	}
}
