// Package proactive — проактивный контур: план сессии, ветки уровней,
// Монте-Карло при входе (mc.go) и майнинг правил ведения позиции по ветвям
// (branchmin.go).
//
// branchmin.go — «ведение по ветвям» (ЭТАП 1 ТЗ 13.10.2026). Для каждой
// закрытой сделки позиция сканируется по минутным барам; в каждом баре
// фиксируется состояние S из фиксированного словаря (S1–S6), затем сравниваются
// два контрфактических исхода В ДЕНЬГАХ ФАКТИЧЕСКОЙ ПОЗИЦИИ: «выйти сейчас» и
// «держать ещё 15/30/60 минут» (по фактическому пути цены; если фактический
// выход раньше горизонта — берётся его цена). Издержки — по модели раздела 8
// ALGORITHMS.md (execution.CostModel: комиссия 0.05%/сторона + спред/скольжение
// на fill). Без lookahead: состояние бара считается только из данных ≤ T;
// будущее участвует исключительно как контрфактика замера.
//
// Гейт правила (нарушать нельзя): N ≥ 30, |edge| ≥ 25 ₽/сделку после издержек,
// знак на ≥2 из 3 непересекающихся окон, двусторонний t-тест p < 0.05,
// bootstrap 10 000 пересборок — 95%-интервал среднего не пересекает ноль.
// Правило, не прошедшее гейт, в файл правил не попадает.
package proactive

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/execution"
	"tradertip/internal/trades"
)

// Константы гейта и контрфактики (ТЗ, этап 1).
const (
	branchMinEdgeRub  = 25.0 // минимальный edge, ₽/сделку после издержек
	branchMinN        = 30   // минимум наблюдений на ячейку
	branchBootstrapN  = 10000
	branchGrindMins   = 5   // окно GrindMins (фикс 13.10, анти-churn): S4 молчит для молодых позиций
	branchTimeStopMin = 180 // «больше 3 часов» — S5/S6 (кейс SBERP)
)

// holdHorizons — горизонты «держать ещё», минуты (ТЗ: 15/30/60).
var holdHorizons = [3]int{15, 30, 60}

// BranchMinReport — отчёт майнинга правил ведения.
type BranchMinReport struct {
	BuiltAt string             `json:"builtAt"`
	Days    int                `json:"days"`
	Trades  int                `json:"trades"`  // сделок с данными минуток
	Skipped int                `json:"skipped"` // сделок без минуток
	Points  int                `json:"points"`  // точек решения (баров в позициях)
	Buckets []BranchBucket     `json:"buckets"`
	Tickers []BranchTickerCell `json:"tickers,omitempty"`
	Rules   []BranchRule       `json:"rules"`
	Note    []string           `json:"note,omitempty"`
}

// BranchBucket — замер состояния по одному горизонту удержания. EdgeRub —
// средняя разница P&L «выйти сейчас − держать H минут», ₽/сделку: плюс — выход
// лучше; HoldWins — число случаев, когда лучше «держать».
type BranchBucket struct {
	Key      string  `json:"key"`
	State    string  `json:"state"`
	Desc     string  `json:"desc"`
	Horizon  int     `json:"horizon"`
	N        int     `json:"n"`
	EdgeRub  float64 `json:"edgeRub"`
	HoldWins int     `json:"holdWins"`
}

// BranchTickerCell — разбивка состояния по тикеру (валидна при N ≥ 30).
type BranchTickerCell struct {
	State   string  `json:"state"`
	Ticker  string  `json:"ticker"`
	N       int     `json:"n"`
	EdgeRub float64 `json:"edgeRub"`
}

// BranchRule — правило-кандидат и его вердикт (формат ТЗ: name/state/action/
// параметр/окна/N/edge ₽/p-value). EdgeRub — edge ДЕЙСТВИЯ правила (для
// exit_partial — с учётом остающейся доли позиции: scale_pct × edge полного
// выхода); EdgeFullRub — замер контрфактики полного выхода. PValue — ДО поправки
// на множественный отбор (правил много); финальный критерий включения — A/B
// на корзине, не p-value.
type BranchRule struct {
	Name          string          `json:"name"`
	State         string          `json:"state"`
	Action        string          `json:"action"` // exit | exit_partial | hold | tighten_stop
	Param         string          `json:"param,omitempty"`
	Horizon       int             `json:"horizon_min"`
	Windows       []BranchRuleWin `json:"windows"`
	WindowsPassed int             `json:"windowsPassed"`
	N             int             `json:"n"`
	EdgeRub       float64         `json:"edge_rub_per_trade"`
	EdgeFullRub   float64         `json:"edge_full_exit_rub,omitempty"`
	PValue        float64         `json:"pValue"`
	PValueNote    string          `json:"p_value_note,omitempty"`
	CILo          float64         `json:"ciLo95"`
	CIHi          float64         `json:"ciHi95"`
	Verdict       string          `json:"verdict"`
}

// BranchRuleWin — окно walk-forward.
type BranchRuleWin struct {
	Label   string  `json:"label"`
	N       int     `json:"n"`
	EdgeRub float64 `json:"edgeRub"`
	Ok      bool    `json:"ok"`
}

// branchPoint — точка решения: состояние позиции на баре + ₽-разницы по горизонтам.
type branchPoint struct {
	tradeID string
	ticker  string
	exitDay string
	state   string
	hour    int
	diff    [3]float64 // «выйти сейчас − держать H», ₽, для 15/30/60
}

// branchCtx — кэш состояния бара позиции для проверок S1–S6.
type branchCtx struct {
	upNet      float64 // P&L после издержек обеих сторон, доля от средней
	peakFrac   float64 // пик нереализованной прибыли, доля (gross, по close)
	drawdownF  float64 // откат от пика: (peakPrice − price)/peakPrice
	drop30     float64 // изменение за последние 30 минут, доля
	tmin       int
	rvol5      float64
	barAgainst bool // текущий бар закрылся против направления позиции
}

// branchStateDef — состояние словаря: ID, гипотеза (Exit — «выходить»),
// действие при подтверждении и условие.
type branchStateDef struct {
	ID     string
	Desc   string
	Exit   bool // true — гипотеза «выходить» (S2/S4/S5), false — «держать» (S1/S3/S6)
	Action string
	Param  string
	Match  func(c branchCtx) bool
}

// branchStates — словарь состояний S1–S6 (пороги стартовые, грид уточнит).
var branchStates = []branchStateDef{
	{ID: "S1", Desc: "прибыль <+0.5%, >60 мин, RVOL5<1", Exit: false, Action: "hold",
		Match: func(c branchCtx) bool { return c.upNet > 0 && c.upNet < 0.005 && c.tmin > 60 && c.rvol5 < 1.0 }},
	{ID: "S2", Desc: "пик ≥+1%, откат ≥0.3%, объём против (RVOL5≥1.5)", Exit: true, Action: "exit_partial", Param: "scale_pct=0.5",
		Match: func(c branchCtx) bool {
			return c.peakFrac >= 0.01 && c.drawdownF >= 0.003 && c.rvol5 >= 1.5 && c.barAgainst
		}},
	{ID: "S3", Desc: "пик ≥+1%, откат ≥0.3%, без объёма", Exit: false, Action: "hold",
		Match: func(c branchCtx) bool { return c.peakFrac >= 0.01 && c.drawdownF >= 0.003 && c.rvol5 < 1.5 }},
	// S4: молодая позиция (< GrindMins) исключена — фикс 13.10, анти-churn.
	{ID: "S4", Desc: "сползание ≥0.3%/30 мин при net-прибыли >0.3%", Exit: true, Action: "exit",
		Match: func(c branchCtx) bool { return c.drop30 <= -0.003 && c.upNet > 0.003 && c.tmin > branchGrindMins }},
	{ID: "S5", Desc: ">3 часов, net P&L < 0 (кейс SBERP)", Exit: true, Action: "exit",
		Match: func(c branchCtx) bool { return c.tmin > branchTimeStopMin && c.upNet < 0 }},
	{ID: "S6", Desc: ">3 часов, net P&L ≥ 0", Exit: false, Action: "hold",
		Match: func(c branchCtx) bool { return c.tmin > branchTimeStopMin && c.upNet >= 0 }},
}

// MineBranches — майнинг: точки решения по сделкам с минутками, замеры
// состояний по горизонтам, правила-кандидаты с полным гейтом. text — отчёт
// для toolOutput.
func MineBranches(days int, all []trades.Trade, bars map[string][]aistrat.Bar) (*BranchMinReport, string) {
	cm := execution.Default()
	rep := &BranchMinReport{Days: days, BuiltAt: time.Now().Format("2006-01-02T15:04")}
	var pts []branchPoint
	for _, tr := range all {
		entry, err1 := time.Parse(time.RFC3339, tr.EntryTime)
		exit, err2 := time.Parse(time.RFC3339, tr.ExitTime)
		if err1 != nil || err2 != nil || !exit.After(entry) || tr.EntryPrice <= 0 || tr.Qty <= 0 {
			continue
		}
		day := entry.Format("2006-01-02")
		db := dayBars(bars[tr.Ticker], day)
		if len(db) < 5 {
			rep.Skipped++
			continue
		}
		dir := 1.0
		if tr.IsShort {
			dir = -1.0
		}
		// Вход — первый бар минуты входа; выход — первый бар на/после времени
		// выхода. Точки решения строго между ними.
		entryIdx := sort.Search(len(db), func(i int) bool { return !db[i].Time.Before(entry.Truncate(time.Minute)) })
		exitIdx := len(db)
		for i := entryIdx; i < len(db); i++ {
			if !db[i].Time.Before(exit) {
				exitIdx = i
				break
			}
		}
		if entryIdx >= len(db) || exitIdx-entryIdx < 2 {
			rep.Skipped++
			continue
		}
		rep.Trades++
		pts = append(pts, collectPoints(db, entryIdx, exitIdx, tr, dir, day, cm)...)
	}
	rep.Points = len(pts)
	finalizeReport(rep, pts)
	return rep, renderBranchText(rep)
}

// dayBars — минутки тикера за одну дату.
func dayBars(all []aistrat.Bar, day string) []aistrat.Bar {
	var out []aistrat.Bar
	for _, b := range all {
		if b.Time.Format("2006-01-02") == day {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// collectPoints — точки решения сделки. На каждом баре позиции вычисляется
// состояние (данные ≤ T), контрфактика по трём горизонтам: «выйти сейчас»
// против «держать ещё H минут» (по фактическому пути; фактический выход раньше
// горизонта закрывает ветку держания его ценой). Издержки обеих сторон —
// по модели CostModel. Одна точка на (сделка, состояние) — первое вхождение.
func collectPoints(db []aistrat.Bar, entryIdx, exitIdx int, tr trades.Trade, dir float64, day string, cm execution.CostModel) []branchPoint {
	entryBar := db[entryIdx]
	// Издержки входа одинаковы в обеих ветках, но включаем в обе для честных ₽.
	entryFill := cm.FillPrice(tr.EntryPrice, tr.IsShort) // лонг: покупка (isBuy=true), шорт: продажа
	entryComm := cm.Commission(entryFill * float64(tr.Qty))
	dirSign := 1.0
	if tr.IsShort {
		dirSign = -1.0 // шорт: прибыль при падении цены
	}
	pnlOf := func(price float64) float64 {
		fill := cm.FillPrice(price, !tr.IsShort) // лонг: продажа (isBuy=false), шорт: выкуп (isBuy=true)
		comm := cm.Commission(fill * float64(tr.Qty))
		gross := dirSign * (fill - entryFill) * float64(tr.Qty)
		return gross - entryComm - comm
	}
	var peakPrice float64
	var out []branchPoint
	seenState := map[string]bool{}
	for i := entryIdx; i < exitIdx; i++ {
		b := db[i]
		// Пик цены позиции: лонг — максимум close, шорт — минимум close.
		if peakPrice == 0 || (b.Close-peakPrice)*dirSign > 0 {
			peakPrice = b.Close
		}
		upNet := pnlOf(b.Close) / (entryFill * float64(tr.Qty)) // доля от номинала входа (после издержек)
		var drawdownF float64
		if peakPrice > 0 {
			drawdownF = (peakPrice - b.Close) / peakPrice * dirSign
			if drawdownF < 0 {
				drawdownF = 0 // для шорта (peakPrice ниже цены) формула даёт минус — нулим
			}
		}
		var drop30 float64
		if j := i - 30; j >= entryIdx {
			drop30 = (b.Close - db[j].Close) / db[j].Close
		}
		rvol5v := rvol5At(db, entryIdx, i)
		barAgainst := dirSign*(b.Close-b.Open) < 0
		c := branchCtx{
			upNet: upNet, peakFrac: dirSign * (peakPrice - tr.EntryPrice) / tr.EntryPrice,
			drawdownF: drawdownF, drop30: drop30, tmin: int(b.Time.Sub(entryBar.Time).Minutes()),
			rvol5: rvol5v, barAgainst: barAgainst,
		}
		msk := b.Time.In(time.FixedZone("MSK", 3*60*60))
		for _, st := range branchStates {
			if !st.Match(c) || seenState[st.ID] {
				continue
			}
			seenState[st.ID] = true
			p := branchPoint{tradeID: tr.Ticker + "|" + day, ticker: tr.Ticker, exitDay: day, state: st.ID, hour: msk.Hour()}
			for h, H := range holdHorizons {
				p.diff[h] = pnlOf(b.Close) - holdPnl(db, i, exitIdx, H, tr, dirSign, cm, entryFill, entryComm)
			}
			out = append(out, p)
			break // один бар — одно состояние (приоритет словаря сверху вниз)
		}
	}
	return out
}

// holdPnl — P&L ветки «держать ещё H минут»: выход на баре T+H, если позиция
// ещё открыта; фактический выход раньше горизонта закрывает ветку его ценой.
func holdPnl(db []aistrat.Bar, i, exitIdx, H int, tr trades.Trade, dirSign float64, cm execution.CostModel, entryFill, entryComm float64) float64 {
	j := i + H
	if j >= exitIdx {
		j = exitIdx - 1 // фактический выход раньше горизонта
		if j <= i {
			j = i
		}
	}
	fill := cm.FillPrice(db[j].Close, !tr.IsShort)
	comm := cm.Commission(fill * float64(tr.Qty))
	return dirSign*(fill-entryFill)*float64(tr.Qty) - entryComm - comm
}

// rvol5 — относительный объём: сумма объёмов последних 5 баров к предыдущим 25.
func rvol5At(db []aistrat.Bar, entryIdx, i int) float64 {
	lo := i - 4
	if lo < entryIdx {
		return 0 // мало данных — гейты с RVOL молчат (условия не выполняются)
	}
	a, b := 0.0, 0.0
	for k := lo; k <= i; k++ {
		a += db[k].Volume
	}
	for k := lo - 25; k < lo; k++ {
		if k < entryIdx {
			continue
		}
		b += db[k].Volume
	}
	if b <= 0 {
		return 0
	}
	return a / b
}

// finalizeReport — бакеты (состояние × горизонт), разбивка по тикерам и
// правила-кандидаты с полным гейтом.
func finalizeReport(rep *BranchMinReport, pts []branchPoint) {
	rep.Note = append(rep.Note,
		"Edge — разница P&L «выйти сейчас − держать H минут», ₽/сделку после издержек (комиссия 0.05%/сторона + спред/скольжение): плюс — выход лучше.",
		"Гейт: N ≥ 30, |edge| ≥ 25 ₽, знак на ≥2 из 3 непересекающихся окон, t-тест p < 0.05, bootstrap 10k — 95%-интервал не пересекает ноль. Не прошедшее гейт правило в файл не попадает.")
	// ── Бакеты (первое вхождение состояния на сделку) ──
	type agg struct {
		n, holdWins int
		diffs       []float64
	}
	bySH := map[string]*agg{}
	seen := map[string]bool{}
	for _, p := range pts {
		for h := range holdHorizons {
			key := p.state + "|" + fmt.Sprint(holdHorizons[h]) + "|" + p.tradeID
			if seen[key] {
				continue
			}
			seen[key] = true
			k := p.state + "|" + fmt.Sprint(holdHorizons[h])
			a := bySH[k]
			if a == nil {
				a = &agg{}
				bySH[k] = a
			}
			a.n++
			a.diffs = append(a.diffs, p.diff[h])
			if p.diff[h] < 0 {
				a.holdWins++
			}
		}
	}
	for _, st := range branchStates {
		for _, H := range holdHorizons {
			a := bySH[st.ID+"|"+fmt.Sprint(H)]
			if a == nil {
				continue
			}
			sum := 0.0
			for _, d := range a.diffs {
				sum += d
			}
			rep.Buckets = append(rep.Buckets, BranchBucket{
				Key: st.ID + " (держать " + fmt.Sprint(H) + " мин)", State: st.ID, Horizon: H,
				N: a.n, EdgeRub: sum / float64(a.n), HoldWins: a.holdWins,
			})
		}
	}
	// ── Разбивка по тикерам (валидна при N ≥ 30, горизонт 30 мин) ──
	tAgg := map[string]*agg{}
	seenT := map[string]bool{}
	for _, p := range pts {
		key := p.state + "|30|" + p.tradeID
		if seenT[key] {
			continue
		}
		seenT[key] = true
		k := p.state + "|" + p.ticker
		a := tAgg[k]
		if a == nil {
			a = &agg{}
			tAgg[k] = a
		}
		a.n++
		a.diffs = append(a.diffs, p.diff[1])
	}
	for k, a := range tAgg {
		if a.n < branchMinN {
			continue
		}
		parts := strings.SplitN(k, "|", 2)
		sum := 0.0
		for _, d := range a.diffs {
			sum += d
		}
		rep.Tickers = append(rep.Tickers, BranchTickerCell{
			State: parts[0], Ticker: parts[1], N: a.n, EdgeRub: sum / float64(a.n),
		})
	}
	sort.Slice(rep.Tickers, func(i, j int) bool {
		if rep.Tickers[i].State != rep.Tickers[j].State {
			return rep.Tickers[i].State < rep.Tickers[j].State
		}
		return rep.Tickers[i].N > rep.Tickers[j].N
	})
	// ── Правила-кандидаты: гейт по всем критериям, горизонт — с наибольшим
	// worst-window edge ──
	for _, st := range branchStates {
		best := -1
		var bestWin []BranchRuleWin
		var bestDiffs []float64
		for h, H := range holdHorizons {
			var rp []branchPoint
			seenR := map[string]bool{}
			for _, p := range pts {
				if p.state != st.ID {
					continue
				}
				if seenR[p.tradeID+"|"+fmt.Sprint(H)] {
					continue
				}
				seenR[p.tradeID+"|"+fmt.Sprint(H)] = true
				rp = append(rp, p)
			}
			if len(rp) < branchMinN {
				continue
			}
			wins := windowsOf(rp, h)
			if len(wins) == 0 {
				continue
			}
			worst := wins[0].EdgeRub
			for _, w := range wins {
				if w.EdgeRub < worst {
					worst = w.EdgeRub
				}
			}
			if best == -1 || worst > bestWorstOf(bestWin) {
				best, bestWin = h, wins
				bestDiffs = extractDiffs(rp, h)
			}
		}
		if best == -1 {
			continue // нет горизонта с N ≥ 30 — правило не формируется
		}
		r := buildRule(st, holdHorizons[best], bestWin, bestDiffs)
		rep.Rules = append(rep.Rules, r)
	}
	sort.Slice(rep.Rules, func(i, j int) bool { return rep.Rules[i].State < rep.Rules[j].State })
}

func bestWorstOf(wins []BranchRuleWin) float64 {
	worst := wins[0].EdgeRub
	for _, w := range wins {
		if w.EdgeRub < worst {
			worst = w.EdgeRub
		}
	}
	return worst
}

func extractDiffs(rp []branchPoint, h int) []float64 {
	out := make([]float64, len(rp))
	for i, p := range rp {
		out[i] = p.diff[h]
	}
	return out
}

// windowsOf — 3 непересекающихся окна по дате выхода.
func windowsOf(rp []branchPoint, h int) []BranchRuleWin {
	sort.Slice(rp, func(i, j int) bool { return rp[i].exitDay < rp[j].exitDay })
	third := len(rp) / 3
	if third == 0 {
		return nil
	}
	var out []BranchRuleWin
	for w := 0; w < 3; w++ {
		lo, hi := w*third, (w+1)*third
		if w == 2 {
			hi = len(rp)
		}
		part := rp[lo:hi]
		sum := 0.0
		for _, p := range part {
			sum += p.diff[h]
		}
		out = append(out, BranchRuleWin{Label: fmt.Sprintf("окно %d", w+1), N: len(part), EdgeRub: sum / float64(len(part))})
	}
	return out
}

// buildRule — гейт: знак на ≥2 из 3 окон (в сторону гипотезы), N ≥ 30,
// |edge| ≥ 25 ₽, t-тест p < 0.05, bootstrap 95%-CI не пересекает ноль.
func buildRule(st branchStateDef, horizon int, wins []BranchRuleWin, diffs []float64) BranchRule {
	n := len(diffs)
	sum := 0.0
	for _, d := range diffs {
		sum += d
	}
	edge := sum / float64(n)
	passed := 0
	for _, w := range wins {
		if (w.EdgeRub > 0) == st.Exit {
			passed++
		}
	}
	pv := tTestTwoSided(diffs)
	lo, hi := bootstrapCI(diffs)
	name := st.ID + "_"
	switch st.Action {
	case "exit_partial":
		name += "scale_out"
	case "exit":
		name += "exit"
	case "hold":
		name += "hold"
	default:
		name += strings.ReplaceAll(st.Action, "-", "_")
	}
	r := BranchRule{
		Name: name, State: st.ID, Action: st.Action, Param: st.Param, Horizon: horizon,
		Windows: wins, WindowsPassed: passed, N: n, EdgeFullRub: edge, PValue: pv, CILo: lo, CIHi: hi,
		PValueNote: "до поправки на множественный отбор; финальный критерий — A/B на корзине",
	}
	// Edge действия: exit_partial продаёт долю позиции — edge пропорционален
	// (остающаяся доля следует ветке держания), издержки линейны.
	scale := 1.0
	if st.Action == "exit_partial" {
		scale = scalePctOf(st.Param)
	}
	r.EdgeRub = edge * scale
	r.CILo, r.CIHi = lo*scale, hi*scale
	switch {
	case passed >= 2 && math.Abs(r.EdgeRub) >= branchMinEdgeRub && pv < 0.05 &&
		((st.Exit && r.CILo > 0) || (!st.Exit && r.CIHi < 0)):
		r.Verdict = "ПРОШЕЛ ГЕЙТ — кандидат в движок"
	case n < branchMinN:
		r.Verdict = "мало данных (N < 30)"
	case passed < 2:
		r.Verdict = "знак не устойчив по окнам"
	case math.Abs(r.EdgeRub) < branchMinEdgeRub:
		r.Verdict = "edge ниже порога 25 ₽"
	case pv >= 0.05:
		r.Verdict = "t-тест не значим (p ≥ 0.05)"
	default:
		r.Verdict = "bootstrap-интервал пересекает ноль"
	}
	return r
}

// scalePctOf — доля exit_partial из param ("scale_pct=0.5" → 0.5).
func scalePctOf(param string) float64 {
	i := strings.Index(param, "=")
	if i < 0 {
		return 1
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(param[i+1:]), 64)
	if err != nil || v <= 0 || v > 1 {
		return 1
	}
	return v
}

// renderBranchText — текстовый отчёт для toolOutput и CLI.
func renderBranchText(rep *BranchMinReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "== Ведение по ветвям: замеры состояний S1–S6 (%d дн) ==\n", rep.Days)
	fmt.Fprintf(&sb, "Сделок с минутками: %d (пропущено: %d), точек решения: %d\n\n", rep.Trades, rep.Skipped, rep.Points)
	sb.WriteString("-- Замеры: edge = «выйти сейчас − держать H», ₽/сделку после издержек; плюс = выход лучше --\n")
	for _, b := range rep.Buckets {
		fmt.Fprintf(&sb, "%-42s H=%-3d N=%-5d edge %+8.1f ₽  держать лучше в %d%%\n",
			b.Key, b.Horizon, b.N, b.EdgeRub, pctOf(b.N, b.N-b.HoldWins))
	}
	var passed, failed []BranchRule
	for _, r := range rep.Rules {
		if strings.HasPrefix(r.Verdict, "ПРОШЕЛ ГЕЙТ") {
			passed = append(passed, r)
		} else {
			failed = append(failed, r)
		}
	}
	if len(passed) > 0 {
		sb.WriteString("\n-- Правила, прошедшие гейт --\n")
		for _, r := range passed {
			fmt.Fprintf(&sb, "%s [%s %s]: N=%d, edge %+.1f ₽/сд, p=%.4f, окна %d/3\n",
				r.Name, r.State, r.Action, r.N, r.EdgeRub, r.PValue, r.WindowsPassed)
		}
	} else {
		sb.WriteString("\nПравил, прошедших гейт, нет.\n")
	}
	for _, r := range failed {
		fmt.Fprintf(&sb, "    не прошло: %s [%s]: N=%d, edge %+.1f ₽/сд, p=%.4f, окна %d/3 — %s\n",
			r.Name, r.State, r.N, r.EdgeRub, r.PValue, r.WindowsPassed, r.Verdict)
	}
	if len(rep.Tickers) > 0 {
		sb.WriteString("\n-- Разбивка по тикерам (N ≥ 30, горизонт 30 мин) --\n")
		for _, t := range rep.Tickers {
			fmt.Fprintf(&sb, "%s %-8s N=%-4d edge %+.1f ₽/сд\n", t.State, t.Ticker, t.N, t.EdgeRub)
		}
	}
	return sb.String()
}

func pctOf(n, k int) int {
	if n == 0 {
		return 0
	}
	return 100 * k / n
}

// ── Статистика ──

// tTestTwoSided — двусторонний p-value t-теста среднего (H0: mean = 0).
// p через неполную бета-функцию: p = I_{df/(df+t²)}(df/2, 1/2).
func tTestTwoSided(xs []float64) float64 {
	n := float64(len(xs))
	if len(xs) < 2 {
		return 1
	}
	mean, sd := meanSd(xs)
	if math.IsNaN(sd) {
		return 1
	}
	if sd == 0 {
		if mean == 0 {
			return 1 // нулевая разница — не значимо
		}
		return 0 // константное ненулевое среднее — вырожденно значимо
	}
	t := math.Abs(mean / (sd / math.Sqrt(n)))
	df := n - 1
	x := df / (df + t*t)
	return incompleteBeta(df/2, 0.5, x)
}

// meanSd — среднее и исправленное стандартное отклонение.
func meanSd(xs []float64) (float64, float64) {
	n := float64(len(xs))
	if n == 0 {
		return 0, 0
	}
	m := 0.0
	for _, x := range xs {
		m += x
	}
	m /= n
	v := 0.0
	for _, x := range xs {
		v += (x - m) * (x - m)
	}
	if n > 1 {
		v /= n - 1
	}
	return m, math.Sqrt(v)
}

// incompleteBeta — регулярная неполная бета-функция I_x(a,b) (continued
// fraction Ленца, Numerical Recipes §6.4).
func incompleteBeta(a, b, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	la, _ := math.Lgamma(a + b)
	lb, _ := math.Lgamma(a)
	lc, _ := math.Lgamma(b)
	front := math.Exp(la - lb - lc + a*math.Log(x) + b*math.Log(1-x))
	if x < (a+1)/(a+b+2) {
		return front * betaCF(a, b, x) / a
	}
	return 1 - math.Exp(la-lb-lc+b*math.Log(1-x)+a*math.Log(x))*betaCF(b, a, 1-x)/b
}

func betaCF(a, b, x float64) float64 {
	const eps = 3e-9
	const fpmin = 1e-300
	var qab, qap, qam float64
	qab, qap, qam = a+b, a+1, a-1
	c, d := 1.0, 1.0-qap*x/qab
	if math.Abs(d) < fpmin {
		d = fpmin
	}
	d = 1 / d
	h := d
	for m := 1; m <= 300; m++ {
		m2 := 2 * m
		aa := float64(m) * (b - float64(m)) * x / ((qam + float64(m2)) * (a + float64(m2)))
		d = 1 + aa*d
		if math.Abs(d) < fpmin {
			d = fpmin
		}
		c = 1 + aa/c
		if math.Abs(c) < fpmin {
			c = fpmin
		}
		d = 1 / d
		h *= d * c
		aa = -(a + float64(m)) * (qab + float64(m)) * x / ((a + float64(m2)) * (qap + float64(m2)))
		d = 1 + aa*d
		if math.Abs(d) < fpmin {
			d = fpmin
		}
		c = 1 + aa/c
		if math.Abs(c) < fpmin {
			c = fpmin
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < eps {
			break
		}
	}
	return h
}

// bootstrapCI — 95%-перцентильный интервал среднего по 10 000 пересборок.
func bootstrapCI(xs []float64) (float64, float64) {
	n := len(xs)
	if n < 2 {
		return 0, 0
	}
	rng := rand.New(rand.NewSource(1)) // детерминизм отчёта
	means := make([]float64, branchBootstrapN)
	buf := make([]float64, n)
	for b := 0; b < branchBootstrapN; b++ {
		s := 0.0
		for i := range buf {
			buf[i] = xs[rng.Intn(n)]
			s += buf[i]
		}
		means[b] = s / float64(n)
	}
	sort.Float64s(means)
	return means[branchBootstrapN/40], means[branchBootstrapN-branchBootstrapN/40-1] // 2.5% и 97.5%
}

// SaveRulesDraft — черновик правил (только прошедшие гейт) в
// data/tune/proactive.json (ключ rules; конфиг контура незнакомые ключи
// игнорирует). Включение набора — один флаг --proactive (по умолч. off).
func SaveRulesDraft(dataDir string, rep *BranchMinReport) error {
	var confirmed []Rule
	for _, r := range rep.Rules {
		if !strings.HasPrefix(r.Verdict, "ПРОШЕЛ ГЕЙТ") {
			continue
		}
		rule := Rule{Name: r.Name, State: r.State, Action: r.Action, Horizon: r.Horizon}
		if r.Param != "" {
			if k, v, err := parseParam(r.Param); err == nil && k == "scale_pct" {
				rule.ScalePct = v
			}
		}
		confirmed = append(confirmed, rule)
	}
	if len(confirmed) == 0 {
		return nil
	}
	doc := map[string]any{
		"schema":       RulesSchema,
		"rules":        confirmed,
		"rulesBuiltAt": rep.BuiltAt,
	}
	if b, err := json.MarshalIndent(doc, "", " "); err == nil {
		p := filepath.Join(dataDir, "tune", "proactive.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
			return os.WriteFile(p, b, 0o644)
		}
	}
	return nil
}
