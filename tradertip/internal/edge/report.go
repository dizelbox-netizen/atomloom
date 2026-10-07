package edge

// Сборка отчёта (Report) из точек и сделок, рендер EDGE.md и JSON.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// BuildFromSignals — отчёт по точкам срабатывания стратегий.
func BuildFromSignals(pts []Point, costs Costs) *Report {
	rep := &Report{
		GeneratedAt: time.Now().Format("02.01.2006 15:04"),
		Signals:     len(pts),
		Costs:       costs,
		CostAggr:    costs.AggressiveRoundTripPct(),
		CostPass:    costs.PassiveEntryRoundTripPct(),
	}
	if len(pts) == 0 {
		rep.Warn = append(rep.Warn, "точек срабатывания нет — данных недостаточно для вердикта")
		rep.Verdict = "недостаточно данных"
		return rep
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].Day < pts[j].Day })
	rep.From, rep.To = pts[0].Day, pts[len(pts)-1].Day
	rep.Rows = buildRows(pts, costs)
	rep.Verdict = overallVerdict(rep.Rows)
	rep.Exec = AnalyzeExec(pts, costs)
	rep.Gates = GatesAudit(pts)
	// Разбивки на EOD-горизонте (фаза 1 ТЗ: стратегия × тикер × час × ячейка).
	rep.ByTicker = breakdown(pts, 2, func(p Point) string { return p.Ticker }, nil)
	rep.ByHour = breakdown(pts, 2, func(p Point) string {
		return fmt.Sprintf("%02d:00", p.Min/60)
	}, nil)
	rep.ByCell = cellBreakdown(pts)
	return rep
}

// cellBreakdown — ячейки контекста EOD: RVOL × тренд-фильтр (из признаков
// точки; пустые значения → «нет данных»).
func cellBreakdown(pts []Point) []Breakdown {
	key := func(p Point) string {
		rv := "rvol: нет данных"
		switch {
		case p.RVOL <= 0:
		case p.RVOL < 0.7:
			rv = "rvol: <0.7"
		case p.RVOL < 1.0:
			rv = "rvol: 0.7–1.0"
		case p.RVOL < 1.5:
			rv = "rvol: 1.0–1.5"
		default:
			rv = "rvol: ≥1.5"
		}
		return rv
	}
	return breakdown(pts, 2, key, nil)
}

// BuildFromTrades — сводка реализованных сделок (брутто/нетто) по стратегиям.
func BuildFromTrades(tp []TradePoint, costs Costs) *Report {
	rep := &Report{
		GeneratedAt: time.Now().Format("02.01.2006 15:04"),
		Trades:      len(tp),
		Costs:       costs,
		CostAggr:    costs.AggressiveRoundTripPct(),
		CostPass:    costs.PassiveEntryRoundTripPct(),
	}
	if len(tp) == 0 {
		rep.Warn = append(rep.Warn, "закрытых сделок нет — раздел «как торговались» отсутствует")
		return rep
	}
	sort.Slice(tp, func(i, j int) bool { return tp[i].Day < tp[j].Day })
	rep.From, rep.To = tp[0].Day, tp[len(tp)-1].Day
	byStrat := map[string][]TradePoint{}
	var order []string
	for _, p := range tp {
		if _, ok := byStrat[p.Strat]; !ok {
			order = append(order, p.Strat)
		}
		byStrat[p.Strat] = append(byStrat[p.Strat], p)
	}
	sort.Strings(order)
	for _, s := range order {
		gross := make([]float64, 0, len(byStrat[s]))
		net := make([]float64, 0, len(byStrat[s]))
		for _, p := range byStrat[s] {
			gross = append(gross, p.GrossPct)
			net = append(net, p.NetPct)
		}
		rep.Rows = append(rep.Rows, StratRow{
			Strat: s, Horizon: "реализовано",
			Stat:     statOf(net),
			CostAggr: costs.AggressiveRoundTripPct(), CostPass: costs.PassiveEntryRoundTripPct(),
			NetAggr: mean(gross), NetPass: mean(net),
			Verdict: "",
		})
	}
	return rep
}

// RenderMarkdown — человекочитаемый EDGE.md.
func RenderMarkdown(rep *Report) string {
	var b strings.Builder
	fmt.Fprintln(&b, "# EDGE.md — диагностика эджа сигнального слоя")
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "Сгенерирован: %s · окно данных: %s … %s · сигналов %d · сделок %d\n",
		rep.GeneratedAt, rep.From, rep.To, rep.Signals, rep.Trades)
	fmt.Fprintf(&b, "Издержки (модель execution.Default): агрессивный круг **%.2f%%**, пассивный вход (полспреда) **%.2f%%**\n",
		rep.CostAggr, rep.CostPass)
	fmt.Fprintf(&b, "Пороги вердикта: < %.2f%% — мёртв; %.2f–%.2f%% — на грани; > %.2f%% — живой\n",
		VerdictDead, VerdictDead, VerdictLiving, VerdictLiving)
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "**Общий вердикт: %s**\n", rep.Verdict)
	for _, w := range rep.Warn {
		fmt.Fprintf(&b, "\n> ⚠ %s\n", w)
	}
	if len(rep.Rows) > 0 {
		fmt.Fprintln(&b, "\n## Стратегия × горизонт (точки срабатывания на истории)")
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "| Стратегия | Горизонт | n | Expectancy брутто, % | t | Доля+, % | Издержки агр., % | Нетто агр., % | Нетто пассив., % | Вердикт |")
		fmt.Fprintln(&b, "|---|---|---:|---:|---:|---:|---:|---:|---:|---|")
		for _, r := range rep.Rows {
			fmt.Fprintf(&b, "| %s | %s | %d | %+.3f | %.1f | %.0f | %.2f | %+.3f | %+.3f | %s |\n",
				r.Strat, r.Horizon, r.Stat.N, r.Stat.Mean, r.Stat.T, r.Stat.Pct, r.CostAggr, r.NetAggr, r.NetPass, r.Verdict)
		}
	}
	if len(rep.ByTicker) > 0 {
		fmt.Fprintln(&b, "\n## Разбивка по тикерам (EOD)")
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "| Тикер | n | Expectancy, % | t | Доля+, % |")
		fmt.Fprintln(&b, "|---|---:|---:|---:|---:|")
		for _, x := range rep.ByTicker {
			fmt.Fprintf(&b, "| %s | %d | %+.3f | %.1f | %.0f |\n", x.Key, x.N, x.Mean, x.T, x.Pct)
		}
	}
	if len(rep.ByHour) > 0 {
		fmt.Fprintln(&b, "\n## Разбивка по часам входа (EOD)")
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "| Час | n | Expectancy, % | t | Доля+, % |")
		fmt.Fprintln(&b, "|---|---:|---:|---:|---:|")
		for _, x := range rep.ByHour {
			fmt.Fprintf(&b, "| %s | %d | %+.3f | %.1f | %.0f |\n", x.Key, x.N, x.Mean, x.T, x.Pct)
		}
	}
	if len(rep.ByCell) > 0 {
		fmt.Fprintln(&b, "\n## Разбивка по ячейкам контекста (EOD)")
		fmt.Fprintln(&b)
		fmt.Fprintln(&b, "| Ячейка | n | Expectancy, % | t | Доля+, % |")
		fmt.Fprintln(&b, "|---|---:|---:|---:|---:|")
		for _, x := range rep.ByCell {
			fmt.Fprintf(&b, "| %s | %d | %+.3f | %.1f | %.0f |\n", x.Key, x.N, x.Mean, x.T, x.Pct)
		}
	}
	if rep.Exec != nil && rep.Exec.Total.N > 0 {
		b.WriteString(RenderExec(rep.Exec))
	}
	if len(rep.Gates) > 0 {
		SortGates(rep.Gates)
		b.WriteString(RenderGates(rep.Gates))
	}
	fmt.Fprintln(&b, "\nМетодология: пороги входа НЕ применяются (сигналы «как есть»), форварды против закрытия горизонта,")
	fmt.Fprintln(&b, "SELL инвертирован; издержки — модель internal/execution; вердикты по брутто-эджу (ТЗ фазы 1).")
	fmt.Fprintln(&b, "Если данных недостаточно для вердикта — пишется «недостаточно данных», без интерпретаций.")
	return b.String()
}

// Save — EDGE.md + edge-report.json.
func Save(dir string, rep *Report, md string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "EDGE.md"), []byte(md), 0o644); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rep, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "edge-report.json"), b, 0o644)
}
