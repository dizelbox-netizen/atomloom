package strategy

import "fmt"

// Combined — комбинированная стратегия: SMA-кроссовер + RSI.
//
// Логика сигналов:
//   - Буллиш: быстрая SMA выше медленной И RSI < 70 (не перекуплено) И цена выше быстрой SMA → ПОКУПАТЬ
//   - Бирриш: быстрая SMA ниже медленной И RSI > 30 (не перепроданно) И цена ниже быстрой SMA → ПРОДАВАТЬ
//   - Иначе → НЕ ТОРГОВАТЬ
type Combined struct {
	Fast int // период быстрой SMA
	Slow int // период медленной SMA
	RSI  int // период RSI
}

// NewCombined создаёт стратегию с разумными значениями по умолчанию.
func NewCombined() Indicator {
	return &Combined{Fast: 9, Slow: 21, RSI: 14}
}

func (s *Combined) Signal(prices []float64) (Signal, string) {
	if len(prices) < s.Slow+1 {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.Slow+1, len(prices))
	}

	fast := SMA(prices, s.Fast)
	slow := SMA(prices, s.Slow)
	rsi := RSI(prices, s.RSI)
	last := prices[len(prices)-1]

	reason := fmt.Sprintf(
		"цена %.2f | SMA%d %.2f | SMA%d %.2f | RSI %.1f",
		last, s.Fast, fast, s.Slow, slow, rsi,
	)

	switch {
	case fast > slow && rsi < 70 && last > fast:
		return Buy, reason + " | восходящий тренд, не перекуплено"
	case fast < slow && rsi > 30 && last < fast:
		return Sell, reason + " | нисходящий тренд, не перепроданно"
	case rsi >= 70:
		return Hold, reason + " | RSI в зоне перекупленности (>70) — вход рискован"
	case rsi <= 30:
		return Hold, reason + " | RSI в зоне перепроданности (<30) — тренд может развернуться"
	default:
		return Hold, reason + " | тренд неопределён"
	}
}
