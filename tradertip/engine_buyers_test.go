package main

import (
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

// Атрибуция входов портфеля: кто и по какой стратегии купил (задача T336).
func TestEntryBuyersAttribution(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	now := time.Now()

	// Движок купил по стратегии «MACD», затем докупился той же стратегией —
	// источники сливаются (объём суммируется, время — последнее).
	eng.applyFill("SBER", true, 10, 100, 1, "сигнал покупки", "MACD", nil, now, false)
	eng.applyFill("SBER", true, 5, 105, 1, "сигнал покупки", "MACD", nil, now.Add(time.Minute), false)
	// ИИ-агент нарастил позицию (стратегии у агента нет) — второй источник.
	eng.applyFill("SBER", true, 3, 110, 1, "ИИ-агент: усреднение", "", nil, now.Add(2*time.Minute), false)

	got := eng.EntryBuyersAll()["SBER"]
	if len(got) != 2 {
		t.Fatalf("хотим 2 источника (движок·MACD, ИИ-агент), получили %+v", got)
	}
	first, second := got[0], got[1]
	if first.Who != "движок" || first.Strat != "MACD" || first.Qty != 15 {
		t.Fatalf("движок: %+v", first)
	}
	if second.Who != "ИИ-агент" || second.Strat != "" || second.Qty != 3 {
		t.Fatalf("агент: %+v", second)
	}
	if first.At == "" || second.At == "" {
		t.Fatalf("время входа не зафиксировано: %+v %+v", first, second)
	}

	// Ручная покупка владельца из веб-интерфейса — отдельный источник.
	eng.applyFill("GAZP", true, 7, 130, 1, "ручная покупка из веб-интерфейса", "", nil, now, false)
	got = eng.EntryBuyersAll()["GAZP"]
	if len(got) != 1 || got[0].Who != "владелец" || got[0].Qty != 7 {
		t.Fatalf("владелец: %+v", got)
	}

	// Полное закрытие позиции сбрасывает атрибуцию.
	eng.applyFill("SBER", false, 18, 120, 1, "тейк-профит", "", nil, now.Add(3*time.Minute), false)
	if got := eng.EntryBuyersAll()["SBER"]; len(got) != 0 {
		t.Fatalf("после закрытия атрибуция должна исчезнуть, получили %+v", got)
	}

	// Новый вход после закрытия — атрибуция с чистого листа.
	eng.applyFill("SBER", true, 4, 115, 1, "сигнал покупки", "Bollinger", nil, now.Add(4*time.Minute), false)
	got = eng.EntryBuyersAll()["SBER"]
	if len(got) != 1 || got[0].Who != "движок" || got[0].Strat != "Bollinger" || got[0].Qty != 4 {
		t.Fatalf("повторный вход: %+v", got)
	}
}

// Шорт: открытие и наращивание фиксируются как входы, покрытие — нет.
func TestEntryBuyersShort(t *testing.T) {
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	now := time.Now()

	eng.applyFill("LKOH", false, 6, 6200, 1, "открытие шорта по сигналу продажи", "отскок-уровень", nil, now, false)
	eng.applyFill("LKOH", false, 4, 6100, 1, "ребаланс (перевес позиции)", "", nil, now.Add(time.Minute), false)
	got := eng.EntryBuyersAll()["LKOH"]
	if len(got) != 2 {
		t.Fatalf("хотим 2 источника шорта, получили %+v", got)
	}
	if got[0].Who != "движок" || got[0].Strat != "отскок-уровень" || got[0].Qty != 6 {
		t.Fatalf("шорт-вход: %+v", got[0])
	}
	if got[1].Who != "движок" || got[1].Strat != "" || got[1].Qty != 4 {
		t.Fatalf("наращивание шорта: %+v", got[1])
	}

	// Покрытие шорта — не вход: атрибуция сбрасывается.
	eng.applyFill("LKOH", true, 10, 5900, 1, "закрытие шорта по сигналу покупки", "", nil, now.Add(2*time.Minute), false)
	if got := eng.EntryBuyersAll()["LKOH"]; len(got) != 0 {
		t.Fatalf("после покрытия атрибуция должна исчезнуть, получили %+v", got)
	}
}

// Атрибуция входов переживает рестарт: saveState → RestoreState → «Купили: …»
// остаётся в /api/portfolio (бага 30.10.2026: после перезапуска подстрока исчезала,
// т.к. buyers не сериализовались в engine_state.json).
func TestEntryBuyersSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine_state.json")
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetStatePath(path)
	now := time.Now()

	eng.applyFill("SBER", true, 10, 100, 1, "сигнал покупки", "MACD", nil, now, false)
	eng.applyFill("SBER", true, 3, 110, 1, "ИИ-агент: усреднение", "", nil, now.Add(time.Minute), false)
	eng.saveState()

	// «Перезапуск»: новый движок восстанавливает состояние из файла.
	eng2 := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng2.SetStatePath(path)
	eng2.RestoreState()

	got := eng2.EntryBuyersAll()["SBER"]
	if len(got) != 2 {
		t.Fatalf("после рестарта хотим 2 источника, получили %+v", got)
	}
	if got[0].Who != "движок" || got[0].Strat != "MACD" || got[0].Qty != 10 || got[0].At == "" {
		t.Fatalf("движок после рестарта: %+v", got[0])
	}
	if got[1].Who != "ИИ-агент" || got[1].Qty != 3 || got[1].At == "" {
		t.Fatalf("агент после рестарта: %+v", got[1])
	}

	// После рестарта атрибуция продолжает жить обычной жизнью: докупка добавляется,
	// полное закрытие сбрасывает её.
	eng2.applyFill("SBER", true, 2, 112, 1, "сигнал покупки", "MACD", nil, now.Add(2*time.Minute), false)
	got = eng2.EntryBuyersAll()["SBER"]
	if len(got) != 2 || got[0].Qty != 12 {
		t.Fatalf("докупка после рестарта: %+v", got)
	}
	eng2.applyFill("SBER", false, 15, 120, 1, "тейк-профит", "", nil, now.Add(3*time.Minute), false)
	if got := eng2.EntryBuyersAll()["SBER"]; len(got) != 0 {
		t.Fatalf("закрытие после рестарта должно сбросить атрибуцию: %+v", got)
	}
}
