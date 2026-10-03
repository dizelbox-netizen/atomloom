package main

import (
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// fakeTuneProvider — провайдер самонастройки для тестов движка: фиксированные
// пороги + запись вызовов Observe.
type fakeTuneProvider struct {
	th       tune.Thresholds
	version  string
	observes []tune.EntryCtx
	outcomes []tune.Outcome
}

func (f *fakeTuneProvider) Active(c tune.EntryCtx) tune.Thresholds { return f.th }
func (f *fakeTuneProvider) Observe(c tune.EntryCtx, o tune.Outcome, _ time.Time) {
	f.observes = append(f.observes, c)
	f.outcomes = append(f.outcomes, o)
}
func (f *fakeTuneProvider) Report(day time.Time, pnl, rMultiple float64) {}
func (f *fakeTuneProvider) Version() string                              { return f.version }
func (f *fakeTuneProvider) Close()                                       {}

// TestDecideAutoTuneForbiddenCell — запрещённая самонастройкой ячейка контекста
// блокирует новые входы (лонг и шорт); с --auto-tune=off (nil) входы проходят.

func TestDecideAutoTuneForbiddenCell(t *testing.T) {
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6}
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = 0.9
	lot := func(string) int { return 10 }

	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("без провайдера вход должен проходить, получили %+v", acts)
	}
	fp := &fakeTuneProvider{th: tune.Thresholds{Forbidden: true}, version: "t1"}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("запрещённая ячейка должна блокировать лонг, получили %+v", acts)
	}
	qs := mkQuote("SBER", 100, 0, 0, strategy.Sell)
	qs.Score = -0.9
	if acts := decide(cfg, []Quote{qs}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("запрещённая ячейка должна блокировать шорт, получили %+v", acts)
	}
}

// TestDecideAutoTuneMinScoreAdd — добавка к порогу композита режет слабые входы:
// базовый порог 0.6, добавка ячейки 0.25 → вход с score 0.8 не проходит.

func TestDecideAutoTuneMinScoreAdd(t *testing.T) {
	lot := func(string) int { return 10 }
	mk := func(score float64) Quote {
		q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
		q.Score = score
		return q
	}
	cfg := EngineConfig{MaxShare: 0.2, MinEntryScore: 0.6}

	// Без самонастройки score 0.8 > 0.6 — вход проходит.
	if acts := decide(cfg, []Quote{mk(0.8)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatalf("базовый порог должен пропускать score 0.8, получили %+v", acts)
	}
	// Ужесточённая ячейка: 0.8 < 0.6+0.25 — блок.
	fp := &fakeTuneProvider{th: tune.Thresholds{MinScoreAdd: 0.25}, version: "t2"}
	if acts := decide(cfg, []Quote{mk(0.8)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 0 {
		t.Fatalf("ужесточённый порог 0.85 должен резать score 0.8, получили %+v", acts)
	}
	// Сильный сигнал проходит и через ужесточение.
	if acts := decide(cfg, []Quote{mk(1.0)}, map[string]int{}, 10000, 10000, lot, nil, time.Now(), nil, nil, 0, nil, nil, fp); len(acts) != 1 {
		t.Fatalf("score 1.0 > 0.85 должен проходить, получили %+v", acts)
	}
}

// TestLedgerAutoTuneObserveAndVersion — при закрытии сделки с живым снимком
// контекста провайдер получает исход (бандит учится), а сделка несёт версию
// профиля, зафиксированную НА МОМЕНТ ВХОДА; сделки без снимка не идут в обучение.

func TestLedgerAutoTuneObserveAndVersion(t *testing.T) {
	dir := t.TempDir()
	sts, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	fp := &fakeTuneProvider{version: "t7"}
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetTrades(sts)
	eng.SetParamProvider(fp)

	// Контекст цикла на входе.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "боковик"
	eng.prevTurnover["SBER"] = 350000
	eng.prevVol["SBER"] = 1.2
	eng.mu.Unlock()
	eng.applyFill("SBER", true, 10, 100, 1, "сигнал покупки", "", nil, time.Now(), false)

	// Позиция от брокера (без снимка) — в обучение не идёт.
	eng2 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.SetTrades(sts)
	eng2.SetParamProvider(fp)
	eng2.reconcile([]broker.Position{{Ticker: "LKOH", Qty: 5, AvgPrice: 70}})
	eng2.applyFill("LKOH", false, 5, 75, 0, "выход", "", nil, time.Now(), false)

	// Закрытие первой позиции.
	eng.mu.Lock()
	eng.prevRegime["SBER"] = "волатильность"
	eng.mu.Unlock()
	eng.applyFill("SBER", false, 10, 110, 1, "тейк-профит", "", nil, time.Now(), false)

	all, err := sts.All()
	if err != nil || len(all) != 2 {
		t.Fatalf("ожидали две сделки, got %v (%v)", all, err)
	}
	if len(fp.observes) != 1 {
		t.Fatalf("в Observe должна попасть только сделка со снимком, вызовов: %d", len(fp.observes))
	}
	oc := fp.observes[0]
	if oc.Regime != "боковик" || oc.Turnover != 350000 || oc.Vol != 1.2 {
		t.Fatalf("контекст Observe неверен: %+v", oc)
	}
	if oc.Hour < 0 || oc.Hour > 23 {
		t.Fatalf("час МСК в Observe неверен: %d", oc.Hour)
	}
	if fp.outcomes[0].PnL <= 0 || !fp.outcomes[0].Win {
		t.Fatalf("исход Observe неверен: %+v", fp.outcomes[0])
	}
	// Версия профиля зафиксирована на входе.
	for _, tr := range all {
		if tr.Ticker == "SBER" && tr.ProfileVersion != "t7" {
			t.Fatalf("ProfileVersion сделки = %q, ожидали t7", tr.ProfileVersion)
		}
		if tr.Ticker == "LKOH" && tr.ProfileVersion != "" {
			t.Fatalf("позиция от брокера не должна иметь версию профиля, got %q", tr.ProfileVersion)
		}
	}
}
