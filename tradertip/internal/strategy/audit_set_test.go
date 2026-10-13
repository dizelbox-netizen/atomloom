package strategy

// Файл audit_set_test.go — Фаза 2 аудита: НАБОР И СТРАТЕГИИ. Проверяется:
// (1) агрегация OR набора (aggregate) — таблица истинности на синтетических
// результатах; (2) оконные хелперы набора (rvolLast, swingHigh/Low, rangeK,
// rangeOf, median/mean) против независимых эталонов на реальных барах фикстур;
// (3) примитивы разворотных свечей (молот/звезда/поглощение/доджи/утренняя и
// вечерняя звезда) против независимой ре-деривации; (4) полные поведенческие
// цепочки стратегий momentum/bounce/falseBreak/volume/breakout (включая
// трёхшаговый MTF) против независимых реализаций, описаных семантик — сигнал и
// балл на каждом семплированном баре. Данные — ТОЛЬКО фикстуры реальных баров
// MOEX (5м и локальная 15м/дневная агрегация из них); сеть не используется.

import (
	"math"
	"testing"

	"tradertip/internal/moex"
	"tradertip/internal/testutil"
)

// ---------- независимые эталоны для хелперов набора ----------

// refRvolLast — сумма объёмов последних k к предыдущим k (1 при мало данных/0).
func refRvolLast(cs []Candle, k int) float64 {
	n := len(cs)
	if n < 2*k {
		return 1
	}
	rec, ear := 0.0, 0.0
	for i := n - k; i < n; i++ {
		rec += cs[i].Volume
	}
	for i := n - 2*k; i < n-k; i++ {
		ear += cs[i].Volume
	}
	if ear <= 0 {
		return 1
	}
	return rec / ear
}

// refSwingHigh/Low — экстремум High/Low за последние window баров БЕЗ последнего.
func refSwingHigh(cs []Candle, window int) float64 {
	n := len(cs)
	if n < 2 {
		return math.NaN()
	}
	from := maxInt(0, n-1-window)
	hi := cs[from].High
	for i := from + 1; i < n-1; i++ {
		if cs[i].High > hi {
			hi = cs[i].High
		}
	}
	return hi
}

func refSwingLow(cs []Candle, window int) float64 {
	n := len(cs)
	if n < 2 {
		return math.NaN()
	}
	from := maxInt(0, n-1-window)
	lo := cs[from].Low
	for i := from + 1; i < n-1; i++ {
		if cs[i].Low < lo {
			lo = cs[i].Low
		}
	}
	return lo
}

// refRangeOf — (max High, min Low) по полуинтервалу [from, to).
func refRangeOf(cs []Candle, from, to int) (hi, lo float64) {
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
	for i := from + 1; i < to; i++ {
		if cs[i].High > hi {
			hi = cs[i].High
		}
		if cs[i].Low < lo {
			lo = cs[i].Low
		}
	}
	return hi, lo
}

// refRangeK — позиция последнего Close внутри [lo,hi] за последние period баров.
func refRangeK(cs []Candle, period int) (k float64, lo, hi float64) {
	n := len(cs)
	if n < period+1 || period <= 0 {
		return math.NaN(), 0, 0
	}
	lo, hi = math.Inf(1), math.Inf(-1)
	for i := n - period; i < n; i++ {
		if cs[i].Low < lo {
			lo = cs[i].Low
		}
		if cs[i].High > hi {
			hi = cs[i].High
		}
	}
	last := cs[n-1].Close
	if hi <= lo {
		return math.NaN(), lo, hi
	}
	return (last - lo) / (hi - lo), lo, hi
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func refClamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// refMedian — медиана набора (верхняя: c[len/2] для чётной длины).
func refMedian(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	if len(v) == 1 {
		return v[0]
	}
	c := append([]float64(nil), v...)
	for i := 1; i < len(c); i++ {
		for j := i; j > 0 && c[j] < c[j-1]; j-- {
			c[j], c[j-1] = c[j-1], c[j]
		}
	}
	return c[len(c)/2]
}

// ---------- независимые ре-деривации стратегий ----------

// refMomentum — ре-деривация «моментума» из описания: медвежий выход при закрытии
// ниже трендового среднего и предыдущего бара; бычий вход = тренд вверх + откат к
// быстрой EMA + восстановление + импульс + объём + не-перегрев.
func refMomentum(cs []Candle, s momentum) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Slow+3 {
		return r
	}
	cl := Closes(cs)
	last := cs[n-1]
	atr := refATRSMA(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	smaCur := refSMA(cl, s.Slow)
	if math.IsNaN(smaCur) {
		return r
	}
	smaPrev := refSMA(cl[:n-3], s.Slow)
	emaS := refEMA(cl, s.Slow)
	emaF := refEMA(cl, s.Fast)
	if len(emaS) == 0 || len(emaF) == 0 {
		return r
	}
	es, ef := emaS[n-1], emaF[n-1]

	// Медвежий выход — до бычьих проверок (ранний возврат).
	if last.Close < es && last.Close < cs[n-2].Close {
		score := refClamp((es-last.Close)/(2*atr), 0, 1)
		if score >= 0.3 {
			r.Signal, r.Fired, r.Score = Sell, true, -score
		}
		return r
	}
	if last.Close <= es {
		return r
	}
	if smaCur <= smaPrev {
		return r
	}
	if ef <= es {
		return r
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
		return r
	}
	touch := false
	for i := n - s.PullBars; i < n; i++ {
		if i < 0 {
			continue
		}
		if cs[i].Low <= ef+0.5*atr {
			touch = true
			break
		}
	}
	if !touch {
		return r
	}
	if last.Close <= ef {
		return r
	}
	if last.Close <= cs[n-2].Close {
		return r
	}
	stretch := (last.Close - ef) / atr
	if stretch > s.MaxStretch {
		return r
	}
	rvol := refRvolLast(cs, 5)
	if rvol < s.RVOL {
		return r
	}
	score := 0.45 + refClamp(mom/(4*s.MomMin), 0, 0.3) + refClamp((rvol-s.RVOL)*0.3, 0, 0.25)
	score = refClamp(score, 0, 1)
	if score >= 0.3 {
		r.Signal, r.Fired, r.Score = Buy, true, score
	}
	return r
}

// refBounce — ре-деривация «отскока от уровня».
func refBounce(cs []Candle, s bounce) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Period+5 {
		return r
	}
	support := refSwingLow(cs, s.Period)
	resist := refSwingHigh(cs, s.Period)
	if math.IsNaN(support) || math.IsNaN(resist) {
		return r
	}
	last := cs[n-1]
	atr := refATRSMA(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	if last.Low <= support+s.ATRMult*atr && last.Close > support {
		bump := refRvolLast(cs, 5) >= 1.2
		panic := refRSILow(cs, 2, 15)
		ok := refBullReversal(cs) || refRSILow(cs, 14, 32) || panic || bump
		if ok {
			score := refClamp((last.Close-support)/(3*atr), 0, 1)
			if bump {
				score = refClamp(score+0.15, 0, 1)
			}
			if panic {
				score = refClamp(score+0.1, 0, 1)
			}
			if score >= 0.3 {
				r.Signal, r.Fired, r.Score = Buy, true, score
			}
			return r
		}
	}
	if last.High >= resist-s.ATRMult*atr && last.Close < resist {
		bump := refRvolLast(cs, 5) >= 1.2
		bubble := refRSIHigh(cs, 2, 85)
		ok := refBearReversal(cs) || refRSIHigh(cs, 14, 68) || bubble || bump
		if ok {
			score := refClamp((resist-last.Close)/(3*atr), 0, 1)
			if bump {
				score = refClamp(score+0.15, 0, 1)
			}
			if bubble {
				score = refClamp(score+0.1, 0, 1)
			}
			if score >= 0.3 {
				r.Signal, r.Fired, r.Score = Sell, true, -score
			}
		}
	}
	return r
}

// refFalseBreak — ре-деривация «ложного пробоя».
func refFalseBreak(cs []Candle, s falseBreak) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < s.Period+5 {
		return r
	}
	support := refSwingLow(cs, s.Period)
	resist := refSwingHigh(cs, s.Period)
	if math.IsNaN(support) || math.IsNaN(resist) {
		return r
	}
	last := cs[n-1]
	atr := refATRSMA(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	if refPiercedBelow(cs, support) && last.Close > support {
		depth := (support - refMinLow(cs)) / atr
		score := refClamp(1-depth/2.0, 0.25, 0.95)
		bump := refRvolLast(cs, 5) >= 1.2
		panic := refRSILow(cs, 2, 15)
		if bump {
			score = refClamp(score+0.12, 0.25, 0.95)
		}
		if panic {
			score = refClamp(score+0.1, 0.25, 0.95)
		}
		r.Signal, r.Fired, r.Score = Buy, true, score
		return r
	}
	if refPiercedAbove(cs, resist) && last.Close < resist {
		depth := (refMaxHigh(cs) - resist) / atr
		score := refClamp(1-depth/2.0, 0.25, 0.95)
		bump := refRvolLast(cs, 5) >= 1.2
		bubble := refRSIHigh(cs, 2, 85)
		if bump {
			score = refClamp(score+0.12, 0.25, 0.95)
		}
		if bubble {
			score = refClamp(score+0.1, 0.25, 0.95)
		}
		r.Signal, r.Fired, r.Score = Sell, true, -score
	}
	return r
}

const refFBLookback = 3

func refPiercedBelow(cs []Candle, level float64) bool {
	for i := len(cs) - refFBLookback; i < len(cs); i++ {
		if cs[i].Low < level {
			return true
		}
	}
	return false
}

func refPiercedAbove(cs []Candle, level float64) bool {
	for i := len(cs) - refFBLookback; i < len(cs); i++ {
		if cs[i].High > level {
			return true
		}
	}
	return false
}

func refMinLow(cs []Candle) float64 {
	m := math.Inf(1)
	for i := len(cs) - refFBLookback; i < len(cs); i++ {
		if cs[i].Low < m {
			m = cs[i].Low
		}
	}
	return m
}

func refMaxHigh(cs []Candle) float64 {
	m := math.Inf(-1)
	for i := len(cs) - refFBLookback; i < len(cs); i++ {
		if cs[i].High > m {
			m = cs[i].High
		}
	}
	return m
}

// refVolume — ре-деривация «объёмов».
func refVolume(cs []Candle, s volume) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	n := len(cs)
	if n < 15 {
		return r
	}
	rvol := refRvolLast(cs, 5)
	if rvol < s.RVOLThr {
		return r
	}
	last, prev := cs[n-1], cs[n-2]
	atr := refATRSMA(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	move := (last.Close - prev.Close) / atr
	if move > 0.3 && last.Close >= (last.High+last.Low)/2 {
		score := refClamp((rvol-s.RVOLThr)/(2*s.RVOLThr)+0.4, 0.4, 1)
		r.Signal, r.Fired, r.Score = Buy, true, score
	} else if move < -0.3 && last.Close <= (last.High+last.Low)/2 {
		score := refClamp((rvol-s.RVOLThr)/(2*s.RVOLThr)+0.4, 0.4, 1)
		r.Signal, r.Fired, r.Score = Sell, true, -score
	}
	return r
}

// refBreakoutEval — ре-деривация «пробоя-ретеста» по рабочим свечам.
func refBreakoutEval(cs []Candle, s breakout) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	if s.Disabled {
		return r
	}
	n := len(cs)
	if n < s.Period+breakoutRetestBars+2 {
		return r
	}
	end := n - breakoutRetestBars
	hi, lo := refRangeOf(cs, end-s.Period, end)
	if math.IsNaN(hi) || math.IsNaN(lo) {
		return r
	}
	last := cs[n-1]
	atr := refATRSMA(cs, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = last.Close * 0.01
	}
	rvol := refRvolLast(cs, 5)
	if refBullRetest(cs[end:], hi, atr) {
		dist := (last.Close - hi) / atr
		score := refClamp(math.Abs(dist)/3.0, 0, 1)
		if rvol > s.RVOLThr {
			score = refClamp(score+0.2, 0, 1)
		}
		if score >= 0.35 {
			r.Signal, r.Fired, r.Score = Buy, true, score
		}
		return r
	}
	if refBearRetest(cs[end:], lo, atr) {
		dist := (lo - last.Close) / atr
		score := refClamp(math.Abs(dist)/3.0, 0, 1)
		if rvol > s.RVOLThr {
			score = refClamp(score+0.2, 0, 1)
		}
		if score >= 0.35 {
			r.Signal, r.Fired, r.Score = Sell, true, -score
		}
	}
	return r
}

func refBullRetest(win []Candle, level, atr float64) bool {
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

func refBearRetest(win []Candle, level, atr float64) bool {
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

// refBreakoutMTF — ре-деривация трёхшагового «пробоя-ретеста» по MTFCandles.
func refBreakoutMTF(c MTFCandles, s breakout) Result {
	r := Result{Name: s.Name(), Signal: Hold}
	if s.Disabled {
		return r
	}
	daily, m15, m5 := c.Daily, c.M15, c.M5
	if len(daily) == 0 || len(m15) < 2 || len(m5) < 2 {
		return r
	}
	y := daily[len(daily)-1]
	yHigh, yLow := y.High, y.Low
	if yHigh <= 0 || yHigh <= yLow {
		return r
	}
	atr := refATRSMA(m5, 14)
	if math.IsNaN(atr) || atr <= 0 {
		atr = m5[len(m5)-1].Close * 0.01
	}
	tol := atr * breakoutRetestTol
	last := m5[len(m5)-1]
	if m15cls := m15[len(m15)-1]; m15cls.Close > yHigh {
		if last.Low <= yHigh+tol && (refHammer(last) || refBullEngulf(m5)) {
			r.Signal, r.Fired, r.Score = Buy, true, 0.72
			return r
		}
	}
	if m15cls := m15[len(m15)-1]; m15cls.Close < yLow {
		if last.High >= yLow-tol && (refShootingStar(last) || refBearEngulf(m5)) {
			r.Signal, r.Fired, r.Score = Sell, true, -0.72
			return r
		}
	}
	return r
}

// ---------- примитивы свечей (независимо ре-деривированы) ----------

func refHammer(c Candle) bool {
	rg := c.High - c.Low
	if rg <= 0 {
		return false
	}
	lower, upper := c.Close-c.Low, c.High-c.Close
	return lower >= 3*upper && c.Close >= c.High-rg*0.25
}

func refShootingStar(c Candle) bool {
	rg := c.High - c.Low
	if rg <= 0 {
		return false
	}
	lower, upper := c.Close-c.Low, c.High-c.Close
	return upper >= 3*lower && c.Close <= c.Low+rg*0.25
}

func refBullEngulf(cs []Candle) bool {
	if len(cs) < 2 {
		return false
	}
	b, p := cs[len(cs)-1], cs[len(cs)-2]
	return b.High >= p.High && b.Low <= p.Low && b.Close > p.Close && b.Close > b.Low
}

func refBearEngulf(cs []Candle) bool {
	if len(cs) < 2 {
		return false
	}
	b, p := cs[len(cs)-1], cs[len(cs)-2]
	return b.High >= p.High && b.Low <= p.Low && b.Close < p.Close
}

func refDoji(c Candle) bool {
	rg := c.High - c.Low
	if rg <= 0 {
		return false
	}
	lower := c.Close - c.Low
	upper := c.High - c.Close
	return math.Abs(lower-upper) <= rg*0.25
}

// refBullPattern — бычьи паттерны: молот, перевёрнутый молот, доджи-разворот,
// утренняя звезда.
func refBullPattern(cs []Candle) (string, bool) {
	h := cs[len(cs)-1]
	rg := h.High - h.Low
	if rg <= 0 {
		return "", false
	}
	lower := h.Close - h.Low
	upper := h.High - h.Close
	if lower >= 3*upper && h.Close >= h.High-rg*0.25 {
		return "молот", true
	}
	if upper >= 3*lower && h.Close >= h.High-rg*0.3 {
		return "перевёрнутый молот", true
	}
	if refDoji(h) && len(cs) >= 2 && h.Close > cs[len(cs)-2].Close {
		return "доджи-разворот", true
	}
	if n := len(cs); n >= 4 {
		if cs[n-4].Close > cs[n-3].Close && refDoji(cs[n-2]) && h.Close > cs[n-3].Close && h.Close >= h.High-rg*0.3 {
			return "утренняя звезда", true
		}
	}
	return "", false
}

// refBearPattern — медвежьи паттерны.
func refBearPattern(cs []Candle) (string, bool) {
	h := cs[len(cs)-1]
	rg := h.High - h.Low
	if rg <= 0 {
		return "", false
	}
	lower := h.Close - h.Low
	upper := h.High - h.Close
	if upper >= 3*lower && h.Close <= h.Low+rg*0.25 {
		return "падающая звезда", true
	}
	if lower >= 3*upper && h.Close <= h.Low+rg*0.3 {
		return "висящий человек", true
	}
	if refDoji(h) && len(cs) >= 2 && h.Close < cs[len(cs)-2].Close {
		return "доджи-разворот (медв.)", true
	}
	if n := len(cs); n >= 4 {
		if cs[n-4].Close < cs[n-3].Close && refDoji(cs[n-2]) && h.Close < cs[n-3].Close && h.Close <= h.Low+rg*0.3 {
			return "вечерняя звезда", true
		}
	}
	return "", false
}

func refBullReversal(cs []Candle) bool {
	_, ok := refBullPattern(cs)
	return ok
}

func refBearReversal(cs []Candle) bool {
	_, ok := refBearPattern(cs)
	return ok
}

// refRSILow/refRSIHigh — простой RSI ниже/выше порога (перепроданность/перекупленность).
func refRSILow(cs []Candle, period int, thr float64) bool {
	p := Closes(cs)
	if len(p) < period+1 {
		return false
	}
	r := refRSISimple(p, period)
	return !math.IsNaN(r) && r < thr
}

func refRSIHigh(cs []Candle, period int, thr float64) bool {
	p := Closes(cs)
	if len(p) < period+1 {
		return false
	}
	r := refRSISimple(p, period)
	return !math.IsNaN(r) && r > thr
}

// ---------- тест: оконные хелперы набора ----------

func TestSetWindowHelpers(t *testing.T) {
	for _, tk := range auditTickers {
		cs := loadAuditCandles(t, tk)
		step := 41
		for i := 40; i < len(cs); i += step {
			pref := cs[:i+1]
			// rvolLast(5)
			g := rvolLast(pref, 5)
			w := refRvolLast(pref, 5)
			if math.Abs(g-w) > 1e-9 {
				t.Fatalf("[rvolLast %s bar=%d] got=%.12g want=%.12g", tk, i, g, w)
			}
			// swingHigh/swingLow(20)
			if math.Abs(swingHigh(pref, 20)-refSwingHigh(pref, 20)) > 1e-9 {
				t.Fatalf("[swingHigh %s bar=%d] got=%.12g", tk, i, swingHigh(pref, 20))
			}
			if math.Abs(swingLow(pref, 20)-refSwingLow(pref, 20)) > 1e-9 {
				t.Fatalf("[swingLow %s bar=%d] got=%.12g", tk, i, swingLow(pref, 20))
			}
			// rangeK(20)
			gk, glo, ghi := rangeK(pref, 20)
			rk, rlo, rhi := refRangeK(pref, 20)
			if (math.IsNaN(gk) != math.IsNaN(rk)) || (!math.IsNaN(gk) && math.Abs(gk-rk) > 1e-9) ||
				math.Abs(glo-rlo) > 1e-9 || math.Abs(ghi-rhi) > 1e-9 {
				t.Fatalf("[rangeK %s bar=%d] got=(%v,%v,%v) want=(%v,%v,%v)", tk, i, gk, glo, ghi, rk, rlo, rhi)
			}
			// median
			vals := []float64{3, 1, 2, 5, 4}
			if median(vals) != refMedian(vals) {
				t.Fatalf("[median] got=%v want=%v", median(vals), refMedian(vals))
			}
		}
	}
}

// ---------- тест: статистика срабатываний набора ----------

// TestSetFiringStats — как часто каждая стратегия набора подаёт Buy/Sell на
// реальных данных (все 6 тикеров, семплированная сетка баров). Информационный
// тест: показывает «живые» стратегии и их долю в наборе; тест не падает.
func TestSetFiringStats(t *testing.T) {
	st := NewSet(SetConfig{})
	counts := map[string][3]int{} // name -> {buy, sell, hold}
	total := 0
	for _, tk := range auditTickers {
		cs := loadAuditCandles(t, tk)
		for i := 60; i < len(cs); i += 25 {
			total++
			for _, r := range st.EvaluateAll(cs[:i+1]) {
				c := counts[r.Name]
				switch r.Signal {
				case Buy:
					c[0]++
				case Sell:
					c[1]++
				default:
					c[2]++
				}
				counts[r.Name] = c
			}
		}
	}
	// Суммарный сигнал набора (OR).
	netBuy, netSell := 0, 0
	for _, tk := range auditTickers {
		cs := loadAuditCandles(t, tk)
		for i := 60; i < len(cs); i += 25 {
			sig, _, _ := st.EvaluateCandles(cs[:i+1])
			switch sig {
			case Buy:
				netBuy++
			case Sell:
				netSell++
			}
		}
	}
	if total == 0 {
		t.Fatal("нет данных")
	}
	for name := range defaultOrder {
		n := defaultOrder[name]
		c := counts[n]
		t.Logf("набор: %-16s buy=%5d sell=%5d hold=%d (доля срабатываний %.1f%%)",
			n, c[0], c[1], c[2], float64(c[0]+c[1])/float64(c[0]+c[1]+c[2])*100)
	}
	t.Logf("набор итого по OR: Buy=%d Sell=%d из %d баров (%.1f%% %% сделок)",
		netBuy, netSell, total, float64(netBuy+netSell)/float64(total)*100)
}

// ---------- тест: агрегация OR набора (таблица истинности) ----------

func TestSetAggregateTruthTable(t *testing.T) {
	s := Set{}
	near := func(name string, gotSig Signal, gotScore float64, wantSig Signal, wantScore float64) {
		t.Helper()
		if gotSig != wantSig || math.Abs(gotScore-wantScore) > 1e-9 {
			t.Fatalf("%s: got=(%v,%.4g) want=(%v,%.4g)", name, gotSig, gotScore, wantSig, wantScore)
		}
	}
	// Пусто — Hold, 0.
	gs, gc, _ := s.AggregateFrom(nil)
	near("empty", gs, gc, Hold, 0)
	// Только Buy.
	gs, gc, _ = s.AggregateFrom([]Result{{Name: "a", Signal: Buy, Score: 0.6, Fired: true}})
	near("buy", gs, gc, Buy, 0.6)
	// Только Sell.
	gs, gc, _ = s.AggregateFrom([]Result{{Name: "a", Signal: Sell, Score: -0.5, Fired: true}})
	near("sell", gs, gc, Sell, -0.5)
	// Hold с ненулевым баллом не считается сигналом.
	gs, gc, _ = s.AggregateFrom([]Result{{Name: "a", Signal: Hold, Score: 0.9, Fired: false}})
	near("hold-no-fire", gs, gc, Hold, 0.9)
	// Buy и Sell одновременно: побеждает сторона с большим |Score|.
	gs, gc, _ = s.AggregateFrom([]Result{
		{Name: "a", Signal: Buy, Score: 0.8, Fired: true},
		{Name: "b", Signal: Sell, Score: -0.6, Fired: true},
	})
	near("conflict-buy", gs, gc, Buy, 0.8)
	gs, gc, _ = s.AggregateFrom([]Result{
		{Name: "a", Signal: Buy, Score: 0.5, Fired: true},
		{Name: "b", Signal: Sell, Score: -0.7, Fired: true},
	})
	near("conflict-sell", gs, gc, Sell, -0.7)
	// Равенство силы → Hold, балл 0.
	gs, gc, _ = s.AggregateFrom([]Result{
		{Name: "a", Signal: Buy, Score: 0.6, Fired: true},
		{Name: "b", Signal: Sell, Score: -0.6, Fired: true},
	})
	near("conflict-equal", gs, gc, Hold, 0)
	// Нет сработавших: среднее по всем баллам.
	gs, gc, _ = s.AggregateFrom([]Result{
		{Name: "a", Signal: Hold, Score: 0.4, Fired: false},
		{Name: "b", Signal: Hold, Score: 0.0, Fired: false},
	})
	near("avg", gs, gc, Hold, 0.2)
	// Несколько Buy: балл — максимальный.
	gs, gc, _ = s.AggregateFrom([]Result{
		{Name: "a", Signal: Buy, Score: 0.3, Fired: true},
		{Name: "b", Signal: Buy, Score: 0.9, Fired: true},
	})
	near("many-buy", gs, gc, Buy, 0.9)
}

// ---------- тест: примитивы свечей ----------

func TestCandlePatternPrimitives(t *testing.T) {
	for _, tk := range auditTickers {
		cs := loadAuditCandles(t, tk)
		for i := 3; i < len(cs); i++ {
			pref := cs[:i+1]
			last := cs[i]
			if refHammer(last) != isHammer(last) {
				t.Fatalf("[hammer %s bar=%d] got=%v want=%v", tk, i, isHammer(last), refHammer(last))
			}
			if refShootingStar(last) != isShootingStar(last) {
				t.Fatalf("[shootingStar %s bar=%d] got=%v want=%v", tk, i, isShootingStar(last), refShootingStar(last))
			}
			if refBullEngulf(pref) != isBullEngulf(pref) {
				t.Fatalf("[bullEngulf %s bar=%d] got=%v want=%v", tk, i, isBullEngulf(pref), refBullEngulf(pref))
			}
			if refBearEngulf(pref) != isBearEngulf(pref) {
				t.Fatalf("[bearEngulf %s bar=%d] got=%v want=%v", tk, i, isBearEngulf(pref), refBearEngulf(pref))
			}
			gname, gok := bullPattern(pref)
			rname, rok := refBullPattern(pref)
			if gok != rok || (gok && gname != rname) {
				t.Fatalf("[bullPattern %s bar=%d] got=(%q,%v) want=(%q,%v)", tk, i, gname, gok, rname, rok)
			}
			gname, gok = bearPattern(pref)
			rname, rok = refBearPattern(pref)
			if gok != rok || (gok && gname != rname) {
				t.Fatalf("[bearPattern %s bar=%d] got=(%q,%v) want=(%q,%v)", tk, i, gname, gok, rname, rok)
			}
			if refDoji(last) != isDoji(last) {
				t.Fatalf("[doji %s bar=%d] got=%v want=%v", tk, i, isDoji(last), refDoji(last))
			}
		}
	}
}

// ---------- тест: поведенческие цепочки стратегий ----------

// compareResult сверяет сигнал/балл результата стратегии с эталоном.
func compareResult(t *testing.T, label string, i int, got, want Result) {
	t.Helper()
	if got.Signal != want.Signal {
		t.Fatalf("[%s bar=%d] сигнал: got=%v want=%v", label, i, got.Signal, want.Signal)
	}
	if got.Fired != want.Fired {
		t.Fatalf("[%s bar=%d] Fired: got=%v want=%v", label, i, got.Fired, want.Fired)
	}
	if math.Abs(got.Score-want.Score) > 1e-9 {
		t.Fatalf("[%s bar=%d] балл: got=%.12g want=%.12g", label, i, got.Score, want.Score)
	}
}

func TestStrategiesBehavioral(t *testing.T) {
	// Стратегии с дефолтными параметрами набора.
	mom := momentum{Slow: 30, Fast: 10, MomWindow: 10, MomMin: 0.01, RVOL: 1.2, MaxStretch: 3, PullBars: 3}
	bou := bounce{Period: 20, ATRMult: 1.5}
	fb := falseBreak{Period: 20, ATRMult: 0.75}
	vol := volume{RVOLThr: 1.3, Window: 20}
	bk := breakout{Period: 20, RVOLThr: 1.15}

	for _, tk := range auditTickers {
		cs := loadAuditCandles(t, tk)
		step := 25
		for i := 60; i < len(cs); i += step {
			pref := cs[:i+1]
			compareResult(t, "momentum "+tk, i, mom.Evaluate(pref), refMomentum(pref, mom))
			compareResult(t, "bounce "+tk, i, bou.Evaluate(pref), refBounce(pref, bou))
			compareResult(t, "falsebreak "+tk, i, fb.Evaluate(pref), refFalseBreak(pref, fb))
			compareResult(t, "volume "+tk, i, vol.Evaluate(pref), refVolume(pref, vol))
			compareResult(t, "breakout "+tk, i, bk.Evaluate(pref), refBreakoutEval(pref, bk))
		}
	}
}

// loadAuditCandlesWithBegin загружает 5-мин фикстуру с временем Begin (moex.Candle).
func loadAuditCandlesWithBegin(t *testing.T, ticker string) []moex.Candle {
	t.Helper()
	cs, err := testutil.LoadTicker5m(ticker)
	if err != nil {
		t.Fatalf("загрузка фикстуры %s: %v", ticker, err)
	}
	return cs
}

// refResampleLocal — локальная агрегация 5м→15м (независимый ресемплер; бакет 15м
// = Unix/900); время берётся из mcs[i].Begin.
type aggCandle struct {
	High, Low, Close float64
	Begin            int64 // unix
}

func refResampleTo(cs []Candle, minutes int, begin func(i int) int64) []aggCandle {
	step := int64(minutes * 60)
	var out []aggCandle
	for i := 0; i < len(cs); {
		bkt := begin(i) / step
		b := aggCandle{High: cs[i].High, Low: cs[i].Low, Close: cs[i].Close, Begin: bkt * step}
		j := i + 1
		for j < len(cs) && begin(j)/step == bkt {
			if cs[j].High > b.High {
				b.High = cs[j].High
			}
			if cs[j].Low < b.Low {
				b.Low = cs[j].Low
			}
			b.Close = cs[j].Close
			j++
		}
		out = append(out, b)
		i = j
	}
	return out
}

func strategyCandlesOf(a []aggCandle) []Candle {
	out := make([]Candle, len(a))
	for i, x := range a {
		out[i] = Candle{High: x.High, Low: x.Low, Close: x.Close}
	}
	return out
}

// TestBreakoutMTFVsReference — трёхшаговый «пробой-ретест»: MTFCandles собираем
// независимой агрегацией (15м из 5м по Unix/900, дневные по календарному дню МСК),
// сверяем EvaluateMTF с эталоном на семплированной сетке баров.
func TestBreakoutMTFVsReference(t *testing.T) {
	bk := breakout{Period: 20, RVOLThr: 1.15}
	for _, tk := range auditTickers {
		cs := loadAuditCandles(t, tk)
		// Время баров (для 15м/дневной агрегации) берём из moex.Candle фикстуры.
		mcs := loadAuditCandlesWithBegin(t, tk)
		if len(mcs) != len(cs) {
			t.Fatalf("%s: длины фикстур не совпадают: %d vs %d", tk, len(mcs), len(cs))
		}
		step := 29
		for i := 120; i < len(cs); i += step {
			pref := cs[:i+1]
			pall := mcs[:i+1]
			pm15 := refResampleTo(pref, 15, func(j int) int64 { return pall[j].Begin.Unix() })
			pdaily := dailyAggMsk(pall)
			mtf := MTFCandles{Daily: pdaily, M15: strategyCandlesOf(pm15), M5: pref}
			g := bk.EvaluateMTF(mtf)
			w := refBreakoutMTF(mtf, bk)
			compareResult(t, "breakoutMTF "+tk, i, g, w)
		}
	}
}

// dailyAggMsk — дневные бары (High/Low/Close) по календарному дню МСК (как стандартный
// дневной бар: High=макс, Low=мин, Close=последнее закрытие дня). Последний
// «неполный» (текущий) день отбрасывается — MTF-семантике нужен ВЧЕРАШНИЙ
// завершённый диапазон.
func dailyAggMsk(cs []moex.Candle) []Candle {
	var out []Candle
	for i := 0; i < len(cs); {
		day := cs[i].Begin.Format("2006-01-02")
		h, l, c := cs[i].High, cs[i].Low, cs[i].Close
		j := i + 1
		for j < len(cs) && cs[j].Begin.Format("2006-01-02") == day {
			if cs[j].High > h {
				h = cs[j].High
			}
			if cs[j].Low < l {
				l = cs[j].Low
			}
			c = cs[j].Close
			j++
		}
		out = append(out, Candle{High: h, Low: l, Close: c})
		i = j
	}
	if len(out) > 0 {
		out = out[:len(out)-1]
	}
	return out
}
