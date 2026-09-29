package main

import (
	"testing"
	"time"

	"tradertip/internal/execution"
)

// execTestEngine — движок с включённым слоем наблюдения и пустой картой obs.
func execTestEngine(confirm int, hold time.Duration) *Engine {
	e := NewEngine(EngineConfig{
		ExecConfirm: confirm,
		ExecHold:    hold,
	}, nil, nil, nil, execution.CostModel{}, false)
	return e
}

// входит ли действие в результирующий список по тикеру и направлению.
func contains(t *testing.T, acts []Action, ticker string, isBuy bool) bool {
	t.Helper()
	for _, a := range acts {
		if a.Ticker == ticker && a.IsBuy == isBuy {
			return true
		}
	}
	return false
}

// TestExecLayerIsNoopByDefault — при выключенном слое (0/0) все действия проходят сразу.
func TestExecLayerIsNoopByDefault(t *testing.T) {
	e := execTestEngine(0, 0)
	pos := map[string]int{}
	acts := []Action{{Ticker: "SBER", IsBuy: true, Shares: 10, Reason: "сигнал покупки"}}
	out := e.applyExecObservation(time.Now(), pos, acts)
	if !contains(t, out, "SBER", true) {
		t.Fatal("при выключенном слое рекомендация должна исполняться сразу")
	}
}

// TestExecLayerEntryConfirm — вход исполняется только после N циклов И времени hold.
func TestExecLayerEntryConfirm(t *testing.T) {
	e := execTestEngine(3, 2*time.Minute)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "SBER", IsBuy: true, Shares: 10, Reason: "сигнал покупки"}}

	// Цикл 1: 1/3, времени нет.
	if out := e.applyExecObservation(base, pos, buy); contains(t, out, "SBER", true) {
		t.Fatal("цикл 1: вход не должен исполняться (1/3)")
	}
	// Цикл 2 (спустя 1м): 2/3, hold 2м ещё не прошёл.
	if out := e.applyExecObservation(base.Add(time.Minute), pos, buy); contains(t, out, "SBER", true) {
		t.Fatal("цикл 2: вход не должен исполняться (2/3, с 1м < 2м)")
	}
	// Цикл 3 (спустя 2м): 3/3 И прошло 2м — подтверждён.
	if out := e.applyExecObservation(base.Add(2*time.Minute), pos, buy); !contains(t, out, "SBER", true) {
		t.Fatal("цикл 3: вход должен исполниться (3/3 и hold 2м прошёл)")
	}
}

// TestExecLayerNeedsHoldEvenIfStreakMet — даже при достигнутой серии циклов раньше
// времени hold вход не исполняется (нужно И то, И другое).
func TestExecLayerNeedsHoldEvenIfStreakMet(t *testing.T) {
	e := execTestEngine(2, 30*time.Minute)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "GAZP", IsBuy: true, Shares: 5, Reason: "сигнал покупки"}}
	e.applyExecObservation(base, pos, buy) // 1/2
	if out := e.applyExecObservation(base.Add(time.Second), pos, buy); contains(t, out, "GAZP", true) {
		t.Fatal("серия 2/2 достигнута, но hold 30м не прошёл — исполнять рано")
	}
}

// TestExecLayerSignalDissolveResets — исчезновение сигнала сбрасывает серию.
func TestExecLayerSignalDissolveResets(t *testing.T) {
	e := execTestEngine(2, time.Second)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "LKOH", IsBuy: true, Shares: 5, Reason: "сигнал покупки"}}
	e.applyExecObservation(base, pos, buy) // 1/2
	// Сигнал разошёлся (пустой цикл) — серия должна сброситься (кандидат удалён).
	e.applyExecObservation(base.Add(time.Second), pos, nil)
	// Снова пришёл сигнал — это снова 1/2, а не 2/2 (confirmed бы исполнился при hold 1с).
	if out := e.applyExecObservation(base.Add(2*time.Second), pos, buy); contains(t, out, "LKOH", true) {
		t.Fatal("после развала сигнала серия сброшена — вход не должен подтвердиться на 1-м цикле")
	}
}

// TestExecLayerProtectiveAlwaysImmediate — защитные действия (стоп/тейк/рез) исполняются
// сразу, минуя слой, даже когда есть ненаблюдаемый кандидат по тому же тикеру.
func TestExecLayerProtectiveAlwaysImmediate(t *testing.T) {
	e := execTestEngine(5, 30*time.Minute) // строгий слой
	pos := map[string]int{"SBER": 10}
	base := time.Now()
	// Стоп-лосс при held>0 всегда сразу.
	stop := []Action{{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 0, Reason: "стоп-лосс (цена 275.00 <= 275.00)"}}
	if out := e.applyExecObservation(base, pos, stop); !contains(t, out, "SBER", false) {
		t.Fatal("стоп-лосс должен исполняться сразу, минуя слой наблюдения")
	}
	// Тейк-профит — тоже сразу.
	tp := []Action{{Ticker: "SBER", IsBuy: false, Shares: 10, Price: 0, Reason: "тейк-профит (цена 295.00 >= 295.00)"}}
	if out := e.applyExecObservation(base.Add(time.Second), pos, tp); !contains(t, out, "SBER", false) {
		t.Fatal("тейк-профит должен исполняться сразу, минуя слой наблюдения")
	}
}

// TestExecLayerExitSignalIsObserved — сигнальный выход лонга тоже ведётся слоем.
func TestExecLayerExitSignalIsObserved(t *testing.T) {
	e := execTestEngine(2, time.Second)
	pos := map[string]int{"SBER": 10}
	base := time.Now()
	sell := []Action{{Ticker: "SBER", IsBuy: false, Shares: 10, Reason: "сигнал продажи"}}
	// Первый цикл — не исполняем.
	if out := e.applyExecObservation(base, pos, sell); contains(t, out, "SBER", false) {
		t.Fatal("сигнальный выход не должен исполняться на 1-м цикле")
	}
	// Второй цикл (прошло >= hold) — подтверждён, исполняем.
	if out := e.applyExecObservation(base.Add(2*time.Second), pos, sell); !contains(t, out, "SBER", false) {
		t.Fatal("сигнальный выход должен исполниться после подтверждения")
	}
}

// TestExecLayerShortEntryObserved — открытие шорта тоже наблюдается.
func TestExecLayerShortEntryObserved(t *testing.T) {
	e := execTestEngine(2, time.Second)
	pos := map[string]int{}
	base := time.Now()
	sh := []Action{{Ticker: "NVTK", IsBuy: false, Short: true, Shares: 10, Reason: "открытие шорта по сигналу продажи"}}
	if out := e.applyExecObservation(base, pos, sh); contains(t, out, "NVTK", false) {
		t.Fatal("шорт не должен исполняться на 1-м цикле")
	}
	if out := e.applyExecObservation(base.Add(2*time.Second), pos, sh); !contains(t, out, "NVTK", false) {
		t.Fatal("шорт должен исполниться после подтверждения")
	}
}

// TestExecLayerObservedSnapshot — observedSnapshot показывает кандидатов, которые движок
// ведёт, но заявки по которым ещё НЕ созданы (пока они в наблюдении); после подтверждения
// и исполнения кандидат исчезает из снимка.
func TestExecLayerObservedSnapshot(t *testing.T) {
	e := execTestEngine(3, 2*time.Minute)
	pos := map[string]int{}
	base := time.Now()
	buy := []Action{{Ticker: "SBER", IsBuy: true, Shares: 10, Reason: "сигнал покупки"}}

	// Цикл 1: вход под наблюдением, заявка не создана — снимок должен показать кандидата.
	e.applyExecObservation(base, pos, buy)
	obs := e.observedSnapshot(base.Add(30 * time.Second))
	if len(obs) != 1 {
		t.Fatalf("ожидался 1 кандидат в наблюдении, получено %d", len(obs))
	}
	o := obs[0]
	if o.Ticker != "SBER" || o.Kind != "enterLong" {
		t.Fatalf("неверный кандидат: %+v", o)
	}
	if o.Streak != 1 || o.Need != 3 {
		t.Fatalf("серия/лимит неверны: streak=%d need=%d", o.Streak, o.Need)
	}
	if o.Left == "" {
		t.Fatal("ожидалось «осталось до исполнения», время hold ещё не прошло")
	}
	if o.KindRu == "" {
		t.Fatal("должен быть человекочитаемый вид")
	}

	// Цикл 3 (прошло >= hold): подтверждена и исполнена — из снимка исчезает.
	e.applyExecObservation(base.Add(time.Minute), pos, buy)   // 2/3
	e.applyExecObservation(base.Add(2*time.Minute), pos, buy) // 3/3 + hold → исполнена
	if obs2 := e.observedSnapshot(base.Add(2 * time.Minute)); len(obs2) != 0 {
		t.Fatalf("после исполнения снимок должен быть пуст, получено %d: %+v", len(obs2), obs2)
	}
}
