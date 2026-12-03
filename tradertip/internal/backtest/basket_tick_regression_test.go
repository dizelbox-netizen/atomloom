package backtest

import (
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type tickDirectionControl struct{ short bool }

func (c tickDirectionControl) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) == 1 && !c.short || len(prices) == 2 && c.short {
		return strategy.Buy, "tick control"
	}
	if len(prices) == 1 && c.short || len(prices) == 2 && !c.short {
		return strategy.Sell, "tick control"
	}
	return strategy.Hold, ""
}

func tickRegressionRun(t *testing.T, short bool) *BasketResult {
	t.Helper()
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	exit := 110.
	if short {
		exit = 90
	}
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(2*time.Minute), exit, exit)}
	d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 1, Tick: "0.5", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
	raw, _ := json.Marshal(d)
	m, err := marketmeta.Declared(raw, at.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	p := exitCausalParams()
	p.EntryJournal, p.Short, p.RequireMetadataCoverage = true, short, true
	p.Risk.MaxShortShare = .1
	p.Cost = execution.CostModel{SpreadPct: .0001}
	return RunBasket(tickDirectionControl{short}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs, Metadata: []*marketmeta.Snapshot{m}}}, p)
}

func TestBasketTickRegressionLongEntry(t *testing.T) {
	r := tickRegressionRun(t, false)
	if r.Full.InputError != "" || len(r.EntryEvents) != 1 || r.EntryEvents[0].Price != 100.5 {
		t.Fatalf("declared tick ignored for long entry: %+v", r.EntryEvents)
	}
}

func TestBasketTickRegressionShortEntry(t *testing.T) {
	r := tickRegressionRun(t, true)
	if r.Full.InputError != "" || len(r.EntryEvents) != 1 || r.EntryEvents[0].Price != 99.5 {
		t.Fatalf("declared tick ignored for short entry: %+v", r.EntryEvents)
	}
}

func TestBasketTickRegressionLongExit(t *testing.T) {
	r := tickRegressionRun(t, false)
	fills := exitFilled(r)
	if len(fills) != 1 || fills[0].Price != 109.5 {
		t.Fatalf("declared tick ignored for long exit: %+v", fills)
	}
}

func TestBasketTickRegressionShortCover(t *testing.T) {
	r := tickRegressionRun(t, true)
	fills := exitFilled(r)
	if len(fills) != 1 || fills[0].Price != 90.5 {
		t.Fatalf("declared tick ignored for short cover: %+v", fills)
	}
}
