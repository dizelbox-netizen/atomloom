package backtest

import (
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

var msk = time.FixedZone("MSK", 3*60*60)

// flipInd — наивная стратегия: первые 10 баров Buy, потом Sell (для теста).
type flipInd struct{}

func (flipInd) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices)%20 < 10 {
		return strategy.Buy, ""
	}
	return strategy.Sell, ""
}

// mkCandles строит свечи из цен закрытия (ежедневно с start, по МСК).
func mkCandles(prices []float64, start time.Time) []moex.Candle {
	out := make([]moex.Candle, len(prices))
	for i, p := range prices {
		out[i] = moex.Candle{Begin: start.AddDate(0, 0, i), Close: p, Volume: 1_000_000}
	}
	return out
}

func TestBasketTradesAndProfit(t *testing.T) {
	var prices []float64
	px := 100.0
	for i := 0; i < 40; i++ { // монотонный рост: любые Buy затем Sell дают прибыль
		prices = append(prices, px)
		px += 2
	}
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "GAZP", Lot: 1, Candles: mkCandles(prices, start)}}

	res := RunBasket(flipInd{}, stocks, BasketParams{
		Initial:    100_000,
		Cost:       execution.Default(),
		Risk:       risk.DefaultConfig(),
		Trailing:   true,
		MinStopPct: 0.005,
		BuyBias:    0.002,
		SellBias:   0.002,
	})
	if res.Full.Trades == 0 {
		t.Fatalf("ожидали сделки, got 0 (capital=%.2f)", res.Full.Capital)
	}
	// Монотонный рост и чередование Buy/Sell должны дать прибыль после издержек.
	if res.Full.Capital <= 100_000 {
		t.Fatalf("при росте стратегия должна быть прибыльной, capital=%.2f", res.Full.Capital)
	}
	if res.Full.TotalRetPct <= 0 {
		t.Fatalf("доходность должна быть положительной, got %.2f%%", res.Full.TotalRetPct)
	}
	if res.Dates != 40 {
		t.Fatalf("просимуллировано баров = %d, ожидали 40", res.Dates)
	}
}

func TestBasketIntradayExitsDaily(t *testing.T) {
	prices := []float64{100, 101, 102, 103, 104} // каждый день +1
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, Candles: mkCandles(prices, start)}}

	res := RunBasket(flipInd{}, stocks, BasketParams{
		Initial:  100_000,
		Cost:     execution.Default(),
		Risk:     risk.DefaultConfig(),
		Trailing: true,
		Intraday: true, // позиции должны закрываться в конце каждого дня
		BuyBias:  0.002,
		SellBias: 0.002,
	})
	if res.Full.Trades == 0 {
		t.Fatalf("внутридневной прогон должен дать сделки, got 0")
	}
}
