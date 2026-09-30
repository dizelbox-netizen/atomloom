package strategy

// Файл falsebreak.go — стратегия «ложный пробой». Цена прокалывает уровень
// поддержки/сопротивления, но закрывается обратно внутри диапазона — ложный
// пробой (ловушка), который обычно разворачивает движение. Ложный пробой вниз
// → бычий сигнал, ложный пробой вверх → медвежий.

import (
	"fmt"
	"math"
)

// falseBreak — ложный пробой уровня с возвратом.
type falseBreak struct {
	Period  int     // окно уровней
	ATRMult float64 // порог глубины прокола в ATR (меньше — «фейковее»)
}

func (s falseBreak) Name() string { return "ложный-пробой" }

// falseBreakLookback — за сколько последних баров ищем прокол.
const falseBreakLookback = 3

func (s falseBreak) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Period+5 {
		return r
	}
	support := swingLow(cs, s.Period)
	resist := swingHigh(cs, s.Period)
	if math.IsNaN(support) || math.IsNaN(resist) {
		return r
	}
	last := cs[n-1]
	atr := ATR(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	// Ложный пробой ВНИЗ → бычий: был прокол ниже поддержки, последняя свеча закрылась
	// обратно внутри (над поддержкой). Это и есть «покупка после резкого падения»: прокол
	// дна + возврат. Сила сильнее, когда возврат идёт на объёме (RVOL ≥1.2 — покупатели
	// пришли) или после перепроданности RSI(2)<15 (паника — кандидат на отскок).
	if piercedBelow(cs, support) && last.Close > support {
		depth := (support - minLow(cs)) / atr // глубина прокола в ATR (малый = ложный)
		score := clamp(1.0-depth/2.0, 0.25, 0.95)
		bump := rvolLast(cs, 5) >= 1.2
		panic := rsiLow(cs, 2, 15)
		if bump {
			score = clamp(score+0.12, 0.25, 0.95) // объёмный возврат — сильнее
		}
		if panic {
			score = clamp(score+0.1, 0.25, 0.95) // дно после паники — сильнее
		}
		r.Signal, r.Fired, r.Score = Buy, true, score
		r.Detail = fmt.Sprintf("ложный пробой вниз поддержки %.2f, захлопнут %.2f (глубина %.2f×ATR)%s", support, last.Close, depth, detailBoost(bump, panic))
		return r
	}
	// Ложный пробой ВВЕРХ → медвежий.
	if piercedAbove(cs, resist) && last.Close < resist {
		depth := (maxHigh(cs) - resist) / atr
		score := clamp(1.0-depth/2.0, 0.25, 0.95)
		bump := rvolLast(cs, 5) >= 1.2
		bubble := rsiHigh(cs, 2, 85)
		if bump {
			score = clamp(score+0.12, 0.25, 0.95)
		}
		if bubble {
			score = clamp(score+0.1, 0.25, 0.95) // вершина после перекупленности — сильнее
		}
		r.Signal, r.Fired, r.Score = Sell, true, -score
		r.Detail = fmt.Sprintf("ложный пробой вверх сопротивления %.2f, захлопнут %.2f (глубина %.2f×ATR)%s", resist, last.Close, depth, detailBoost(bump, bubble))
	}
	return r
}

func piercedBelow(cs []Candle, level float64) bool {
	for i := len(cs) - falseBreakLookback; i < len(cs); i++ {
		if cs[i].Low < level {
			return true
		}
	}
	return false
}

func piercedAbove(cs []Candle, level float64) bool {
	for i := len(cs) - falseBreakLookback; i < len(cs); i++ {
		if cs[i].High > level {
			return true
		}
	}
	return false
}

func minLow(cs []Candle) float64 {
	m := math.Inf(1)
	for i := len(cs) - falseBreakLookback; i < len(cs); i++ {
		if cs[i].Low < m {
			m = cs[i].Low
		}
	}
	return m
}

func maxHigh(cs []Candle) float64 {
	m := math.Inf(-1)
	for i := len(cs) - falseBreakLookback; i < len(cs); i++ {
		if cs[i].High > m {
			m = cs[i].High
		}
	}
	return m
}
