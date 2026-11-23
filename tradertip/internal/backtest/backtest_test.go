package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// uptrendStrategy — тривиальная стратегия «всегда покупать», для детерминированных
// тестов на синтетическом тренде.
type alwaysBuy struct{}

func (alwaysBuy) Signal([]float64) (strategy.Signal, string) { return strategy.Buy, "всегда" }

// alwaysSell — стратегия «всегда продавать»: открывает шорт по самой первой свече
// (Score<0), т.е. идеальный вход в начале падения.
type alwaysSell struct{}

func (alwaysSell) Signal([]float64) (strategy.Signal, string) { return strategy.Sell, "всегда" }

// sellThenBuy — Sell первые nSell баров, дальше Buy (для теста покрытия шорта).
type sellThenBuy struct{ nSell int }

func (s sellThenBuy) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) <= s.nSell {
		return strategy.Sell, "коротко"
	}
	return strategy.Buy, "покрытие"
}

func dailyCandles(start float64, step float64, n int) []moex.Candle {
	out := make([]moex.Candle, n)
	t := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	price := start
	for i := 0; i < n; i++ {
		out[i] = moex.Candle{Close: price, Begin: t}
		price += step
		t = t.AddDate(0, 0, 1)
	}
	return out
}

type twoCycle struct{}

func (twoCycle) Signal(prices []float64) (strategy.Signal, string) {
	switch len(prices) {
	case 1, 3:
		return strategy.Buy, "вход"
	case 2, 4:
		return strategy.Sell, "выход"
	}
	return strategy.Hold, ""
}

// intradayCandles строит внутридневные свечи: days торговых дней по perDay баров.
func intradayCandles(start, step float64, days, perDay int) []moex.Candle {
	var out []moex.Candle
	price := start
	for d := 0; d < days; d++ {
		t := time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC).AddDate(0, 0, d)
		for k := 0; k < perDay; k++ {
			out = append(out, moex.Candle{Close: price, Begin: t})
			price += step
			t = t.Add(30 * time.Minute)
		}
	}
	return out
}

func TestEndOfDayIndices(t *testing.T) {
	candles := dailyCandles(100, 1, 5) // 5 отдельных дней
	eod := endOfDayIndices(candles)
	if len(eod) != 5 {
		t.Fatalf("ожидали 5 концов дней, got %v", eod)
	}
	for i, v := range eod {
		if v != i {
			t.Fatalf("индекс %d должен быть %d, got %d", i, i, v)
		}
	}
}

// TestMonteCarloUsesPositionMargin проверяет, что сделки на половину маржи
// влияют на equity вдвое слабее полнослизовых: иначе корзинный Monte Carlo
// завышал риск маленьких позиций.
func TestMonteCarloUsesPositionMargin(t *testing.T) {
	full := MonteCarlo([]Trade{{ReturnPct: 10}}, 100_000, 1000, 0.3, 42)
	half := MonteCarlo([]Trade{{ReturnPct: 10, Margin: 50_000}}, 100_000, 1000, 0.3, 42)
	if math.Abs(full.MedRet-10) > 1e-9 {
		t.Fatalf("полнослизовая сделка ожидалась +10%%, got %.4f%%", full.MedRet)
	}
	if math.Abs(half.MedRet-5) > 1e-9 {
		t.Fatalf("сделка на 50%% маржи ожидалась +5%%, got %.4f%%", half.MedRet)
	}
}

func TestMonteCarloDeterministicAndBounds(t *testing.T) {
	trades := make([]Trade, 40)
	for i := range trades {
		trades[i] = Trade{ReturnPct: 1.0} // все сделки +1%
	}
	mc := MonteCarlo(trades, 100_000, 5000, 0.3, 42)
	if mc.RuinPct != 0 {
		t.Fatalf("при всех прибыльных сделках сливов быть не должно, got %.2f", mc.RuinPct)
	}
	if !(mc.MCDD5 <= mc.MCDD95) {
		t.Fatalf("5-й перцентиль просадки должен быть <= 95-го: %.3f vs %.3f", mc.MCDD5, mc.MCDD95)
	}
	// Воспроизводимость при фикс. seed.
	mc2 := MonteCarlo(trades, 100_000, 5000, 0.3, 42)
	if math.Abs(mc.RuinPct-mc2.RuinPct) >= 1e-9 {
		t.Fatal("Monte Carlo должен быть воспроизводим при фикс. seed")
	}
}

// Calmar — отношение годовой доходности (CAGR) к максимальной просадке. Удвоение
// капитала за год (год. доходность 100%) при просадке 20% даёт Calmar = 5.
func TestCalmarComputed(t *testing.T) {
	got := calmar(100_000, 200_000, 252, 0.2)
	if got < 4.99 || got > 5.01 {
		t.Fatalf("calmar удвоения капитала за год при просадке 20%% ожидали ≈5, got %.3f", got)
	}
	// Просадки нет при прибыли — это лучший риск-профиль, оптимизатор должен
	// видеть его как +Inf, а не как «нулевой» результат.
	if v := calmar(100_000, 150_000, 252, 0); !math.IsInf(v, 1) {
		t.Fatalf("при нулевой просадке и прибыли calmar должен быть +Inf, got %v", v)
	}
}
