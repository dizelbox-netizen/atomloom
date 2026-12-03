package main

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func quoteVWAPFixture() ([]moex.Candle, intraday.VWAPContext) {
	at := time.Date(2023, 2, 28, 10, 0, 0, 0, mskZone)
	return []moex.Candle{{Begin: at.Add(-24 * time.Hour), Open: 200, High: 200, Low: 200, Close: 200, Volume: 1000},
			{Begin: at, Open: 100, High: 100, Low: 100, Close: 100, Volume: 100},
			{Begin: at.Add(5 * time.Minute), Open: 110, High: 110, Low: 110, Close: 110, Volume: 100}},
		intraday.VWAPContext{IntervalMinutes: 5, AsOf: at.Add(10 * time.Minute)}
}

func quoteVWAPFrom(cs []moex.Candle, ctx intraday.VWAPContext) Quote {
	return baseQuote(&regimeIntegrityProbe{}, Stock{Ticker: "TST"}, cs, 0, 0, 0, 0, nil, 0, nil, .01, strategy.MTFCandles{}, ctx)
}

func TestQuoteVWAPCurrentWindowSameAsOfAndObservableBasis(t *testing.T) {
	cs, ctx := quoteVWAPFixture()
	wide, narrow := quoteVWAPFrom(cs, ctx), quoteVWAPFrom(cs[1:], ctx)
	if wide.Vwap != 105 || narrow.Vwap != 105 || math.Abs(wide.VwapPct-100.0/21) > 1e-12 || !reflect.DeepEqual(wide.VwapObservation, narrow.VwapObservation) {
		t.Fatal("same-asof window depends on prior day", wide.Vwap, narrow.Vwap, wide.VwapObservation)
	}
	raw, err := json.Marshal(wide)
	if err != nil || !strings.Contains(string(raw), intraday.VWAPPolicy) {
		t.Fatal("missing API basis", err, string(raw))
	}
	if quoteVWAPEntryIssue(&wide) != "" {
		t.Fatal("valid reference rejected")
	}
	wide.Vwap = 200
	if quoteVWAPEntryIssue(&wide) == "" {
		t.Fatal("unbound scalar value admitted")
	}
}

func TestQuoteVWAPMissingHistoryBlocksNewEntryButPreservesStops(t *testing.T) {
	cs, ctx := quoteVWAPFixture()
	q := quoteVWAPFrom(cs[2:], ctx)
	if q.Vwap != 0 || q.VwapObservation == nil || q.VwapObservation.Issue != "vwap_window_incomplete" {
		t.Fatal(q.Vwap, q.VwapObservation)
	}
	q.Signal, q.Raw, q.Score = strategy.Buy, strategy.Buy, 1
	blocked, why := entrySessionBlocked(EngineConfig{VWAPFilter: true}, &q, ctx.AsOf)
	if !blocked || !strings.HasPrefix(why, "VWAP:") {
		t.Fatal("missing reference bypassed", blocked, why)
	}
	if blocked, _ := entrySessionBlocked(EngineConfig{}, &q, ctx.AsOf); blocked {
		t.Fatal("disabled overlay changed unrelated entry policy")
	}
	q.StopLoss = 111
	acts := decide(EngineConfig{VWAPFilter: true}, []Quote{q}, map[string]int{"TST": 10}, 10000, 11000, constLot(""), nil, ctx.AsOf, map[string]float64{"TST": 112}, nil, 1.001, nil, stopVetoCtx())
	if !hasStop(acts) || len(acts) != 1 {
		t.Fatal("VWAP missing history suppressed a stop", acts)
	}
	acts = decide(EngineConfig{VWAPFilter: true}, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, ctx.AsOf, nil, nil, 1.001, nil, stopVetoCtx())
	if len(acts) != 0 {
		t.Fatal("incomplete history created an entry", acts)
	}
}

func TestQuoteVWAPDisplayRefusalAndReallocation(t *testing.T) {
	cs, ctx := quoteVWAPFixture()
	good, bad := quoteVWAPFrom(cs, ctx), quoteVWAPFrom(cs[2:], ctx)
	good.Ticker = "GOOD"
	bad.Ticker = "BAD"
	good.Signal, bad.Signal = strategy.Buy, strategy.Buy
	good.Score, bad.Score = 1, 1
	held := bad
	held.Ticker = "HELD"
	held.Held = 10
	held.Signal = strategy.Sell
	quotes := []Quote{good, bad, held}
	quotes = allocateBuys(quotes, 1000, 40, false, .05)
	applyVWAPDisplayFilter(quotes)
	quotes = allocateBuys(quotes, 1000, 40, false, .05)
	if quotes[0].BuyBudget != 40 || quotes[1].BuyBudget != 0 || quotes[1].Signal != strategy.Hold || !strings.HasPrefix(quotes[1].Reason, "VWAP:") || quotes[2].Signal != strategy.Sell {
		t.Fatal("display retained invalid entry budget or blocked reduction", quotes)
	}
}

type quoteVWAPSource struct{ bars []moex.Candle }

func (s quoteVWAPSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return append([]moex.Candle(nil), s.bars...), nil
}

func TestQuoteVWAPFetchPassesDeclaredClock(t *testing.T) {
	cs, _ := quoteVWAPFixture()
	before := time.Now()
	quotes, _ := fetchAllQuotes(context.Background(), quoteVWAPSource{cs}, &regimeIntegrityProbe{}, []Stock{{Ticker: "TST"}}, 5, 2, 0, 0, 0, 0, 0, .01, false, 0, false)
	after := time.Now()
	if len(quotes) != 1 || quotes[0].VwapObservation == nil {
		t.Fatal("fetch omitted observation")
	}
	o := quotes[0].VwapObservation
	if o.IntervalMinutes != 5 || o.AsOf.Before(before) || o.AsOf.After(after) || o.Available() {
		t.Fatal("fetch guessed clock or admitted stale historical fixture", o)
	}
}

func TestQuoteVWAPEntryMarketClockBinding(t *testing.T) {
	for _, name := range []string{"valid", "interval", "receipt", "bar", "old_feature"} {
		t.Run(name, func(t *testing.T) {
			cs, ctx := quoteVWAPFixture()
			q := quoteVWAPFrom(cs, ctx)
			q.EntryMarket = &trades.EntryMarketData{BarBegin: cs[2].Begin, ObservedAt: ctx.AsOf, IntervalMinutes: 5}
			switch name {
			case "interval":
				q.EntryMarket.IntervalMinutes = 1
			case "receipt":
				q.EntryMarket.ObservedAt = q.EntryMarket.ObservedAt.Add(time.Second)
			case "bar":
				q.EntryMarket.BarBegin = q.EntryMarket.BarBegin.Add(time.Minute)
			case "old_feature":
				q.VwapObservation.AsOf = q.VwapObservation.AsOf.Add(-24 * time.Hour)
			}
			issue := quoteVWAPEntryIssue(&q)
			if (issue == "") != (name == "valid") {
				t.Fatal("incorrect market clock binding", name, issue)
			}
		})
	}
}

func TestQuoteVWAPObservedFormingPriceCanUseClosedReference(t *testing.T) {
	cs, ctx := quoteVWAPFixture()
	ctx.AsOf = ctx.AsOf.Add(-time.Second)
	q := quoteVWAPFrom(cs, ctx)
	q.EntryMarket = &trades.EntryMarketData{BarBegin: cs[2].Begin, ObservedAt: ctx.AsOf, IntervalMinutes: 5}
	if q.Price != 110 || q.Vwap != 100 || q.VwapObservation.IgnoredFormingBars != 1 || quoteVWAPEntryIssue(&q) != "" {
		t.Fatal("actual quote forced into the closed mean, or always blocked", q.Price, q.Vwap, q.VwapObservation)
	}
}
