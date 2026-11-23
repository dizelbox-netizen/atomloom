// Пакет pairs — парный трейдинг (статарбитраж) на связанных бумагах: два актива,
// исторически ходящих вместе (SBER/SBERP, TATN/TATNP, SNGS/SNGSP), разъезжаются —
// ставим на возврат спреда к норме. Рыночно-нейтральный класс альфы: P/L зависит
// от относительного движения пары, а не от направления рынка.
//
// Математика: спред = ln(A) − β·ln(B), β — коэффициент хеджа по OLS на обучающей
// части истории. Спред нормируется в z-score по скользящему окну. Вход при
// |z| ≥ Entry, выход при |z| ≤ Exit, аварийный выход при |z| ≥ StopZ или по
// таймеру MaxHold. Половина жизни спреда (Ornstein-Uhlenbeck) оценивает, как
// быстро спред возвращается к среднему.
package pairs

import (
	"math"
	"time"

	"tradertip/internal/moex"
)

// Params — параметры прогона пары.
type Params struct {
	Window    int     // окно z-score, баров (0 → 60)
	Entry     float64 // |z| для входа (0 → 2.0)
	Exit      float64 // |z| для выхода (0 → 0.5)
	StopZ     float64 // аварийный выход (0 → 3.5)
	MaxHold   int     // максимум баров в позиции (0 → 20)
	CostPct   float64 // полная круговая издержка обеих ног, % (0 → 0.4)
	TrainFrac float64 // доля истории для подбора хеджа (0..1; 0 → 0.5)
}

// Default — рабочие значения по умолчанию.
var Default = Params{Window: 60, Entry: 2.0, Exit: 0.5, StopZ: 3.5, MaxHold: 20, CostPct: 0.4, TrainFrac: 0.5}

// Trade — закрытая сделка по спреду.
type Trade struct {
	PnL float64 // net P/L, units of initial allocated capital

	EntrySignalIdx, ExitSignalIdx int
	EntryIdx, ExitIdx             int     // индексы выровненного ряда
	LongSpread                    bool    // true: лонг A против B; false: наоборот
	RetPct                        float64 // чистая доходность сделки, % (после издержек)
	Reason                        string  // «цель» | «стоп» | «таймер»
}

// Result — итог прогона пары.
type Result struct {
	OK          bool // диагностический расчёт выполнен, не торговый допуск
	Status      string
	Limitations []string
	Trades      []Trade
	TotalRetPct float64 // доходность условного общего капитала, % (реинвестирование)
	AvgPct      float64 // средняя сделка, %
	WinPct      float64 // доля прибыльных, %
	PF          float64 // profit factor (Inf — убытков нет)
	MaxDD       float64 // макс. просадка по закрытиям баров и исполнениям, %
	HedgeRatio  float64 // β хеджа (по обучающей части)
	HalfLife    float64 // половина жизни спреда, баров (−1 — не возвращается)
	N           int     // выровненных баров
	Params      Params
}

// HedgeRatio fits log(A) = intercept + beta*log(B), matching SpreadSeries.
func HedgeRatio(a, b []float64) float64 {
	n := len(a)
	if n != len(b) || n < 3 {
		return math.NaN()
	}
	var sa, sb float64
	for i := 0; i < n; i++ {
		if !positive(a[i]) || !positive(b[i]) {
			return math.NaN()
		}
		sa += math.Log(a[i])
		sb += math.Log(b[i])
	}
	ma, mb := sa/float64(n), sb/float64(n)
	var num, den float64
	for i := 0; i < n; i++ {
		la, lb := math.Log(a[i])-ma, math.Log(b[i])-mb
		num += la * lb
		den += lb * lb
	}
	if den <= 0 {
		return math.NaN()
	}
	return num / den
}

// SpreadSeries — ряд спреда ln(a) − β·ln(b).
func SpreadSeries(a, b []float64, beta float64) []float64 {
	s := make([]float64, len(a))
	for i := range s {
		s[i] = math.Log(a[i]) - beta*math.Log(b[i])
	}
	return s
}

// RollingZ — z-score по скользящему окну win (до заполнения окна — 0).
func RollingZ(s []float64, win int) []float64 {
	z := make([]float64, len(s))
	if win < 2 {
		return z
	}
	for i := win - 1; i < len(s); i++ {
		var sum, sumSq float64
		for j := i - win + 1; j <= i; j++ {
			sum += s[j]
			sumSq += s[j] * s[j]
		}
		m := sum / float64(win)
		v := sumSq/float64(win) - m*m
		if v <= 0 {
			continue
		}
		z[i] = (s[i] - m) / math.Sqrt(v)
	}
	return z
}

// HalfLife — половина жизни спреда: регрессия Δs на s (AR(1)); −1 — возврата нет.
func HalfLife(s []float64) float64 {
	if len(s) < 10 {
		return -1
	}
	n := float64(len(s) - 1)
	mx, my := 0., 0.
	for i := 1; i < len(s); i++ {
		if !finite(s[i-1]) || !finite(s[i]) {
			return -1
		}
		mx += s[i-1]
		my += s[i]
	}
	mx /= n
	my /= n
	cov, variance := 0., 0.
	for i := 1; i < len(s); i++ {
		x := s[i-1] - mx
		cov += x * (s[i] - my)
		variance += x * x
	}
	if variance <= 0 {
		return -1
	}
	phi := cov / variance
	if phi <= 0 || phi >= 1-1e-12 {
		return -1
	}
	return -math.Ln2 / math.Log(phi)
}

func finite(x float64) bool   { return !math.IsNaN(x) && !math.IsInf(x, 0) }
func positive(x float64) bool { return finite(x) && x > 0 }

// align — выровнять два ряда свечей по времени начала бара.
func align(a, b []moex.Candle) (ca, cb []moex.Candle, dates []time.Time) {
	idx := make(map[int64]moex.Candle, len(b))
	for _, c := range b {
		idx[c.Begin.Unix()] = c
	}
	for _, c := range a {
		if other, ok := idx[c.Begin.Unix()]; ok {
			ca = append(ca, c)
			cb = append(cb, other)
			dates = append(dates, c.Begin)
		}
	}
	return
}

// Run is an isolated, fractional two-leg diagnostic. It cannot validate an
// executable strategy: historical borrow, lots/ticks, spread, depth and delays
// are absent. No broker integration and no automatic research promotion.
func Run(a, b []moex.Candle, p Params) *Result {
	if p.Window == 0 {
		p.Window = 60
	}
	if p.Entry == 0 {
		p.Entry = 2
	}
	if p.Exit == 0 {
		p.Exit = .5
	}
	if p.StopZ == 0 {
		p.StopZ = 3.5
	}
	if p.MaxHold == 0 {
		p.MaxHold = 20
	}
	if p.CostPct == 0 {
		p.CostPct = .4
	}
	if p.TrainFrac == 0 {
		p.TrainFrac = .5
	}
	r := &Result{Params: p, Status: "DIAGNOSTIC_NOT_VALIDATED", Limitations: []string{"fractional legs; no historical lot/tick or capacity model", "short borrow availability and fees unknown", "daily diagnostic is not the intraday long-only research target", "bar-close drawdown misses intrabar extrema"}}
	if p.Window < 2 || p.MaxHold < 1 || !positive(p.Entry) || !positive(p.Exit) || !positive(p.StopZ) || p.Exit >= p.Entry || p.StopZ <= p.Entry || !positive(p.CostPct) || p.CostPct >= 100 || !positive(p.TrainFrac) || p.TrainFrac >= 1 || !validCandles(a) || !validCandles(b) {
		return r
	}
	ca, cb, _ := align(a, b)
	r.N = len(ca)
	if r.N < p.Window+30 {
		return r
	}
	pa, pb := make([]float64, r.N), make([]float64, r.N)
	for i := range ca {
		pa[i], pb[i] = ca[i].Close, cb[i].Close
	}
	trainEnd := int(float64(r.N) * p.TrainFrac)
	if trainEnd < p.Window+10 {
		trainEnd = p.Window + 10
	}
	if trainEnd >= r.N-2 {
		return r
	}
	beta := HedgeRatio(pa[:trainEnd], pb[:trainEnd])
	if !positive(beta) {
		return r
	}
	r.HedgeRatio = beta
	spread := SpreadSeries(pa, pb, beta)
	z := RollingZ(spread, p.Window)
	r.HalfLife = HalfLife(spread[:trainEnd])
	type position struct {
		entry, signal int
		long          bool
		capital       float64
	}
	var cur *position
	cash, peak := 1., 1.
	mark := func(equity float64) {
		if equity > peak {
			peak = equity
		}
		if peak > 0 {
			r.MaxDD = math.Max(r.MaxDD, 100*(1-equity/peak))
		}
	}
	for i := trainEnd; i < r.N; i++ {
		// The prior close can submit for this open. Never execute at that close.
		if cur != nil {
			reason := pairExitReason(cur.long, z[i-1], i-1-cur.entry, p)
			if i == r.N-1 {
				reason = "конец истории"
			} // fixed end-date liquidation, known in advance
			if reason != "" {
				ret := pairReturn(ca[cur.entry].Open, cb[cur.entry].Open, ca[i].Open, cb[i].Open, beta, cur.long, p.CostPct)
				r.Trades = append(r.Trades, Trade{EntrySignalIdx: cur.signal, ExitSignalIdx: i - 1, EntryIdx: cur.entry, ExitIdx: i, LongSpread: cur.long, RetPct: ret * 100, PnL: cur.capital * ret, Reason: reason})
				cash = cur.capital * (1 + ret)
				cur = nil
				mark(cash)
				// Do not re-enter on the same close that already requested an exit.
				continue
			}
		} else if i > trainEnd && i < r.N-1 && math.Abs(z[i-1]) >= p.Entry && math.Abs(z[i-1]) < p.StopZ && cash > 0 {
			cur = &position{entry: i, signal: i - 1, long: z[i-1] < 0, capital: cash}
			mark(cash * (1 - p.CostPct/200))
		}
		if cur != nil {
			ret := pairReturn(ca[cur.entry].Open, cb[cur.entry].Open, ca[i].Close, cb[i].Close, beta, cur.long, p.CostPct)
			mark(cur.capital * (1 + ret))
		} else {
			mark(cash)
		}
	}
	r.TotalRetPct = (cash - 1) * 100
	gw, gl, sum, wins := 0., 0., 0., 0
	for _, tr := range r.Trades {
		sum += tr.RetPct
		if tr.RetPct > 0 {
			wins++
			gw += tr.PnL
		} else {
			gl -= tr.PnL
		}
	}
	if len(r.Trades) > 0 {
		r.AvgPct = sum / float64(len(r.Trades))
		r.WinPct = 100 * float64(wins) / float64(len(r.Trades))
	}
	if gl > 0 {
		r.PF = gw / gl
	} else if gw > 0 {
		r.PF = math.Inf(1)
	}
	r.OK = true
	return r
}

// Gross exposure is one unit of allocated capital, split 1:beta. Entry and
// exit costs are charged on actual gross notionals, including the short leg.
func pairReturn(entryA, entryB, exitA, exitB, beta float64, long bool, costPct float64) float64 {
	wa, wb := 1/(1+beta), beta/(1+beta)
	ra, rb := exitA/entryA, exitB/entryB
	pnl := wa*(ra-1) - wb*(rb-1)
	if !long {
		pnl = -pnl
	}
	return pnl - (costPct/200)*(1+wa*ra+wb*rb)
}

func pairExitReason(long bool, z float64, held int, p Params) string {
	if (long && z <= -p.StopZ) || (!long && z >= p.StopZ) {
		return "стоп"
	}
	// Crossing through zero is also a return to the mean, even if the sampled
	// close skips the narrow target band.
	if (long && z >= -p.Exit) || (!long && z <= p.Exit) {
		return "цель"
	}
	if held >= p.MaxHold {
		return "таймер"
	}
	return ""
}

func validCandles(candles []moex.Candle) bool {
	for i, c := range candles {
		if c.Begin.IsZero() || (i > 0 && !c.Begin.After(candles[i-1].Begin)) || !positive(c.Open) || !positive(c.Close) || !positive(c.High) || !positive(c.Low) || c.Volume < 0 || c.High < math.Max(c.Open, c.Close) || c.Low > math.Min(c.Open, c.Close) || c.Low > c.High {
			return false
		}
	}
	return true
}
