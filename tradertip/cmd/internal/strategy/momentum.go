package strategy

// Файл momentum.go — стратегия «моментум»: покупка внутри устоявшегося восходящего
// тренда на откате с возобновлением импульса. Моментум-продолжение — классика
// трендовой торговли: не ловим вершину (не покупаем растянутый разгон), а входим,
// когда цена в тренде откатила к быстрой EMA и снова её восстановила с подтверждением
// объёмом. Продажа — при развороте тренда вниз (закрытие ниже медленного среднего).

import (
	"fmt"
	"math"
)

// momentum — стратегия импульса-продолжения.
type momentum struct {
	Slow       int     // период медленного среднего (трендовый фильтр)
	Fast       int     // период быстрой EMA (откат и его восстановление)
	MomWindow  int     // окно для расчёта импульса (ROC)
	MomMin     float64 // минимальный положительный импульс за окно, доля цены
	RVOL       float64 // порог подтверждающего относительного объёма
	MaxStretch float64 // максимум «растяжения» цены над быстрой EMA в ATR — защита от вершины
	PullBars   int     // окно, в котором ищем откат к быстрой EMA
}

func (s momentum) Name() string { return "моментум" }

func (s momentum) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Slow+3 {
		return r
	}
	cl := Closes(cs)
	last := cs[n-1]
	atr := ATR(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}

	smaCur := meanRange(cl, n-s.Slow, n-1)
	if math.IsNaN(smaCur) {
		return r
	}
	smaPrev := meanRange(cl, n-s.Slow-3, n-4)
	emaS := EMA(cl, s.Slow)[n-1]
	emaF := EMA(cl, s.Fast)[n-1]

	// Медвежий выход: закрытие ниже трендового среднего и ниже предыдущего бара —
	// импульс развернулся, тренд сломан. Даём продажу для фиксации/выхода.
	if last.Close < emaS && last.Close < cs[n-2].Close {
		score := clamp((emaS-last.Close)/(2*atr), 0, 1)
		if score >= 0.3 {
			r.Signal, r.Fired, r.Score = Sell, true, -score
			r.Detail = fmt.Sprintf("моментум развернулся: закрытие %.2f ниже EMA%d (%.2f×ATR)", last.Close, s.Slow, (emaS-last.Close)/atr)
		}
		return r
	}

	// Бычий вход: тренд вверх + откат к быстрой EMA + её восстановление с объёмом.
	if last.Close <= emaS {
		return r // ниже трендового среднего — импульс-продолжение неуместен
	}
	if smaCur <= smaPrev {
		return r // медленное среднее не растёт — тренд не набирает силу
	}
	if emaF <= emaS {
		return r // быстрая ниже медленной — бычья структура нарушена
	}
	if n-1-s.MomWindow < 0 {
		return r
	}
	base := cl[n-1-s.MomWindow]
	if base <= 0 {
		return r
	}
	mom := (last.Close - base) / base
	if mom < s.MomMin {
		return r // импульс за окно слишком слаб
	}

	// Откат к быстрой EMA: хотя бы один бар из последних PullBars коснулся зоны EMA.
	emaFast := EMA(cl, s.Fast)[n-1]
	touch := false
	for i := n - s.PullBars; i < n; i++ {
		if i < 0 {
			continue
		}
		if cs[i].Low <= emaFast+0.5*atr {
			touch = true
			break
		}
	}
	if !touch {
		return r // без отката это погоня за разгоном, а не продолжение тренда
	}
	if last.Close <= emaFast {
		return r // цена ещё не восстановила быструю EMA
	}
	if last.Close <= cs[n-2].Close {
		return r // бар не вырос — возобновления импульса нет
	}

	// Не перегрето над EMA: избыточное растяжение — признаки вершины, не входим.
	stretch := (last.Close - emaFast) / atr
	if stretch > s.MaxStretch {
		return r
	}
	rvol := rvolLast(cs, 5)
	if rvol < s.RVOL {
		return r // движение без объёма ненадёжно
	}

	// Сила: базовая + вклад импульса и объёма (мягкий, без резких скачков балла).
	score := 0.45 + clamp(mom/(4*s.MomMin), 0, 0.3) + clamp((rvol-s.RVOL)*0.3, 0, 0.25)
	score = clamp(score, 0, 1)
	if score >= 0.3 {
		r.Signal, r.Fired, r.Score = Buy, true, score
		r.Detail = fmt.Sprintf("моментум %.1f%% за %d, откат к EMA%d, объём %.2f×RVOL, растяжение %.2f×ATR", mom*100, s.MomWindow, s.Fast, rvol, stretch)
	}
	return r
}

// meanRange — среднее цен p[from..to] включительно; NaN при некорректном диапазоне.
func meanRange(p []float64, from, to int) float64 {
	if from < 0 {
		from = 0
	}
	if to >= len(p) {
		to = len(p) - 1
	}
	if to < from {
		return math.NaN()
	}
	s := 0.0
	for i := from; i <= to; i++ {
		s += p[i]
	}
	return s / float64(to-from+1)
}
