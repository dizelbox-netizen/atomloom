// Файл tune_rule_ab.go — ЭТАП 4 ТЗ проактивного модуля (13.10.2026): A/B-замер
// правила S2_scale_out на корзине. A — база, B — база + правило (частичная
// фиксация при «раздаче на пике»). Три walk-forward окна 12+5 со сдвигом 5.
// Критерий приёмки: B лучше A минимум на 2 окнах И не хуже на третьем — иначе
// правило не включается (в файле остаётся enabled=false / флаг off).
// Абсолютный уровень корзины на live не переносится (в ней нет фиксов 13.10).
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/strategy"
)

// runRuleABCLI — прогон: --rule-ab=N (глубина, дней), --rule-ab-top=K.
func runRuleABCLI(days, top int, ai *aistrat.AIStrategy) {
	if err := requireBasketResearchDeclaration(); err != nil {
		fmt.Println(err)
		return
	}
	bsp := abLoadStocks(days, top, ai)
	dayList, _ := optTimeline(bsp)
	wins := wfWindows(dayList, 12, 5, 5, 3)
	if len(wins) == 0 {
		log.Fatalf("[rule-ab] данных мало даже для одного окна")
	}
	base := gridParamsOf(gridBaseCombo())

	type ruleWin struct {
		Start, End string
		A, B       abRun
	}
	var rows []ruleWin
	for _, f := range wins {
		sl := optCombinedSlice(bsp, f, 240)
		if len(sl) == 0 {
			continue
		}
		ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
		// A: база без правила.
		pa := base
		pa.Signals = precomputeBasketResearchSignals(ind, sl, pa)
		ra := runBasketExperiment(ind, sl, pa)
		// B: база + правило S2 (частичная фиксация 50%).
		pb := base
		pb.S2ScalePct = 0.5
		pb.Signals = precomputeBasketResearchSignals(ind, sl, pb)
		rb := runBasketExperiment(ind, sl, pb)
		rows = append(rows, ruleWin{Start: f.OptStart, End: f.ValEnd, A: abRunOf(ra), B: abRunOf(rb)})
	}
	// Вердикт. Честная формулировка (замечание к приёмке 13.10): критерий
	// «B лучше на ≥2 окнах и не хуже на третьем» при малых дельтах проверяет
	// только «правило НЕ ВРЕДИТ на корзине», а не «правило работает»:
	// согласованность знаков на трёх перекрывающихся окнах — до 1/8 даже при
	// H0, а дельты сопоставимы с точностью модели издержек и заливок.
	// Валидация эффекта (+72 ₽/сделку) — paper-фаза 3–5 дней по зафиксированным
	// критериям (CLAUDE.md), затем A/B live.
	better, worse := 0, 0
	for _, w := range rows {
		if w.B.Expect > w.A.Expect {
			better++
		} else if w.B.Expect < w.A.Expect {
			worse++
		}
	}
	fmt.Println("== A/B правила S2_scale_out (A — база, B — база + правило; ₽, NET издержек) ==")
	for i, w := range rows {
		fmt.Printf("Окно %d: %s … %s\n", i+1, w.Start, w.End)
		fmt.Printf("  A: сделок %d, P/L %+.0f ₽, ожидание %+.0f ₽/сд, PF %.2f, DD %.2f%%\n",
			w.A.Trades, w.A.PnL, w.A.Expect, w.A.PF, w.A.MaxDD*100)
		fmt.Printf("  B: сделок %d, P/L %+.0f ₽, ожидание %+.0f ₽/сд, PF %.2f, DD %.2f%%\n",
			w.B.Trades, w.B.PnL, w.B.Expect, w.B.PF, w.B.MaxDD*100)
		d := w.B.Expect - w.A.Expect
		cls := "="
		if d > 0 {
			cls = "лучше"
		} else if d < 0 {
			cls = "хуже"
		}
		fmt.Printf("  Δ ожидания: %+.0f ₽/сд (%s)\n", d, cls)
	}
	switch {
	case better >= 2 && worse == 0:
		rel := 0.0
		for _, w := range rows {
			if w.A.Expect != 0 {
				if r := math.Abs(w.B.Expect-w.A.Expect) / math.Abs(w.A.Expect); r > rel {
					rel = r
				}
			}
		}
		fmt.Printf("== Вердикт: НЕ ВРЕДИТ на корзине (B ≥ A на всех %d окнах; макс. относительная дельта %.1f%% — сопоставима с точностью модели издержек; это НЕ валидация эффекта +72 ₽/сд) ==\n", len(rows), rel*100)
		fmt.Println("== Проверка работоспособности — paper-фаза 3–5 дней по зафиксированным критериям (CLAUDE.md) ==")
	case better >= 2:
		fmt.Printf("== Вердикт: СТОП (B лучше на %d окнах, но хуже на %d — критерий «не хуже на третьем» не выполнен) ==\n", better, worse)
	default:
		fmt.Printf("== Вердикт: СТОП (B лучше только на %d окнах из %d) ==\n", better, len(rows))
	}
	// Отчёт на диск (страница /proactive может показать позже).
	doc := map[string]any{"builtAt": time.Now().Format("2006-01-02T15:04"), "windows": rows,
		"better": better, "worse": worse}
	if b, err := json.MarshalIndent(doc, "", " "); err == nil {
		p := filepath.Join("data", "tune", "rule-ab.json")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, b, 0o644)
	}
}
