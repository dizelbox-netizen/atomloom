package backtest

import (
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

func TestDbgABBasket(t *testing.T) {
	var candles []moex.Candle
	cur := time.Date(2025, 3, 3, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	var ai []float64
	for i := 0; i < 240; i++ {
		p := 100 + float64(i%20)*0.2
		if cur.Hour() >= 18 {
			cur = cur.Add(15 * time.Hour)
		}
		candles = append(candles, moex.Candle{Begin: cur, Close: p, Open: p, High: p + 0.1, Low: p - 0.1, Volume: 1_000_000})
		ai = append(ai, 1.0)
		cur = cur.Add(5 * time.Minute)
	}
	stocks := []BasketStock{{Ticker: "GAZP", Lot: 1, Candles: candles, AI: ai, WarmupBars: 40}}
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	p := BasketParams{Initial: 1_000_000, MinScore: 0.6, AIScoreMin: 0.6, EvalWindow: 400, Intraday: true, MinStopPct: 0.005}
	cfg := proactive.DefaultCfg()
	cfg.RegistryPath = "/tmp/dbg_branches.jsonl"
	p.Proactive = &cfg
	p.Signals = PrecomputeSignals(ind, stocks, p)
	r := RunBasket(ind, stocks, p)
	if r.Proactive == nil {
		t.Fatal("нет статистики контура")
	}
	t.Logf("approved=%d rejected=%d", r.Proactive.Approved, r.Proactive.Rejected)
	for k, v := range r.Proactive.Reasons {
		t.Logf("reason %q: %d", k, v)
	}
}
