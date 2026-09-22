package strategy

// Файл trendbounce.go — стратегия «отскок по тренду». В восходящем тренде
// (цена выше медленной SMA, SMA растёт) ждём откат к быстрой скользящей и отскок
// вверх — покупка на откате в направлении тренда. Зеркально в нисходящем тренде.

import (
	"fmt"
	"math"
)

// trendBounce — откат к скользящей в направлении тренда.
type trendBounce struct {
	Fast    int     // быстрая EMA (линия отката)
	Slow    int     // медленная SMA (определение тренда)
	ATRMult float64 // порог «отката» в ATR (насколько близко цена подошла к линии)
}

func (s trendBounce) Name() string { return "отскок-тренд" }

func (s trendBounce) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Slow+5 {
		return r
	}
	prices := Closes(cs)
	last := cs[n-1]
	smaNow := SMA(prices, s.Slow)
	smaPrev := SMA(prices[:n-1], s.Slow)
	if math.IsNaN(smaNow) || math.IsNaN(smaPrev) {
		return r
	}
	ema := EMA(prices, s.Fast)
	if len(ema) == 0 {
		return r
	}
	emaFast := ema[len(ema)-1]
	atr := ATR(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}

	// Бычий откат: восходящий тренд (цена > SMA, SMA растёт), откат к растущей EMA и
	// бычий отскок над ней.
	if last.Close > smaNow && smaNow > smaPrev && emaFast > smaPrev {
		if last.Low <= emaFast+s.ATRMult*atr && last.Close > emaFast && last.Close >= (last.High+last.Low)/2 {
			score := clamp((last.Close-emaFast)/(2*atr), 0.3, 1)
			r.Signal, r.Fired, r.Score = Buy, true, score
			r.Detail = fmt.Sprintf("откат по тренду к EMA%d=%.2f, отскок %.2f (SMA%d=%.2f)", s.Fast, emaFast, last.Close, s.Slow, smaNow)
			return r
		}
	}
	// Медвежий откат: нисходящий тренд, откат вверх к падающей EMA и отбой вниз.
	if last.Close < smaNow && smaNow < smaPrev && emaFast < smaPrev {
		if last.High >= emaFast-s.ATRMult*atr && last.Close < emaFast && last.Close <= (last.High+last.Low)/2 {
			score := clamp((emaFast-last.Close)/(2*atr), 0.3, 1)
			r.Signal, r.Fired, r.Score = Sell, true, -score
			r.Detail = fmt.Sprintf("откат по тренду к EMA%d=%.2f, отбой %.2f (SMA%d=%.2f)", s.Fast, emaFast, last.Close, s.Slow, smaNow)
		}
	}
	return r
}
