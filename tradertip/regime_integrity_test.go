package main

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type regimeIntegrityProbe struct{ calls int }

func (s *regimeIntegrityProbe) EvaluateCandles([]strategy.Candle) (strategy.Signal, string, float64) {
	s.calls++
	return strategy.Buy, "fixture BUY", 1
}

func regimeIntegrityQuote(t *testing.T, bad float64, index int) (Quote, int) {
	t.Helper()
	start := time.Date(2026, 11, 6, 10, 0, 0, 0, mskZone)
	cs := make([]moex.Candle, 40)
	for i := range cs {
		cs[i] = moex.Candle{Begin: start.Add(time.Duration(i) * 5 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 1000}
	}
	if index >= 0 {
		cs[index].Close = bad
	}
	s := &regimeIntegrityProbe{}
	q := baseQuote(s, Stock{Ticker: "TST"}, cs, 0, 0, 0, 0, nil, 0, nil, .01, strategy.MTFCandles{})
	return q, s.calls
}

func TestRegimeIntegrityQuoteStopsBeforeProviderAndRemainsSerializable(t *testing.T) {
	for _, index := range []int{0, 20, 39} {
		for _, value := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
			q, calls := regimeIntegrityQuote(t, value, index)
			if calls != 0 || q.Raw != strategy.Hold || q.Signal != strategy.Hold || q.Score != 0 || q.SizeFactor != 0 || q.Reason != "regime_prices_invalid" {
				t.Fatalf("invalid history reached provider: index=%d calls=%d quote=%+v", index, calls, q)
			}
			raw, err := json.Marshal(q)
			if err != nil {
				t.Fatal("unavailable quote must serialize:", err)
			}
			var response struct {
				RegimeIssue string `json:"regimeIssue"`
			}
			if err = json.Unmarshal(raw, &response); err != nil || response.RegimeIssue != "regime_prices_invalid" {
				t.Fatal("missing explicit issue", err, string(raw))
			}
			if index != 39 && (q.Price != 100 || q.Error != "") {
				t.Fatal("usable terminal price removed by historical issue", q)
			}
			if index == 39 && q.Price != 0 {
				t.Fatal("invalid terminal price retained or substituted", q.Price)
			}
		}
	}
	q, calls := regimeIntegrityQuote(t, 0, -1)
	if calls != 1 || q.Raw != strategy.Buy || q.SizeFactor != 1 || q.Regime == "" {
		t.Fatal("valid observation changed", q, calls)
	}
}

func TestRegimeIntegrityIssueBlocksEntriesWithoutDelayingStop(t *testing.T) {
	now := time.Date(2026, 11, 6, 12, 0, 0, 0, mskZone)
	q, _ := regimeIntegrityQuote(t, math.NaN(), 0)
	// A subsequent provider or accidental copied BUY cannot erase the data gate.
	q.Raw, q.Signal, q.Score = strategy.Buy, strategy.Buy, 1
	blocked, why := entrySessionBlocked(EngineConfig{}, &q, now)
	if !blocked || why != "regime_prices_invalid" {
		t.Fatal("regime data issue did not block new risk", blocked, why)
	}
	// Model a validated current price and an existing stop, supplied separately
	// by the ledger. History classification must not disable protective exits.
	q.StopLoss, q.BuyLimit = 101, 100
	acts := decide(EngineConfig{}, []Quote{q}, map[string]int{"TST": 10}, 10000, 11000,
		constLot(""), nil, now, map[string]float64{"TST": 102}, nil, 1.001, nil, stopVetoCtx())
	if !hasStop(acts) || len(acts) != 1 || acts[0].Shares != 10 {
		t.Fatal("historical issue delayed validated-price stop", acts)
	}
	acts = decide(EngineConfig{}, []Quote{q}, map[string]int{}, 10000, 10000,
		constLot(""), nil, now, nil, nil, 1.001, nil, stopVetoCtx())
	if len(acts) != 0 {
		t.Fatal("invalid history opened a position", acts)
	}
	valid, _ := regimeIntegrityQuote(t, 0, -1)
	if blocked, why = entrySessionBlocked(EngineConfig{}, &valid, now); blocked {
		t.Fatal("new gate rejected ordinary valid quote", why)
	}
}

func TestRegimeIntegrityUnavailableVolCannotRatchetOrClearEstablishedStop(t *testing.T) {
	e, _ := positionMarketEngine(t, 100, time.Now())
	q, _ := regimeIntegrityQuote(t, math.NaN(), 0)
	q.Ticker, q.Price = "A", 110
	q.EntryMarket = positionMarketObservation(-time.Second)
	// Simulate fetch's separate successful freshness result and a later signal
	// overlay. Regime failure survives both and cannot enter training features.
	q.EntryDataIssue = ""
	q.Raw, q.Signal, q.Score = strategy.Buy, strategy.Buy, 1
	q.Indicators, q.Strats = []float64{1}, []float64{1}
	quotes := []Quote{q}
	e.sanitizeSourceQuotes(quotes, time.Now())
	q = quotes[0]
	if q.EntryDataIssue != "regime_prices_invalid" || q.StopInputsIssue == "" || q.DerivedDataIssue == "" || q.Raw != strategy.Hold || q.Score != 0 || len(q.Indicators) != 0 || len(q.Strats) != 0 {
		t.Fatal("unavailable history became valid features/volatility", q)
	}
	pos, avg := map[string]int{"A": 10}, map[string]float64{"A": 100}
	e.trailStops(quotes, pos, avg)
	if e.stops["A"] != 95 || e.entryStops["A"] != .02 {
		t.Fatal("missing volatility ratcheted an established stop", e.stops, e.entryStops)
	}
	quotes[0].Price = 90
	marks := e.positionPriceObservations(context.Background(), quotes, pos)
	acts := e.positionPriceStopActions(marks, pos, avg, nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 10 || acts[0].Price != 0 || e.stops["A"] != 95 {
		t.Fatal("invalid history suppressed ledger-price protection", acts, e.stops)
	}
}
