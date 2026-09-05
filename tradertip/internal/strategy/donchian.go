package strategy

import (
	"fmt"
)

// Donchian — стратегия «пробоя канала Дончиана» (класика трендовых систем,
// например, «линия тёртла»). Покупка — закрытие выше максимума за период
// (пробой восходящего канала); продажа — закрытие ниже минимума за период.
type Donchian struct {
	Period int // окно канала (по умолчанию 20)
}

// NewDonchian создаёт стратегию со значениями по умолчанию.
func NewDonchian() *Donchian {
	return &Donchian{Period: 20}
}

func (s *Donchian) need() int { return s.Period + 1 }

func (s *Donchian) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	hi := DonchianHigh(candles, s.Period)
	lo := DonchianLow(candles, s.Period)
	last := candles[len(candles)-1].Close
	reason := fmt.Sprintf("цена %.2f | канал%d верх %.2f низ %.2f", last, s.Period, hi, lo)
	switch {
	case last > hi:
		return Buy, reason + " | пробой максимума канала вверх"
	case last < lo:
		return Sell, reason + " | пробой минимума канала вниз"
	default:
		return Hold, reason + " | цена внутри канала"
	}
}

// Score возвращает позицию цены внутри недавнего диапазона: выше середины —
// бычий пробой, ниже — медвежий.
func (s *Donchian) ScoreCandles(candles []Candle) float64 {
	n := len(candles)
	if n < s.need() {
		return 0
	}
	hi := DonchianHigh(candles, s.Period)
	lo := DonchianLow(candles, s.Period)
	last := candles[n-1].Close
	if hi == lo {
		return 0
	}
	return clamp((last-lo)/(hi-lo)*2-1, -1, 1)
}
