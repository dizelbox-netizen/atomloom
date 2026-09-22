package strategy

// Файл channel.go — стратегия «торговля в канале (боковике)». Пока цена движется
// в горизонтальном диапазоне без выраженного тренда, играем возврат к среднему:
// покупка у нижней границы канала, продажа у верхней.

import (
	"fmt"
	"math"
)

// channel — торговля в боковике (возврат к среднему).
type channel struct {
	Period   int     // окно канала
	RangePct float64 // максимальная «боковистость» (размах/среднее) для классификации боковика
}

func (s channel) Name() string { return "канал" }

func (s channel) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Period+5 {
		return r
	}
	k, lo, hi := rangeK(cs, s.Period)
	if math.IsNaN(k) {
		return r
	}
	last := cs[n-1]
	// Боковик: малый размах относительно средней цены (нет сильного тренда).
	mid := (lo + hi) / 2
	if hi <= 0 || (hi-lo)/mid > s.RangePct {
		return r
	}
	// Возврат от нижней границы: %K низкий + закрытие в верхней половине бара.
	// Явные ориентиры на границах канала: тейк-профит у ВЕРХНЕЙ границы, защитный
	// стоп — у НИЖНЕЙ (выход из канала вниз отменяет тезис возврата к среднему).
	if k < 0.25 && last.Close >= (last.High+last.Low)/2 {
		score := clamp((0.35-k)/0.25, 0.3, 1)
		r.Signal, r.Fired, r.Score = Buy, true, score
		r.TP, r.SL = hi, lo
		r.Detail = fmt.Sprintf("канал %.2f–%.2f, %%K=%.2f, покупка у нижней границы", lo, hi, k)
		return r
	}
	// Возврат от верхней границы: %K высокий + закрытие в нижней половине бара.
	// Зеркально для шорта: тейк у НИЖНЕЙ границы (покрытие), стоп у ВЕРХНЕЙ.
	if k > 0.75 && last.Close <= (last.High+last.Low)/2 {
		score := clamp((k-0.65)/0.25, 0.3, 1)
		r.Signal, r.Fired, r.Score = Sell, true, -score
		r.TP, r.SL = lo, hi
		r.Detail = fmt.Sprintf("канал %.2f–%.2f, %%K=%.2f, продажа у верхней границы", lo, hi, k)
	}
	return r
}
