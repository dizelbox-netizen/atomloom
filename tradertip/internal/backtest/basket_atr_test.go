package backtest

import (
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

// runATR — прогон корзины на зигзаге цен с заданными ATR-множителями.
func runATR(t *testing.T, stopK, takeK, trailK float64, mktGate int) *BasketResult {
	t.Helper()
	// Зигзаг: локальные экстремумы на каждом 10-м баре — тренд-фазы и откаты.
	var prices []float64
	px := 100.0
	for i := 0; i < 120; i++ {
		prices = append(prices, px)
		switch {
		case i%20 < 10:
			px *= 1.02
		default:
			px *= 0.99
		}
	}
	start := time.Date(2025, 2, 3, 10, 0, 0, 0, msk)
	stocks := []BasketStock{{Ticker: "GAZP", Lot: 1, Candles: mkCandles(prices, start)}}
	p := BasketParams{
		Initial:    1_000_000,
		Cost:       execution.Default(),
		Risk:       risk.DefaultConfig(),
		Trailing:   true,
		MinStopPct: 0.005,
		BuyBias:    0.002,
		SellBias:   0.002,
		ATRStopK:   stopK, ATRTakeK: takeK, ATRTrailK: trailK,
		MarketRegimeGate: mktGate,
	}
	return RunBasket(flipInd{}, stocks, p)
}

// TestBasketATRMultipliers — ATR-множители меняют поведение (сделки/итог),
// а гейт режима рынка по бенчмарку не паникует и фильтрует входы.
func TestBasketATRMultipliers(t *testing.T) {
	base := runATR(t, 0, 0, 0, 0)
	tight := runATR(t, 0.5, 1.0, 0.5, 0)
	if len(base.Trades) == 0 || len(tight.Trades) == 0 {
		t.Fatalf("нет сделок: базовых %d, ATR %d", len(base.Trades), len(tight.Trades))
	}
	// Тейк 1×ATR вместо 2× стопа должен менять исходы (не равные серии P/L).
	if pnlSum(base.Trades) == pnlSum(tight.Trades) {
		t.Fatalf("ATR-множители не повлияли на прогоны: суммы равны %.2f", pnlSum(base.Trades))
	}
	// Гейт рынка (2 = только тренд) — фильтрует или сохраняет входы, без паники.
	gated := runATR(t, 0, 0, 0, 2)
	if len(gated.Trades) > len(base.Trades) {
		t.Fatalf("гейт режима увеличил число сделок: %d > %d", len(gated.Trades), len(base.Trades))
	}
}

func pnlSum(tr []Trade) float64 {
	s := 0.0
	for _, t := range tr {
		s += t.ReturnPct * t.Margin / 100
	}
	return s
}
