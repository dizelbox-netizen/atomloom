package proactive

import (
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/execution"
)

// mkCand — кандидат в журнале.
func mkCand(ticker, ts string, dir, reason string, price float64) Candidate {
	return Candidate{TS: ts, Ticker: ticker, Dir: dir, Reason: reason, Price: price, Rvol: 1.2}
}

// TestAuditFiltersEmpty — пустой журнал: отчёт честно пустой (данные не
// выдумываются), текст поясняет, что журнал наполняется движком.
func TestAuditFiltersEmpty(t *testing.T) {
	rep, text := AuditFilters(30, nil, nil)
	if rep.N != 0 || len(rep.Filter) != 0 {
		t.Fatalf("пустой журнал должен давать пустой отчёт: %+v", rep)
	}
	if !strings.Contains(text, "Журнал пуст") && !strings.Contains(text, "Кандидатов с контрфактикой: 0") {
		t.Fatalf("текст не поясняет пустоту: %s", text)
	}
}

// TestCounterfactualEntry — контрфактика входа: рост после входа → тейк 2R
// (профит), обвал — стоп; шорт зеркален.
func TestCounterfactualEntry(t *testing.T) {
	day := "2026-09-01"
	// Вход 100, ATR мал (бары в узком диапазоне 0.02) → стоп 100×(1−0.005)=99.5
	// (min-stop-pct), тейк 99.0. Кривая: полчаса флэта, потом рост до 99.6.
	prices := make([]float64, 90)
	for i := range prices {
		switch {
		case i < 30:
			prices[i] = 100
		default:
			prices[i] = 100 + 0.008*float64(i-29) // к бару 90: ~100.5
		}
	}
	db := mkDayBars(day, prices, nil)
	pnl := counterfactualEntry(db, 0, false, defaultCM())
	if pnl <= 0 {
		t.Fatalf("рост до тейка: ожидался плюс, получено %.1f", pnl)
	}
	// Обвал: через час цена 98 → стоп сработал → убыток ≈ −R − издержки.
	p2 := make([]float64, 90)
	for i := range p2 {
		switch {
		case i < 30:
			p2[i] = 100
		default:
			p2[i] = 100 - 0.02*float64(i-29)
		}
	}
	pnl2 := counterfactualEntry(mkDayBars(day, p2, nil), 0, false, defaultCM())
	if pnl2 >= 0 {
		t.Fatalf("обвал до стопа: ожидался минус, получено %.1f", pnl2)
	}
}

// TestAuditFiltersWithCandidates — фильтр, отсекающий прибыльных кандидатов,
// получает чистый минус и вердикт «кандидат на ослабление»; ячейки заполняются.
func TestAuditFiltersFilterRow(t *testing.T) {
	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	bars := map[string][]aistrat.Bar{}
	var cands []Candidate
	for d := 0; d < 40; d++ {
		dd := day.AddDate(0, 0, d).Format("2006-01-02")
		// Восходящая кривая: кандидат с min-score был бы прибыльным входом.
		p := make([]float64, 200)
		for i := range p {
			p[i] = 100 + 0.01*float64(i)
		}
		bars["UP"] = append(bars["UP"], mkDayBars(dd, p, nil)...)
		cands = append(cands, mkCand("UP", dd+"T10:00:00+03:00", "long", "min-score", 100))
		// Нисходящая: кандидат с RVOL был бы убыточным входом (фильтр спас).
		pn := make([]float64, 200)
		for i := range pn {
			pn[i] = 100 - 0.01*float64(i)
		}
		bars["DOWN"] = append(bars["DOWN"], mkDayBars(dd, pn, nil)...)
		cands = append(cands, mkCand("DOWN", dd+"T10:00:00+03:00", "long", "RVOL", 100))
	}
	rep, _ := AuditFilters(60, cands, bars)
	if rep.N != 80 {
		t.Fatalf("ожидались 80 кандидатов, получено %d (skipped %d)", rep.N, rep.Skipped)
	}
	var up, down *FilterRow
	for i := range rep.Filter {
		switch rep.Filter[i].Reason {
		case "min-score":
			up = &rep.Filter[i]
		case "RVOL":
			down = &rep.Filter[i]
		}
	}
	if up == nil || up.Net <= 0 {
		t.Fatalf("min-score на восходящих данных: ожидался чистый минус (режет прибыль): %+v", up)
	}
	if down == nil || down.Net >= 0 {
		t.Fatalf("RVOL на нисходящих данных: ожидался плюс (спасает от убытков): %+v", down)
	}
	if !strings.Contains(up.Verdict, "кандидат на ослабление") {
		t.Fatalf("вердикт min-score: %q", up.Verdict)
	}
}

// TestMineEntryDelay — отложенный вход лучше немедленного на гэпе вверх
// (цена у high20 при тренде против и сухом объёме, потом откат).
func TestMineEntryDelay(t *testing.T) {
	bars := map[string][]aistrat.Bar{}
	var cands []Candidate
	for d := 0; d < 40; d++ {
		dd := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d).Format("2006-01-02")
		// 10:00–10:19 флэт 100 (high20=100), всплеск на баре кандидата 100.3
		// (в пределах 0.3% от high20), откат (немедленный вход выбивает стопом),
		// затем ход вверх (отложенный вход на 20–30 минут входит дешевле и берёт тейк 2R).
		p := make([]float64, 120)
		for i := range p {
			switch {
			case i == 0:
				p[i] = 100
			case i < 20:
				p[i] = 100
			case i == 20:
				p[i] = 100.3
			case i <= 59:
				p[i] = 100.3 - 0.01*float64(i-20) // откат к 99.5
			default:
				p[i] = 99.5 + 0.03*float64(i-59) // ход вверх к ~102
			}
		}
		bars["GAP"] = append(bars["GAP"], mkDayBars(dd, p, nil)...)
		c := mkCand("GAP", dd+"T10:20:00+03:00", "long", "min-score", 100.3)
		c.Rvol = 0.5
		c.HTFDown = true // дневной тренд против — условие 2б
		cands = append(cands, c)
	}
	rep, _ := AuditFilters(60, cands, bars)
	found := false
	for _, r := range rep.Delay {
		if r.Name == "entry_delay_20" || r.Name == "entry_delay_30" || r.Name == "entry_delay_10" {
			if strings.HasPrefix(r.Verdict, "ПРОШЕЛ ГЕЙТ") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("отложенный вход не подтверждён на синтетике: %+v", rep.Delay)
	}
}

// defaultCM — модель издержек для тестов (дефолт раздела 8).
func defaultCM() execution.CostModel { return execution.Default() }
