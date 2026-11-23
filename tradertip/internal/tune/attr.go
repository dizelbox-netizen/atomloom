// Пакет tune — система самонастройки параметров торговли (контуры тактических
// таблиц, ночного автоподбора и атрибуции сделок). На этапе 2 здесь только
// АТРИБУЦИЯ: разбор каждой закрытой сделки по снимку контекста входа (час МСК,
// режим рынка, RVOL, композит, волатильность, ликвидность ленты, рыночная
// широта, контекст защитных гейтов) и диагноз одной из категорий:
//
//	«типер-специфика»            — тикер статистически устойчиво убыточен, надо блокировать его, а не крутить пороги;
//	«смена режима рынка»         — вход против risk-off/в волатильности, лечится профиль режима, не глобальные пороги;
//	«вход слишком рано»          — перед сигналом гейты отклоняли вход, но вето не дожало (контекст ниже порога вето);
//	«вход слишком поздно»        — сигнал силой выше рабочего порога пришёл при ещё не подтверждённом объёме (RVOL<1);
//	«вход не нужен был вообще»   — сделка легла в статистически убыточную ячейку контекста;
//	«» (без диагноза)            — прибыльная сделка или шум вне категорий.
//
// Атрибуция НИЧЕГО не меняет: только группирует и печатает. Автокоррекции —
// этапы 4+ (отдельные контуры с окнами наблюдения и самоокупаемостью).
//
// Все группировки считаются по NET P/L (trades.Trade.PnL уже с учётом комиссий
// всех филлов позиции) — целевая метрика системы, не gross.
package tune

import (
	"fmt"
	"io"
	"sort"

	"tradertip/internal/trades"
)

// Пороги атрибуции — рабочие дефолты движка, чтобы диагнозы согласовывались с
// тем, как реально работают фильтры:
const (
	// gateVetoThr — порог вето «горячего контекста» (--ai-gate-veto, дефолт 3):
	// сумма отклонений гейтов прямо перед входом. Ниже порога вето не сработало —
	// если сделка убыточна, это кандидат в «вход слишком рано».
	gateVetoThr = 3
	// strongScore — сильный сигнал по композиту (--min-score, рабочий 0.75).
	strongScore = 0.75
	// minGroupN — минимальная выборка ячейки/группы для статистических диагнозов:
	// меньше сделок — группа не считается доказанной (бандит-правило этапа 4).
	minGroupN = 10
	// minTickerLosses — минимум УБЫТОЧНЫХ сделок тикера для диагноза
	// «типер-специфика» (зеркало --adv-min-trades=5 live-движка).
	minTickerLosses = 5
	// tickerWR — винрейт тикера ниже порога → блокировка (зеркало --adv-block-wr=0.4).
	tickerWR = 0.40
	// cheapPrice — граница «копеечных» бумаг (сентябрь 2026: бумаги <2.5₽ дали
	// −34k₽ на 130 сделках; спред и комиссия в процентах цены огромны).
	cheapPrice = 2.5
	// riskOffBreadth — порог risk-off по широте (--breadth-min дефолт 0.45):
	// вход при широте ниже — торговля против падающего большинства рынка.
	riskOffBreadth = 0.45
)

// Диагнозы (строковые константы — попадут в отчёт и журнал этапа 4).
const (
	DiagTicker = "типер-специфика"
	DiagRegime = "смена режима рынка"
	DiagEarly  = "вход слишком рано"
	DiagLate   = "вход слишком поздно"
	DiagCell   = "вход не нужен был вообще"
	DiagNone   = ""
)

// Cell — контекстная ячейка входа: (час МСК, режим рынка, кластер ликвидности,
// кластер волатильности). Корректируется только та ячейка, где прошла сделка:
// утренние сливы не ломают вечернюю торговлю (этап 4).
type Cell struct {
	Hour      int    // час МСК входа
	Regime    string // режим рынка на входе ("" — нет данных)
	Liquidity string // кластер ликвидности ленты ₽/мин
	Vol       string // кластер волатильности, %
}

// CellOf requires a consistent original decision. Legacy labels and replayed
// features remain available in history, but cannot generate learned cells.
func CellOf(tr trades.Trade) (Cell, bool) {
	if trades.ContextLearningExclusion(tr) != "" {
		return Cell{}, false
	}
	entryT := trades.DecisionTime(tr)
	if entryT.IsZero() {
		return Cell{}, false
	}
	return Cell{
		Hour:      entryT.In(moscow).Hour(),
		Regime:    tr.Regime,
		Liquidity: LiquidityCluster(tr.EntryTurnover),
		Vol:       VolCluster(tr.Vol),
	}, true
}

// String — человекочитаемый ключ ячейки («14ч|боковик|ликв 100k-1M|волат 1-3%»).
func (c Cell) String() string {
	return fmt.Sprintf("%02dч|%s|%s|%s", c.Hour, orNone(c.Regime), c.Liquidity, c.Vol)
}

func orNone(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// LiquidityCluster — кластер ликвидности ленты по медианному обороту ₽/мин.
// Границы из рабочих наблюдений (флаг --min-turnover): мёртвая лента 19-43 ₽/мин
// (NKNC/LSNG/FEES), синие фишки 300k-36M ₽/мин.
func LiquidityCluster(turnover float64) string {
	switch {
	case turnover <= 0:
		return "нет данных"
	case turnover < 30000:
		return "мёртвая <30k"
	case turnover < 100000:
		return "низкая 30-100k"
	case turnover < 1000000:
		return "средняя 100k-1M"
	default:
		return "высокая >1M"
	}
}

// VolCluster — кластер реализованной волатильности входа, % (внутридневная
// вола акций типично 0.5-5%).
func VolCluster(vol float64) string {
	switch {
	case vol <= 0:
		return "нет данных"
	case vol < 1:
		return "низкая <1%"
	case vol < 3:
		return "средняя 1-3%"
	default:
		return "высокая >3%"
	}
}

// Group — накопитель статистики группы сделок (ячейка, час, тикер…).
type Group struct {
	N, Wins                    int
	PnL, WinSum, LossSum, RSum float64
	RN                         int // сделки с определённым R (R=0 — риск не задан)
	Losses                     int
}

func (g *Group) Add(tr trades.Trade) {
	g.N++
	g.PnL += tr.PnL
	if tr.PnL >= 0 {
		g.Wins++
		g.WinSum += tr.PnL
	} else {
		g.Losses++
		g.LossSum -= tr.PnL
	}
	if tr.RMultiple != 0 {
		g.RSum += tr.RMultiple
		g.RN++
	}
}

func (g Group) WinRate() float64 {
	if g.N == 0 {
		return 0
	}
	return float64(g.Wins) / float64(g.N)
}

// PF — profit factor по NET P/L (прибыль / |убыток|; без убытков — 0).
func (g Group) PF() float64 {
	if g.LossSum == 0 {
		return 0
	}
	return g.WinSum / g.LossSum
}

func (g Group) AvgR() float64 {
	if g.RN == 0 {
		return 0
	}
	return g.RSum / float64(g.RN)
}

// Diagnose ставит убыточной сделке диагноз по приоритету от самого частного к
// самому общему: тикер → режим → гейты-контекст → сила сигнала → ячейка.
// Прибыльным сделкам диагноз не ставится (attr := "").
func Diagnose(tr trades.Trade, cellOK bool, cellSt, tickSt Group) string {
	if tr.PnL >= 0 {
		return DiagNone
	}
	// 4. Тикер-специфика: тикер уже устойчиво убыточен (включая текущую сделку) —
	// усиливать существующую блокировку убыточных тикеров, а не крутить пороги.
	if tickSt.N >= minGroupN && tickSt.Losses >= minTickerLosses && tickSt.WinRate() < tickerWR {
		return DiagTicker
	}
	// 5. Смена режима рынка: вход при risk-off широте или в волатильном режиме —
	// лечится профилем режима, а не глобальным ужесточением порогов.
	if cellOK && tr.EntryBreadth > 0 && tr.EntryBreadth < riskOffBreadth {
		return DiagRegime
	}
	if tr.Regime == "волатильность" {
		return DiagRegime
	}
	// 1. Вход слишком рано: перед сигналом гейты отклоняли вход (контекст горячий),
	// но сумма отклонений ниже порога вето — вето не дожало, вход прошёл.
	if gc := tr.EntryGatePeak + tr.EntryGateKnife + tr.EntryGateWall; gc > 0 && gc < gateVetoThr {
		return DiagEarly
	}
	// 2. Вход слишком поздно: сигнал силой выше рабочего порога композита пришёл
	// при RVOL<1 — объём ещё не подтвердил ход, вход дожидался «позднего» объёма.
	if tr.Score >= strongScore && tr.EntryRvol > 0 && tr.EntryRvol < 1 {
		return DiagLate
	}
	// 3. Вход не нужен был вообще: ячейка контекста статистически убыточна.
	if cellOK && cellSt.N >= minGroupN && cellSt.WinRate() < 0.4 && cellSt.PF() < 1 {
		return DiagCell
	}
	return DiagNone
}

// Attributed — результат атрибуции: статистики ячеек/тикеров и диагноз сделки.
type Attributed struct {
	Trade    trades.Trade
	Cell     Cell
	CellOK   bool
	Diag     string
	CellSt   Group
	TickerSt Group
}

// Attribute прогоняет атрибуцию по всем сделкам: сначала собирает статистики
// ячеек и тикеров (двухпроходно — диагноз ячейки требует её итоговой статистики),
// затем ставит каждой сделке диагноз.
func Attribute(all []trades.Trade) []Attributed {
	cells := map[Cell]*Group{}
	tickers := map[string]*Group{}
	for _, tr := range all {
		if c, ok := CellOf(tr); ok {
			g := cells[c]
			if g == nil {
				g = &Group{}
				cells[c] = g
			}
			g.Add(tr)
		}
		g := tickers[tr.Ticker]
		if g == nil {
			g = &Group{}
			tickers[tr.Ticker] = g
		}
		g.Add(tr)
	}
	out := make([]Attributed, 0, len(all))
	for _, tr := range all {
		a := Attributed{Trade: tr}
		if c, ok := CellOf(tr); ok {
			a.Cell, a.CellOK = c, true
			a.CellSt = *cells[c]
		}
		a.TickerSt = *tickers[tr.Ticker]
		a.Diag = Diagnose(tr, a.CellOK, a.CellSt, a.TickerSt)
		out = append(out, a)
	}
	return out
}

// Report печатает отчёт атрибуции (без автокоррекций): сводка, разрезы по
// осям контекста, тикеры-антиподы, распределение диагнозов и проверка известных
// эффектов (вечерние входы, копеечные бумаги, утренние сливы).
func Report(all []trades.Trade, w io.Writer) {
	attr := Attribute(all)
	var total Group
	noCtxN := 0
	snapN, replayN := 0, 0
	diagCnt := map[string]int{}
	diagPnL := map[string]float64{}
	for _, a := range attr {
		if !a.CellOK {
			noCtxN++
			continue
		}
		total.Add(a.Trade)
		switch a.Trade.ContextSource {
		case "snapshot":
			snapN++
		case "raw-replay":
			replayN++
		}
		if a.Diag != DiagNone {
			diagCnt[a.Diag]++
			diagPnL[a.Diag] += a.Trade.PnL
		}
	}
	fmt.Fprintf(w, "═══ АТРИБУЦИЯ СДЕЛОК (этап 2, без автокоррекций) ═══\n")
	fmt.Fprintf(w, "сделок %d, с контекстом %d (N=%d win=%.1f%% PF=%.2f P/L %+.0f₽ Rср=%.2f), без контекста %d\n",
		len(attr), total.N, total.N, pct(total.WinRate()), total.PF(), total.PnL, total.AvgR(), noCtxN)
	fmt.Fprintf(w, "снимки: живых snapshot %d, восстановленных raw-replay %d (для восстановленных гейт-контекст входа недоступен — атрибуция «рано/поздно» по ним ограничена)\n\n",
		snapN, replayN)
	contextReport := trades.AssessEntryContexts(all)
	reasons := make([]string, 0, len(contextReport.Excluded))
	for reason := range contextReport.Excluded {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	for _, reason := range reasons {
		fmt.Fprintf(w, "исключено из контекстной атрибуции: %s — %d (финансовая история сохранена)\n", reason, contextReport.Excluded[reason])
	}

	// — Разрезы по осям контекста —
	axis := func(title string, key func(Attributed) string) {
		fmt.Fprintf(w, "── %s ──\n", title)
		groups := map[string]*Group{}
		for _, a := range attr {
			if !a.CellOK {
				continue
			}
			k := key(a)
			g := groups[k]
			if g == nil {
				g = &Group{}
				groups[k] = g
			}
			g.Add(a.Trade)
		}
		keys := make([]string, 0, len(groups))
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return groups[keys[i]].PnL < groups[keys[j]].PnL })
		for _, k := range keys {
			g := groups[k]
			fmt.Fprintf(w, "  %-24s N=%4d win=%5.1f%% PF=%5.2f P/L %+.0f₽ Rср=%+.2f\n",
				k, g.N, pct(g.WinRate()), g.PF(), g.PnL, g.AvgR())
		}
		fmt.Fprintln(w)
	}
	axis("По часу входа (МСК)", func(a Attributed) string { return fmt.Sprintf("%02d:00", a.Cell.Hour) })
	axis("По режиму рынка", func(a Attributed) string { return orNone(a.Cell.Regime) })
	axis("По ликвидности ленты", func(a Attributed) string { return a.Cell.Liquidity })
	axis("По волатильности", func(a Attributed) string { return a.Cell.Vol })
	axis("По широте рынка на входе", func(a Attributed) string {
		switch {
		case a.Trade.EntryBreadth <= 0:
			return "нет данных"
		case a.Trade.EntryBreadth < riskOffBreadth:
			return fmt.Sprintf("risk-off <%.0f%%", riskOffBreadth*100)
		default:
			return fmt.Sprintf("≥%.0f%%", riskOffBreadth*100)
		}
	})
	axis("По цене бумаги", func(a Attributed) string {
		if a.Trade.EntryPrice < cheapPrice {
			return fmt.Sprintf("копеечные <%.1f₽", cheapPrice)
		}
		return "обычные"
	})

	// — Тикеры-антиподы —
	tg := map[string]*Group{}
	for _, a := range attr {
		g := tg[a.Trade.Ticker]
		if g == nil {
			g = &Group{}
			tg[a.Trade.Ticker] = g
		}
		g.Add(a.Trade)
	}
	var tks []string
	for k := range tg {
		tks = append(tks, k)
	}
	sort.Slice(tks, func(i, j int) bool { return tg[tks[i]].PnL < tg[tks[j]].PnL })
	fmt.Fprintln(w, "── Тикеры: 6 худших / 6 лучших ──")
	show := tks
	if len(show) > 12 {
		show = append(append([]string{}, tks[:6]...), tks[len(tks)-6:]...)
	}
	for _, k := range show {
		g := tg[k]
		fmt.Fprintf(w, "  %-8s N=%4d win=%5.1f%% PF=%5.2f P/L %+.0f₽\n", k, g.N, pct(g.WinRate()), g.PF(), g.PnL)
	}
	fmt.Fprintln(w)

	// — Диагнозы убыточных сделок —
	fmt.Fprintln(w, "── Диагнозы убыточных сделок ──")
	order := []string{DiagTicker, DiagRegime, DiagEarly, DiagLate, DiagCell}
	for _, d := range order {
		if diagCnt[d] == 0 {
			continue
		}
		fmt.Fprintf(w, "  %-26s n=%4d  P/L %+.0f₽\n", d, diagCnt[d], diagPnL[d])
	}
	undia := 0
	for _, a := range attr {
		if a.Trade.PnL < 0 && a.Diag == DiagNone {
			undia++
		}
	}
	fmt.Fprintf(w, "  %-26s n=%4d  (убыточные вне категорий — шум/недостаточно данных)\n", "без диагноза", undia)
	fmt.Fprintln(w)

	// — Проверка известных эффектов (приёмка этапа 2) —
	// Вечер = входы после 18:00 МСК (документированный эффект: «вечерние входы
	// систематически убыточны», --last-entry=1080; 17:00 в данных не worse).
	// Копеечные = P/L<0 и PF существенно хуже обычных бумаг (в минусующий период
	// контроль «обычные» тоже в минусе — эффект проверяется сравнением, не знаком).
	fmt.Fprintln(w, "── Известные эффекты (приёмка) ──")
	check := func(name string, g Group, wantLoss bool) {
		verdict := "НЕ ПОВТОРИЛСЯ"
		if g.N < minGroupN {
			verdict = "мало данных"
		} else if wantLoss == (g.PnL < 0) {
			verdict = "повторился"
		}
		fmt.Fprintf(w, "  %-46s N=%4d win=%5.1f%% PF=%5.2f P/L %+.0f₽ → %s\n",
			name, g.N, pct(g.WinRate()), g.PF(), g.PnL, verdict)
	}
	var evening, morning, cheap, normal Group
	for _, a := range attr {
		if !a.CellOK {
			continue
		}
		tr := a.Trade
		if a.Cell.Hour >= 18 {
			evening.Add(tr)
		} else if a.Cell.Hour < 11 {
			morning.Add(tr)
		}
		if tr.EntryPrice > 0 && tr.EntryPrice < cheapPrice {
			cheap.Add(tr)
		} else if tr.EntryPrice > 0 {
			normal.Add(tr)
		}
	}
	check("вечерние входы ≥18:00 МСК убыточны", evening, true)
	check("утренние входы до 11:00 МСК убыточны", morning, true)
	if cheap.N >= minGroupN && normal.N >= minGroupN {
		verdict := "НЕ ПОВТОРИЛСЯ"
		if cheap.PnL < 0 && cheap.PF() < normal.PF() {
			verdict = "повторился"
		}
		fmt.Fprintf(w, "  %-46s N=%4d win=%5.1f%% PF=%5.2f P/L %+.0f₽ → %s (обычные: PF %.2f)\n",
			"копеечные бумаги <2.5₽ убыточны, PF хуже", cheap.N, pct(cheap.WinRate()), cheap.PF(), cheap.PnL, verdict, normal.PF())
	} else {
		fmt.Fprintf(w, "  %-46s → мало данных\n", "копеечные бумаги <2.5₽ убыточны, PF хуже")
	}
}

func pct(f float64) float64 { return f * 100 }
