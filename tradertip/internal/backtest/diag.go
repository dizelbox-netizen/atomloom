package backtest

import (
	"fmt"
	"sort"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// Диагностический прогон автонастройки (06.10.2026): «только сигналы, без
// исполнения сделок». На всей истории окна собираются ВСЕ кандидаты входа
// (сработал технабор ИЛИ нейросеть ≥ AIScoreMin) и для каждого фильтра —
// распределение его значений. Из квантилей строятся пороги, отсекающие
// 10/30/50/70/90% сигналов: сетка оптимизатора всегда накрывает рабочую зону,
// а не «отсекает всё» (дефект 05.10: лучший результат 0 сделок).
// Ядро эмуляции (basket.go) не затрагивается.

// DiagPoint — один кандидат входа со значениями всех фильтров и сырым
// форвард-результатом (без управления выходами).
type DiagPoint struct {
	Ticker            string
	SignalAt, LabelAt time.Time // causal close availability; zero when interval is unknown
	EntryScore        float64   // effective long entry confidence, not signed technical composite
	Day               string
	Min               int     // минуты суток МСК (0 = 00:00) — для майнинга ячеек «час дня»
	Score             float64 // композит набора (min-score)
	AI                float64 // сигнал нейросети (-1 — нет модели)
	RVOL              float64
	Vol               float64 // реализованная вола (кап max-vol)
	Fall              float64 // падение за 10 баров, ≥0 (нож)
	Rise              float64 // рост за 10 баров, ≥0 (пик)
	TurnPm            float64 // медианный оборот, ₽/мин
	Price             float64
	Confl             float64 // сила «против»: -мин.балл сработавших продаж, ≥0
	VwapD             float64 // цена/VWAP − 1
	TrendD            float64 // цена/SMA(TrendBars) − 1
	Brdth             float64 // рыночная широта: доля бумаг корзины выше SMA20
	Fwd               float64 // от следующего открытия до закрытия горизонта, % после расходов
}

// DiagLevel — один уровень порога фильтра.
type DiagLevel struct {
	CutPct int     // отсекается CutPct% кандидатов
	Cut    float64 // значение порога
	Passed int     // прошло кандидатов
	Expect float64 // средний сырой Fwd прошедших, %
}

// DiagFilter — распределение значений фильтра по кандидатам + уровни порогов.
type DiagFilter struct {
	Name   string `json:"name"`
	Dir    string `json:"dir"` // "min" — порог снизу (проходит v≥cut), "max" — сверху (v≤cut)
	Min    float64
	Median float64
	Max    float64
	Levels []DiagLevel `json:"levels"`
	TooFew bool        `json:"too_few"` // даже мягкий порог оставляет < N_MIN сигналов
}

// DiagTicker — сводка кандидатов по бумаге.
type DiagTicker struct {
	Ticker  string  `json:"ticker"`
	Signals int     `json:"signals"`
	Expect  float64 `json:"expect"` // средний сырой Fwd, %
	Median  float64 `json:"median"`
	Wins    int     `json:"wins"` // Fwd > 0
}

// DiagReport — отчёт диагностического прогона.
type DiagReport struct {
	InputError   string         `json:"inputError,omitempty"`
	Attempt      *BasketAttempt `json:"attempt,omitempty"`
	CacheAttempt *BasketAttempt `json:"cacheAttempt,omitempty"`
	Scope        string         `json:"scope"`
	Days         int            `json:"days"`
	From, To     string         // окно данных
	Tickers      int            `json:"tickers"`
	Bars         int            `json:"bars"`
	Signals      int            `json:"signals"`
	Candidates   int            `json:"candidates"`
	LabelIssues  map[string]int `json:"labelIssues,omitempty"`
	HorizonBars  int            `json:"horizon_bars"`
	CostPct      float64        `json:"cost_pct"` // порог роста цены до округления по тику, %
	RawExpect    float64        `json:"raw_expect"`
	RawMedian    float64        `json:"raw_median"`
	Wins         int            `json:"wins"`
	NMin         int            `json:"n_min"`
	Filters      []DiagFilter   `json:"filters"`
	PerTicker    []DiagTicker   `json:"per_ticker"`
	Warn         []string       `json:"warn,omitempty"`
}

// Diagnose — диагностический прогон «сигналы без сделок» по корзине.
// ind — набор стратегий (тот же, что в эмуляции); p — базовые параметры
// (используются AIScoreMin, Cost, EvalWindow, Signals); horizonBars —
// горизонт сырого результата в барах.
func Diagnose(ind interface{}, stocks []BasketStock, p BasketParams, horizonBars int) *DiagReport {
	rep, _ := DiagnoseFull(ind, stocks, p, horizonBars)
	return rep
}

// DiagnoseFull — то же, что Diagnose, но возвращает и сырые точки кандидатов
// (для майнинга ячеек, mining.go). rep.Points НЕ сериализуется в отчёт —
// используется только вызывающим кодом.
func DiagnoseFull(ind interface{}, stocks []BasketStock, p BasketParams, horizonBars int) (*DiagReport, []DiagPoint) {
	if horizonBars <= 0 {
		horizonBars = 30 // 2.5 часа на 5-минутках
	}
	cost, _ := BasketRoundTripCostFloor(p.Cost, p.BuyBias, p.SellBias)
	cache := p.Signals
	if cache == nil {
		cache = PrecomputeSignals(ind, stocks, p)
	}
	if cache != nil && cache.InputError == "" {
		if audit := ValidateBasketInputs(stocks, func() BasketParams { q := p; q.Signals = cache; return q }()); audit.FatalCount > 0 {
			cache = &SignalCache{InputError: audit.RejectionReason()}
		} else if reason := signalCacheStrategyFailure(ind, cache); reason != "" {
			cache = &SignalCache{InputError: reason}
		}
	}
	rep := &DiagReport{HorizonBars: horizonBars, CostPct: cost * 100, NMin: 50, Scope: "signal_forward_change_diagnostic_not_portfolio_return"}
	if cache == nil {
		rep.InputError = "diagnostic strategy Set adapter required"
		rep.Warn = append(rep.Warn, "набор стратегий не распознан — диагностика требует *strategy.Set")
		return rep, nil
	}
	if cache.InputError != "" {
		rep.InputError = cache.InputError
		rep.Warn = append(rep.Warn, cache.InputError)
		return rep, nil
	}
	rep.CacheAttempt = cache.Attempt
	tickers := make([]string, 0, len(stocks))
	for _, s := range stocks {
		tickers = append(tickers, s.Ticker)
	}
	rep.Tickers = len(tickers)
	pricing := newBasketPrices(stocks, p)
	intradaySession := intraday.New(intraday.Config{Enabled: p.Intraday, HoldOvernight: p.HoldOvernight})
	exitLead := intraday.DefaultExitBefore
	if p.IntradayExitMin > 0 {
		exitLead = time.Duration(p.IntradayExitMin) * time.Minute
	}
	// Рыночная широта: доля бумаг выше SMA(20) на каждом штампе времени.
	brdSum := map[int64]int{}
	brdCnt := map[int64]int{}
	above := map[string][]bool{}
	smaOK := map[string][]bool{}
	for _, s := range stocks {
		pr := candleCloses(s.Candles)
		ab := make([]bool, len(pr))
		ok := make([]bool, len(pr))
		for i := range pr {
			if i >= 19 {
				m := strategy.SMA(pr[:i+1], 20)
				if m > 0 {
					ab[i], ok[i] = pr[i] > m, true
				}
			}
		}
		above[s.Ticker], smaOK[s.Ticker] = ab, ok
		for i, c := range s.Candles {
			if ok[i] {
				k := c.Begin.Unix()
				if ab[i] {
					brdSum[k]++
				}
				brdCnt[k]++
			}
		}
	}

	var pts []DiagPoint
	var from, to time.Time
	for _, s := range stocks {
		n := len(s.Candles)
		rep.Bars += n
		if n == 0 {
			continue
		}
		if from.IsZero() || s.Candles[0].Begin.Before(from) {
			from = s.Candles[0].Begin
		}
		if s.Candles[n-1].Begin.After(to) {
			to = s.Candles[n-1].Begin
		}
		pr := candleCloses(s.Candles)
		stepMins := stepMinutes(s.Candles)
		arr := cache.ByTk[s.Ticker]
		aiArr := s.AI
		staysIntraday := p.Intraday && !intradaySession.HoldOvernight(s.Ticker)
		for i := 1; i < n; i++ {
			if i < s.WarmupBars {
				continue
			}
			var cb CachedBar
			if i < len(arr) {
				cb = arr[i]
			}
			ai := -1.0
			if i < len(aiArr) {
				ai = aiArr[i]
			}
			aiCand := p.AIScoreMin > 0 && ai >= p.AIScoreMin
			if cb.Sig != 1 && !aiCand {
				continue
			}
			if p.EvalWindow > 0 && i < p.EvalWindow {
				continue // прогрев окна оценки, как в эмуляции
			}
			rep.Candidates++
			signalAt, labelAt, fwd, issue := diagnosticForward(s, i, horizonBars, staysIntraday, exitLead, p, pricing)
			if issue != "" {
				if rep.LabelIssues == nil {
					rep.LabelIssues = make(map[string]int)
				}
				rep.LabelIssues[issue]++
				continue
			}
			clock := signalAt
			if clock.IsZero() {
				clock = s.Candles[i].Begin
			}
			lt := clock.In(risk.MSK)
			pt := DiagPoint{
				Ticker: s.Ticker, SignalAt: signalAt, LabelAt: labelAt,
				Day: lt.Format(time.DateOnly), Min: lt.Hour()*60 + lt.Minute(),
				Score: float64(cb.Score), AI: ai, Price: s.Candles[i].Close,
				RVOL: rvolAt(s.Candles, i), Vol: strategy.RecentVol(pr[:i+1]), Brdth: -1, Fwd: fwd,
			}
			pt.EntryScore = pt.Score
			if p.AIScoreMin > 0 && ai >= p.AIScoreMin && ai > pt.EntryScore {
				pt.EntryScore = ai
			}
			if k, ok := brdCnt[s.Candles[i].Begin.Unix()]; ok && k > 0 {
				pt.Brdth = float64(brdSum[s.Candles[i].Begin.Unix()]) / float64(k)
			}
			if n10 := i - 10; n10 >= 0 && pr[n10] > 0 {
				d := pr[i]/pr[n10] - 1
				if d < 0 {
					pt.Fall = -d
				} else {
					pt.Rise = d
				}
			}
			pt.TurnPm = turnoverAt(s.Candles, i, stepMins)
			if vw := vwapAt(s.Candles[:i+1]); vw > 0 {
				pt.VwapD = s.Candles[i].Close/vw - 1
			}
			if tb := p.TrendBars; tb > 0 && i >= tb {
				if m := strategy.SMA(pr[:i+1], tb); m > 0 {
					pt.TrendD = s.Candles[i].Close/m - 1
				}
			}
			pt.Confl = -float64(cb.MinOppSell) // ≥0: сила противоположного консенсуса
			pts = append(pts, pt)
		}
	}
	rep.From, rep.To = from.Format("2006-01-02"), to.Format("2006-01-02")
	rep.Signals = len(pts)
	if rep.Candidates != rep.Signals {
		rep.Warn = append(rep.Warn, fmt.Sprintf("Оценены %d из %d сигналов. Для остальных недоступна цена или полный допустимый горизонт.", rep.Signals, rep.Candidates))
	}
	if len(pts) == 0 {
		if rep.Candidates == 0 {
			rep.Warn = append(rep.Warn, "Стратегии не дали сигналов покупки в проверенном окне.")
		}
		return rep, pts
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].Day < pts[j].Day })
	if len(pts) > 0 {
		rep.From, rep.To = pts[0].Day, pts[len(pts)-1].Day
	}

	// Агрегаты: дни, бумаги.
	daySet := map[string]bool{}
	tkAgg := map[string]*DiagTicker{}
	var fwds []float64
	for _, pt := range pts {
		fwds = append(fwds, pt.Fwd)
		daySet[pt.Day] = true
		a := tkAgg[pt.Ticker]
		if a == nil {
			a = &DiagTicker{Ticker: pt.Ticker}
			tkAgg[pt.Ticker] = a
		}
		a.Signals++
		a.Expect += pt.Fwd
		if pt.Fwd > 0 {
			a.Wins++
		}
	}
	rep.Days = len(daySet)
	rep.RawExpect = mean(fwds)
	rep.RawMedian = medianOf(fwds)
	for _, f := range fwds {
		if f > 0 {
			rep.Wins++
		}
	}
	for _, a := range tkAgg {
		a.Expect /= float64(a.Signals)
		a.Median = 0
		rep.PerTicker = append(rep.PerTicker, *a)
	}
	sort.Slice(rep.PerTicker, func(i, j int) bool { return rep.PerTicker[i].Signals > rep.PerTicker[j].Signals })

	// Фильтры: распределения и уровни порогов.
	type dist struct {
		name string
		dir  string
		vals []float64
	}
	var ds []dist
	add := func(name, dir string, vals []float64) {
		if len(vals) >= 20 {
			ds = append(ds, dist{name, dir, vals})
		}
	}
	var scoreV, aiV, rvolV, volV, fallV, riseV, turnV, priceV, conflV, vwapV, trendV, brdV []float64
	for _, pt := range pts {
		scoreV = append(scoreV, pt.Score)
		if pt.AI >= 0 {
			aiV = append(aiV, pt.AI)
		}
		rvolV = append(rvolV, pt.RVOL)
		volV = append(volV, pt.Vol)
		fallV = append(fallV, pt.Fall)
		riseV = append(riseV, pt.Rise)
		if pt.TurnPm > 0 {
			turnV = append(turnV, pt.TurnPm)
		}
		priceV = append(priceV, pt.Price)
		conflV = append(conflV, pt.Confl)
		if pt.VwapD != 0 {
			vwapV = append(vwapV, pt.VwapD)
		}
		if pt.TrendD != 0 {
			trendV = append(trendV, pt.TrendD)
		}
		if pt.Brdth >= 0 {
			brdV = append(brdV, pt.Brdth)
		}
	}
	add("Мин. балл входа (min-score)", "min", scoreV)
	add("ИИ: мин. уверенность", "min", aiV)
	add("RVOL минимум", "min", rvolV)
	add("Кап волатильности (max-vol)", "max", volV)
	add("Нож: падение за 10 баров", "max", fallV)
	add("Пик: рост за 10 баров", "max", riseV)
	add("Мин. оборот (₽/мин)", "min", turnV)
	add("Мин. цена", "min", priceV)
	add("Консенсус против (сила)", "max", conflV)
	add("VWAP-дистанция", "min", vwapV)
	add("Тренд SMA-дистанция", "min", trendV)
	add("Широта (доля выше SMA20)", "min", brdV)

	nmin := rep.NMin
	if nmin <= 0 {
		nmin = 50
	}
	for _, d := range ds {
		sorted := append([]float64(nil), d.vals...)
		sort.Float64s(sorted)
		f := DiagFilter{Name: d.name, Dir: d.dir, Min: sorted[0], Median: quantile(sorted, 0.5), Max: sorted[len(sorted)-1]}
		for _, pct := range []int{10, 30, 50, 70, 90} {
			var cut float64
			if d.dir == "min" {
				cut = quantile(sorted, float64(pct)/100)
			} else {
				cut = quantile(sorted, 1-float64(pct)/100)
			}
			lv := DiagLevel{CutPct: pct, Cut: cut}
			for _, pt := range pts {
				v := filterVal(d.name, pt)
				if d.dir == "min" && v >= cut || d.dir == "max" && v <= cut {
					lv.Passed++
					lv.Expect += pt.Fwd
				}
			}
			if lv.Passed > 0 {
				lv.Expect /= float64(lv.Passed)
			}
			if lv.Passed >= nmin {
				f.TooFew = false
			}
			if lv.Passed < nmin && pct == 10 {
				f.TooFew = true
			}
			f.Levels = append(f.Levels, lv)
		}
		rep.Filters = append(rep.Filters, f)
	}
	anyOK := false
	for _, f := range rep.Filters {
		if !f.TooFew {
			anyOK = true
		}
	}
	if !anyOK && len(rep.Filters) > 0 {
		rep.Warn = append(rep.Warn, fmt.Sprintf("Ни один порог диагностики не оставил %d оценённых сигналов.", nmin))
	}
	if rep.Signals < nmin {
		rep.Warn = append(rep.Warn, fmt.Sprintf("Оценённых сигналов меньше %d.", nmin))
	}
	if rep.Days > 0 && rep.Days < 15 {
		rep.Warn = append(rep.Warn, fmt.Sprintf("торговых дней %d < 15 — выборка нерепрезентативна", rep.Days))
	}
	return rep, pts
}

func diagnosticForward(s BasketStock, index, horizon int, staysIntraday bool, exitLead time.Duration, p BasketParams, prices basketPrices) (signalAt, labelAt time.Time, fwd float64, issue string) {
	if horizon >= len(s.Candles)-index {
		return signalAt, labelAt, 0, "target_unavailable"
	}
	signal, entry, target := s.Candles[index], s.Candles[index+1], s.Candles[index+horizon]
	interval := time.Duration(s.IntervalMinutes) * time.Minute
	if interval > 0 && interval <= 24*time.Hour {
		signalAt, labelAt = signal.Begin.Add(interval).UTC(), target.Begin.Add(interval).UTC()
	}
	if staysIntraday && interval < 24*time.Hour {
		if signalAt.IsZero() || !entry.Begin.Equal(signalAt) {
			return signalAt, labelAt, 0, "entry_bar_unavailable"
		}
		marketDate := signalAt.In(risk.MSK)
		at := labelAt.In(risk.MSK)
		cutoff := time.Date(marketDate.Year(), marketDate.Month(), marketDate.Day(), 0, 0, 0, 0, risk.MSK).
			Add(time.Duration(intraday.DefaultCloseMinutes)*time.Minute - exitLead)
		if at.After(cutoff) {
			return signalAt, labelAt, 0, "target_after_intraday_exit"
		}
		if labelAt.Sub(signalAt) != time.Duration(horizon)*interval {
			return signalAt, labelAt, 0, "incomplete_horizon"
		}
		if !basketExecutionWindow(p, s.Ticker, signal.Begin, labelAt).Allowed ||
			basketCalendarExitDue(p, s.Ticker, labelAt.Add(-time.Nanosecond)) {
			return signalAt, labelAt, 0, "target_outside_continuous_phase"
		}
	}
	buy, reason := prices.at(s.Ticker, entry.Begin, entry.Open, true)
	if reason != "" {
		return signalAt, labelAt, 0, reason
	}
	sell, reason := prices.at(s.Ticker, target.Begin, target.Close, false)
	if reason != "" {
		return signalAt, labelAt, 0, reason
	}
	debit := buy.Price + p.Cost.Commission(buy.Price)
	credit := sell.Price - p.Cost.Commission(sell.Price)
	fwd = 100 * (credit/debit - 1)
	if !finiteBasketValue(fwd) {
		return signalAt, labelAt, 0, "nonfinite_forward_return"
	}
	return signalAt, labelAt, fwd, ""
}

// filterVal — значение конкретного фильтра у точки (для подсчёта уровней).
func filterVal(name string, pt DiagPoint) float64 {
	switch name {
	case "Мин. балл входа (min-score)":
		return pt.Score
	case "ИИ: мин. уверенность":
		return pt.AI
	case "RVOL минимум":
		return pt.RVOL
	case "Кап волатильности (max-vol)":
		return pt.Vol
	case "Нож: падение за 10 баров":
		return pt.Fall
	case "Пик: рост за 10 баров":
		return pt.Rise
	case "Мин. оборот (₽/мин)":
		return pt.TurnPm
	case "Мин. цена":
		return pt.Price
	case "Консенсус против (сила)":
		return pt.Confl
	case "VWAP-дистанция":
		return pt.VwapD
	case "Тренд SMA-дистанция":
		return pt.TrendD
	case "Широта (доля выше SMA20)":
		return pt.Brdth
	}
	return 0
}

// stepMinutes — медианный шаг баров в минутах (для оборота ₽/мин).
func stepMinutes(cs []moex.Candle) float64 {
	if len(cs) < 5 {
		return 0
	}
	var ds []float64
	for i := 1; i < len(cs) && i < 40; i++ {
		if d := cs[i].Begin.Sub(cs[i-1].Begin).Minutes(); d > 0 {
			ds = append(ds, d)
		}
	}
	if len(ds) == 0 {
		return 0
	}
	sort.Float64s(ds)
	return ds[len(ds)/2]
}

func candleCloses(cs []moex.Candle) []float64 {
	pr := make([]float64, len(cs))
	for i, c := range cs {
		pr[i] = c.Close
	}
	return pr
}

// rvolAt — RVOL на баре i: сумма объёмов 5 баров к предыдущим 5 (как в RunBasket).
func rvolAt(cs []moex.Candle, i int) float64 {
	if i < 10 {
		return 0
	}
	recent, earlier := 0.0, 0.0
	for _, c := range cs[i-4 : i+1] {
		recent += float64(c.Volume)
	}
	for _, c := range cs[i-9 : i-4] {
		earlier += float64(c.Volume)
	}
	if earlier <= 0 {
		return 0
	}
	return recent / earlier
}

// turnoverAt — медианный оборот ₽/мин на окне до бара i (зеркало medianTurnoverPm).
func turnoverAt(cs []moex.Candle, i int, stepMins float64) float64 {
	if stepMins <= 0 {
		return 0
	}
	lo := i - 48
	if lo < 0 {
		lo = 0
	}
	if i-lo < 12 {
		return 0
	}
	vals := make([]float64, 0, i-lo)
	for _, c := range cs[lo : i+1] {
		vals = append(vals, float64(c.Volume)*c.Close)
	}
	sort.Float64s(vals)
	return vals[len(vals)/2] / stepMins
}

func vwapAt(cs []moex.Candle) float64 {
	var pv, vv float64
	for _, c := range cs {
		pv += c.Close * float64(c.Volume)
		vv += float64(c.Volume)
	}
	if vv <= 0 {
		return 0
	}
	return pv / vv
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func medianOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return quantile(s, 0.5)
}

// quantile — линейная интерполяция по отсортированному массиву.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	if q <= 0 {
		return sorted[0]
	}
	if q >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := q * float64(len(sorted)-1)
	lo := int(pos)
	hi := lo + 1
	if hi >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	return sorted[lo] + (pos-float64(lo))*(sorted[hi]-sorted[lo])
}
