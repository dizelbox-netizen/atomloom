package strategy

import (
	"fmt"
)

// StochRSI — стратегия на стохастике RSI: комбинация чувствительности RSI с
// нормализацией стохастика по собственному диапазону. Ловите развороты: покупка,
// когда %K выходит из зоны перепроданности и пересекает %D снизу вверх; продажа —
// при выходе из перекупленности и пересечении %D сверху вниз. (См. теорию
// торговых систем «лучших практик» трейдеров.)
type StochRSI struct {
	K     int     // окно стохастика (по умолчанию 14)
	Lower float64 // порог перепроданности (по умолчанию 20)
	Upper float64 // порог перекупленности (по умолчанию 80)
}

// NewStochRSI создаёт стратегию со значениями по умолчанию.
func NewStochRSI() *StochRSI {
	return &StochRSI{K: 14, Lower: 20, Upper: 80}
}

// need — минимальное число свечей (RSI 14 + окно K + запас на %D).
func (s *StochRSI) need() int { return 14 + s.K + 3 }

func (s *StochRSI) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	k, d := StochRSIValue(candles, s.K)
	reason := fmt.Sprintf("StochRSI %%K %.1f | %%D %.1f | препроданность <%.0f | перекупленность >%.0f",
		k, d, s.Lower, s.Upper)
	switch {
	case k > s.Lower && d > s.Lower && k > d:
		return Buy, reason + " | %K выходит из перепроданности и растёт над %D"
	case k < s.Upper && d < s.Upper && k < d:
		return Sell, reason + " | %K уходит из перекупленности и падает под %D"
	default:
		return Hold, reason + " | момент стохастика неопределён"
	}
}

// Score возвращает балл силы: выше 0 при растущем стохастике (бычий момент),
// ниже — при падающем; зоны экстремумов учитывают разворот (mean-reversion).
func (s *StochRSI) ScoreCandles(candles []Candle) float64 {
	if len(candles) < s.need() {
		return 0
	}
	k, _ := StochRSIValue(candles, s.K)
	// 50 — нейтраль: k>50 бычий, k<50 медвежий.
	return clamp((k-50)/50, -1, 1)
}
