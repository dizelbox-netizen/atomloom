package strategy

// Файл breakout.go — стратегия «пробой и ретест». Пробой диапазона (Donchian)
// с подтверждающим объёмом, затем откат к пробитому уровню и удержание над ним —
// классический сигнал продолжения тренда. Зеркально для пробоя вниз.
//
// Опорный диапазон считается по барам СТРОГО до «окна действия» (последних
// K баров), чтобы пробойная свеча и ретест не «задирали» сам уровень.

import (
	"fmt"
	"math"
)

// breakout — стратегия пробоя и ретеста диапазона.
type breakout struct {
	Period  int     // окно Donchian-канала
	RVOLThr float64 // порог подтверждающего относительного объёма
	// Disabled — стратегия выключена (всегда Hold): движок ставит true вне первых 30 минут
	// торговой сессии, когда пробой считывается по закрытию вчерашнего дня и дальше не нужен.
	Disabled bool
}

func (s breakout) Name() string { return "пробой-ретест" }

// breakoutRetestTol — допустимая близость ретеста к уровню в долях ATR5: цена должна
// коснуться/подойти к пробитому уровню (возврат), но не уйти глубоко внутрь диапазона.
const breakoutRetestTol = 0.5

// EvaluateMTF — трёхшаговый «пробой и ретест» по трём таймфреймам (TradingView manual):
//
//	Шаг 1 (Daily): диапазон = вчерашние High/Low (движок отдаёт только завершённые дневные
//	бары). Над верхней и под нижней границей копится ликвидность (отложенные заявки и стопы
//	других трейдеров) — рынок тянется к уровню, это основа системы.
//	Шаг 2 (M15): цена должна ЗАКРЫТЬСЯ за границей (Close выше вчерашнего High для лонга /
//	ниже вчерашнего Low для шорта), а не просто коснуться — фильтр ложных проколов.
//	Шаг 3 (M5): после пробоя цена возвращается к уровню (ретест); на уровне должна закрыться
//	одна из четырёх разворотных свечей: молот / бычье поглощение (для лонга) или падающая
//	звезда / медвежье поглощение (для шорта) — точка входа.
func (s breakout) EvaluateMTF(c MTFCandles) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	if s.Disabled || len(c.M15) < 2 {
		return r
	}
	daily, m5 := c.Daily, c.M5
	if len(daily) == 0 || len(m5) < 2 {
		return r
	}
	y := daily[len(daily)-1]
	last := m5[len(m5)-1]
	bull, bear := breakoutRetestPatterns(y, m5)
	m15Close := c.M15[len(c.M15)-1].Close
	if bull != "" && m15Close > y.High {
		r.Signal, r.Fired, r.Score = Buy, true, 0.72
		r.Detail = fmt.Sprintf("пробой-ретест: вчерашний диапазон %.2f–%.2f; 15м закрытие %.2f > %.2f; ретест %.2f (%s)",
			y.Low, y.High, m15Close, y.High, last.Close, bull)
	} else if bear != "" && m15Close < y.Low {
		r.Signal, r.Fired, r.Score = Sell, true, -0.72
		r.Detail = fmt.Sprintf("пробой-ретест: вчерашний диапазон %.2f–%.2f; 15м закрытие %.2f < %.2f; ретест %.2f (%s)",
			y.Low, y.High, m15Close, y.Low, last.Close, bear)
	}
	return r
}

// The retest is required independently of the M15 close. Sharing the check
// lets the quote collector prove Hold without reading an irrelevant M15.
func breakoutRetestPatterns(day Candle, m5 []Candle) (bull, bear string) {
	if day.High <= 0 || day.High <= day.Low {
		return "", ""
	}
	last := m5[len(m5)-1]
	atr := ATR(m5, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	tol := atr * breakoutRetestTol
	if last.Low <= day.High+tol {
		if isHammer(last) {
			bull = "молот"
		} else if isBullEngulf(m5) {
			bull = "бычье поглощение"
		}
	}
	if last.High >= day.Low-tol {
		if isShootingStar(last) {
			bear = "падающая звезда"
		} else if isBearEngulf(m5) {
			bear = "медвежье поглощение"
		}
	}
	return bull, bear
}

// isHammer — молот: длинная нижняя тень, закрытие у верха бара (разворотная свеча лонга).
func isHammer(c Candle) bool {
	rg := c.High - c.Low
	if rg <= 0 {
		return false
	}
	lower, upper := c.Close-c.Low, c.High-c.Close
	return lower >= 3*upper && c.Close >= c.High-rg*0.25
}

// isShootingStar — падающая звезда: длинная верхняя тень, закрытие у низа (разворот шорта).
func isShootingStar(c Candle) bool {
	rg := c.High - c.Low
	if rg <= 0 {
		return false
	}
	lower, upper := c.Close-c.Low, c.High-c.Close
	return upper >= 3*lower && c.Close <= c.Low+rg*0.25
}

// isBullEngulf — бычье поглощение (аппроксимация: в модели свечи нет Open): последний бар
// поглощает диапазон предыдущего и закрывается выше его закрытия.
func isBullEngulf(cs []Candle) bool {
	if len(cs) < 2 {
		return false
	}
	b, p := cs[len(cs)-1], cs[len(cs)-2]
	return b.High >= p.High && b.Low <= p.Low && b.Close > p.Close && b.Close > b.Low
}

// isBearEngulf — медвежье поглощение: последний бар поглощает предыдущий и закрывается ниже.
func isBearEngulf(cs []Candle) bool {
	if len(cs) < 2 {
		return false
	}
	b, p := cs[len(cs)-1], cs[len(cs)-2]
	return b.High >= p.High && b.Low <= p.Low && b.Close < p.Close
}

// breakoutRetestBars — ширина «окна действия» (пробой + ретест) в последних барах.
const breakoutRetestBars = 4

func (s breakout) Evaluate(cs []Candle) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	if s.Disabled {
		return r
	}
	n := len(cs)
	if n < s.Period+breakoutRetestBars+2 {
		return r
	}
	// Опорный диапазон — по барам до окна действия.
	end := n - breakoutRetestBars
	hi, lo := rangeOf(cs, end-s.Period, end)
	if math.IsNaN(hi) || math.IsNaN(lo) {
		return r
	}
	last := cs[n-1]
	atr := ATR(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	rvol := rvolLast(cs, 5)

	// Пробой вверх с ретестом.
	if s.bullRetest(cs[end:], hi, atr) {
		dist := (last.Close - hi) / atr
		score := clamp(math.Abs(dist)/3.0, 0, 1)
		if rvol > s.RVOLThr {
			score = clamp(score+0.2, 0, 1)
		}
		if score >= 0.35 {
			r.Signal, r.Fired, r.Score = Buy, true, score
			r.Detail = fmt.Sprintf("пробой %.2f, удержание %.2f (+%.2f×ATR), объём %.2f×RVOL", hi, last.Close, dist, rvol)
		}
		return r
	}
	// Пробой вниз с ретестом.
	if s.bearRetest(cs[end:], lo, atr) {
		dist := (lo - last.Close) / atr
		score := clamp(math.Abs(dist)/3.0, 0, 1)
		if rvol > s.RVOLThr {
			score = clamp(score+0.2, 0, 1)
		}
		if score >= 0.35 {
			r.Signal, r.Fired, r.Score = Sell, true, -score
			r.Detail = fmt.Sprintf("пробой %.2f, удержание %.2f (−%.2f×ATR), объём %.2f×RVOL", lo, last.Close, dist, rvol)
		}
	}
	return r
}

// bullRetest — внутри окна был пробой вверх (закрытие выше уровня), после чего
// цена откатила к уровню (касание) и финальная свеча удержалась над ним.
// окно — последние breakoutRetestBars свечей (после опорного диапазона).
func (s breakout) bullRetest(win []Candle, level, atr float64) bool {
	n := len(win)
	if n == 0 {
		return false
	}
	broke := -1
	for i := 0; i < n; i++ {
		if win[i].Close > level {
			broke = i
			break
		}
	}
	if broke < 0 {
		return false
	}
	touch := false
	for i := broke; i < n; i++ {
		if win[i].Low <= level+atr*0.25 {
			touch = true
			break
		}
	}
	last := win[n-1]
	return touch && last.Close > level
}

// bearRetest — зеркало: пробой вниз и удержание под уровнем поддержки.
func (s breakout) bearRetest(win []Candle, level, atr float64) bool {
	n := len(win)
	if n == 0 {
		return false
	}
	broke := -1
	for i := 0; i < n; i++ {
		if win[i].Close < level {
			broke = i
			break
		}
	}
	if broke < 0 {
		return false
	}
	touch := false
	for i := broke; i < n; i++ {
		if win[i].High >= level-atr*0.25 {
			touch = true
			break
		}
	}
	last := win[n-1]
	return touch && last.Close < level
}

// rangeOf возвращает (max High, min Low) по полуинтервалу [from, to); NaN при
// пустом диапазоне.
func rangeOf(cs []Candle, from, to int) (hi, lo float64) {
	if from < 0 {
		from = 0
	}
	if to > len(cs) {
		to = len(cs)
	}
	if from >= to {
		return math.NaN(), math.NaN()
	}
	hi, lo = cs[from].High, cs[from].Low
	for i := from; i < to; i++ {
		if cs[i].High > hi {
			hi = cs[i].High
		}
		if cs[i].Low < lo {
			lo = cs[i].Low
		}
	}
	return hi, lo
}
