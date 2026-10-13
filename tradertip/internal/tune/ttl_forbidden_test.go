package tune

// Тест ежедневной переоценки запрета ячейки (разбор 12–13.10.2026).

import (
	"testing"
	"time"
)

// TestTuneForbiddenCellRelaxesDaily — полный запрет ячейки переоценивается
// ежедневно (RelaxForbiddenAfterDays=1), а не раз в неделю: запрет, «простоявший»
// два дня без ужесточения, снимается; оставшиеся ступени гейтов продолжают работать.
func TestTuneForbiddenCellRelaxesDaily(t *testing.T) {
	lowEvidence(t, MinCellN)
	p := newTestProvider(t, ModeApply)
	past := time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
	cell := (&Cell{Hour: 11, Regime: "волатильность", Liquidity: "высокая >1M", Vol: "средняя 1-3%"}).String()
	p.tbl.Cells[cell] = &CellState{Forbidden: true, N: 50, Wins: 40, LastChange: past, LastTighten: past, SinceChange: 10}
	ctx := EntryCtx{Hour: 11, Regime: "волатильность", Turnover: 2000000, Vol: 2.0}
	p.Observe(ctx, Outcome{TradeID: "t", PnL: -10, Win: false}, time.Now())
	st := p.tbl.Cells[cell]
	if st.Forbidden {
		t.Fatalf("запрет ячейки должен сниматься по TTL %d дн. (13.10.2026: ячейка «час 11, волатильность» была запрещена после стопов 12.10, а 13.10 в ней прошли лучшие сделки)", RelaxForbiddenAfterDays)
	}
	if th := p.Active(ctx); th.Forbidden {
		t.Fatal("после снятия запрета Active не должен быть запрещён")
	}
}

// TestPurgeStaleCleansProfitableOnly — чистка снимает запрет с осей/ячеек,
// чья живая статистика прибыльна (и с пустых ячеек очищенного часа), и
// НЕ трогает убыточные/малообъёмные правила.
func TestPurgeStaleCleansProfitableOnly(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	profit := &CellState{Forbidden: true, N: 13, Wins: 9, PnL: 2046}
	fewButGood := &CellState{Forbidden: true, N: 5, Wins: 4, PnL: 324}
	loss := &CellState{Forbidden: true, N: 20, Wins: 5, PnL: -3000}
	emptyOfClearedHour := &CellState{Forbidden: true, N: 0}
	emptyOfKeptHour := &CellState{Forbidden: true, N: 0}
	p.tbl.Axes["час 11"] = profit
	p.tbl.Axes["ликв высокая >1M"] = fewButGood
	// sanity ключа ячейки: часы парсятся как «NNч»

	p.tbl.Axes["час 17"] = loss
	p.tbl.Cells["11ч|боковик|мёртвая <30k|низкая <1%"] = emptyOfClearedHour
	p.tbl.Cells["17ч|боковик|мёртвая <30k|низкая <1%"] = emptyOfKeptHour

	n := p.PurgeStale(time.Now())
	if n != 3 {
		t.Fatalf("ожидали 3 очищенных правила (две прибыльные оси + пустая ячейка 11ч), получили %d", n)
	}
	if p.tbl.Axes["ликв высокая >1M"].Forbidden {
		t.Fatal("ось N=5 WR 80% (+324₽) должна очищаться (для снятия запрета хватает меньшей выборки, бандит вернёт запрет при деградации)")
	}
	if p.tbl.Axes["час 11"].Forbidden || p.tbl.Axes["час 11"].MinScoreSteps != 0 {
		t.Fatal("прибыльная ось должна быть очищена")
	}
	if !p.tbl.Axes["час 17"].Forbidden {
		t.Fatal("убыточная ось должна остаться под запретом")
	}
	if p.tbl.Cells["11ч|боковик|мёртвая <30k|низкая <1%"].Forbidden {
		t.Fatal("пустая ячейка очищенного часа должна быть разблокирована")
	}
	if !p.tbl.Cells["17ч|боковик|мёртвая <30k|низкая <1%"].Forbidden {
		t.Fatal("пустая ячейка НЕочищенного часа остаётся под запретом")
	}
	// Статистика сохранена (чистка не обнуляет N/wins/PnL).
	if p.tbl.Axes["час 11"].N != 13 || p.tbl.Axes["час 11"].PnL != 2046 {
		t.Fatal("живая статистика должна сохраниться после чистки")
	}
	// Откат возможен: снапшот сделан до первой мутации.
	if len(p.tbl.Versions) == 0 {
		t.Fatal("снапшот для отката должен быть создан перед мутацией")
	}
}

// TestPurgeStaleSkipsFreshTighten — свежее (< суток) ужесточение чистка при
// старте НЕ трогает, даже если кумулятивная статистика ячейки положительная:
// бандит только что отреагировал на свежую серию, пусть докажет её дальше.
func TestPurgeStaleSkipsFreshTighten(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	fresh := &CellState{Forbidden: true, N: 10, Wins: 9, PnL: 500,
		LastTighten: time.Now().Add(-2 * time.Hour).Format(time.RFC3339)}
	stale := &CellState{Forbidden: true, N: 10, Wins: 9, PnL: 500,
		LastTighten: time.Now().Add(-72 * time.Hour).Format(time.RFC3339)}
	p.tbl.Axes["час 10"] = fresh
	p.tbl.Axes["час 12"] = stale
	if n := p.PurgeStale(time.Now()); n != 1 {
		t.Fatalf("очищено %d, ожидали 1 (только устаревшая ось)", n)
	}
	if !p.tbl.Axes["час 10"].Forbidden {
		t.Fatal("свежее ужесточение должно пережить чистку при старте")
	}
	if p.tbl.Axes["час 12"].Forbidden {
		t.Fatal("устаревшее ужесточение должно быть снято")
	}
}
