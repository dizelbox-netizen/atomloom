package strategy

// Файл bounce.go — стратегия «отскок от уровня». Цена касается недавнего уровня
// поддержки/сопротивления и разворачивается (бычья/медвежья свеча, перепроданность
// или перекупленность RSI) — классический отскок от горизонтального уровня.

import (
	"fmt"
	"math"
)

// bounce — отскок от уровня поддержки/сопротивления.
type bounce struct {
	Period  int     // окно поиска уровня
	ATRMult float64 // зона уровня в единицах ATR (как близко цена должна подойти)
}

func (s bounce) Name() string { return "отскок-уровень" }

func (s bounce) Evaluate(cs []Candle) Result {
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
	// Бычий отскок: цена подошла к поддержке (±зона) и развернулась вверх.
	if last.Low <= support+s.ATRMult*atr && last.Close > support {
		ok := isBullReversal(cs) || rsiLow(cs, 14, 32)
		if ok {
			// сила отскока — доля отскока относительно ATR от уровня.
			score := clamp((last.Close-support)/(3*atr), 0, 1)
			if score >= 0.3 {
				r.Signal, r.Fired, r.Score = Buy, true, score
				r.Detail = fmt.Sprintf("отскок от поддержки %.2f, закрытие %.2f (%.2f×ATR выше)", support, last.Close, (last.Close-support)/atr)
			}
			return r
		}
	}
	// Медвежий отскок: цена подошла к сопротивлению и развернулась вниз.
	if last.High >= resist-s.ATRMult*atr && last.Close < resist {
		ok := isBearReversal(cs) || rsiHigh(cs, 14, 68)
		if ok {
			score := clamp((resist-last.Close)/(3*atr), 0, 1)
			if score >= 0.3 {
				r.Signal, r.Fired, r.Score = Sell, true, -score
				r.Detail = fmt.Sprintf("отскок от сопротивления %.2f, закрытие %.2f (%.2f×ATR ниже)", resist, last.Close, (resist-last.Close)/atr)
			}
		}
	}
	return r
}

// rsiLow — RSI(period) ниже порога (перепроданность у поддержки).
func rsiLow(cs []Candle, period int, thr float64) bool {
	p := Closes(cs)
	if len(p) < period+1 {
		return false
	}
	r := RSI(p, period)
	return !math.IsNaN(r) && r < thr
}

// rsiHigh — RSI(period) выше порога (перекупленность у сопротивления).
func rsiHigh(cs []Candle, period int, thr float64) bool {
	p := Closes(cs)
	if len(p) < period+1 {
		return false
	}
	r := RSI(p, period)
	return !math.IsNaN(r) && r > thr
}
