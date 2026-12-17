package strategy

import (
	"fmt"
)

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

// MACD — стратегия на осцилляторе MACD и его сигнальной линии.
//
// Логика:
//   - ПОКУПАТЬ — линия MACD пересекает сигнальную снизу вверх (восходящий сигнал);
//   - ПРОДАВАТЬ — линия MACD пересекает сигнальную сверху вниз;
//   - иначе — НЕ ТОРГОВАТЬ.
type MACD struct {
	Fast         int // быстрая EMA (по умолчанию 12)
	Slow         int // медленная EMA (по умолчанию 26)
	SignalPeriod int // сигнальная EMA MACD (по умолчанию 9)
}

// NewMACD создаёт стратегию MACD со значениями по умолчанию (12/26/9).
func NewMACD() Indicator {
	return &MACD{Fast: 12, Slow: 26, SignalPeriod: 9}
}

func (m *MACD) Signal(prices []float64) (Signal, string) {
	if len(prices) < m.Slow+m.SignalPeriod+2 {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", m.Slow+m.SignalPeriod+2, len(prices))
	}
	line := MACDLine(prices, m.Fast, m.Slow)
	sig := EMA(line, m.SignalPeriod)
	last := len(prices) - 1
	reason := fmt.Sprintf("MACD %.4f | сигнал %.4f | гист. %.4f",
		line[last], sig[last], line[last]-sig[last])

	if line[last] > sig[last] && line[last-1] <= sig[last-1] {
		return Buy, reason + " | линия MACD пересекла сигнальную вверх"
	}
	if line[last] < sig[last] && line[last-1] >= sig[last-1] {
		return Sell, reason + " | линия MACD пересекла сигнальную вниз"
	}
	return Hold, reason
}

// Bollinger — стратегия возврата к среднему (mean-reversion) по полосам Боллинджера.
//
// Логика:
//   - ПОКУПАТЬ — цена пересекает нижнюю полосу сверху вниз (перепроданность → отскок);
//   - ПРОДАВАТЬ — цена пересекает верхнюю полосу снизу вверх (перекупленность);
//   - иначе — НЕ ТОРГОВАТЬ.
type Bollinger struct {
	Period int     // окно скользящего среднего (по умолчанию 20)
	Mult   float64 // множитель стандартного отклонения (по умолчанию 2)
}

// NewBollinger создаёт стратегию Bollinger со значениями по умолчанию (20, 2).
func NewBollinger() Indicator {
	return &Bollinger{Period: 20, Mult: 2}
}

func (b *Bollinger) Signal(prices []float64) (Signal, string) {
	n := len(prices)
	if n < b.Period+2 {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", b.Period+2, n)
	}
	last := n - 1
	prev := n - 2
	_, uPrev, lPrev := BollingerBands(prices, b.Period, b.Mult, prev)
	mid, upper, lower := BollingerBands(prices, b.Period, b.Mult, last)
	reason := fmt.Sprintf("цена %.2f | SMA%d %.2f | верх %.2f | низ %.2f",
		prices[last], b.Period, mid, upper, lower)

	if prices[prev] > lPrev && prices[last] < lower {
		return Buy, reason + " | цена ушла ниже нижней полосы (перепроданность)"
	}
	if prices[prev] < uPrev && prices[last] > upper {
		return Sell, reason + " | цена ушла выше верхней полосы (перекупленность)"
	}
	return Hold, reason
}
