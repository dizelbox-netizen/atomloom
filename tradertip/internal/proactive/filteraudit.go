// Файл filteraudit.go — ЭТАП 2 ТЗ проактивного модуля (13.10.2026).
//
// 2а. Аудит фильтров по журналу кандидатов: для каждого отклонённого кандидата
// считается контрфактический P&L — вход по сигнальной цене, стоп ATR14 (но не
// уже --min-stop-pct), тейк 2R, выход по time-stop 3h, издержки по модели
// раздела 8. Группировка по причине отказа и по ячейкам бандита (час МСК,
// режим рынка, диапазон RVOL, группа ликвидности). Отчёт: сколько прибыли
// фильтр отсёк и сколько убытка предотвратил, по трём walk-forward окнам.
// Фильтр с чистым минусом отсечённого — кандидат на ослабление на один шаг
// (не более одного параметра за запуск, общие правила ТЗ).
//
// 2б. Правило отложенного входа: сигнал при цене в пределах 0.3% от high20,
// RVOL5 < 0.8 и дневном тренде против. Контрфактика: вход сейчас против входа
// через 10/20/30 минут. Если отложенный лучше на ≥2 окнах — реализуется
// EntryDelay (30 минут).
//
// 2в. ИИ2 как признак: разбивка ячеек по знаку score «ИИ2-модуль»/«ИИ2-прогноз»
// из журнала (направленность ИИ2 ≈ 0.52 — самостоятельное правило не строится).
//
// Журнал наполняется живым движком (после рестарта с новой сборкой); на пустом
// журнале отчёт честно пуст — данные не выдумываются.
package proactive

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/execution"
	"tradertip/internal/trades"
)

// Параметры контрфактики входа (ТЗ, 2а).
const (
	auditTakeR      = 2.0 // тейк 2R
	auditTimeStop   = 3 * time.Hour
	auditMinStopPct = 0.005 // нижняя граница стопа (дефолт --min-stop-pct)
	auditNotional   = 100000.0
)

// FilterAuditReport — отчёт аудита фильтров.
type FilterAuditReport struct {
	BuiltAt string       `json:"builtAt"`
	Days    int          `json:"days"`
	N       int          `json:"candidates"` // кандидатов с минутками
	Skipped int          `json:"skipped"`
	Filter  []FilterRow  `json:"filters"`
	Cells   []CellRow    `json:"cells,omitempty"`
	Delay   []BranchRule `json:"delay,omitempty"`
	// TradeDelay — те же правила 2б, но на точках входа сделок (данные есть
	// до накопления журнала кандидатов; состояние редкое — N обычно < 30).
	TradeDelay []BranchRule `json:"tradeDelay,omitempty"`
	Note       []string     `json:"note,omitempty"`
}

// FilterRow — сводка по одному фильтру: отсечённый P&L кандидатов (₽ на 100 тыс.
// позиции, NET). ProfitCut — сумма ПЛОХИХ отсечённых сделок? Нет: Profit —
// суммарный P&L отсечённых ПРИБЫЛЬНЫх (то, что фильтр отрезал от счёта),
// LossAvoided — суммарный |убыток| отсечённых УБЫТОЧНЫХ (то, что фильтр спас).
// Net = Profit − LossAvoided: минус — фильтр режет прибыль, кандидат на
// ослабление (проверяется по окнам).
type FilterRow struct {
	Reason      string      `json:"reason"`
	N           int         `json:"n"`
	Profit      float64     `json:"profitCut"`   // ₽/100k: прибыль отсечённых
	LossAvoided float64     `json:"lossAvoided"` // ₽/100k: |убыток| отсечённых
	Net         float64     `json:"net"`         // Profit − LossAvoided: минус = фильтр вреден
	Verdict     string      `json:"verdict,omitempty"`
	Windows     []FilterWin `json:"windows,omitempty"`
}

// FilterWin — окно walk-forward по фильтру.
type FilterWin struct {
	Label string  `json:"label"`
	N     int     `json:"n"`
	Net   float64 `json:"net"`
}

// CellRow — ячейка бандита (час × режим × диапазон RVOL × ликвидность × знак ИИ2).
type CellRow struct {
	Key string  `json:"key"`
	N   int     `json:"n"`
	Net float64 `json:"net"` // средний контрфактический P&L, ₽/100k
}

// AuditFilters — аудит по журналу кандидатов за N дней.
func AuditFilters(days int, cands []Candidate, bars map[string][]aistrat.Bar) (*FilterAuditReport, string) {
	cm := execution.Default()
	rep := &FilterAuditReport{Days: days, BuiltAt: time.Now().Format("2006-01-02T15:04")}
	rep.Note = append(rep.Note,
		"Контрфактика кандидата: вход по сигнальной цене, стоп ATR14 (не уже min-stop-pct), тейк 2R, выход по time-stop 3ч; издержки по модели раздела 8. P&L нормирован на позицию 100 000 ₽.",
		"Net = прибыль отсечённых − |убыток| отсечённых: минус — фильтр режет прибыль (кандидат на ослабление на один шаг за запуск). Финальный критерий — A/B.",
		"Журнал наполняется живым движком (data/<аккаунт>/candidates/); пустой журнал — отчёт пустой, данные не выдумываются.")

	var rows []auditRec
	for _, c := range cands {
		day := c.TS[:10]
		t, err := time.Parse(time.RFC3339, c.TS)
		if err != nil {
			continue
		}
		db := dayBars(bars[c.Ticker], day)
		if len(db) < 30 {
			rep.Skipped++
			continue
		}
		idx := sort.Search(len(db), func(i int) bool { return !db[i].Time.Before(t.Truncate(time.Minute)) })
		if idx >= len(db)-5 {
			rep.Skipped++
			continue
		}
		pnl := counterfactualEntry(db, idx, c.Dir == "short", cm)
		rows = append(rows, auditRec{reason: c.Reason, dir: c.Dir, exitDay: day, pnl: pnl})
	}
	rep.N = len(rows)

	// ── Сводка по фильтрам (агрегат + по направлениям) ──
	type agg struct {
		n, profit, loss float64
		rows            []auditRec
	}
	byF := map[string]*agg{}
	for _, r := range rows {
		a := byF[r.reason]
		if a == nil {
			a = &agg{}
			byF[r.reason] = a
		}
		a.n++
		if r.pnl > 0 {
			a.profit += r.pnl
		} else {
			a.loss += -r.pnl
		}
		a.rows = append(a.rows, r)
	}
	for reason, a := range byF {
		sort.Slice(a.rows, func(i, j int) bool { return a.rows[i].exitDay < a.rows[j].exitDay })
		fw := filterWindows(a.rows)
		passed := 0
		for _, w := range fw {
			if w.Net > 0 { // Net > 0 — отрезал больше прибыли, чем спас убытков
				passed++
			}
		}
		row := FilterRow{Reason: reason, N: len(a.rows), Profit: a.profit, LossAvoided: a.loss, Net: a.profit - a.loss, Windows: fw}
		if a.n >= branchMinN {
			if passed >= 2 {
				row.Verdict = "отсекает прибыль на ≥2 окнах — кандидат на ослабление (один шаг, после A/B)"
			} else {
				row.Verdict = "фильтр полезен или неустойчив — не трогать"
			}
		} else {
			row.Verdict = fmt.Sprintf("мало данных (N=%d < 30)", len(a.rows))
		}
		rep.Filter = append(rep.Filter, row)
	}
	sort.Slice(rep.Filter, func(i, j int) bool { return rep.Filter[i].Net < rep.Filter[j].Net })

	// ── Ячейки бандита: час × режим × RVOL × ликвидность × знак ИИ2 (2а/2в) ──
	fillCells(rep, cands, bars)

	// ── 2б: отложенный вход ──
	rep.Delay = mineEntryDelay(cands, bars, cm)
	return rep, renderAuditText(rep)
}

// LossAvoid — имя поля отчёта (псевдоним для читаемости JSON).
type cellAggT struct {
	n   int
	sum float64
}

func fillCells(rep *FilterAuditReport, cands []Candidate, bars map[string][]aistrat.Bar) {
	// Ячейки считаются на кандидатах с контрфактикой (час, режим, RVOL-диапазон,
	// ликвидность, знак ИИ2) — то же выравнивание, что у фильтров.
	type keyPnl struct {
		key string
		pnl float64
		day string
	}
	var kps []keyPnl
	for _, c := range cands {
		t, err := time.Parse(time.RFC3339, c.TS)
		if err != nil {
			continue
		}
		day := c.TS[:10]
		db := dayBars(bars[c.Ticker], day)
		if len(db) < 30 {
			continue
		}
		idx := sort.Search(len(db), func(i int) bool { return !db[i].Time.Before(t.Truncate(time.Minute)) })
		if idx >= len(db)-5 {
			continue
		}
		pnl := counterfactualEntry(db, idx, c.Dir == "short", execution.Default())
		rvolKey := "rvol<0.8"
		switch {
		case c.Rvol >= 1.5:
			rvolKey = "rvol≥1.5"
		case c.Rvol >= 0.8:
			rvolKey = "rvol 0.8–1.5"
		}
		liq := "ликв низкая"
		switch {
		case c.TurnoverPM >= 5_000_000:
			liq = "ликв высокая"
		case c.TurnoverPM >= 1_000_000:
			liq = "ликв средняя"
		}
		ai2 := "ИИ2 нет"
		for name, v := range c.Strats {
			if strings.Contains(name, "ИИ2") {
				ai2 = "ИИ2+"
				if v < 0 {
					ai2 = "ИИ2−"
				}
				break
			}
		}
		kps = append(kps, keyPnl{
			key: fmt.Sprintf("час %02d | %s | %s | %s | %s", c.Hour, orDash(c.Regime), rvolKey, liq, ai2),
			pnl: pnl, day: day,
		})
	}
	agg := map[string]*cellAggT{}
	seen := map[string]bool{}
	for _, k := range kps {
		id := k.key + "|" + k.day
		if seen[id] {
			continue
		}
		seen[id] = true
		a := agg[k.key]
		if a == nil {
			a = &cellAggT{}
			agg[k.key] = a
		}
		a.n++
		a.sum += k.pnl
	}
	for k, a := range agg {
		rep.Cells = append(rep.Cells, CellRow{Key: k, N: a.n, Net: a.sum / float64(a.n)})
	}
	sort.Slice(rep.Cells, func(i, j int) bool { return rep.Cells[i].N > rep.Cells[j].N })
	if len(rep.Cells) > 30 {
		rep.Cells = rep.Cells[:30]
	}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// counterfactualEntry — контрфактический P&L входа кандидата: вход по цене
// кандидата, стоп max(ATR14, min-stop-pct), тейк 2R, time-stop 3 часа (бар
// пробития — по Low/High фактического пути); издержки по модели раздела 8.
// Возвращает ₽ на позицию 100 000 ₽ (нормирование — у кандидата нет размера).
func counterfactualEntry(db []aistrat.Bar, idx int, isShort bool, cm execution.CostModel) float64 {
	return counterfactualEntryAt(db, idx, isShort, db[idx].Close, cm)
}

// counterfactualEntryAt — то же с ЯВНОЙ ценой входа (для сделок: фактическая
// средняя входа; для кандидатов — цена сигнала).
func counterfactualEntryAt(db []aistrat.Bar, idx int, isShort bool, entryPrice float64, cm execution.CostModel) float64 {
	entry := entryPrice
	fillEntry := cm.FillPrice(entry, isShort) // лонг: покупка (isBuy=true), шорт: продажа
	shares := int(auditNotional / fillEntry)
	if shares < 1 {
		return 0
	}
	atr := atr14(db, idx)
	stopFrac := atr / entry
	if stopFrac < auditMinStopPct {
		stopFrac = auditMinStopPct // не уже --min-stop-pct
	}
	stop := entry * (1 - stopFrac)
	take := entry * (1 + 2*stopFrac)
	if isShort {
		stop, take = entry*(1+stopFrac), entry*(1-2*stopFrac)
	}
	last := idx + int(auditTimeStop.Minutes())
	if last >= len(db) {
		last = len(db) - 1
	}
	exitPrice := db[last].Close // time-stop
	for i := idx; i <= last; i++ {
		b := db[i]
		if !isShort { // лонг: стоп снизу, тейк сверху
			if b.Low <= stop {
				exitPrice = stop
				break
			}
			if b.High >= take {
				exitPrice = take
				break
			}
		} else { // шорт: стоп сверху, тейк снизу
			if b.High >= stop {
				exitPrice = stop
				break
			}
			if b.Low <= take {
				exitPrice = take
				break
			}
		}
	}
	fillExit := cm.FillPrice(exitPrice, !isShort) // лонг: продажа, шорт: выкуп
	gross := (fillExit - fillEntry) * float64(shares)
	if isShort {
		gross = -gross
	}
	comm := cm.Commission(fillEntry*float64(shares)) + cm.Commission(fillExit*float64(shares))
	return (gross - comm) / auditNotional * 100000
}

// atr14 — ATR(14) по 5-минутным барам, агрегированным из минуток до бара idx.
func atr14(db []aistrat.Bar, idx int) float64 {
	n := 14
	if idx < n*5+1 {
		return 0
	}
	trs, cnt := 0.0, 0
	for k := idx; k > 5 && cnt < n; k -= 5 {
		lo, hi := k-4, k
		if lo < 0 {
			break
		}
		h, l := db[hi].High, db[hi].Low
		for j := lo; j <= hi; j++ {
			if db[j].High > h {
				h = db[j].High
			}
			if db[j].Low < l {
				l = db[j].Low
			}
		}
		prevClose := db[lo-1].Close
		tr := h - l
		if v := math.Abs(h - prevClose); v > tr {
			tr = v
		}
		if v := math.Abs(l - prevClose); v > tr {
			tr = v
		}
		trs += tr
		cnt++
	}
	if cnt == 0 {
		return 0
	}
	return trs / float64(cnt)
}

// mineEntryDelay — 2б: сигнал при цене в пределах 0.3% от high20, RVOL < 0.8,
// дневной тренд против; сравнение входа сейчас против входа через 10/20/30 мин.
func mineEntryDelay(cands []Candidate, bars map[string][]aistrat.Bar, cm execution.CostModel) []BranchRule {
	var pts []struct {
		ticker, day string
		t           time.Time
		isShort     bool
		diff        [3]float64
	}
	for _, c := range cands {
		if c.Reason == "" || c.Rvol >= 0.8 {
			continue
		}
		t, err := time.Parse(time.RFC3339, c.TS)
		if err != nil {
			continue
		}
		day := c.TS[:10]
		db := dayBars(bars[c.Ticker], day)
		if len(db) < 60 {
			continue
		}
		idx := sort.Search(len(db), func(i int) bool { return !db[i].Time.Before(t.Truncate(time.Minute)) })
		if idx < 20 || idx >= len(db)-35 {
			continue
		}
		// high20 — максимум high последних 20 баров ДО кандидата.
		high20 := db[idx-20].High
		for i := idx - 19; i < idx; i++ {
			if db[i].High > high20 {
				high20 = db[i].High
			}
		}
		if math.Abs(db[idx].Close-high20)/high20 > 0.003 {
			continue
		}
		// Дневной тренд против: лонг при HTFDown, шорт при HTFUp.
		if c.Dir == "long" && !c.HTFDown {
			continue
		}
		if c.Dir == "short" && !c.HTFUp {
			continue
		}
		now := counterfactualEntry(db, idx, c.Dir == "short", cm)
		var d [3]float64
		for k, H := range []int{10, 20, 30} {
			later := counterfactualEntry(db, idx+H, c.Dir == "short", cm)
			d[k] = now - later // >0 — вход сейчас лучше; <0 — отложенный лучше
		}
		pts = append(pts, struct {
			ticker, day string
			t           time.Time
			isShort     bool
			diff        [3]float64
		}{c.Ticker, day, t, c.Dir == "short", d})
	}
	// Гейт: отложенный вход лучше (diff < 0) на ≥2 окнах.
	var out []BranchRule
	for k, H := range []int{10, 20, 30} {
		var diffs []float64
		seen := map[string]bool{}
		for _, p := range pts {
			if seen[p.ticker+"|"+p.day] {
				continue
			}
			seen[p.ticker+"|"+p.day] = true
			diffs = append(diffs, p.diff[k])
		}
		if len(diffs) < branchMinN {
			break
		}
		sum := 0.0
		for _, d := range diffs {
			sum += d
		}
		pv := tTestTwoSided(diffs)
		lo, hi := bootstrapCI(diffs)
		verdict := "не подтверждено"
		if sum/float64(len(diffs)) < -branchMinEdgeRub && pv < 0.05 && hi < 0 {
			verdict = "ПРОШЕЛ ГЕЙТ — реализовать EntryDelay (таймаут 30 мин)"
		} else {
			verdict = fmt.Sprintf("мало данных или edge мал (N=%d, edge %+.1f ₽)", len(diffs), sum/float64(len(diffs)))
		}
		out = append(out, BranchRule{
			Name: fmt.Sprintf("entry_delay_%d", H), State: "2b", Action: "entry_delay",
			Param: fmt.Sprintf("delay_min=%d", H), N: len(diffs), EdgeRub: sum / float64(len(diffs)),
			PValue: pv, CILo: lo, CIHi: hi, Verdict: verdict,
		})
	}
	return out
}

// auditRec — строка контрфактики кандидата.
type auditRec struct {
	reason, dir, exitDay string
	pnl                  float64
}

// filterWindows — 3 окна по дате кандидата.
func filterWindows(rows []auditRec) []FilterWin {
	third := len(rows) / 3
	if third == 0 {
		return nil
	}
	var out []FilterWin
	for w := 0; w < 3; w++ {
		lo, hi := w*third, (w+1)*third
		if w == 2 {
			hi = len(rows)
		}
		sum := 0.0
		for _, r := range rows[lo:hi] {
			sum += r.pnl
		}
		out = append(out, FilterWin{Label: fmt.Sprintf("окно %d", w+1), N: hi - lo, Net: sum})
	}
	return out
}

// renderAuditText — текст отчёта для toolOutput/CLI.
func renderAuditText(rep *FilterAuditReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "== Аудит фильтров по журналу кандидатов (%d дн) ==\n", rep.Days)
	fmt.Fprintf(&sb, "Кандидатов с контрфактикой: %d (пропущено: %d)\n\n", rep.N, rep.Skipped)
	if rep.N == 0 {
		sb.WriteString("Журнал пуст — запустите движок с новой сборкой (журнал data/<аккаунт>/candidates/ наполняется автоматически).\n")
	}
	sb.WriteString("-- Фильтры: Net = прибыль отсечённых − |убыток| отсечённых (₽/100k позиции); минус = фильтр вреден --\n")
	for _, f := range rep.Filter {
		fmt.Fprintf(&sb, "%-20s N=%-5d отсечено прибыли %+.0f ₽, предотвращено убытка %.0f ₽, Net %+.0f ₽ — %s\n",
			f.Reason, f.N, f.Profit, f.LossAvoided, f.Net, f.Verdict)
	}
	printDelay := func(title string, rs []BranchRule) {
		if len(rs) == 0 {
			return
		}
		sb.WriteString("\n-- " + title + " --\n")
		for _, r := range rs {
			fmt.Fprintf(&sb, "%s: N=%d, edge %+.1f ₽, p=%.4f — %s\n", r.Name, r.N, r.EdgeRub, r.PValue, r.Verdict)
		}
	}
	printDelay("2б Отложенный вход (по журналу кандидатов)", rep.Delay)
	printDelay("2б Отложенный вход (по точкам входа сделок — до накопления журнала)", rep.TradeDelay)
	if len(rep.Cells) > 0 {
		sb.WriteString("\n-- Ячейки (час | режим | RVOL | ликвидность | ИИ2), топ-30 по N --\n")
		for _, c := range rep.Cells {
			fmt.Fprintf(&sb, "%-52s N=%-4d ср. P&L %+.0f ₽\n", c.Key, c.N, c.Net)
		}
	}
	return sb.String()
}

// LoadCandidates — чтение журнала data/<аккаунт>/candidates/**.jsonl за N дней.
func LoadCandidates(dataDir string, days int) ([]Candidate, error) {
	var out []Candidate
	entries, err := fs.Glob(os.DirFS(dataDir), "*/candidates/*/*.jsonl")
	if err != nil {
		return nil, err
	}
	sort.Strings(entries)
	cut := time.Now().AddDate(0, 0, -days).Format("2006-01-02")
	for _, e := range entries {
		day := filepath.Base(e)
		day = strings.TrimSuffix(day, ".jsonl")
		if day < cut {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(e)))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var c Candidate
			if json.Unmarshal([]byte(line), &c) == nil {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

// AuditEntryDelayOnTrades — цифры 2б из ИМЕЮЩИХСЯ данных до накопления журнала
// кандидатов: состояния отложенного входа на точках ВХОДА закрытых сделок
// (EntryRvol < 0.8, цена входа в 0.3% от high20 минуток, дневной тренд против
// — EntryHTFDown/EntryHTFUp). Контрфактика: фактический вход против входа
// через 10/20/30 минут по цене бара (выход — та же механика стоп ATR14/2R/3ч).
// Это НЕ подмена журнала кандидатов (полная картина 2а/2б — после рестарта
// движка), а максимально честная оценка на том, что логируется сегодня.
func AuditEntryDelayOnTrades(days int, all []trades.Trade, bars map[string][]aistrat.Bar) []BranchRule {
	cm := execution.Default()
	type pt struct {
		ticker, day string
		dir         string
		entry       float64
		idx         int
		diff        [3]float64
	}
	var pts []pt
	for _, tr := range all {
		entry, err1 := time.Parse(time.RFC3339, tr.EntryTime)
		_, err2 := time.Parse(time.RFC3339, tr.ExitTime)
		if err1 != nil || err2 != nil || tr.EntryPrice <= 0 || tr.Qty <= 0 {
			continue
		}
		if tr.EntryRvol > 0 && tr.EntryRvol >= 0.8 {
			continue // объём есть — состояние 2б не выполнено
		}
		day := entry.Format("2006-01-02")
		db := dayBars(bars[tr.Ticker], day)
		if len(db) < 60 {
			continue
		}
		idx := sort.Search(len(db), func(i int) bool { return !db[i].Time.Before(entry.Truncate(time.Minute)) })
		if idx < 20 || idx >= len(db)-35 {
			continue
		}
		high20 := db[idx-20].High
		for i := idx - 19; i < idx; i++ {
			if db[i].High > high20 {
				high20 = db[i].High
			}
		}
		if math.Abs(tr.EntryPrice-high20)/high20 > 0.003 {
			continue // цена не у high20
		}
		// ВАЖНО: полный критерий 2б включает «дневной тренд против», но сделки
		// прошли htf-фильтр — тренд-против среди них нет по построению (замер:
		// N=0). Здесь считаем ЦЕНОВУЮ/ОБЪЁМНУЮ часть состояния (у high20 при
		// сухом объёме); полный критерий проверится по журналу кандидатов.
		_ = tr.EntryHTFOK || tr.EntryHTFDown
		isShort := tr.IsShort
		p := pt{ticker: tr.Ticker, day: day, dir: map[bool]string{false: "long", true: "short"}[isShort], entry: tr.EntryPrice, idx: idx}
		for k, H := range []int{10, 20, 30} {
			if idx+H >= len(db)-5 {
				continue
			}
			now := counterfactualEntryAt(db, idx, isShort, tr.EntryPrice, cm)
			later := counterfactualEntryAt(db, idx+H, isShort, db[idx+H].Close, cm)
			p.diff[k] = now - later
		}
		pts = append(pts, p)
	}
	var out []BranchRule
	for k, H := range []int{10, 20, 30} {
		var diffs []float64
		seen := map[string]bool{}
		for _, p := range pts {
			if seen[p.ticker+"|"+p.day] {
				continue
			}
			seen[p.ticker+"|"+p.day] = true
			diffs = append(diffs, p.diff[k])
		}
		if len(diffs) == 0 {
			continue
		}
		sum := 0.0
		for _, d := range diffs {
			sum += d
		}
		edge := sum / float64(len(diffs))
		pv := tTestTwoSided(diffs)
		lo, hi := bootstrapCI(diffs)
		verdict := "мало данных — состояние редкое, ждать журнала кандидатов"
		if len(diffs) >= branchMinN {
			switch {
			case edge < -branchMinEdgeRub && pv < 0.05 && hi < 0:
				verdict = "ПРОШЕЛ ГЕЙТ на сделках (ценовая/объёмная часть 2б; полный критерий с трендом — по журналу кандидатов) — кандидат на реализацию EntryDelay"
			case edge < 0 && pv < 0.05:
				verdict = "отложенный вход лучше, но edge ниже порога 25 ₽"
			default:
				verdict = "отложенный вход не лучше немедленного на этих данных"
			}
		}
		out = append(out, BranchRule{
			Name: fmt.Sprintf("entry_delay_%d", H), State: "2b", Action: "entry_delay",
			Param: fmt.Sprintf("delay_min=%d", H), N: len(diffs), EdgeRub: edge,
			PValue: pv, CILo: lo, CIHi: hi, Verdict: verdict,
		})
	}
	return out
}
