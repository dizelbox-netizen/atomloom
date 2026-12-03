package backtest

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// This fixture also runs unmodified against ST1 to check nil-policy compatibility.
type policyHandControl struct{}

func (policyHandControl) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) == 1 {
		return strategy.Buy, "hand entry"
	}
	if len(prices) == 3 {
		return strategy.Sell, "hand exit"
	}
	return strategy.Hold, ""
}
func (policyHandControl) ResearchDefinition() ([]byte, error) {
	return []byte(`{"schema":"sp1-fixed-hand-control-v1","buyAt":1,"sellAt":3}`), nil
}
func policyHandFixture(t *testing.T) ([]BasketStock, BasketParams) {
	t.Helper()
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	p := BasketParams{Initial: 1000, MinStopPct: .5, EntryJournal: true, RequireMetadataCoverage: true, RequireResearchProfile: true, MaxPositions: 1,
		Risk: risk.Config{PerTradeRisk: .5, MaxPosShare: 1, MaxDailyLoss: .5, MaxDrawdown: .75}, Liquidity: &BasketLiquidity{Participation: .1, Availability: 1}}
	var stocks []BasketStock
	for symbol, prices := range map[string][]float64{"A": {100, 100, 100, 90, 90}, "B": {100, 100, 110, 120, 120}} {
		start := at
		if symbol == "B" {
			start = start.Add(time.Minute)
		}
		d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: symbol, Board: "TQBR", Lot: 1, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at.Add(-time.Hour), EffectiveUntil: at.Add(time.Hour)}
		raw, _ := json.Marshal(d)
		meta, e := marketmeta.Declared(raw, at.AddDate(0, 0, 1))
		if e != nil {
			t.Fatal(e)
		}
		s := BasketStock{Ticker: symbol, Lot: 1, IntervalMinutes: 1, Metadata: []*marketmeta.Snapshot{meta}}
		for i, price := range prices {
			s.Candles = append(s.Candles, moex.Candle{Begin: start.Add(time.Duration(i) * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 100000})
		}
		stocks = append(stocks, s)
	}
	return stocks, p
}
func TestBasketPolicyLegacyBaselineEvidence(t *testing.T) {
	if os.Getenv("SP1_BASELINE") != "1" {
		t.Skip("explicit isolated before/after control")
	}
	stocks, p := policyHandFixture(t)
	profile, e := RegisterBasketResearch(policyHandControl{}, stocks, p)
	if e != nil {
		t.Fatal(e)
	}
	p.ResearchProfile = profile
	r := RunBasket(policyHandControl{}, stocks, p)
	if r.Full.InputError != "" || len(r.Trades) != 1 || r.Trades[0].Ticker != "A" || r.Cash != 900 || r.Full.Capital != 900 {
		t.Fatalf("manual baseline %+v", r)
	}
	raw, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	t.Log("SP1_BASELINE=" + string(raw))
}
