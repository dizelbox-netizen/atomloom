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
	// 26.10.2026 (поручение владельца): пустые состояния (N=0) снимаются всегда —
	// запрет без живой статистики нечем подтвердить; здесь это пустая ячейка
	// НЕочищенного часа 17 → 4 правила.
	if n != 4 {
		t.Fatalf("ожидали 4 очищенных правила (две прибыльные оси + обе пустые ячейки N=0), получили %d", n)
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
	if p.tbl.Cells["17ч|боковик|мёртвая <30k|низкая <1%"].Forbidden {
		t.Fatal("пустая (N=0) ячейка НЕочищенного часа тоже снимается: запрет без живой статистики нечем подтвердить (поручение 26.10.2026)")
	}
	if !p.tbl.Axes["час 17"].Forbidden {
		t.Fatal("убыточная ось с живой статистикой (N>0) остаётся защитной")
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

// TestPurgeStaleSkipsFreshEmpty — свежее (< суток) ужесточение ПУСТОГО (N=0)
// состояния чистка тоже не трогает (тот же принцип, что и для состояний со
// статистикой: бандит только что решил — пусть докажет); устаревшее пустое
// снимается (поручение 26.10.2026: запреты без живой статистики — устаревшие).
func TestPurgeStaleSkipsFreshEmpty(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	fresh := &CellState{Forbidden: true, N: 0,
		LastTighten: time.Now().Add(-2 * time.Hour).Format(time.RFC3339)}
	stale := &CellState{Forbidden: true, N: 0}
	p.tbl.Axes["час 16"] = fresh
	p.tbl.Cells["16ч|боковик|средняя 100k-1M|средняя 1-3%"] = stale
	if n := p.PurgeStale(time.Now()); n != 1 {
		t.Fatalf("очищено %d, ожидали 1 (только устаревшая пустая ячейка)", n)
	}
	if !p.tbl.Axes["час 16"].Forbidden {
		t.Fatal("свежий запрет пустого состояния должен пережить чистку")
	}
	if p.tbl.Cells["16ч|боковик|средняя 100k-1M|средняя 1-3%"].Forbidden {
		t.Fatal("устаревший запрет пустой ячейки должен быть снят")
	}
}

// TestTTLSweepRelaxesExpiredForbidden — фоновый sweep снимает запрет, чей TTL
// истёк, БЕЗ привязки к сделкам (19.10.2026: запрещённая ячейка «час 10 ×
// волатильность» резала входы SBER целый день, потому что ослабление по TTL
// жило в maybeAct — на сделках запрещённой ячейки, которых нет). Свежий запрет,
// запрет без даты (bootstrap) не трогаются.
func TestTTLSweepRelaxesExpiredForbidden(t *testing.T) {
	p := newTestProvider(t, ModeApply)
	stale := &CellState{Forbidden: true, N: 50, Wins: 40,
		LastTighten: time.Now().Add(-48 * time.Hour).Format(time.RFC3339)}
	fresh := &CellState{Forbidden: true, N: 50, Wins: 5,
		LastTighten: time.Now().Add(-2 * time.Hour).Format(time.RFC3339)}
	noDate := &CellState{Forbidden: true, N: 50, Wins: 5}
	p.tbl.Cells["10ч|волатильность|высокая >1M|средняя 1-3%"] = stale
	p.tbl.Axes["час 10"] = fresh
	p.tbl.Axes["режим волатильность"] = noDate

	p.relaxExpiredForbidden(time.Now())

	if p.tbl.Cells["10ч|волатильность|высокая >1M|средняя 1-3%"].Forbidden {
		t.Fatal("запрет с истёкшим TTL должен сниматься без сделки («запрет-вампир»)")
	}
	if !p.tbl.Axes["час 10"].Forbidden {
		t.Fatal("свежий запрет (< TTL) должен остаться")
	}
	if !p.tbl.Axes["режим волатильность"].Forbidden {
		t.Fatal("запрет без даты (унаследованный) снимает только ручная чистка PurgeStale")
	}
	// Статистика сохранена, снапшот для отката сделан.
	st := p.tbl.Cells["10ч|волатильность|высокая >1M|средняя 1-3%"]
	if st.N != 50 || st.Wins != 40 {
		t.Fatal("живая статистика ячейки должна сохраниться")
	}
	if len(p.tbl.Versions) == 0 {
		t.Fatal("снапшот для отката должен быть создан перед первой мутацией")
	}
}

// TestTTLSweepObserveOnlyProposes — в observe sweep запрет НЕ снимает,
// а только предлагает в журнал (контракт observe: пороги не трогаются).
func TestTTLSweepObserveOnlyProposes(t *testing.T) {
	p := newTestProvider(t, ModeObserve)
	p.tbl.Cells["10ч|волатильность|высокая >1M|средняя 1-3%"] = &CellState{
		Forbidden: true, N: 50, Wins: 5,
		LastTighten: time.Now().Add(-48 * time.Hour).Format(time.RFC3339)}

	p.relaxExpiredForbidden(time.Now())

	if !p.tbl.Cells["10ч|волатильность|высокая >1M|средняя 1-3%"].Forbidden {
		t.Fatal("в observe запрет сниматься не должен — только предложение")
	}
	if p.tbl.Cells["10ч|волатильность|высокая >1M|средняя 1-3%"].LastProposed == "" {
		t.Fatal("в observe должен остаться след предложения (LastProposed)")
	}
}
