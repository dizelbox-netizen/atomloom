package edge

// Фаза 4 (07.10.2026): издержки агрессивного входа против пассивной лимитки.
// Модель честная: пассивная заявка МОЖЕТ НЕ ИСПОЛНИТЬСЯ — лимитка BUY на
// полспреда внутри сигнальной цены исполняется, только если следующий бар
// коснулся её (NextLow ≤ лимит; для SELL — NextHigh ≥ лимит). Неисполненные —
// упущенные сделки: их форвард — альтернативная стоимость пассивности.
// Эффект пассивного входа = доля исполнения × (форвард от цены лимита −
// пассивный круг издержек) против «все сделки агрессивно с полным кругом».

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ExecRow — строка разбивки исполнения по стратегии (EOD-горизонт).
type ExecRow struct {
	Strat string `json:"strat"`
	// Агрессивный вход (все сделки исполняются по рынку).
	N        int     `json:"n"`
	FwdGross float64 `json:"fwdGross"` // средний форвард EOD брутто, %
	NetAggr  float64 `json:"netAggr"`  // форвард − полный круг, %
	// Пассивный вход (лимитка на полспреда внутри цены сигнала).
	FillRate  float64 `json:"fillRate"` // доля исполнившихся, %
	Fills     int     `json:"fills"`
	Missed    int     `json:"missed"`    // упущено (не исполнились)
	FwdFilled float64 `json:"fwdFilled"` // форвард ИСПОЛНЕННЫХ от цены лимита, %
	FwdMissed float64 `json:"fwdMissed"` // форвард упущенных (альтернативная стоимость), %
	NetPass   float64 `json:"netPass"`   // ожидание пассивного входа, % (доля исполнения учтена)
	Verdict   string  `json:"verdict"`
}

// ExecReport — сводка по всем стратегиям + итог.
type ExecReport struct {
	Rows     []ExecRow `json:"rows"`
	Total    ExecRow   `json:"total"`
	FillCost float64   `json:"fillCost"` // пассивный круг, %
	AggrCost float64   `json:"aggrCost"` // агрессивный круг, %
	Warn     []string  `json:"warn,omitempty"`
}

// fwdFromLimit — форвард от цены пассивного лимита (вход лучше сигнальной
// цены на полспреда): BUY входит дешевле, SELL продаётся дороже.
func fwdFromLimit(fwdPct, halfSpreadPct float64, dir int) float64 {
	hs := halfSpreadPct / 100
	if dir > 0 {
		return ((1+fwdPct/100)/(1-hs) - 1) * 100
	}
	return (1 - (1-fwdPct/100)/(1+hs)) * 100
}

// limitFilled — исполнилась ли пассивная лимитка следующим баром.
func limitFilled(p Point, halfSpreadPct float64) bool {
	if p.Dir > 0 {
		return p.NextLow <= p.Price*(1-halfSpreadPct/100)
	}
	return p.NextHigh >= p.Price*(1+halfSpreadPct/100)
}

// AnalyzeExec — сравнение входов по точкам (EOD-горизонт).
func AnalyzeExec(pts []Point, costs Costs) *ExecReport {
	rep := &ExecReport{FillCost: costs.PassiveEntryRoundTripPct(), AggrCost: costs.AggressiveRoundTripPct()}
	if costs.SpreadPct <= 0 {
		rep.Warn = append(rep.Warn, "спред нулевой в модели — пассивный вход неотличим от агрессивного")
	}
	byStrat := map[string][]Point{}
	var order []string
	for _, p := range pts {
		if math.IsNaN(p.FwdEOD) || p.Price <= 0 || p.NextLow <= 0 || p.NextHigh <= 0 {
			continue
		}
		if _, ok := byStrat[p.Strat]; !ok {
			order = append(order, p.Strat)
		}
		byStrat[p.Strat] = append(byStrat[p.Strat], p)
	}
	sort.Strings(order)
	rowOf := func(name string, sub []Point) ExecRow {
		// NaN-форварды (недоезженные горизонты) в статистику не идут.
		var clean []Point
		for _, p := range sub {
			if !math.IsNaN(p.FwdEOD) && p.Price > 0 && p.NextLow > 0 && p.NextHigh > 0 {
				clean = append(clean, p)
			}
		}
		sub = clean
		row := ExecRow{Strat: name, N: len(sub)}
		if row.N == 0 {
			return row
		}
		var sumFwd, sumFilled, sumMissed float64
		for _, p := range sub {
			sumFwd += p.FwdEOD
			if limitFilled(p, costs.SpreadPct) {
				row.Fills++
				sumFilled += fwdFromLimit(p.FwdEOD, costs.SpreadPct, p.Dir)
			} else {
				sumMissed += p.FwdEOD
			}
		}
		row.Missed = row.N - row.Fills
		row.FillRate = float64(row.Fills) / float64(row.N) * 100
		row.FwdGross = sumFwd / float64(row.N)
		if row.Fills > 0 {
			row.FwdFilled = sumFilled / float64(row.Fills)
		}
		if row.Missed > 0 {
			row.FwdMissed = sumMissed / float64(row.Missed)
		}
		row.NetAggr = row.FwdGross - costs.AggressiveRoundTripPct()
		// Ожидание пассивного входа: исполнившиеся зарабатывают (форвард от
		// лимита минус пассивный круг), неисполненные — ноль (денег нет в рынке).
		row.NetPass = float64(row.Fills) / float64(row.N) * (row.FwdFilled - costs.PassiveEntryRoundTripPct())
		switch {
		case row.NetPass > row.NetAggr+0.02:
			row.Verdict = "пассивный вход выгоднее"
		case row.NetAggr > row.NetPass+0.02:
			row.Verdict = "агрессивный выгоднее (упущенные сделки дороже экономии)"
		default:
			row.Verdict = "разница в шуме (±0.02%)"
		}
		return row
	}
	for _, s := range order {
		rep.Rows = append(rep.Rows, rowOf(s, byStrat[s]))
	}
	rep.Total = rowOf("ИТОГО", pts)
	return rep
}

// RenderExec — текст для EDGE.md (раздел фазы 4).
func RenderExec(rep *ExecReport) string {
	var b strings.Builder
	fmt.Fprintln(&b, "\n## Исполнение: агрессивный вход против пассивной лимитки (EOD, фаза 4)")
	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "Модель: агрессивный вход платит полный круг %.2f%%; пассивная лимитка (полспреда, круг %.2f%%) исполняется при касании цены следующим баром, иначе сделка упущена (её форвард — альтернативная стоимость).\n",
		rep.AggrCost, rep.FillCost)
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "| Стратегия | n | Fwd брутто, % | Нетто агр., % | Филл, % | Fwd исполненных (от лимита), % | Упущено | Fwd упущенных, % | Нетто пассив., % | Вердикт |")
	fmt.Fprintln(&b, "|---|---:|---:|---:|---:|---:|---:|---:|---:|---|")
	for _, r := range rep.Rows {
		fmt.Fprintf(&b, "| %s | %d | %+.3f | %+.3f | %.0f | %+.3f | %d | %+.3f | %+.3f | %s |\n",
			r.Strat, r.N, r.FwdGross, r.NetAggr, r.FillRate, r.FwdFilled, r.Missed, r.FwdMissed, r.NetPass, r.Verdict)
	}
	if rep.Total.N > 0 {
		r := rep.Total
		fmt.Fprintf(&b, "| **ИТОГО** | %d | %+.3f | %+.3f | %.0f | %+.3f | %d | %+.3f | %+.3f | %s |\n",
			r.N, r.FwdGross, r.NetAggr, r.FillRate, r.FwdFilled, r.Missed, r.FwdMissed, r.NetPass, r.Verdict)
	}
	for _, w := range rep.Warn {
		fmt.Fprintf(&b, "\n> ⚠ %s\n", w)
	}
	return b.String()
}
