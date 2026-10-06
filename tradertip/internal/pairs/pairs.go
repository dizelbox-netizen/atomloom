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
	EntryIdx, ExitIdx int     // индексы выровненного ряда
	LongSpread        bool    // true: лонг A против B; false: наоборот
	RetPct            float64 // чистая доходность сделки, % (после издержек)
	Reason            string  // «цель» | «стоп» | «таймер»
}

// Result — итог прогона пары.
type Result struct {
	OK          bool // данных достаточно для торговли
	Trades      []Trade
	TotalRetPct float64 // суммарная доходность, % (сложение сделок)
	AvgPct      float64 // средняя сделка, %
	WinPct      float64 // доля прибыльных, %
	PF          float64 // profit factor (Inf — убытков нет)
	MaxDD       float64 // макс. просадка кумулятивной кривой, п.п.
	HedgeRatio  float64 // β хеджа (по обучающей части)
	HalfLife    float64 // половина жизни спреда, баров (−1 — не возвращается)
	N           int     // выровненных баров
	Params      Params
}

// HedgeRatio — β регрессии ln(b) на ln(a) методом наименьших квадратов.
func HedgeRatio(a, b []float64) float64 {
	n := len(a)
	if n != len(b) || n < 3 {
		return 1
	}
	var sa, sb float64
	for i := 0; i < n; i++ {
		sa += math.Log(a[i])
		sb += math.Log(b[i])
	}
	ma, mb := sa/float64(n), sb/float64(n)
	var num, den float64
	for i := 0; i < n; i++ {
		la, lb := math.Log(a[i])-ma, math.Log(b[i])-mb
		num += la * lb
		den += la * la
	}
	if den <= 0 {
		return 1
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
	n := len(s)
	if n < 10 {
		return -1
	}
	var num, den float64
	for i := 1; i < n; i++ {
		num += s[i-1] * (s[i] - s[i-1])
		den += s[i-1] * s[i-1]
	}
	if den <= 0 || num >= 0 {
		return -1 // спред расходится
	}
	lambda := num / den
	return math.Ln2 / (-lambda)
}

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

// Run — прогон пары по дневным (или одинаковым по интервалу) свечам.
func Run(a, b []moex.Candle, p Params) *Result {
	if p.Window <= 0 {
		p.Window = 60
	}
	if p.Entry <= 0 {
		p.Entry = 2.0
	}
	if p.Exit <= 0 {
		p.Exit = 0.5
	}
	if p.StopZ <= 0 {
		p.StopZ = 3.5
	}
	if p.MaxHold <= 0 {
		p.MaxHold = 20
	}
	if p.CostPct <= 0 {
		p.CostPct = 0.4
	}
	if p.TrainFrac <= 0 || p.TrainFrac >= 1 {
		p.TrainFrac = 0.5
	}
	r := &Result{Params: p}
	ca, cb, _ := align(a, b)
	r.N = len(ca)
	if r.N < p.Window+30 {
		return r // данных мало — честно не торгуем
	}
	pa := make([]float64, r.N)
	pb := make([]float64, r.N)
	for i := 0; i < r.N; i++ {
		if ca[i].Close <= 0 || cb[i].Close <= 0 {
			r.N = i
			break
		}
		pa[i], pb[i] = ca[i].Close, cb[i].Close
	}
	if r.N < p.Window+30 {
		return r
	}
	trainEnd := int(float64(r.N) * p.TrainFrac)
	if trainEnd < p.Window+10 {
		trainEnd = p.Window + 10
	}
	beta := HedgeRatio(pa[:trainEnd], pb[:trainEnd])
	r.HedgeRatio = beta
	spread := SpreadSeries(pa, pb, beta)
	z := RollingZ(spread, p.Window)
	r.HalfLife = HalfLife(spread[:trainEnd])

	type pos struct {
		entry int
		long  bool
	}
	var cur *pos
	flat := func(exit int, reason string) {
		if cur == nil {
			return
		}
		base := math.Log(pa[exit]/pa[cur.entry]) - beta*math.Log(pb[exit]/pb[cur.entry])
		ret := base * 100
		if !cur.long {
			ret = -ret
		}
		ret -= p.CostPct
		r.Trades = append(r.Trades, Trade{EntryIdx: cur.entry, ExitIdx: exit, LongSpread: cur.long, RetPct: ret, Reason: reason})
		cur = nil
	}
	for i := trainEnd; i < r.N; i++ {
		az := math.Abs(z[i])
		if cur == nil {
			if az >= p.Entry {
				long := z[i] < 0
				cur = &pos{entry: i, long: long}
			}
			continue
		}
		held := i - cur.entry
		against := (cur.long && z[i] >= p.StopZ) || (!cur.long && z[i] <= -p.StopZ)
		switch {
		case against:
			flat(i, "стоп")
		case az <= p.Exit:
			flat(i, "цель")
		case held >= p.MaxHold:
			flat(i, "таймер")
		}
	}
	if cur != nil {
		flat(r.N-1, "конец истории")
	}

	// Метрики.
	r.TotalRetPct = 0
	gw, gl := 0.0, 0.0
	wins := 0
	eq, peak := 0.0, 0.0
	for _, t := range r.Trades {
		r.TotalRetPct += t.RetPct
		eq += t.RetPct
		if eq > peak {
			peak = eq
		}
		if peak-eq > r.MaxDD {
			r.MaxDD = peak - eq
		}
		if t.RetPct >= 0 {
			gw += t.RetPct
			wins++
		} else {
			gl -= t.RetPct
		}
	}
	if len(r.Trades) > 0 {
		r.AvgPct = r.TotalRetPct / float64(len(r.Trades))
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
