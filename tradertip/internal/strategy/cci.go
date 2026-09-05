package strategy

import (
	"fmt"
)

// CCI — стратегия на индексе товарного канала (Commodity Channel Index).
// CCI измеряет отклонение типичной цены от её скользящего среднего с учётом
// размаха бара. Пробой +100 — сильный восходящий импульс; −100 — нисходящий.
// Экстремумы CCI (>200/<−200) трактуются как перегрев и сигнализируют о развороте.
type CCI struct {
	Period int     // окно CCI (по умолчанию 20)
	Upper  float64 // порог импульса (по умолчанию 100)
	Lower  float64 // порог экстремума / разворота (по умолчанию 200)
}

// NewCCI создаёт стратегию со значениями по умолчанию.
func NewCCI() *CCI {
	return &CCI{Period: 20, Upper: 100, Lower: 200}
}

func (s *CCI) need() int { return s.Period + 1 }

func (s *CCI) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	prev := CCIValue(candles[:len(candles)-1], s.Period)
	cur := CCIValue(candles, s.Period)
	reason := fmt.Sprintf("CCI %.1f | импульс |%.0f|, разворот |%.0f|", cur, s.Upper, s.Lower)

	switch {
	case prev < s.Upper && cur >= s.Upper:
		return Buy, reason + " | пробой +100 вверх (восходящий импульс)"
	case prev > -s.Upper && cur <= -s.Upper:
		return Sell, reason + " | пробой −100 вниз (нисходящий импульс)"
	case cur > s.Lower:
		return Hold, reason + " | CCI сильно перегрет (>+200) — риск отката"
	case cur < -s.Lower:
		return Hold, reason + " | CCI глубоко в минусе (<−200) — риск отскока"
	default:
		return Hold, reason + " | импульс слабый"
	}
}

// Score возвращает балл силы по величине и знаку CCI (нормированный на порог).
func (s *CCI) ScoreCandles(candles []Candle) float64 {
	if len(candles) < s.need() {
		return 0
	}
	cci := CCIValue(candles, s.Period)
	return clamp(cci/s.Upper, -1, 1)
}
