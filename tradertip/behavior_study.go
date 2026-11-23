package main

// behavior_study.go — исследование поведения бумаг по дневным данным.
// Источник дневных баров: кэш data/behavior/cache/<тикер>.json (10 лет дневных
// с MOEX), при отсутствии — агрегация из RAW-архива поминуток
// (behavior_raw.go, 10 лет 2016–2026 уже на диске). Результат: пер-бумажные
// паспорта + глобальный отчёт BEHAVIOR.md + файл правил
// data/behavior/stock-behavior.json (его применяет движок при старте).
// Один и тот же движок работает из CLI (--behavior-study) и из кнопки
// «Поведение бумаг» на /proactive (фоновое задание behavior_web.go).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/behavior"
)

// studyProgress — колбэк прогресса (готово/всего, пояснение).
type studyProgress func(done, total int, note string)

// studyResult — итог исследования (для UI и CLI).
type studyResult struct {
	Studied    int                         `json:"studied"`
	FromRaw    int                         `json:"fromRaw"` // бумаг, чьи дневные собраны из RAW-поминуток
	Rules      int                         `json:"rules"`
	Characters map[string]int              `json:"characters"`
	Global     []string                    `json:"global"` // строки сводки рынка
	Top        []string                    `json:"top"`    // бумаги с выраженными правилами
	BuiltAt    string                      `json:"builtAt"`
	Status     string                      `json:"status"`
	Draft      *behavior.StudyDraftReceipt `json:"draft,omitempty"`
}

// countBehaviorRules — сколько правил бумаги прошло гейты.
func countBehaviorRules(sb *behavior.StockBehavior) int {
	n := 0
	for i := range sb.Gaps {
		g := &sb.Gaps[i]
		if float64(g.N) >= 100 && g.Stable && absF(g.Mean) >= 0.15 {
			n++
		}
	}
	for _, arr := range [][]behavior.StreakStat{sb.StreakUp, sb.StreakDn} {
		for _, st := range arr {
			if st.K >= 2 && float64(st.N) >= 150 && st.Stable && (st.Continue >= 0.56 || st.Continue <= 0.44) {
				n++
			}
		}
	}
	for _, dd := range sb.Drawdowns {
		if float64(dd.N) >= 60 && dd.Stable && (dd.Up5 <= 0.40 || dd.Up5 >= 0.60) {
			n++
		}
	}
	return n
}

// behaviorRulesDesc — человекочитаемая сводка правил бумаги.
func behaviorRulesDesc(sb *behavior.StockBehavior) string {
	var parts []string
	for _, g := range sb.Gaps {
		if float64(g.N) < 100 || !g.Stable || absF(g.Mean) < 0.15 {
			continue
		}
		dir := fmt.Sprintf("%+.0f..%+.0f%%", g.Lo, g.Hi)
		if g.Lo < -900 {
			dir = fmt.Sprintf("ниже %+.0f%%", g.Hi)
		}
		if g.Hi > 900 {
			dir = fmt.Sprintf("выше %+.0f%%", g.Lo)
		}
		parts = append(parts, fmt.Sprintf("гэп %s → %+.2f%% (n=%d)", dir, g.Mean, g.N))
	}
	for _, st := range sb.StreakUp {
		if st.K >= 2 && float64(st.N) >= 150 && st.Stable && (st.Continue >= 0.56 || st.Continue <= 0.44) {
			parts = append(parts, fmt.Sprintf("%d+ вверх: %s %d%% (n=%d)", st.K, contVerb(st.Continue), int(st.Continue*100), st.N))
		}
	}
	for _, st := range sb.StreakDn {
		if st.K >= 2 && float64(st.N) >= 150 && st.Stable && (st.Continue >= 0.56 || st.Continue <= 0.44) {
			parts = append(parts, fmt.Sprintf("%d+ вниз: %s %d%% (n=%d)", st.K, contVerb(st.Continue), int(st.Continue*100), st.N))
		}
	}
	for _, dd := range sb.Drawdowns {
		if float64(dd.N) < 60 || !dd.Stable || (dd.Up5 > 0.40 && dd.Up5 < 0.60) {
			continue
		}
		verb := "отскок"
		if dd.Up5 <= 0.40 {
			verb = "продолжение падения"
		}
		parts = append(parts, fmt.Sprintf("просадка б.%d: %s %d%% (n=%d)", dd.Bucket, verb, int(dd.Up5*100), dd.N))
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, "; ")
}

func contVerb(c float64) string {
	if c <= 0.44 {
		return "разворот"
	}
	return "продолжение"
}

// runBehaviorStudy — полное исследование: дневные бары (кэш или RAW) →
// паспорта → файл правил + BEHAVIOR.md. cancelled() проверяется между
// тикерами (true — вернуть ErrStudyCancelled).
func runBehaviorStudy(stocks []Stock, prog studyProgress, cancelled func() bool) (*studyResult, error) {
	return runBehaviorStudyAt(defaultBehaviorPaths(), stocks, prog, cancelled)
}

func runBehaviorStudyAt(paths behaviorPaths, stocks []Stock, prog studyProgress, cancelled func() bool) (*studyResult, error) {
	total := len(stocks)
	if total == 0 || total > 8192 {
		return nil, fmt.Errorf("рабочий список пуст")
	}
	seen := map[string]bool{}
	for _, stock := range stocks {
		if !behaviorTickerPattern.MatchString(stock.Ticker) || seen[stock.Ticker] {
			return nil, fmt.Errorf("invalid or duplicate behavior ticker")
		}
		seen[stock.Ticker] = true
	}
	now := time.Now()
	inputs := make([]behavior.StudyInput, total)
	failures := make([]error, total)
	if prog != nil {
		prog(0, total, "сбор дневных баров (кэш / RAW-поминутки)")
	}
	var mu sync.Mutex
	results := make([]*behavior.StockBehavior, total)
	fromRawFlags := make([]bool, total)
	var doneCount atomic.Int32

	sem := make(chan struct{}, 6) // не душим диск при живом движке
	var wg sync.WaitGroup
	cancelledNow := false
	for i, st := range stocks {
		if cancelled != nil && cancelled() {
			cancelledNow = true
			break
		}
		wg.Add(1)
		go func(i int, st Stock) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if cancelled != nil && cancelled() {
				return
			}
			bars, err := readBehaviorCacheFile(filepath.Join(paths.cacheDir(), st.Ticker+".json"))
			if err != nil {
				failures[i] = fmt.Errorf("daily cache unavailable or invalid for %s", st.Ticker)
				return
			}
			raw := false
			source := "DAILY_CACHE"
			if len(bars) == 0 {
				bars = rawDailyBars(paths.Raw, st.Ticker)
				raw = len(bars) > 0
				source = "RAW_AGGREGATE_UNATTESTED"
			}
			bars, err = mergeBehaviorCandles(bars, nil, now)
			if err != nil {
				failures[i] = fmt.Errorf("daily observations invalid or future-dated for %s", st.Ticker)
				return
			}
			input := behavior.StudyInput{Source: source, Status: "MISSING", Rows: len(bars)}
			if len(bars) > 0 {
				encoded, e := json.Marshal(bars)
				if e != nil {
					failures[i] = fmt.Errorf("daily input encoding")
					return
				}
				digest := sha256.Sum256(encoded)
				input.SHA256 = hex.EncodeToString(digest[:])
				input.First = bars[0].Date.Format("2006-01-02")
				input.Last = bars[len(bars)-1].Date.Format("2006-01-02")
				input.Status = "INSUFFICIENT"
			}
			mu.Lock()
			fromRawFlags[i] = raw
			if sb := behavior.Study(st.Ticker, bars); sb != nil {
				results[i] = sb
				input.Status = "STUDIED"
			}
			inputs[i] = input
			mu.Unlock()
			done := int(doneCount.Add(1))
			if prog != nil {
				prog(done, total, fmt.Sprintf("%s: %d дней дневных", st.Ticker, len(bars)))
			}
		}(i, st)
	}
	wg.Wait()
	if cancelledNow || (cancelled != nil && cancelled()) {
		return nil, ErrStudyCancelled
	}
	for _, err := range failures {
		if err != nil {
			return nil, err
		}
	}
	var all []*behavior.StockBehavior
	fromRaw := 0
	for i, sb := range results {
		if sb == nil {
			continue
		}
		if fromRawFlags[i] {
			fromRaw++
		}
		all = append(all, sb)
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("данных нет: кэш и RAW-архив пусты для рабочего списка")
	}

	// Файл правил.
	f := &behavior.File{Schema: behavior.Schema, Built: now, Tickers: map[string]*behavior.StockBehavior{}}
	for _, sb := range all {
		f.Tickers[sb.Ticker] = sb
		f.Days += sb.Days
	}

	// Глобальные агрегаты.
	res := &studyResult{Characters: map[string]int{}, BuiltAt: now.Format(time.RFC3339), Status: "RESEARCH_ONLY"}
	rules := 0
	for _, sb := range all {
		res.Characters[sb.Character]++
		rules += countBehaviorRules(sb)
	}
	res.FromRaw = fromRaw
	res.Studied = len(all)
	res.Rules = rules
	res.Global = globalSummary(all)
	res.Top = topRulesList(all)

	inputMap := map[string]behavior.StudyInput{}
	for i, stock := range stocks {
		inputMap[stock.Ticker] = inputs[i]
	}
	if cancelled != nil && cancelled() {
		return nil, ErrStudyCancelled
	}
	summary, err := json.Marshal(res)
	if err != nil {
		return nil, err
	}
	receipt, err := behavior.SaveStudyDraft(paths.Data, f, inputMap, renderBehaviorMD(all, res), summary)
	if err != nil {
		return nil, err
	}
	res.Draft = &receipt
	if prog != nil {
		prog(len(all), total, "готово")
	}
	return res, nil
}

// topRulesList — топ бумаг по числу правил.
func topRulesList(all []*behavior.StockBehavior) []string {
	sort.Slice(all, func(i, j int) bool {
		return countBehaviorRules(all[i]) > countBehaviorRules(all[j])
	})
	var out []string
	for _, sb := range all {
		n := countBehaviorRules(sb)
		if n == 0 || len(out) >= 12 {
			continue
		}
		out = append(out, fmt.Sprintf("%s [%s] правил %d: %s", sb.Ticker, sb.Character, n, behaviorRulesDesc(sb)))
	}
	return out
}

// globalSummary — строки глобальной сводки рынка.
func globalSummary(all []*behavior.StockBehavior) []string {
	var lines []string
	type gapAggT struct {
		n              int
		meanSum, upSum float64
	}
	gapAgg := map[[2]float64]*gapAggT{}
	var order [][2]float64
	for _, sb := range all {
		for _, g := range sb.Gaps {
			k := [2]float64{g.Lo, g.Hi}
			if gapAgg[k] == nil {
				gapAgg[k] = &gapAggT{}
				order = append(order, k)
			}
			gapAgg[k].n += g.N
			gapAgg[k].meanSum += g.Mean * float64(g.N)
			gapAgg[k].upSum += g.UpClose * float64(g.N)
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i][0] < order[j][0] })
	lines = append(lines, "Реакция дня на гэп открытия (агрегат):")
	for _, k := range order {
		a := gapAgg[k]
		if a.n == 0 {
			continue
		}
		lo, hi := "−∞", "+∞"
		if k[0] > -900 {
			lo = fmt.Sprintf("%+.1f", k[0])
		}
		if k[1] < 900 {
			hi = fmt.Sprintf("%+.1f", k[1])
		}
		lines = append(lines, fmt.Sprintf("гэп [%s..%s)%%: n=%d, ход %+.2f%%, выше открытия %d%%",
			lo, hi, a.n, a.meanSum/float64(a.n), int(a.upSum/float64(a.n)*100)))
	}
	type strAgg struct {
		n                int
		contSum, meanSum float64
	}
	strUp := map[int]*strAgg{}
	strDn := map[int]*strAgg{}
	for _, sb := range all {
		for _, st := range sb.StreakUp {
			a := strUp[st.K]
			if a == nil {
				a = &strAgg{}
				strUp[st.K] = a
			}
			a.n += st.N
			a.contSum += st.Continue * float64(st.N)
			a.meanSum += st.Mean * float64(st.N)
		}
		for _, st := range sb.StreakDn {
			a := strDn[st.K]
			if a == nil {
				a = &strAgg{}
				strDn[st.K] = a
			}
			a.n += st.N
			a.contSum += st.Continue * float64(st.N)
			a.meanSum += st.Mean * float64(st.N)
		}
	}
	lines = append(lines, "Серии дневных закрытий:")
	for k := 1; k <= 4; k++ {
		if up := strUp[k]; up != nil && up.n > 0 {
			lines = append(lines, fmt.Sprintf("вверх после %d+ растущих дней: P=%.2f, ход %+.2f%% (n=%d)", k, up.contSum/float64(up.n), up.meanSum/float64(up.n), up.n))
		}
		if dn := strDn[k]; dn != nil && dn.n > 0 {
			lines = append(lines, fmt.Sprintf("вниз после %d+ падающих дней: P=%.2f, ход %+.2f%% (n=%d)", k, dn.contSum/float64(dn.n), dn.meanSum/float64(dn.n), dn.n))
		}
	}
	type ddA struct {
		n            int
		up5, mean5   float64
		recSum, recN int
	}
	ddAgg := map[int]*ddA{1: {}, 2: {}, 3: {}}
	ddNames := map[int]string{1: "5–10%", 2: "10–20%", 3: ">20%"}
	for _, sb := range all {
		for _, dd := range sb.Drawdowns {
			a := ddAgg[dd.Bucket]
			a.n += dd.N
			a.up5 += dd.Up5 * float64(dd.N)
			a.mean5 += dd.Mean5 * float64(dd.N)
			if dd.RecMed > 0 {
				a.recSum += dd.RecMed
				a.recN++
			}
		}
	}
	lines = append(lines, "Поведение после просадки от 20-дневного максимума:")
	for b := 1; b <= 3; b++ {
		a := ddAgg[b]
		if a.n == 0 {
			continue
		}
		rec := "—"
		if a.recN > 0 {
			rec = fmt.Sprintf("%d дн", a.recSum/a.recN)
		}
		lines = append(lines, fmt.Sprintf("просадка %s: n=%d, рост через 5д в %d%%, ср. 5-д ход %+.2f%%, мед. возврат %s",
			ddNames[b], a.n, int(a.up5/float64(a.n)*100), a.mean5/float64(a.n), rec))
	}
	return lines
}

// writeBehaviorMD — отчёт-файл.
func renderBehaviorMD(all []*behavior.StockBehavior, res *studyResult) []byte {
	var b strings.Builder
	b.WriteString("# Исследование поведения бумаг по доступным дневным свечам\n\n")
	b.WriteString(fmt.Sprintf("_Построено %s. Бумаг с профилем: %d (моментум %d / реверс %d / нейтральные %d). Исследовательских правил-кандидатов: %d._\n\n",
		res.BuiltAt, res.Studied, res.Characters["моментум"], res.Characters["реверс"], res.Characters["нейтральная"], res.Rules))
	b.WriteString("Статус RESEARCH_ONLY: активные правила не изменены; доходность после расходов и независимая проверка не подтверждены.\n\nГейты правил: N ≥ 100 (гэпы) / 150 (серии) / 60 (просадки) событий, знак эффекта одинаков во всех трёх третях истории. Бумаги без устойчивого поведения остаются на общих порогах.\n\n")
	b.WriteString("## Сводка рынка\n\n")
	for _, l := range res.Global {
		b.WriteString("- " + l + "\n")
	}
	b.WriteString("\n## Бумаги с активными правилами\n\n")
	b.WriteString("| Тикер | Характер | Правил | Правила |\n|---|---|---|---|\n")
	for _, sb := range all {
		n := countBehaviorRules(sb)
		if n == 0 {
			continue
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %d | %s |\n", sb.Ticker, sb.Character, n, behaviorRulesDesc(sb)))
	}
	b.WriteString("\n## Характеристики бумаг\n\n")
	b.WriteString("| Тикер | Дней | Характер | Моментум | Размах, % | ADR, % |\n|---|---|---|---|---|---|\n")
	for _, sb := range all {
		b.WriteString(fmt.Sprintf("| %s | %d | %s | %.2f | %.2f | %.2f |\n",
			sb.Ticker, sb.Days, sb.Character, sb.Momentum, sb.RangeMed, sb.ADR))
	}
	return []byte(b.String())
}

// runBehaviorStudyCLI — CLI-обёртка.
func runBehaviorStudyCLI(stocks []Stock) { runBehaviorStudyCLIAt(defaultBehaviorPaths(), stocks) }
func runBehaviorStudyCLIAt(paths behaviorPaths, stocks []Stock) {
	res, err := runBehaviorStudyAt(paths, stocks, func(done, total int, note string) {
		if done%20 == 0 || done == total {
			fmt.Printf("  [%d/%d] %s\n", done, total, note)
		}
	}, nil)
	if err != nil {
		fmt.Println("[behavior]", err)
		os.Exit(1)
	}
	fmt.Println()
	fmt.Println("══════ ИССЛЕДОВАНИЕ ПОВЕДЕНИЯ РЫНКА (доступные дневные свечи) ══════")
	fmt.Printf("бумаг с профилем: %d; из RAW-поминуток: %d\n", res.Studied, res.FromRaw)
	fmt.Printf("характер: моментум %d / реверс %d / нейтральные %d / мало данных %d\n",
		res.Characters["моментум"], res.Characters["реверс"], res.Characters["нейтральная"], res.Characters["мало данных"])
	fmt.Printf("кандидатов правил (гейты N + стабильность по третям; без OOS-допуска): %d\n", res.Rules)
	for _, l := range res.Global {
		fmt.Println("  " + l)
	}
	fmt.Println("\n── Бумаги с самыми выраженными правилами ──")
	for _, l := range res.Top {
		fmt.Println("  " + l)
	}
	fmt.Printf("\n[behavior] RESEARCH_ONLY: кандидат %s; отчёт внутри behavior/research-drafts. Активные правила не изменены.\n", res.Draft.ID)
}

// ErrStudyCancelled — исследование отменено пользователем.
var ErrStudyCancelled = fmt.Errorf("исследование отменено")

// behaviorRulesPath — файл правил поведенческого слоя.
func behaviorRulesPath() string { return defaultBehaviorPaths().rulesPath() }

func behaviorSummaryID(result studyResult) string {
	result.Draft = nil
	raw, err := json.Marshal(result)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
