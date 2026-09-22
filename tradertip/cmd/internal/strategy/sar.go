package strategy

import (
	"fmt"
)

// SAR — стратегия на Parabolic SAR (стоп-и-разворот Уайлдера). SAR — точка,
// движущаяся вдоль цены и служащая динамическим стопом: при восходящем тренде
// находится под ценой, при нисходящем — над ней. Переворот SAR через цену —
// сигнал разворота (покупка/продажа).
type SAR struct {
	AF    float64 // шаг ускорения (по умолчанию 0.02)
	AFMax float64 // предел ускорения (по умолчанию 0.2)
}

// NewSAR создаёт стратегию со значениями по умолчанию.
func NewSAR() *SAR {
	return &SAR{AF: 0.02, AFMax: 0.2}
}

func (s *SAR) need() int { return 4 }

func (s *SAR) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	curSAR, curUp := PSAR(candles, s.AF, s.AFMax)
	_, prevUp := PSAR(candles[:len(candles)-1], s.AF, s.AFMax)
	last := candles[len(candles)-1].Close
	reason := fmt.Sprintf("SAR %.2f | цена %.2f | направление %s",
		curSAR, last, dirWord(curUp))

	switch {
	case curUp && !prevUp:
		return Buy, reason + " | SAR развернулся вниз под цену (восходящий сигнал)"
	case !curUp && prevUp:
		return Sell, reason + " | SAR развернулся вверх над ценой (нисходящий сигнал)"
	default:
		return Hold, reason + " | направление SAR стабильно"
	}
}

func dirWord(up bool) string {
	if up {
		return "восходящее"
	}
	return "нисходящее"
}

// Score возвращает балл по направлению SAR и расстоянию до цены.
func (s *SAR) ScoreCandles(candles []Candle) float64 {
	if len(candles) < s.need() {
		return 0
	}
	sar, up := PSAR(candles, s.AF, s.AFMax)
	last := candles[len(candles)-1].Close
	if last <= 0 {
		return 0
	}
	if up {
		return clamp((last-sar)/last*20, 0, 1)
	}
	return clamp((sar-last)/last*20, 0, 1) * -1
}
