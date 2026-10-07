package backtest

// Тесты майнинга ячеек (internal/backtest/mining.go): детерминированные
// синтетические кандидаты — ячейка с заложенным положительным форвардом должна
// находиться и проходить walk-forward, убыточная — попадать в запреты,
// ансамбль «только разрешённые» — улучшать ожидание против «торговали всё».

import (
	"fmt"
	"testing"
)

func minePts(t *testing.T, n int, days []string, hour, rvolBucket int, fwd float64) []DiagPoint {
	t.Helper()
	var pts []DiagPoint
	for i := 0; i < n; i++ {
		day := days[i%len(days)]
		p := DiagPoint{
			Ticker: "SBER",
			Day:    day,
			Min:    hour * 60,
			RVOL:   0.8,
			Vol:    0.015,
			TurnPm: 500000,
			Brdth:  0.5,
			// Вариативность: реальный форвард не константа (иначе t-статистика вырождена).
			Fwd: fwd + float64(i%5-2)*0.02,
		}
		if rvolBucket == 3 {
			p.RVOL = 1.8
		}
		pts = append(pts, p)
	}
	return pts
}

func TestMineCellsFindsStablePositiveCell(t *testing.T) {
	days := make([]string, 30)
	for i := range days {
		days[i] = fmt.Sprintf("2026-09-%02d", i+1)
	}
	// 40 прибыльных кандидатов в 10:00 при RVOL ≥1.5 и 200 шумовых с нулевым форвардом.
	var pts []DiagPoint
	pts = append(pts, minePts(t, 40, days, 10, 3, 0.30)...)
	pts = append(pts, minePts(t, 200, days, 12, 1, 0.00)...)
	rep := MineCells(pts, 30, 1.0, 0.3)
	if rep == nil || len(rep.Positive) == 0 {
		t.Fatalf("прибыльная ячейка не найдена: %+v", rep)
	}
	found := false
	for _, c := range rep.Positive {
		if c.Dim == "час" && c.Bucket == "10" {
			found = true
			if c.Expect <= 0 || !c.Stable || c.N != 40 {
				t.Fatalf("ячейка «час 10» неверна: %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("ячейка «час 10» отсутствует в положительных: %+v", rep.Positive)
	}
	// Ансамбль: разрешённые ячейки не должны ухудшать ожидание против «торговали всё».
	if rep.Ensemble.AllowedN == 0 || rep.Ensemble.AllowedExpect < rep.RawExpect-1e-9 {
		t.Fatalf("ансамбль хуже глобального: allowed %+v raw %.3f", rep.Ensemble, rep.RawExpect)
	}
	// Точный контрфакт: разрешение ТОЛЬКО 2D-ячейки «час 10 × rvol ≥1.5» покрывает
	// ровно 40 прибыльных кандидатов и поднимает ожидание до их уровня.
	dimOf := map[string]mineDim{}
	for _, d := range mineDims {
		dimOf[d.dim] = d
	}
	en := mineEnsemble(pts, []MineCell{{Dim: "час", Bucket: "10", Dim2: "rvol", Bucket2: "≥1.5"}}, dimOf)
	if en.AllowedN != 40 {
		t.Fatalf("2D-правило должно покрыть ровно 40 кандидатов, покрыло %d: %+v", en.AllowedN, en)
	}
	if en.AllowedExpect < 0.29 {
		t.Fatalf("ожидание разрешённых %.3f < заложенного 0.30", en.AllowedExpect)
	}
}

func TestMineCellsNegativeRulesAndMins(t *testing.T) {
	days := make([]string, 24)
	for i := range days {
		days[i] = fmt.Sprintf("2026-10-%02d", i+1)
	}
	// 60 кандидатов в 15:00 с устойчиво отрицательным форвардом.
	var pts []DiagPoint
	pts = append(pts, minePts(t, 60, days, 15, 1, -0.40)...)
	pts = append(pts, minePts(t, 30, days, 16, 1, 0.50)...)
	rep := MineCells(pts, 25, 1.0, 0.3)
	if len(rep.Negative) == 0 {
		t.Fatalf("убыточная ячейка не попала в запреты: %+v", rep.Negative)
	}
	ok := false
	for _, c := range rep.Negative {
		if c.Dim == "час" && c.Bucket == "15" && c.Expect < 0 {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("в запретах нет ячейки «час 15»: %+v", rep.Negative)
	}
	// Малая выборка не проходит nMin: ячеек «час 16» (30 ≥ 25 — проходит) нет в
	// positive только если не стабильно; здесь 0.50 стабильно — должно быть.
	if len(rep.Positive) == 0 {
		t.Fatalf("стабильная прибыльная ячейка потеряна: %+v", rep.Positive)
	}
	// Жёсткий nMin отсекает всё.
	rep2 := MineCells(pts, 100, 1.0, 0.3)
	if len(rep2.Cells) != 0 || len(rep2.Warn) == 0 {
		t.Fatalf("nMin=100 должен отсечь все ячейки и дать предупреждение: %+v", rep2)
	}
}

func TestMineCellsNoEdgeWarns(t *testing.T) {
	days := []string{"2026-10-01", "2026-10-02", "2026-10-05", "2026-10-06"}
	// Все кандидаты с нулевым форвардом — положительных ячеек быть не должно.
	var pts []DiagPoint
	pts = append(pts, minePts(t, 50, days, 11, 1, 0)...)
	rep := MineCells(pts, 20, 1.0, 0.3)
	if len(rep.Positive) != 0 {
		t.Fatalf("нулевые форварды не должны давать прибыльных ячеек: %+v", rep.Positive)
	}
	if len(rep.Warn) == 0 {
		t.Fatal("нет предупреждения об отсутствии края")
	}
}
