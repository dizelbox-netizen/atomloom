package strategy

import (
	"fmt"
)

// Supertrend — трендовая стратегия на основе ATR с чёткими «динамическими стопами»
// (переворот стопов по классике трейдинга). Строит верхнюю и нижнюю границы
// полосы от цены ± множитель·ATR; направление тренда меняется, когда цена
// пересекает текущий стоп — это и есть сигнал покупки/продажи.
type Supertrend struct {
	Period int     // период ATR (по умолчанию 10)
	Mult   float64 // множитель ATR для полосы (по умолчанию 3)
}

// NewSupertrend создаёт стратегию со значениями по умолчанию.
func NewSupertrend() *Supertrend {
	return &Supertrend{Period: 10, Mult: 3}
}

func (s *Supertrend) need() int { return s.Period + 3 }

// supertrend возвращает текущий стоп и направление: true — в восходящем тренде.
func supertrend(c []Candle, period int, mult float64) (st float64, bullish bool) {
	n := len(c)
	stPrev := c[0].Close
	trendUp := true
	for i := 1; i < n; i++ {
		atr := ATR(c[:i+1], period)
		// базовая точка для стопа от среднего диапазона бара
		base := (c[i].High + c[i].Low) / 2.0
		upper := base + mult*atr
		lower := base - mult*atr
		if trendUp {
			// стоп не может опуститься ниже предыдущего
			cs := lower
			if i > 1 && stPrev > cs {
				cs = stPrev
			}
			// переворот в медвежий, если цена закрытия ушла под стоп
			if c[i].Close < cs {
				trendUp = false
				stPrev = upper
			} else {
				stPrev = cs
			}
		} else {
			cs := upper
			if i > 1 && stPrev < cs {
				cs = stPrev
			}
			if c[i].Close > cs {
				trendUp = true
				stPrev = lower
			} else {
				stPrev = cs
			}
		}
	}
	return stPrev, trendUp
}

func (s *Supertrend) SignalCandles(candles []Candle) (Signal, string) {
	if len(candles) < s.need() {
		return Hold, fmt.Sprintf("недостаточно данных для расчёта (нужно >= %d свечей, есть %d)", s.need(), len(candles))
	}
	// Направление на текущем и предыдущем баре — ищем переворот.
	curST, curUp := supertrend(candles, s.Period, s.Mult)
	reason := fmt.Sprintf("Supertrend %.2f | ATR%d %.2f | множитель %.1f",
		curST, s.Period, ATR(candles, s.Period), s.Mult)

	// переворот: предыдущий бар был в другом направлении.
	prevUp := supertrendUp(candles[:len(candles)-1], s.Period, s.Mult)
	switch {
	case curUp && !prevUp:
		return Buy, reason + " | переворот стопа вверх (вход в восходящий тренд)"
	case !curUp && prevUp:
		return Sell, reason + " | переворот стопа вниз (вход в нисходящий тренд)"
	case curUp:
		return Hold, reason + " | устойчивый восходящий тренд"
	default:
		return Hold, reason + " | устойчивый нисходящий тренд"
	}
}

func (s *Supertrend) ScoreCandles(candles []Candle) float64 {
	if len(candles) < s.need() {
		return 0
	}
	_, up := supertrend(candles, s.Period, s.Mult)
	if up {
		return 1
	}
	return -1
}

// supertrendUp возвращает только направление тренда (для проверки переворота).
func supertrendUp(c []Candle, period int, mult float64) bool {
	_, up := supertrend(c, period, mult)
	return up
}
