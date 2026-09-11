package strategy

// Файл volume.go — стратегия «торговля по объёмам». Высокий относительный объём
// (RVOL) в сочетании с направленным закрытием интерпретируется как накопление
// (покупка) или распределение (продажа) крупным участником.

import (
	"fmt"
	"math"
)

// volume — подтверждение движения объёмом.
type volume struct {
	RVOLThr float64 // порог относительного объёма
	Window  int     // окно для оценки направления (SMA)
}

func (s volume) Name() string { return "объёмы" }

func (s volume) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < 15 {
		return r
	}
	rvol := rvolLast(cs, 5)
	if rvol < s.RVOLThr {
		return r
	}
	last := cs[n-1]
	prev := cs[n-2]
	atr := ATR(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	move := (last.Close - prev.Close) / atr // движение в ATR
	// Бычий объём: закрытие вверх + закрытие в верхней половине бара.
	if move > 0.3 && last.Close >= (last.High+last.Low)/2 {
		score := clamp((rvol-s.RVOLThr)/(2*s.RVOLThr)+0.4, 0.4, 1)
		r.Signal, r.Fired, r.Score = Buy, true, score
		r.Detail = fmt.Sprintf("объём %.2f×RVOL, бычье закрытие (+%.2f×ATR)", rvol, move)
		return r
	}
	// Медвежий объём: закрытие вниз + закрытие в нижней половине бара.
	if move < -0.3 && last.Close <= (last.High+last.Low)/2 {
		score := clamp((rvol-s.RVOLThr)/(2*s.RVOLThr)+0.4, 0.4, 1)
		r.Signal, r.Fired, r.Score = Sell, true, -score
		r.Detail = fmt.Sprintf("объём %.2f×RVOL, медвежье закрытие (%.2f×ATR)", rvol, move)
	}
	return r
}
