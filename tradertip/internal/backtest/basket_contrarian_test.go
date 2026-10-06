package backtest

import (
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// bearInd — технабор-заглушка: постоянная ПРОДАЖА с баллом −0.75 (медвежий фон);
// ИИ-сигнал задаётся BasketStock.AI (проверка противофонового входа).
type bearInd struct{}

func (bearInd) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) < 2 {
		return strategy.Hold, ""
	}
	return strategy.Sell, "медвежий фон"
}

func (bearInd) Score(prices []float64) float64 {
	if len(prices) < 2 {
		return 0
	}
	return -0.75
}

func (bearInd) Name() string { return "медвежий фон" }

// aiSet — набор-заглушка для PrecomputeSignals? Противофоновый путь проверяем
// напрямую RunBasket с ИИ-массивом (не Set): сигналы оценит RunBasket сам.
// flipAI даёт Sell → кандидатом входа остаётся только ИИ (aiSig ≥ AIScoreMin).

// TestBasketContrarian — противофоновый вход: ИИ BUY 1.0 при медвежьем техфоне
// и сухом объёме. С AIEarlyRelaxSize > 0 — сделка есть (урезанная), без — нет.
func TestBasketContrarian(t *testing.T) {
	var prices []float64
	px := 100.0
	for i := 0; i < 80; i++ { // зигзаг вокруг 100
		prices = append(prices, px)
		if i%10 < 5 {
			px += 0.4
		} else {
			px -= 0.4
		}
	}
	start := time.Date(2025, 3, 3, 10, 0, 0, 0, msk)
	// 5-минутные бары: 12 баров в день (10:00–15:55), N дней

	ai := make([]float64, len(prices))
	for i := range ai {
		ai[i] = 1.0 // модель уверенно «покупает» на каждом баре
	}
	mk := func(relax float64) *BasketResult {
		// собираем 5-м бары с шагом времени и разрывом на ночь
		var candles []moex.Candle
		cur := start
		for i, p := range prices {
			if cur.Hour() >= 15 {
				cur = cur.Add(18 * time.Hour) // перенос на утро следующего дня
			}
			candles = append(candles, moex.Candle{Begin: cur, Close: p, Open: p, High: p + 0.2, Low: p - 0.2, Volume: 1_000_000})
			cur = cur.Add(5 * time.Minute)
			_ = i
		}
		ai = ai[:len(candles)]
		stocks := []BasketStock{{Ticker: "OZON", Lot: 1, Candles: candles, AI: ai, WarmupBars: 40}}
		return RunBasket(bearInd{}, stocks, BasketParams{
			Initial:    1_000_000,
			Cost:       execution.Default(),
			Risk:       risk.DefaultConfig(),
			MinStopPct: 0.005, Intraday: true,
			AIScoreMin: 0.6, MinScore: 0.65, CompositeGate: 0.25, RVOLMin: 0.7,
			ContradictThr: 0.35, AIHardConflictN: 2,
			AIEarlyRelaxSize: relax,
		})
	}
	on := mk(0.5)
	if on.Full.Trades == 0 {
		t.Fatal("противофоновый вход должен давать сделки")
	}
	off := mk(0)
	if off.Full.Trades != 0 {
		t.Fatalf("без ослабления противофоновые входы должны быть заблокированы, получено %d сделок", off.Full.Trades)
	}
}
