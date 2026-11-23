package tune

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func tableTrade(day int, hour int, pnl float64, score float64, mutate func(*trades.Trade)) trades.Trade {
	// Сделка с входом в день 2026-09-(day), час МСК; выход в тот же день +1ч.
	at := time.Date(2026, 9, day, hour, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	tr := trades.Trade{
		ID: "t", Ticker: "SBER", EntryPrice: 100,
		EntryTime: at.Format(time.RFC3339),
		ExitTime:  at.Add(time.Hour).Format(time.RFC3339),
		PnL:       pnl, ContextSource: "snapshot",
		Regime: "боковик", EntryTurnover: 20000, Vol: 0.8,
		Score: score, EntryRvol: 1.0,
	}
	if mutate != nil {
		mutate(&tr)
	}
	if tr.ContextSource == "snapshot" {
		tr = syntheticTuneDecision(tr)
	}
	return tr
}

// TestBuildTableRules — правила ям и ужесточений по порогам DefaultBootstrap.

func TestBuildTableRules(t *testing.T) {
	var hist []trades.Trade
	// Яма: час 13, 20 сделок с WR 0.15 и глубоким минусом → запрет.
	for i := 0; i < 20; i++ {
		hist = append(hist, tableTrade(1+i/10, 13, -300, 0.9, nil))
		if i < 3 {
			hist = append(hist, tableTrade(1+i/10, 13, 100, 0.9, nil))
		}
	}
	// Слабая группа: час 15, WR 0.35, PF < 1 → ужесточение.
	for i := 0; i < 15; i++ {
		hist = append(hist, tableTrade(5+i/8, 15, -100, 0.9, nil))
		if i < 8 {
			hist = append(hist, tableTrade(5+i/8, 15, 60, 0.9, nil))
		}
	}
	// Нормальная группа: час 12 → правила нет.
	for i := 0; i < 25; i++ {
		hist = append(hist, tableTrade(8+i/13, 12, 50, 0.9, nil))
	}
	// Мало данных: час 16 (3 сделки) → правило не появляется.
	hist = append(hist, tableTrade(20, 16, -100, 0.9, nil), tableTrade(20, 16, -100, 0.9, nil), tableTrade(20, 16, -100, 0.9, nil))

	tbl := BuildTable(completeSyntheticHistory(hist), DefaultBootstrap)
	if p, ok := tbl.Axes["час 13"]; !ok || !p.Forbidden {
		t.Fatalf("час 13 должен быть под запретом, got %+v ok=%v", p, ok)
	}
	if p, ok := tbl.Axes["час 15"]; !ok || p.Forbidden || p.MinScoreAdd <= 0 {
		t.Fatalf("час 15 должен быть ужесточён, got %+v ok=%v", p, ok)
	}
	if _, ok := tbl.Axes["час 12"]; ok {
		t.Fatal("час 12 в норме — правила быть не должно")
	}
	if _, ok := tbl.Axes["час 16"]; ok {
		t.Fatal("при N<MinCellN правило не строится")
	}
}

// TestTableAllowHierarchy — иерархия правил: точная ячейка приоритетнее оси;
// Allow пропускает сделки без контекста и с незаписанными признаками.

func TestTableAllowHierarchy(t *testing.T) {
	tbl := &Table{
		Axes: map[string]CellPolicy{
			"час 13": {Forbidden: true},
		},
		Cells: map[string]CellPolicy{
			"13ч|боковик|мёртвая <30k|низкая <1%": {MinScoreAdd: 0.15},
		},
	}
	// Иерархия: точная ячейка выбирается приоритетнее оси часа (частное сильнее
	// общего), даже если ось часа запрещает вход целиком.
	tr := tableTrade(3, 13, -100, 0.85, nil)
	if _, key, _ := tbl.policyFor(tr); key != "13ч|боковик|мёртвая <30k|низкая <1%" {
		t.Fatalf("иерархия должна выбрать точную ячейку, got %q", key)
	}
	// Ужесточение ячейки: композит 0.85 < 0.75+0.15 — не проходит; 0.95 — проходит.
	if tbl.Allow(tr) {
		t.Fatal("композит ниже порога ужесточённой ячейки должен блокироваться")
	}
	if !tbl.Allow(tableTrade(3, 13, -100, 0.95, nil)) {
		t.Fatal("композит выше порога ячейки должен проходить")
	}
	// Нет точной ячейки → действует запрет часа.
	tr2 := tableTrade(3, 13, -100, 0.9, func(tr *trades.Trade) { tr.EntryTurnover = 500000 })
	if tbl.Allow(tr2) {
		t.Fatal("запрет часовой оси должен блокировать вход без точной ячейки")
	}
	// Сделка без контекста не блокируется (нет основания).
	nc := tableTrade(3, 13, -100, 0.9, func(tr *trades.Trade) { tr.ContextSource = "" })
	if !tbl.Allow(nc) {
		t.Fatal("сделка без контекста не должна блокироваться таблицей")
	}
	// Признаки не записаны (Score=0, RVOL=0) — ужесточение их не заваливает.
	tbl2 := &Table{Axes: map[string]CellPolicy{"час 13": {MinScoreAdd: 0.15, RVOLAdd: 0.2}}}
	tr3 := tableTrade(3, 13, -100, 0, func(tr *trades.Trade) { tr.EntryRvol = 0 })
	if !tbl2.Allow(tr3) {
		t.Fatal("нулевые признаки (нет данных) не должны заваливать ужесточение")
	}
}

// TestReplayNoLookAhead — реплей без подглядывания: в первый день таблица
// пуста (ничего не заблокировано), правило дня D не учитывает сделки,
// закрытые после начала D.

func TestReplayNoLookAhead(t *testing.T) {
	// День 1: 20 убыточных сделок в час 13 (закрыты в день 1) → яма; 10 прибыльных
	// в час 12 — контроль, чтобы PF имел куда расти.
	// День 2: та же структура — адаптер (видит день 1) должен заблокировать
	// убыточный час 13 и пропустить час 12; если бы подглядывал, блокировка
	// была бы и в день 1.
	var all []trades.Trade
	for d := 1; d <= 2; d++ {
		for i := 0; i < 20; i++ {
			all = append(all, tableTrade(d, 13, -100, 0.9, func(tr *trades.Trade) { tr.ID = "d" }))
		}
		for i := 0; i < 10; i++ {
			// Победители в других кластерах ликвидности/режима/волы, чтобы на
			// них не распространялись ужесточения осей, построенные на яме часа 13.
			all = append(all, tableTrade(d, 12, 100, 0.9, func(tr *trades.Trade) {
				tr.ID = "w"
				tr.EntryTurnover = 500000
				tr.Regime = "тренд"
				tr.Vol = 1.5
			}))
		}
	}
	res := Replay(completeSyntheticHistory(all), 1, DefaultBootstrap)
	if res.Blocked != 20 {
		t.Fatalf("адаптер должен заблокировать 20 убыточных входов дня 2, заблокировано %d", res.Blocked)
	}
	if res.Adapt.N != len(all)-20 {
		t.Fatalf("адаптированный набор = все минус заблокированные, got %d", res.Adapt.N)
	}
	if res.Base.PnL >= res.Adapt.PnL {
		t.Fatalf("блокировка убыточной серии должна улучшать P/L: base %+.0f adapt %+.0f", res.Base.PnL, res.Adapt.PnL)
	}
	// Comparison improves, but this method cannot authorize a release.
	if !res.ComparisonPassed || res.CanApply {
		t.Fatalf("ожидали положительную диагностику без допуска, got: %s", res.Verdict)
	}
}

// TestReplayVerdictObserve — если адаптер режет слишком много сделок
// (катастрофическое падение числа сделок) — вердикт «наблюдение».

func TestReplayVerdictObserve(t *testing.T) {
	// Всё время одна и та же яма-ячейка: адаптер блокирует почти всё
	// (остаются сделки без контекста) → <50% сделок → observe.
	var all []trades.Trade
	for d := 1; d <= 6; d++ {
		for i := 0; i < 20; i++ {
			tr := tableTrade(d, 13, -100, 0.9, func(tr *trades.Trade) { tr.ID = "x" })
			tr.EntryTime = time.Date(2026, 9, d, 13, 0, 0, 0, time.FixedZone("MSK", 3*3600)).Format(time.RFC3339)
			tr.ExitTime = tr.EntryTime
			all = append(all, tr)
		}
	}
	res := Replay(completeSyntheticHistory(all), 2, DefaultBootstrap)
	if res.CanApply {
		t.Fatalf("катастрофическое сокращение сделок не должно давать «применим»: %s", res.Verdict)
	}
	if !strings.Contains(res.Verdict, "НАБЛЮДЕНИИ") {
		t.Fatalf("вердикт должен быть «остаётся в наблюдении»: %s", res.Verdict)
	}
}

// TestPrintReplaySections — отчёт реплея печатает метрики, фолды, часы, вердикт.

func TestPrintReplaySections(t *testing.T) {
	var all []trades.Trade
	for i := 0; i < 20; i++ {
		all = append(all, tableTrade(1, 13, -100, 0.9, func(tr *trades.Trade) { tr.ID = "d1" }))
	}
	for i := 0; i < 20; i++ {
		all = append(all, tableTrade(2, 13, -100, 0.9, func(tr *trades.Trade) { tr.ID = "d2" }))
	}
	res := Replay(completeSyntheticHistory(all), 2, DefaultBootstrap)
	var buf bytes.Buffer
	PrintReplay(res, &buf)
	s := buf.String()
	for _, want := range []string{"РЕПЛЕЙ АДАПТЕРА", "Замороженный", "фолд", "по часам", "ВЕРДИКТ"} {
		if !strings.Contains(s, want) {
			t.Fatalf("в отчёте нет %q:\n%s", want, s)
		}
	}
}

// TestMetricsMath — PF и просадка на ручной кривой.

func TestMetricsMath(t *testing.T) {
	// +100, -50, +30, -200: PnL=-120; winSum=130, lossSum=250 → PF=0.52;
	// кривая: 100, 50, 80, -120 → пик 100, дно -120 → DD=220.
	m := computeMetrics([]trades.Trade{
		{PnL: 100, ExitTime: "2026-09-01T10:00:00Z", EntryTime: "2026-09-01T09:00:00Z"},
		{PnL: -50, ExitTime: "2026-09-01T11:00:00Z", EntryTime: "2026-09-01T10:00:00Z"},
		{PnL: 30, ExitTime: "2026-09-01T12:00:00Z", EntryTime: "2026-09-01T11:00:00Z"},
		{PnL: -200, ExitTime: "2026-09-02T12:00:00Z", EntryTime: "2026-09-02T11:00:00Z"},
	})
	if m.PnL != -120 || m.PF < 0.519 || m.PF > 0.521 || m.MaxDD < 219.9 || m.MaxDD > 220.1 {
		t.Fatalf("метрики неверны: %+v", m)
	}
	if m.Sharpe == 0 {
		t.Fatal("Sharpe при двух днях с разными P/L должен быть ненулевым")
	}
}
