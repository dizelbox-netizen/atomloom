package proactive

import (
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/trades"
)

// mskBars — минутки одного дня с 10:00 МСК, close идёт по заданной кривой
// (доли от входа), объёмы заданы отдельным слайсом.
func mskBars(day string, closes []float64, vols []float64) []aistrat.Bar {
	t0, _ := time.Parse("2006-01-02T15:04:05Z07:00", day+"T10:00:00+03:00")
	out := make([]aistrat.Bar, len(closes))
	for i, c := range closes {
		b := aistrat.Bar{Time: t0.Add(time.Duration(i) * time.Minute), Open: c, Close: c, High: c, Low: c}
		if i < len(vols) {
			b.Volume = vols[i]
		} else {
			b.Volume = 100
		}
		out[i] = b
	}
	return out
}

// TestMineBranchesGivebackAndRunner — синтетика по 36 торговым дням: сделки-
// «откаты» (пик +2.4%, спад к +0.4% и выход) должны подтвердить правило «отдача
// прибыли», сделки-«линейки» (чистый рост к +3% и выход) — правило «держать
// линейку»; N ≥ 30 и знак на всех трёх walk-forward окнах.
func TestMineBranchesGivebackAndRunner(t *testing.T) {
	bars := map[string][]aistrat.Bar{}
	var ts []trades.Trade
	for d := 0; d < 36; d++ {
		day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d).Format("2006-01-02")
		// Сделка-откат: рост 100→102.4 за 24 мин, затем спад к 100.4, выход.
		c1 := make([]float64, 45)
		for i := range c1 {
			switch {
			case i <= 24:
				c1[i] = 100 + 0.1*float64(i)
			default:
				c1[i] = 102.4 - 0.1*float64(i-24)
			}
		}
		// Сделка-линейка: ровный рост до +3%, выход в конце.
		c2 := make([]float64, 45)
		for i := range c2 {
			c2[i] = 100 + 0.07*float64(i)
		}
		bars["TEST1"] = append(bars["TEST1"], mskBars(day, c1, nil)...)
		bars["TEST2"] = append(bars["TEST2"], mskBars(day, c2, nil)...)
		ts = append(ts, trades.Trade{Ticker: "TEST1", Qty: 10, EntryPrice: 100, ExitPrice: 100.4,
			EntryTime: day + "T10:00:00+03:00", ExitTime: day + "T10:45:00+03:00"})
		ts = append(ts, trades.Trade{Ticker: "TEST2", Qty: 10, EntryPrice: 100, ExitPrice: 103.1,
			EntryTime: day + "T10:00:00+03:00", ExitTime: day + "T10:45:00+03:00"})
	}
	rep, text := MineBranches(60, ts, bars)
	if rep.Trades != 72 {
		t.Fatalf("ожидались 72 сделки, получено %d (пропущено %d)", rep.Trades, rep.Skipped)
	}
	var gb, runner *BranchRule
	for i := range rep.Rules {
		switch rep.Rules[i].ID {
		case "profit-giveback-04":
			gb = &rep.Rules[i]
		case "hold-runner":
			runner = &rep.Rules[i]
		}
	}
	if gb == nil || runner == nil {
		t.Fatalf("правила не найдены: %+v", rep.Rules)
	}
	// Отдача прибыли: выход в точке срабатывания дороже фактического выхода
	// (цены на спаде ниже пика) → diff > 0, правило выхода подтверждается.
	if gb.N == 0 || gb.AvgDiff <= 0 {
		t.Fatalf("profit-giveback-04: ожидалась положительная разница, получено N=%d avg=%.3f", gb.N, gb.AvgDiff)
	}
	if gb.Verdict != "подтверждено — кандидат в движок" {
		t.Fatalf("profit-giveback-04: неожиданный вердикт %q (N=%d)", gb.Verdict, gb.N)
	}
	// Линейка: фактический выход — конец роста, поэтому любой более ранний
	// выход дешевле (diff < 0) — держание лучше, правило «держать» подтверждено.
	if runner.N == 0 || runner.AvgDiff >= 0 {
		t.Fatalf("hold-runner: ожидалась отрицательная разница, получено N=%d avg=%.3f", runner.N, runner.AvgDiff)
	}
	if !strings.Contains(text, "Ведение по ветвям") || !strings.Contains(text, "Состояния позиции") {
		t.Fatalf("текстовый отчёт неполный:\n%s", text)
	}
}

// TestMineBranchesShort — шорт: зеркальная семантика (профит при падении).
func TestMineBranchesShort(t *testing.T) {
	day := "2026-10-13"
	// Шорт от 100: цена падает до ~96.9 (профит +3%), фактический выход 96.8.
	c := make([]float64, 40)
	for i := range c {
		c[i] = 100 - 0.08*float64(i)
	}
	bars := map[string][]aistrat.Bar{"SHORT": mskBars(day, c, nil)}
	tr := trades.Trade{Ticker: "SHORT", Qty: 10, EntryPrice: 100, ExitPrice: 96.8,
		IsShort: true, EntryTime: day + "T10:00:00+03:00", ExitTime: day + "T10:40:00+03:00"}
	rep, _ := MineBranches(30, []trades.Trade{tr}, bars)
	if rep.Trades != 1 {
		t.Fatalf("сделка не обработана: %+v", rep)
	}
	var runner *BranchRule
	for i := range rep.Rules {
		if rep.Rules[i].ID == "hold-runner" {
			runner = &rep.Rules[i]
		}
	}
	if runner == nil || runner.N == 0 {
		t.Fatalf("hold-runner для шорта не сработал: %+v", rep.Rules)
	}
	if runner.AvgDiff >= 0 {
		t.Fatalf("hold-runner шорт: ожидался минус (держание лучше фактического выхода), получено %.3f", runner.AvgDiff)
	}
}

// TestMineBranchesSkipsNoBars — сделки без минуток считаются пропущенными.
func TestMineBranchesSkipsNoBars(t *testing.T) {
	day := "2026-10-13"
	tr := trades.Trade{Ticker: "NOPE", Qty: 1, EntryPrice: 10, ExitPrice: 10.1,
		EntryTime: day + "T10:00:00+03:00", ExitTime: day + "T10:10:00+03:00"}
	rep, _ := MineBranches(5, []trades.Trade{tr}, nil)
	if rep.Trades != 0 || rep.Skipped != 1 {
		t.Fatalf("ожидались 0 сделок и 1 пропуск, получено %d/%d", rep.Trades, rep.Skipped)
	}
}
