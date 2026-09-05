package strategy

import "fmt"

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
