package main

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

func TestSaveSnapshotRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	src := []Quote{
		{Ticker: "SBER", Price: 250.5, Score: 0.8, Signal: "ПОКУПАТЬ",
			Indicators: []float64{1, 2, 3}, StopLoss: 240, TakeProfit: 260, Regime: "тренд"},
		{Ticker: "GAZP", Price: 150, Score: -0.3, Signal: "ПРОДАВАТЬ"},
	}
	if err := SaveSnapshot(path, src, 12345.6); err != nil {
		t.Fatalf("SaveSnapshot: %v", err)
	}
	snap, err := LoadSnapshot(path)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	if snap == nil {
		t.Fatal("снапшот не загрузился")
	}
	if snap.FreeCapital != 12345.6 || len(snap.Quotes) != 2 {
		t.Fatalf("неверный снапшот: free=%v quotes=%d", snap.FreeCapital, len(snap.Quotes))
	}
	q := snap.Quotes[0]
	if q.Ticker != "SBER" || q.Price != 250.5 || q.Score != 0.8 ||
		q.Signal != "ПОКУПАТЬ" || len(q.Indicators) != 3 || q.StopLoss != 240 {
		t.Fatalf("неверная котировка после восстановления: %+v", q)
	}
}

func TestSaveEngineStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine_state.json")
	st := engineStateJSON{
		Ledger: map[string]ledgerPosJSON{
			"SBER": {Qty: 10, Opened: 10, Avg: 100.5, Realized: 5.5, Commission: 0.75,
				EntryInd: []float64{1, 2}, EntryVol: 0.03, EntryRegime: "тренд",
				EntryStrats: []float64{0.4, -0.2},
				EntryStrat:  "пробой", EntryTime: time.Now()},
		},
		Stops:      map[string]float64{"SBER": 99},
		ShortStops: map[string]float64{},
		Scaled:     []string{"SBER"},
		LastTrade:  map[string]time.Time{"GAZP": time.Now().Add(-time.Hour)},
		LastLoss:   map[string]time.Time{"GAZP": time.Now().Add(-time.Minute)},
		Adaptive: &adaptiveStateJSON{
			LossStreak: 2, Wins: 3, Losses: 2,
			Tickers: map[string]tickerStatJSON{"GAZP": {N: 5, Wins: 3, Pnl: 10}},
		},
	}
	if err := SaveEngineState(path, st); err != nil {
		t.Fatalf("SaveEngineState: %v", err)
	}
	got, err := LoadEngineState(path)
	if err != nil {
		t.Fatalf("LoadEngineState: %v", err)
	}
	if got == nil {
		t.Fatal("состояние не загрузилось")
	}
	lp, ok := got.Ledger["SBER"]
	if !ok {
		t.Fatal("нет позиции SBER после восстановления")
	}
	if lp.Qty != 10 || lp.Avg != 100.5 || lp.Realized != 5.5 || lp.Commission != 0.75 ||
		len(lp.EntryInd) != 2 || len(lp.EntryStrats) != 2 || lp.EntryStrat != "пробой" {
		t.Fatalf("неверная позиция после восстановления: %+v", lp)
	}
	if got.Stops["SBER"] != 99 {
		t.Fatalf("неверный стоп: %v", got.Stops["SBER"])
	}
	if len(got.Scaled) != 1 || got.Scaled[0] != "SBER" {
		t.Fatalf("неверный scaled: %v", got.Scaled)
	}
	if _, ok := got.LastTrade["GAZP"]; !ok {
		t.Fatal("нет lastTrade GAZP")
	}
	if _, ok := got.LastLoss["GAZP"]; !ok {
		t.Fatal("нет lastLoss GAZP")
	}
	if got.Adaptive == nil || got.Adaptive.LossStreak != 2 {
		t.Fatalf("неверная статистика адаптации: %+v", got.Adaptive)
	}
}

func TestPersistNoopEmptyPath(t *testing.T) {
	// Пустой путь — ничего не пишем и не читаем (no error).
	if err := SaveSnapshot("", nil, 0); err != nil {
		t.Fatalf("SaveSnapshot с пустым путём: %v", err)
	}
	if err := SaveEngineState("", engineStateJSON{}); err != nil {
		t.Fatalf("SaveEngineState с пустым путём: %v", err)
	}
	if snap, err := LoadSnapshot(""); err != nil || snap != nil {
		t.Fatalf("LoadSnapshot с пустым путём: snap=%v err=%v", snap, err)
	}
	if st, err := LoadEngineState(""); err != nil || st != nil {
		t.Fatalf("LoadEngineState с пустым путём: st=%v err=%v", st, err)
	}
	// Файла по непустому пути без сохранения нет и это не ошибка.
	path := filepath.Join(t.TempDir(), "missing.json")
	if snap, err := LoadSnapshot(path); err != nil || snap != nil {
		t.Fatalf("LoadSnapshot отсутствующего файла: snap=%v err=%v", snap, err)
	}
}

func TestEngineRestoreStateIntegration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine_state.json")

	e := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e.SetStatePath(path)
	e.rk.Update(100_000, time.Date(2026, 9, 12, 11, 0, 0, 0, risk.MSK))
	e.rk.Update(97_000, time.Date(2026, 9, 12, 12, 0, 0, 0, risk.MSK)) // просадка 3%
	e.mu.Lock()
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100.5, realized: 5.5,
		commission: 0.75, entryInd: []float64{1, 2}, entryRegime: "боковик",
		entryStrats: []float64{0.4, -0.2}, entryStrat: "пробой"}
	e.stops["SBER"] = 99
	e.scaled["SBER"] = true
	e.lastTrade["GAZP"] = time.Now().Add(-time.Minute)
	e.lastLoss["GAZP"] = time.Now().Add(-time.Minute)
	e.mu.Unlock()
	e.saveState()

	// «Перезапуск»: новый движок восстанавливает состояние.
	e2 := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e2.SetStatePath(path)
	e2.RestoreState()
	if st := e2.rk.State(); !st.Halted {
		t.Fatalf("дневной circuit breaker не восстановлен: %+v", st)
	}

	e2.mu.Lock()
	lp := e2.ledger["SBER"]
	if lp == nil {
		e2.mu.Unlock()
		t.Fatal("позиция SBER не восстановлена")
	}
	if lp.qty != 10 || lp.avg != 100.5 || lp.realized != 5.5 || lp.commission != 0.75 ||
		len(lp.entryInd) != 2 || len(lp.entryStrats) != 2 || lp.entryStrat != "пробой" {
		e2.mu.Unlock()
		t.Fatalf("неверная восстановленная позиция: %+v", lp)
	}
	if e2.stops["SBER"] != 99 {
		e2.mu.Unlock()
		t.Fatalf("неверный восстановленный стоп: %v", e2.stops["SBER"])
	}
	if !e2.scaled["SBER"] {
		e2.mu.Unlock()
		t.Fatal("scaled-флаг SBER не восстановлен")
	}
	if _, ok := e2.lastTrade["GAZP"]; !ok {
		e2.mu.Unlock()
		t.Fatal("lastTrade GAZP не восстановлен")
	}
	if _, ok := e2.lastLoss["GAZP"]; !ok {
		e2.mu.Unlock()
		t.Fatal("lastLoss GAZP не восстановлен")
	}
	e2.mu.Unlock()
}

func TestEngineRestoreAdaptive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine_state.json")

	a := NewAdaptive(adaptiveConfig{Streak: 3, Scale: 0.5, BlockWR: 0.35, MinTrades: 3})
	a.account(mkTrade("GAZP", -10))
	a.account(mkTrade("SBER", -5)) // обе убыточные — серия накапливается
	e := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e.SetAdaptive(a)
	e.SetStatePath(path)
	e.saveState()

	e2 := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e2.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 3, Scale: 0.5, BlockWR: 0.35, MinTrades: 3}))
	e2.SetStatePath(path)
	e2.RestoreState()
	if e2.ad.lossStreak != 2 || e2.ad.losses != 2 {
		t.Fatalf("статистика адаптации не восстановлена: streak=%d losses=%d",
			e2.ad.lossStreak, e2.ad.losses)
	}
	if e2.ad.blocked("GAZP") {
		t.Fatal("GAZP с одной сделкой не должен блокироваться (min-trades)")
	}
}

// TestEngineRestoreAdaptivePrefersTradeStore проверяет, что persisted-состояние
// адаптации не затирает статистику, восстановленную из общего хранилища сделок.
func TestEngineRestoreAdaptivePrefersTradeStore(t *testing.T) {
	root := t.TempDir()
	store, err := trades.NewStore(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now() // даты относительно реального времени, чтобы сделки попадали в
	// 14-дневное окно loadRecent (фиксированная дата ломала тест по мере роста таймера)
	for i := 0; i < 3; i++ {
		tr := trades.Trade{
			ID: fmt.Sprintf("GAZP-%d", i), Ticker: "GAZP", PnL: -10,
			ExitTime: now.Add(-time.Duration(3-i) * time.Minute).Format(time.RFC3339),
		}
		if err := store.Add(tr); err != nil {
			t.Fatal(err)
		}
	}

	// Первый движок агрегирует общую историю и сохраняет состояние.
	e := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e.SetAllTradesStore(store)
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 3, Scale: 0.5, BlockWR: 0.35, MinTrades: 3}))
	if !e.adStoreLoaded {
		t.Fatal("адаптация должна быть загружена из trade store")
	}
	path := filepath.Join(t.TempDir(), "engine_state.json")
	e.SetStatePath(path)
	e.saveState()

	// Перезапуск: сначала снова загружаем общий trade store, затем RestoreState.
	e2 := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e2.SetAllTradesStore(store)
	e2.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 3, Scale: 0.5, BlockWR: 0.35, MinTrades: 3}))
	e2.SetStatePath(path)
	e2.RestoreState()
	if st := e2.ad.status(); st.Losses != 3 || st.LossStreak != 3 {
		t.Fatalf("trade store не должен затираться persisted-состоянием: %+v", st)
	}
}

func TestPersistEngineRejectsDirNotFileWhenLoadingMissing(t *testing.T) {
	// Несуществующий каталог/файл — no error.
	path := filepath.Join(t.TempDir(), "nope", "engine_state.json")
	if st, err := LoadEngineState(path); err != nil || st != nil {
		t.Fatalf("LoadEngineState отсутствующего: st=%v err=%v", st, err)
	}
}

// mkTrade — короткая запись закрытой сделки для тестов.
func mkTrade(ticker string, pnl float64) trades.Trade {
	return trades.Trade{Ticker: ticker, PnL: pnl}
}

// TestEngineRestoreDropsScaledForClosedPosition проверяет, что stale scaled-флаг
// закрытой позиции не блокирует каскадный тейк после повторного входа.
func TestEngineRestoreDropsScaledForClosedPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine_state.json")
	e := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e.SetStatePath(path)

	// Позиции уже нет, но stale-флаг остался (например после аварийного пути
	// закрытия). Такой флаг не должен попасть в новую жизнь позиции.
	e.mu.Lock()
	e.ledger["GAZP"] = &ledgerPos{qty: 5, opened: 5, avg: 200, entryTime: time.Now()}
	e.scaled["SBER"] = true
	e.mu.Unlock()
	e.saveState()

	e2 := NewEngine(EngineConfig{}, nil, nil, nil, execution.CostModel{}, false)
	e2.SetStatePath(path)
	e2.RestoreState()
	if e2.scaled["SBER"] {
		t.Fatal("scaled-флаг закрытой позиции не должен восстанавливаться")
	}
}
