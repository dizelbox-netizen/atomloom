package strategy

// Файл fib.go — стратегия «уровни Фибоначчи». По свежему свингу (High/Low) строим
// уровни коррекции 0.382/0.5/0.618; откат цены к уровню и разворот/удержание
// трактуется как сигнал. Для восходящего движения уровни выступают поддержкой,
// для нисходящего — сопротивлением.

import (
	"fmt"
	"math"
)

// fibonacci — откат к уровням Фибоначчи.
type fibonacci struct {
	Window int // окно свинга (сколько баров назад искать High/Low)
}

func (s fibonacci) Name() string { return "фибоначчи" }

// fibTol — допуск «касания» уровня в долях от высоты свинга.
const fibTol = 0.05

func (s fibonacci) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Window+5 {
		return r
	}
	hi := swingHigh(cs, s.Window)
	lo := swingLow(cs, s.Window)
	if math.IsNaN(hi) || math.IsNaN(lo) || hi <= lo {
		return r
	}
	last := cs[n-1]
	range_ := hi - lo
	tol := range_ * fibTol

	// Бычий откат: цена ушла вниз от недавнего максимума к уровню коррекции и
	// удержалась над ним (подъём после глубокой коррекции).
	levels := []float64{hi - range_*0.618, hi - range_*0.5, hi - range_*0.382}
	for _, lvl := range levels {
		if last.Low <= lvl+tol && last.Close > lvl {
			score := clamp(1.0-math.Abs(hi-last.Close)/range_, 0.3, 1)
			r.Signal, r.Fired, r.Score = Buy, true, score
			r.Detail = fmt.Sprintf("откат к уровню Фибоначчи %.2f (свинг %.2f–%.2f), удержание %.2f", lvl, lo, hi, last.Close)
			return r
		}
	}
	// Медвежий откат: цена отскочила вверх к уровню коррекции нисходящего движения
	// и развернулась вниз (удержание под уровнем).
	for _, lvl := range levels {
		if last.High >= lvl-tol && last.Close < lvl {
			score := clamp(1.0-math.Abs(last.Close-lo)/range_, 0.3, 1)
			r.Signal, r.Fired, r.Score = Sell, true, -score
			r.Detail = fmt.Sprintf("откат к уровню Фибоначчи %.2f (свинг %.2f–%.2f), отбой %.2f", lvl, lo, hi, last.Close)
			return r
		}
	}
	return r
}
