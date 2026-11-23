package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// Диагностический прогон автонастройки (06.10.2026, шаг 1 переработки):
// «только сигналы, без сделок» — распределения значений фильтров на всех
// кандидатах входа за окно, уровни порогов квантилями, сырое ожидание.
// Запуск: tradertip --tune-diag=30 [--tune-diag-top=12] [--tune-diag-horizon=30]

// runTuneDiagCLI — CLI-обёрчка: собрать данные, прогнать Diagnose, напечатать отчёт.
func runTuneDiagCLI(days, top, horizon int, ai *aistrat.AIStrategy) *backtest.DiagReport {
	if e := requireBasketResearchDeclaration(); e != nil {
		return &backtest.DiagReport{InputError: e.Error(), Warn: []string{e.Error()}}
	}

	cb, _ := os.ReadFile("config.json")
	var stocks []struct {
		Ticker string `json:"ticker"`
	}
	if err := json.Unmarshal(cb, &stocks); err != nil || len(stocks) == 0 {
		log.Fatalf("[tune-diag] config.json не читается или пуст: %v", err)
	}
	lots := map[string]int{}
	if b, err := os.ReadFile(filepath.Join("data", "fa5065a8-9abe-466c-95a0-4eed6043bc44", "figi_cache.json")); err == nil {
		var lm map[string]struct {
			Lot int `json:"lot"`
		}
		_ = json.Unmarshal(b, &lm)
		for tk, m := range lm {
			lots[tk] = m.Lot
		}
	}
	type loaded struct {
		ticker  string
		lot     int
		candles []moex.Candle
		minutes []aistrat.Bar
		volume  float64
	}
	var uni []loaded
	for _, s := range stocks {
		minutes := parseRawMinutes(s.Ticker, days+3)
		candles := aggregate5mBars(minutes)
		if len(candles) < 500 {
			continue
		}
		vol := 0.0
		for _, c := range candles {
			vol += float64(c.Volume) * c.Close // оборот в ₽ (не акции) — против копеечных бумаг в топе
		}
		uni = append(uni, loaded{s.Ticker, lots[s.Ticker], candles, minutes, vol})
	}
	if len(uni) == 0 {
		log.Fatalf("[tune-diag] нет данных raw за %d дней (ai_strategy_data/raw)", days)
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].volume > uni[j].volume })
	if len(uni) > top {
		uni = uni[:top]
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: 5, WarmupBars: 240})
	}
	if ai != nil {
		for i := range bsp {
			bsp[i].AI = aiSignalsFromMinutes(ai, bsp[i].Ticker, uni[i].minutes, uni[i].candles)
		}
	}
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	p := backtest.BasketParams{
		Initial:    gridPortfolio,
		Cost:       execution.CostModel{CommissionPct: 0.0005, SpreadPct: 0.0005, SlippagePct: 0.0005},
		Risk:       risk.Config{PerTradeRisk: 0.01, MaxPosShare: 0.2, MaxShortShare: 0.05},
		EvalWindow: 400, AIScoreMin: 0.6, MinScore: 0, RVOLMin: 0, MinTurnover: 0,
	}
	rep := diagnoseBasketResearch(ind, bsp, p, horizon)
	printDiagReport(rep, ai != nil)
	saveDiagReport(rep)
	return rep
}

// printDiagReport — человекочитаемый отчёт в лог/stdout.
func printDiagReport(r *backtest.DiagReport, hasAI bool) {
	fmt.Println("════════ ДИАГНОСТИКА СИГНАЛОВ (без сделок) ════════")
	fmt.Printf("окно: %s … %s, торговых дней %d, бумаг %d, баров %d, кандидатов %d (ИИ %v)\n",
		r.From, r.To, r.Days, r.Tickers, r.Bars, r.Signals, hasAI)
	fmt.Printf("горизонт %d баров, издержки круга %.2f%%, сырое ожидание: среднее %.3f%%, медиана %.3f%%, прибыльных %d\n",
		r.HorizonBars, r.CostPct, r.RawExpect, r.RawMedian, r.Wins)
	for _, w := range r.Warn {
		fmt.Println("⚠ " + w)
	}
	fmt.Println("── Бумаги (кандидатов / среднее) ──")
	for _, t := range r.PerTicker {
		fmt.Printf("  %-5s %4d  %+6.3f%%\n", t.Ticker, t.Signals, t.Expect)
	}
	fmt.Println("── Фильтры: распределение и уровни порогов ──")
	for _, f := range r.Filters {
		fmt.Printf("  %s [%s] мин %.4g медиана %.4g макс %.4g\n", f.Name, f.Dir, f.Min, f.Median, f.Max)
		for _, lv := range f.Levels {
			fmt.Printf("    отсечь %2d%%: порог %9.4g → прошло %5d, ожидание %+6.3f%%\n",
				lv.CutPct, lv.Cut, lv.Passed, lv.Expect)
		}
	}
	fmt.Println("═══════════════════════════════════════════════════")
}

func saveDiagReport(r *backtest.DiagReport) {
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return
	}
	dir := "data/tune"
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "diag-report.json"), b, 0o644)
}
