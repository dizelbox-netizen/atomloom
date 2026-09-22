package strategy

// Файл pivot.go — стратегия «точки пивот». По агрегированному «предыдущему
// периоду» (минимум/максимум/закрытие за окно) строим классические уровни пивот
// P/S1/S2/R1/R2 и торгуем отскок от поддержки S1/S2 (покупка) или от сопротивления
// R1/R2 (продажа).

import (
	"fmt"
	"math"
)

// pivot — отскок от уровней пивот.
type pivot struct {
	AVOLThr float64 // порог среднего объёма (необязателен, резерв)
}

func (s pivot) Name() string { return "пивот" }

// pivotWindow — окно «предыдущего периода» для расчёта пивотов.
const pivotWindow = 20

// pivotTol — допуск касания уровня в долях от высоты H-L.
const pivotTol = 0.04

func (s pivot) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < pivotWindow+5 {
		return r
	}
	hi := swingHigh(cs, pivotWindow)
	lo := swingLow(cs, pivotWindow)
	pc := cs[n-pivotWindow-1].Close // «закрытие предыдущего периода»
	if math.IsNaN(hi) || math.IsNaN(lo) || hi <= lo {
		return r
	}
	p := (hi + lo + pc) / 3
	r1 := 2*p - lo
	s1 := 2*p - hi
	r2 := p + (hi - lo)
	s2 := p - (hi - lo)
	last := cs[n-1]
	atr := ATR(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = (hi - lo) * 0.05
	}

	// Покупка: касание поддержки S1/S2 и удержание над ней.
	for _, sup := range []float64{s2, s1} {
		if last.Low <= sup+pivotTol*(hi-lo) && last.Close > sup {
			score := clamp(1.0-math.Abs(last.Close-sup)/atr/3.0, 0.3, 1)
			r.Signal, r.Fired, r.Score = Buy, true, score
			r.Detail = fmt.Sprintf("отскок от пивота-поддержки %.2f (S1=%.2f S2=%.2f), закрытие %.2f", sup, s1, s2, last.Close)
			return r
		}
	}
	// Продажа: касание сопротивления R1/R2 и отбой под ним.
	for _, res := range []float64{r2, r1} {
		if last.High >= res-pivotTol*(hi-lo) && last.Close < res {
			score := clamp(1.0-math.Abs(last.Close-res)/atr/3.0, 0.3, 1)
			r.Signal, r.Fired, r.Score = Sell, true, -score
			r.Detail = fmt.Sprintf("отбой от пивота-сопротивления %.2f (R1=%.2f R2=%.2f), закрытие %.2f", res, r1, r2, last.Close)
			return r
		}
	}
	return r
}
