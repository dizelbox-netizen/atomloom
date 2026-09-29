package main

import (
	"testing"

	"tradertip/internal/trades"
)

// TestKellySizingFactor — дробный Келли: при очевидном положительном эдже (много
// выигрышей по +2R против изредка −1R) кап не режет либо режет слабо (≤1); при
// отрицательном эдже фактор уходит на пол; при малой выборке — 1 (не вмешиваемся).
func TestKellySizingFactor(t *testing.T) {
	mk := func(rs []float64) []trades.Trade {
		out := make([]trades.Trade, len(rs))
		for i, r := range rs {
			out[i] = trades.Trade{RMultiple: r}
		}
		return out
	}
	// Положительный эдж: 60× +2R, 40× −1R. p=0.6, b=2 → f* = 0.6 − 0.4/2 = 0.4.
	// 0.25×0.4 = 0.1 при PerTradeRisk=0.01 → фактор 1 (0.1/0.01 >> 1, clamp).
	var pos []float64
	for i := 0; i < 60; i++ {
		pos = append(pos, 2)
	}
	for i := 0; i < 40; i++ {
		pos = append(pos, -1)
	}
	if f := kellySizingFactor(mk(pos), 0.01); f > 1 || f <= 0 {
		t.Fatalf("положительный эдж: f=%.3f, ожидали в (0,1]", f)
	}
	// Отрицательный эдж: 40× +1R, 60× −1R → f*<0 → floor.
	var neg []float64
	for i := 0; i < 40; i++ {
		neg = append(neg, 1)
	}
	for i := 0; i < 60; i++ {
		neg = append(neg, -1)
	}
	if f := kellySizingFactor(mk(neg), 0.01); f != 0.2 {
		t.Fatalf("отрицательный эдж: f=%.3f, ожидали floor 0.2", f)
	}
	// Слишком мало сделок — не вмешиваемся (1).
	if f := kellySizingFactor(mk([]float64{1, 1, 1, -1}), 0.01); f != 1 {
		t.Fatalf("малая выборка: f=%.3f, ожидали 1", f)
	}
	// Ноль подходящих сделок (нет R) — не вмешиваемся.
	if f := kellySizingFactor(nil, 0.01); f != 1 {
		t.Fatalf("нет сделок: f=%.3f, ожидали 1", f)
	}
}
