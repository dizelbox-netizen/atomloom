package backtest

import (
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// bearStrong — технабор: Buy в рост, затем РЕЗКИЙ Sell −1.0 (аналог «канала» на пике).
type bearStrong struct{}

func (bearStrong) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) < 2 {
		return strategy.Hold, ""
	}
	if len(prices) == 30 { // «пик»: сильный сигнал против
		return strategy.Sell, "канал"
	}
	return strategy.Buy, ""
}

func (bearStrong) Score(prices []float64) float64 {
	if len(prices) < 2 {
		return 0
	}
	if len(prices) == 30 {
		return -1.0
	}
	return 0.5
}

func (bearStrong) Name() string { return "канал" }

// TestBasketExitStrongSignal — сильный единичный Sell −1.0 при прибыли ≥1% закрывает
// позицию в тот же бар (кэш сигналов), не дожидаясь сползания.
func TestBasketExitStrongSignal(t *testing.T) {
	var candles []moex.Candle
	cur := time.Date(2025, 3, 3, 10, 0, 0, 0, msk)
	var ai []float64
	for i := 0; i < 60; i++ {
		p := 100.0
		if i < 30 {
			p = 100.0 + float64(i)*0.1 // рост к пику 102.9 (+2.9%)
		} else {
			p = 102.9 - float64(i-30)*0.05
		}
		if cur.Hour() >= 15 {
			cur = cur.Add(18 * time.Hour)
		}
		candles = append(candles, moex.Candle{Begin: cur, Close: p, Open: p, High: p, Low: p, Volume: 1_000_000})
		ai = append(ai, 1.0)
		cur = cur.Add(5 * time.Minute)
	}
	stocks := []BasketStock{{Ticker: "SMLT", Lot: 1, Candles: candles, AI: ai, WarmupBars: 5}}
	run := func(strong float64) *BasketResult {
		ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
		p := BasketParams{
			Initial: 1_000_000, Cost: execution.Default(), Risk: risk.DefaultConfig(),
			MinStopPct: 0.005, Intraday: true, MinScore: 0.6,
			AIScoreMin: 0.6, ExitSignalStrong: strong, MinExitProfit: 0.01,
		}
		p.Signals = PrecomputeSignals(ind, stocks, p)
		return RunBasket(ind, stocks, p)
	}
	on := run(1.0)
	off := run(0)
	if on.Full.Trades == 0 || off.Full.Trades == 0 {
		t.Fatalf("ожидались сделки: on=%d off=%d", on.Full.Trades, off.Full.Trades)
	}
	// С флагом выход должен случиться РАНЬШЕ (на баре «пика»), без — позже/по EOD.
	if on.Trades[0].ExitTime > off.Trades[0].ExitTime {
		t.Fatalf("сильный сигнал против должен выходить раньше: %d > %d",
			on.Trades[0].ExitTime, off.Trades[0].ExitTime)
	}
}
