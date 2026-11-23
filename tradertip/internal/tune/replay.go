// Реплей адаптера на истории (этап 3, раздел 3.3 ТЗ): движок прокручивает
// историю по дням, адаптер в каждый день видит ТОЛЬКО сделки, закрытые до
// начала этого дня, строит таблицу и фильтрует входы дня — как жил бы в
// реальном времени. Подглядывание вперёд исключено конструкцией: правило дня D
// строится по сделкам с ExitTime < начала D, поэтому исход сделки, закрытой
// после начала D, в правило дня D попасть не может.
//
// Метрики реплея против «замороженного» прогона с дефолтами: net P/L, PF,
// просадка, Sharpe по дневным P/L, число сделок, распределение по часам.
// Вердикт: адаптер может включаться в живой режим только если на реплее его
// корректировки улучшали результат (PF-дельта > 0 после издержек, просадка не
// хуже, сделок не менее 50% от базового) — иначе он остаётся в наблюдении.
//
// Ограничение метода (честно): блокировка входа считается «сэкономленным»
// P/L сделки; освободившийся риск-бюджет не перераспределяется в другие входы.
// Оценка консервативна по числу сделок, но игнорирует эффект замещения.
package tune

import (
	"fmt"
	"io"
	"math"
	"sort"
	"time"

	"tradertip/internal/trades"
)

// Metrics — метрики набора сделок (NET, PnL уже с комиссиями).
type Metrics struct {
	N      int     // сделок
	Wins   int     // прибыльных
	PnL    float64 // суммарный NET P/L, ₽
	PF     float64 // profit factor
	MaxDD  float64 // макс. просадка кумулятивной кривой P/L, ₽
	Sharpe float64 // среднее/ст.отклонение ДНЕВНОГО P/L (без аннуализации)
}

// computeMetrics считает метрики по списку сделок (кривая капитала — по
// времени выхода).
func computeMetrics(list []trades.Trade) Metrics {
	m := Metrics{N: len(list)}
	sorted := append([]trades.Trade(nil), list...)
	sort.Slice(sorted, func(i, j int) bool {
		et, ei := exitT(sorted[i]), exitT(sorted[j])
		if et.Equal(ei) {
			return sorted[i].ID < sorted[j].ID
		}
		return et.Before(ei)
	})
	eq, peak, winSum, lossSum := 0.0, 0.0, 0.0, 0.0
	for _, tr := range sorted {
		m.PnL += tr.PnL
		if tr.PnL > 0 {
			m.Wins++
			winSum += tr.PnL
		} else {
			lossSum -= tr.PnL
		}
		eq += tr.PnL
		if eq > peak {
			peak = eq
		}
		if peak-eq > m.MaxDD {
			m.MaxDD = peak - eq
		}
	}
	if lossSum > 0 {
		m.PF = winSum / lossSum
	}
	m.Sharpe = dailySharpe(sorted)
	return m
}

func exitT(tr trades.Trade) time.Time {
	et, err := time.Parse(time.RFC3339, tr.ExitTime)
	if err != nil {
		return time.Time{}
	}
	return et
}

// dailySharpe — mean/std дневных сумм P/L (дни с хотя бы одной сделкой).
func dailySharpe(sorted []trades.Trade) float64 {
	perDay := map[string]float64{}
	for _, tr := range sorted {
		et := exitT(tr)
		if et.IsZero() {
			continue
		}
		perDay[et.In(moscow).Format("2006-01-02")] += tr.PnL
	}
	if len(perDay) < 2 {
		return 0
	}
	var sum float64
	vals := make([]float64, 0, len(perDay))
	days := make([]string, 0, len(perDay))
	for d := range perDay {
		days = append(days, d)
	}
	sort.Strings(days)
	for _, d := range days {
		v := perDay[d]
		vals = append(vals, v)
		sum += v
	}
	mean := sum / float64(len(vals))
	var ss float64
	for _, v := range vals {
		ss += (v - mean) * (v - mean)
	}
	std := math.Sqrt(ss / float64(len(vals)-1))
	if std == 0 {
		return 0
	}
	return mean / std
}

// FoldResult — walk-forward окно: таблица обучена на префиксе ДО окна,
// проверка только на сделках окна (последовательные OOS-окна, раздел 3.4 ТЗ).
type FoldResult struct {
	TestFrom, TestTo string // границы окна (дни входа, МСК)
	TestDays         int
	Base             Metrics // замороженный дефолт на окне
	Adapt            Metrics // адаптер на окне
	Blocked          int     // входов, заблокированных таблицей
	BlockedPnL       float64 // их суммарный P/L (сэкономлено, если блокировка верна)
	Purged           int     // outcomes unavailable by this window's end
}

// ReplayResult — итог реплея.
type ReplayResult struct {
	FirstDay, LastDay string
	Base              Metrics           // замороженный прогон: все сделки
	Adapt             Metrics           // адаптер день-за-днём
	Blocked           int               // всего заблокированных входов
	BlockedPnL        float64           // суммарный P/L заблокированных
	HourBase          map[string]*Group // по часам: дефолт (все сделки)
	HourAdapt         map[string]*Group // по часам: после адаптера (пропущенные)
	Folds             []FoldResult
	Verdict           string
	CanApply          bool
	ComparisonPassed  bool
	Evidence          HistoricalEvidence
}

// Replay прогоняет адаптер по истории день-за-днём. folds — число
// последовательных walk-forward окон (1 — без разбиения). cfg — правила
// построения таблиц (DefaultBootstrap).
func Replay(all []trades.Trade, folds int, cfg BootstrapCfg) *ReplayResult {
	checked, evidence, err := historicalEvidence(all, struct {
		Folds int
		Cfg   BootstrapCfg
	}{folds, cfg}, time.Now())
	if err != nil {
		evidence.Reason = err.Error()
		return &ReplayResult{Evidence: evidence, Verdict: "ОСТАЁТСЯ В НАБЛЮДЕНИИ: " + err.Error()}
	}
	all = checked
	// Группируем сделки по ДНЯМ ВХОДА (МСК); всё — по индексам в all.
	byDay := map[string][]int{}
	var days []string
	for i, tr := range all {
		et, err := time.Parse(time.RFC3339, tr.EntryTime)
		if err != nil {
			continue // сделка без разбираемого времени входа не фильтруется
		}
		d := et.In(moscow).Format("2006-01-02")
		if _, seen := byDay[d]; !seen {
			days = append(days, d)
		}
		byDay[d] = append(byDay[d], i)
	}
	sort.Strings(days)
	if len(days) == 0 {
		return &ReplayResult{Verdict: "нет данных для реплея"}
	}
	if folds < 1 {
		folds = 1
	}
	if folds > len(days) {
		folds = len(days)
	}
	foldSpan := (len(days) + folds - 1) / folds

	res := &ReplayResult{
		Evidence: evidence,
		FirstDay: days[0], LastDay: days[len(days)-1],
		HourBase: map[string]*Group{}, HourAdapt: map[string]*Group{},
		Base: computeMetrics(all),
	}
	res.Folds = make([]FoldResult, 0, folds)
	// Разбивка дней на фолды (последовательные окна).
	foldOf := func(dayIdx int) int {
		f := dayIdx / foldSpan
		if f >= folds {
			f = folds - 1
		}
		return f
	}
	foldBase := make([][]int, folds)
	foldAdapt := make([][]int, folds)

	// pending — сделки по времени ВЫХОДА; перед обработкой дня D всё, что
	// закрыто строго до начала D, переезжает в closed (обозримое адаптеру).
	pending := make([]int, len(all))
	for i := range pending {
		pending[i] = i
	}
	sort.Slice(pending, func(a, b int) bool {
		return exitT(all[pending[a]]).Before(exitT(all[pending[b]]))
	})
	var closed []int
	blocked := map[int]bool{}
	head := 0
	for i, day := range days {
		dayStart, _ := time.ParseInLocation("2006-01-02", day, moscow)
		for head < len(pending) {
			xt := exitT(all[pending[head]])
			if xt.IsZero() || !xt.Before(dayStart) {
				break
			}
			closed = append(closed, pending[head])
			head++
		}
		table := BuildTable(closedOf(all, closed), cfg)
		f := foldOf(i)
		for _, idx := range byDay[day] {
			tr := all[idx]
			hb := res.HourBase[fmt.Sprintf("%02d:00", hourMSK(tr))]
			if hb == nil {
				hb = &Group{}
				res.HourBase[fmt.Sprintf("%02d:00", hourMSK(tr))] = hb
			}
			hb.Add(tr)
			foldBase[f] = append(foldBase[f], idx)
			if table.Allow(tr) {
				ha := res.HourAdapt[fmt.Sprintf("%02d:00", hourMSK(tr))]
				if ha == nil {
					ha = &Group{}
					res.HourAdapt[fmt.Sprintf("%02d:00", hourMSK(tr))] = ha
				}
				ha.Add(tr)
				foldAdapt[f] = append(foldAdapt[f], idx)
			} else {
				blocked[idx] = true
				res.Blocked++
				res.BlockedPnL += tr.PnL
			}
		}
	}
	// Метрики адаптера: все сделки минус заблокированные (сделки без
	// разбираемого времени входа адаптер не фильтрует — остаются в наборе).
	adaptAll := make([]trades.Trade, 0, len(all))
	for i, tr := range all {
		if !blocked[i] {
			adaptAll = append(adaptAll, tr)
		}
	}
	res.Adapt = computeMetrics(adaptAll)

	// Walk-forward окна.
	for f := 0; f < folds; f++ {
		fr := FoldResult{}
		var from, to string
		for i := range days {
			if foldOf(i) == f {
				if from == "" {
					from = days[i]
				}
				to = days[i]
				fr.TestDays++
			}
		}
		fr.TestFrom, fr.TestTo = from, to
		fb := make([]trades.Trade, 0, len(foldBase[f]))
		for _, idx := range foldBase[f] {
			fb = append(fb, all[idx])
		}
		fa := make([]trades.Trade, 0, len(foldAdapt[f]))
		for _, idx := range foldAdapt[f] {
			fa = append(fa, all[idx])
		}
		fr.Base = computeMetrics(fb)
		fr.Adapt = computeMetrics(fa)
		fr.Blocked = fr.Base.N - fr.Adapt.N
		res.Folds = append(res.Folds, fr)
	}
	// Точный BlockedPnL по фолдам: пересчитываем из разницы наборов.
	for f := range res.Folds {
		sum := 0.0
		adaptSet := map[int]bool{}
		for _, idx := range foldAdapt[f] {
			adaptSet[idx] = true
		}
		for _, idx := range foldBase[f] {
			if !adaptSet[idx] {
				sum += all[idx].PnL
			}
		}
		res.Folds[f].BlockedPnL = sum
	}

	res.ComparisonPassed, res.Verdict = verdict(res)
	res.CanApply = false
	res.Verdict += "; только диагностика подмножества сделок, применение запрещено до независимой проверки портфеля и контролируемого выпуска"
	return res
}

// closedOf разворачивает индексы в сделки.
func closedOf(all []trades.Trade, idx []int) []trades.Trade {
	out := make([]trades.Trade, 0, len(idx))
	for _, i := range idx {
		out = append(out, all[i])
	}
	return out
}

// verdict — правило включения адаптера (разделы 3.2–3.3 ТЗ): PF строго лучше,
// P/L строго лучше, просадка не хуже, сделок не менее 50% базовых. Все четыре
// условия — консервативная конъюнкция; печатается каждое.
func verdict(r *ReplayResult) (bool, string) {
	if r.Base.N == 0 {
		return false, "нет сделок в базовом прогоне"
	}
	nOK := r.Adapt.N >= r.Base.N/2
	pfOK := r.Adapt.PF > r.Base.PF
	pnlOK := r.Adapt.PnL > r.Base.PnL
	ddOK := r.Adapt.MaxDD <= r.Base.MaxDD
	if nOK && pfOK && pnlOK && ddOK {
		return true, fmt.Sprintf("ДИАГНОСТИЧЕСКОЕ СРАВНЕНИЕ ПРОЙДЕНО: PF %.2f→%.2f, P/L %+.0f→%+.0f₽, DD %.0f→%.0f₽, сделок %d→%d (%.0f%%)",
			r.Base.PF, r.Adapt.PF, r.Base.PnL, r.Adapt.PnL, r.Base.MaxDD, r.Adapt.MaxDD, r.Base.N, r.Adapt.N, 100*float64(r.Adapt.N)/float64(r.Base.N))
	}
	return false, fmt.Sprintf("ОСТАЁТСЯ В НАБЛЮДЕНИИ: PF %.2f→%.2f (%s), P/L %+.0f→%+.0f₽ (%s), DD %.0f→%.0f₽ (%s), сделок %d→%d (%.0f%%, порог 50%%: %s)",
		r.Base.PF, r.Adapt.PF, mark(pfOK), r.Base.PnL, r.Adapt.PnL, mark(pnlOK),
		r.Base.MaxDD, r.Adapt.MaxDD, mark(ddOK), r.Base.N, r.Adapt.N,
		100*float64(r.Adapt.N)/float64(r.Base.N), mark(nOK))
}

func mark(ok bool) string {
	if ok {
		return "ok"
	}
	return "НЕТ"
}

func hourMSK(tr trades.Trade) int {
	et, err := time.Parse(time.RFC3339, tr.EntryTime)
	if err != nil {
		return 0
	}
	return et.In(moscow).Hour()
}

// PrintReplay печатает отчёт реплея.
func PrintReplay(r *ReplayResult, w io.Writer) {
	fmt.Fprintf(w, "═══ РЕПЛЕЙ АДАПТЕРА (этап 3, bootstrap) ═══\n")
	fmt.Fprintf(w, "история: %s … %s; таблица дня строится только по сделкам, закрытым до начала дня (без подглядывания)\n\n", r.FirstDay, r.LastDay)
	fmt.Fprintf(w, "scope=%s; data=%s; config=%s; это фильтрация закрытых сделок, без общего капитала и модели исполнения\n\n", r.Evidence.Scope, r.Evidence.DataSHA256, r.Evidence.ConfigSHA256)
	fmt.Fprintf(w, "── Замороженный дефолт vs адаптер ──\n")
	fmt.Fprintf(w, "  сделок:  %d → %d\n", r.Base.N, r.Adapt.N)
	fmt.Fprintf(w, "  net P/L: %+.0f₽ → %+.0f₽\n", r.Base.PnL, r.Adapt.PnL)
	fmt.Fprintf(w, "  PF:      %.2f → %.2f\n", r.Base.PF, r.Adapt.PF)
	fmt.Fprintf(w, "  max DD:  %.0f₽ → %.0f₽\n", r.Base.MaxDD, r.Adapt.MaxDD)
	fmt.Fprintf(w, "  Sharpe:  %.2f → %.2f (дневной)\n", r.Base.Sharpe, r.Adapt.Sharpe)
	fmt.Fprintf(w, "  заблокировано входов: %d, их P/L %+.0f₽ (сэкономлено, если блокировки верны)\n\n", r.Blocked, r.BlockedPnL)

	fmt.Fprintln(w, "── Walk-forward по фолдам (обучение на префиксе, проверка на окне) ──")
	for i, f := range r.Folds {
		fmt.Fprintf(w, "  фолд %d %s…%s (%d дн.): base P/L %+.0f₽ PF %.2f | adapt P/L %+.0f₽ PF %.2f | заблокировано %d (%+.0f₽)\n",
			i+1, f.TestFrom, f.TestTo, f.TestDays,
			f.Base.PnL, f.Base.PF, f.Adapt.PnL, f.Adapt.PF, f.Blocked, f.BlockedPnL)
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, "── Распределение по часам (пропущено адаптером vs все сделки) ──")
	hours := make([]string, 0, len(r.HourBase))
	for h := range r.HourBase {
		hours = append(hours, h)
	}
	sort.Strings(hours)
	for _, h := range hours {
		b, a := r.HourBase[h], r.HourAdapt[h]
		an, apnl := 0, 0.0
		if a != nil {
			an, apnl = a.N, a.PnL
		}
		fmt.Fprintf(w, "  %s: было N=%3d P/L %+.0f₽ → осталось N=%3d P/L %+.0f₽\n", h, b.N, b.PnL, an, apnl)
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "ВЕРДИКТ: %s\n", r.Verdict)
}
