package main

// Файл audit_context_test.go — Фаза 1 аудита: КОНТЕКСТНЫЕ ФИЧИ КОТИРОВКИ.
// baseQuote() считает RVOL, DropPct, TrendOK, HTF/H1 (старшие таймфреймы), MomUp,
// Vwap, RSI2, ChgPct и метрики ликвидности — всё это сверяется с независимой
// эталонной реализацией НА ОДНИХ И ТЕХ ЖЕ входах (префиксы 5-мин фикстур реальных
// баров MOEX, допуск 1e-6). Казуальность проверяется/подразумевается: каждая
// фича на баре i считается только по барам [0..i] включительно (никаких будущих баров).
//
// Тесты не ходят в сеть — данные ТОЛЬКО из фикстур.

import (
	"math"
	"os"
	"sort"
	"testing"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/testutil"
)

const ctxTol = 1e-6

var ctxTickers = []string{"SBER", "GAZP", "LKOH", "GMKN", "MTSS", "VTBR"}

// loadCtxCandles загружает 5-мин фикстуру как []moex.Candle (с временем Begin).
func loadCtxCandles(t *testing.T, ticker string) []moex.Candle {
	t.Helper()
	cs, err := testutil.LoadTicker5m(ticker)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("фикстура 5м для %s не найдена (запустите go run ./cmd/auditfixture)", ticker)
		}
		t.Fatalf("загрузка фикстуры %s: %v", ticker, err)
	}
	return cs
}

// ---------- независимые эталонные реализации (на тех же входах) ----------

func refSMA(p []float64, w int) float64 {
	if len(p) < w || w <= 0 {
		return math.NaN()
	}
	s := 0.0
	for _, v := range p[len(p)-w:] {
		s += v
	}
	return s / float64(w)
}

func refEMA(p []float64, period int) []float64 {
	out := make([]float64, len(p))
	if len(p) < period || period <= 0 {
		return out
	}
	k := 2.0 / float64(period+1)
	s := 0.0
	for i := 0; i < period; i++ {
		s += p[i]
	}
	out[period-1] = s / float64(period)
	for i := period; i < len(p); i++ {
		out[i] = (p[i]-out[i-1])*k + out[i-1]
	}
	return out
}

func refRSIArr(p []float64, period int) []float64 {
	out := make([]float64, len(p))
	for i := range out {
		out[i] = math.NaN()
	}
	if len(p) < period+1 {
		return out
	}
	g, l := 0.0, 0.0
	for i := 0; i < period; i++ {
		d := p[i+1] - p[i]
		if d > 0 {
			g += d
		} else {
			l -= d
		}
	}
	g /= float64(period)
	l /= float64(period)
	rsiOf := func(g, l float64) float64 {
		if l == 0 {
			return 100
		}
		return 100 - 100/(1+g/l)
	}
	out[period] = rsiOf(g, l)
	k := 1.0 / float64(period)
	for i := period + 1; i < len(p); i++ {
		d := p[i] - p[i-1]
		up, dn := 0.0, 0.0
		if d > 0 {
			up = d
		} else {
			dn = -d
		}
		g = g*(1-k) + up*k
		l = l*(1-k) + dn*k
		out[i] = rsiOf(g, l)
	}
	return out
}

// closesOf — ряд закрытий свечей (объявлен в audit.go).

// dailyClosesMsk — закрытия дневных баров: последнее закрытие каждого календарного
// дня МСК (независимый агрегатор для HTF-проверки).
func dailyClosesMsk(cs []moex.Candle) []float64 {
	var out []float64
	for i := 0; i < len(cs); {
		if cs[i].Begin.Hour() < 6 {
			i++
			continue
		}
		day := cs[i].Begin.Format("2006-01-02")
		j := i
		for j < len(cs) && cs[j].Begin.Format("2006-01-02") == day {
			j++
		}
		out = append(out, cs[j-1].Close)
		i = j
	}
	return out
}

// hourlyCloses — закрытия часовых баров: последнее закрытие каждого часа МСК.
func hourlyClosesMsk(cs []moex.Candle) []float64 {
	var out []float64
	for i := 0; i < len(cs); {
		key := cs[i].Begin.Format("2006-01-02T15")
		j := i
		for j < len(cs) && cs[j].Begin.Format("2006-01-02T15") == key {
			j++
		}
		out = append(out, cs[j-1].Close)
		i = j
	}
	return out
}

// refTurnoverPM — медианный оборот бара ₽/мин по последним 12 барам (шаг бара —
// минимальный положительный шаг Begin).
func refTurnoverPM(cs []moex.Candle) float64 {
	n := len(cs)
	if n == 0 {
		return 0
	}
	step := time.Duration(0)
	for i := 1; i < n; i++ {
		if d := cs[i].Begin.Sub(cs[i-1].Begin); d > 0 && (step == 0 || d < step) {
			step = d
		}
	}
	if step <= 0 {
		step = time.Minute
	}
	var turns []float64
	for i := maxi(0, n-12); i < n; i++ {
		turns = append(turns, cs[i].Close*float64(cs[i].Volume)/step.Minutes())
	}
	sort.Float64s(turns)
	if len(turns) == 0 {
		return 0
	}
	if len(turns)%2 == 1 {
		return turns[len(turns)/2]
	}
	return (turns[len(turns)/2-1] + turns[len(turns)/2]) / 2
}

// refDayTurnover — суммарный оборот последнего дня ряда (группировка как в коде:
// Truncate(24h) в UTC + фильтр Hour>=6).
func refDayTurnover(cs []moex.Candle) float64 {
	n := len(cs)
	if n == 0 {
		return 0
	}
	last := cs[n-1].Begin.Truncate(24 * time.Hour)
	day := 0.0
	for _, c := range cs {
		if c.Begin.Truncate(24*time.Hour).Equal(last) && c.Begin.Hour() >= 6 {
			day += c.Close * float64(c.Volume)
		}
	}
	return day
}

func maxi(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ---------- тест ----------

// TestBaseQuoteContextFeatures — сверка контекстных фич baseQuote с эталоном на
// сетке префиксов 5-мин фикстур.
func TestBaseQuoteContextFeatures(t *testing.T) {
	ind := strategy.NewStochRSI()
	for _, tk := range ctxTickers {
		all := loadCtxCandles(t, tk)
		n := len(all)
		for i := 150; i < n; i += 50 {
			cs := all[:i+1]
			prices := closesOf(cs)
			last := prices[len(prices)-1]
			htf := dailyClosesMsk(cs)
			h1 := hourlyClosesMsk(cs)
			q := baseQuote(ind, Stock{Ticker: tk, Name: tk}, cs, 0.001, 0.001,
				100, 20, htf, 24, h1, 0, strategy.MTFCandles{}, intraday.VWAPContext{IntervalMinutes: 5, AsOf: cs[len(cs)-1].Begin.Add(5 * time.Minute)})

			// RVOL(5): сумма объёма последних 5 к предыдущим 5 (при len>=12).
			if len(cs) >= 12 {
				rec, ear := 0.0, 0.0
				for _, c := range cs[len(cs)-5:] {
					rec += float64(c.Volume)
				}
				for _, c := range cs[len(cs)-10 : len(cs)-5] {
					ear += float64(c.Volume)
				}
				want := 0.0
				if ear > 0 {
					want = rec / ear
				}
				if math.Abs(q.RVOL-want) > ctxTol {
					t.Fatalf("[RVOL %s bar=%d] got=%.12g want=%.12g", tk, i, q.RVOL, want)
				}
			}
			// DropPct(10): изменение за последние 10 свечей (база — закрытие 10 баров назад).
			if len(prices) > 10 {
				b := prices[len(prices)-11]
				want := (last/b - 1) * 100
				if math.Abs(q.DropPct-want) > ctxTol {
					t.Fatalf("[DropPct %s bar=%d] got=%.12g want=%.12g", tk, i, q.DropPct, want)
				}
			}
			// TrendOK: цена выше SMA(100).
			if len(prices) >= 100 {
				sma := refSMA(prices, 100)
				want := last > sma
				if q.TrendOK != want {
					t.Fatalf("[TrendOK %s bar=%d] got=%v want=%v (last=%.4g sma=%.4g)", tk, i, q.TrendOK, want, last, sma)
				}
				if q.TrendDown != (last < sma) {
					t.Fatalf("[TrendDown %s bar=%d] got=%v want=%v", tk, i, q.TrendDown, last < sma)
				}
			}
			// HTF: дневное закрытие vs SMA(20) дневных закрытий.
			if len(htf) >= 20 {
				sma := refSMA(htf, 20)
				lastH := htf[len(htf)-1]
				wantOK, wantDown := lastH > sma, lastH < sma
				wantScore := (lastH/sma - 1) * 100
				if q.HTFOK != wantOK || q.HTFDown != wantDown {
					t.Fatalf("[HTF %s bar=%d] got=(%v,%v) want=(%v,%v)", tk, i, q.HTFOK, q.HTFDown, wantOK, wantDown)
				}
				if math.Abs(q.HTFScore-wantScore) > ctxTol {
					t.Fatalf("[HTFScore %s bar=%d] got=%.12g want=%.12g", tk, i, q.HTFScore, wantScore)
				}
				if q.HTFTrend == "" {
					t.Fatalf("[HTFTrend %s bar=%d] пустой тренд", tk, i)
				}
			}
			// H1: положение цены vs EMA(24) часовых закрытий + наклон EMA(5 назад).
			if len(h1) >= 24 {
				ema := refEMA(h1, 24)
				if !math.IsNaN(ema[len(ema)-1]) {
					lastH := h1[len(h1)-1]
					lastEma := ema[len(ema)-1]
					wantDown := lastH < lastEma && len(ema) >= 6 && ema[len(ema)-6] > lastEma
					wantOK := lastH > lastEma && len(ema) >= 6 && ema[len(ema)-6] < lastEma
					if q.H1Down != wantDown || q.H1OK != wantOK {
						t.Fatalf("[H1 %s bar=%d] got=(%v,%v) want=(%v,%v)", tk, i, q.H1OK, q.H1Down, wantOK, wantDown)
					}
					wantScore := (lastH/lastEma - 1) * 100
					if math.Abs(q.H1Score-wantScore) > ctxTol {
						t.Fatalf("[H1Score %s bar=%d] got=%.12g want=%.12g", tk, i, q.H1Score, wantScore)
					}
				}
			}
			// MomUp: last>SMA(30), SMA(30) растёт (против 3 баров назад), EMA(10)>EMA(30).
			if len(prices) >= 34 {
				sma30 := refSMA(prices, 30)
				sma30Prev := refSMA(prices[:len(prices)-3], 30)
				e10 := refEMA(prices, 10)
				e30 := refEMA(prices, 30)
				want := last > sma30 && sma30 > sma30Prev && e10[len(e10)-1] > e30[len(e30)-1]
				if q.MomUp != want {
					t.Fatalf("[MomUp %s bar=%d] got=%v want=%v", tk, i, q.MomUp, want)
				}
			}
			// Independent current program-window coverage and two-pass weighted mean.
			var sumPV, sumV float64
			local := cs[len(cs)-1].Begin.In(mskZone)
			anchor := time.Date(local.Year(), local.Month(), local.Day(), 10, 0, 0, 0, mskZone)
			expected, complete := anchor, !cs[len(cs)-1].Begin.Before(anchor)
			for _, c := range cs {
				if c.Begin.Before(anchor) {
					continue
				}
				if !c.Begin.Equal(expected) {
					complete = false
				}
				expected = c.Begin.Add(5 * time.Minute)
				typ := (c.High + c.Low + c.Close) / 3
				sumPV += typ * float64(c.Volume)
				sumV += float64(c.Volume)
			}
			if complete && sumV > 0 {
				wantVwap := sumPV / sumV
				if math.Abs(q.Vwap-wantVwap) > ctxTol {
					t.Fatalf("[Vwap %s bar=%d] got=%.12g want=%.12g", tk, i, q.Vwap, wantVwap)
				}
				wantPct := (last/wantVwap - 1) * 100
				if math.Abs(q.VwapPct-wantPct) > ctxTol {
					t.Fatalf("[VwapPct %s bar=%d] got=%.12g want=%.12g", tk, i, q.VwapPct, wantPct)
				}
			} else if q.Vwap != 0 || q.VwapPct != 0 || q.VwapObservation == nil || q.VwapObservation.Issue == "" {
				t.Fatal("incomplete VWAP became a valid feature", tk, i, q.VwapObservation)
			}
			// RSI2: последний RSI(2) Уайлдера.
			if len(prices) >= 3 {
				arr := refRSIArr(prices, 2)
				want := arr[len(arr)-1]
				if math.IsNaN(q.RSI2) != math.IsNaN(want) || (!math.IsNaN(q.RSI2) && math.Abs(q.RSI2-want) > ctxTol) {
					t.Fatalf("[RSI2 %s bar=%d] got=%.12g want=%.12g", tk, i, q.RSI2, want)
				}
			}
			// ChgPct: последняя к первой в окне.
			if len(prices) >= 2 && prices[0] > 0 {
				want := (last/prices[0] - 1) * 100
				if math.Abs(q.ChgPct-want) > ctxTol {
					t.Fatalf("[ChgPct %s bar=%d] got=%.12g want=%.12g", tk, i, q.ChgPct, want)
				}
			}
			// Ликвидность: TurnoverPM (медиана) и DayTurnover (сумма дня).
			wantPM := refTurnoverPM(cs)
			if math.Abs(q.TurnoverPM-wantPM) > 1e-6*math.Max(1, wantPM) {
				t.Fatalf("[TurnoverPM %s bar=%d] got=%.12g want=%.12g", tk, i, q.TurnoverPM, wantPM)
			}
			wantDay := refDayTurnover(cs)
			if math.Abs(q.DayTurnover-wantDay) > 1e-6*math.Max(1, wantDay) {
				t.Fatalf("[DayTurnover %s bar=%d] got=%.9g want=%.9g", tk, i, q.DayTurnover, wantDay)
			}
		}
		t.Logf("baseQuote-контекст %s: %d префиксов сверены с эталоном", tk, (n-150)/50+1)
	}
}
