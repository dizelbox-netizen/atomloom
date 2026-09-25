package main

import (
	"context"
	"math"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

// mkProtectEngine создаёт движок с включённой защитной продажей и бумажным фейковым
// брокером (защита активна проверяется в отдельном тесте; здесь тестируем логику
// работы с самими заявками, не гейт по типам брокера).
func mkProtectEngine() *Engine {
	return NewEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015},
		&fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
}

// protectOrder добавляет во внутренний список движка «в работе» защитную продажу.
func protectOrder(e *Engine, ticker string) *PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextOrdID++
	p := &PendingOrder{
		ID: "p-ord", Created: time.Now(), Updated: time.Now().Add(-time.Hour), // «висела» час
		Ticker: ticker, IsBuy: false, Shares: 100, Price: 101.5,
		Reason: "защитный тейк-профит +1.5%", Status: statusWorking, OrderID: "p-oid",
		Protect: true,
	}
	e.pending = append(e.pending, p)
	return p
}

// TestEnsureProtectsSkipsPartiallyFilledCover проверяет, что активная защитная
// продажа, частично исполнившаяся на весь текущий лонг, не дублируется.
func TestEnsureProtectsSkipsPartiallyFilledCover(t *testing.T) {
	// Нулевой Tinkoff нужен только для гейта protectActive; сетевые методы в этом
	// сценарии не вызываются, потому что покрытие уже закрывает текущую позицию.
	e := NewEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015},
		&broker.Tinkoff{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["SBER"] = &ledgerPos{qty: 5, avg: 100}
	e.mu.Lock()
	e.nextOrdID++
	e.pending = append(e.pending, &PendingOrder{
		ID: "p1", Ticker: "SBER", IsBuy: false, Shares: 5, Filled: 5, Price: 101.5,
		Status: statusPartial, OrderID: "protect-1", Protect: true, Updated: time.Now(),
	})
	e.mu.Unlock()
	e.ensureProtects()
	orders := e.Orders()
	if len(orders) != 1 || orders[0].Status != statusPartial {
		t.Fatalf("защита не должна дублироваться: %+v", orders)
	}
}

func TestProtectTarget(t *testing.T) {
	e := mkProtectEngine()
	if got := e.protectTarget(100); math.Abs(got-101.5) > 1e-9 {
		t.Fatalf("protectTarget(100) = %.6f, want ≈101.5", got)
	}
}

// Защитная заявка не участвует в дедупликации обычных продаж: workingFor её не видит.
func TestWorkingForSkipsProtect(t *testing.T) {
	e := mkProtectEngine()
	protectOrder(e, "SBER")
	if w := e.workingFor("SBER", false); w != nil {
		t.Fatalf("workingFor не должен видеть защитную продажу, нашёл %+v", w)
	}
}

// expireWorking не снимает защитные заявки по времени, даже если они «висят» час.
func TestExpireWorkingKeepsProtect(t *testing.T) {
	e := mkProtectEngine()
	protectOrder(e, "SBER")
	e.expireWorking(context.Background(), time.Now())
	e.mu.Lock()
	defer e.mu.Unlock()
	found := false
	for _, p := range e.pending {
		if p.Protect && p.Ticker == "SBER" && p.Status == statusWorking {
			found = true
		}
	}
	if !found {
		t.Fatal("защитная заявка должна остаться в работе после expireWorking")
	}
}

// cancelProtects снимает защитные заявки через брокера и помечает их «отменена».
func TestCancelProtects(t *testing.T) {
	fb := &fakeBroker{}
	e := NewEngine(EngineConfig{}, fb, broker.NewJournal(""), nil, execution.CostModel{}, false)
	protectOrder(e, "SBER")
	e.cancelProtects("SBER", "стоп-лосс")
	if fb.cancels != 1 {
		t.Fatalf("брокер должен был отменить 1 заявку, отменил %d", fb.cancels)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.pending) != 1 || e.pending[0].Status != statusCanceled {
		t.Fatalf("защитная заявка должна быть помечена «отменена», got %+v", e.pending)
	}
}

// protectActive выключен у неподходящего брокера (не Т-Инвестиций): на бумажном
// портфеле/фейке защитную продажу не ставим (она бы исполнилась мгновенно).
func TestProtectActiveGatedByBroker(t *testing.T) {
	e := mkProtectEngine()
	if e.protectActive() {
		t.Fatal("protectActive должен быть false для не-Тинькофф брокера (бумажный портфель)")
	}
	// Выключение конфигом тоже блокирует.
	e2 := NewEngine(EngineConfig{ProtectTake: true, ProtectPct: 0}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	if e2.protectActive() {
		t.Fatal("protectActive должен быть false при ProtectPct==0")
	}
}

// setProtectErr накапливает серию отказов выставить защитный/выходной ордер и ОДИН раз
// за эпизод помечает тикер как «предупреждён» (protectWarned), а clearProtectErr при
// успешной постановке сбрасывает серию и флаг — чтобы при восстановлении можно было
// предупредить снова.
func TestProtectErrWarnThrottled(t *testing.T) {
	e := mkProtectEngine()
	for i := 0; i < protectExitWarnN-1; i++ {
		e.setProtectErr("SBER")
	}
	e.mu.Lock()
	streak := e.protectStreak["SBER"]
	warned := e.protectWarned["SBER"]
	e.mu.Unlock()
	if streak != protectExitWarnN-1 {
		t.Fatalf("до порога счётчик = %d, ожидали %d", streak, protectExitWarnN-1)
	}
	if warned {
		t.Fatal("до достижения порога предупреждать не должны")
	}
	// Перешагиваем порог — тикер помечается предупреждённым.
	e.setProtectErr("SBER")
	e.mu.Lock()
	warned = e.protectWarned["SBER"]
	e.mu.Unlock()
	if !warned {
		t.Fatal("после перехода порога тикер должен быть помечен предупреждённым")
	}
	// Чтобы не спамить, повторные попытки не поднимают предупреждение повторно.
	e.setProtectErr("SBER")
	e.setProtectErr("SBER")
	e.mu.Lock()
	streak = e.protectStreak["SBER"]
	e.mu.Unlock()
	if streak != protectExitWarnN+2 {
		t.Fatalf("счётчик = %d, ожидали %d (копится и после предупреждения)", streak, protectExitWarnN+2)
	}
	// Успешная постановка защиты сбрасывает серию и флаг предупреждения.
	e.clearProtectErr("SBER")
	e.mu.Lock()
	_, hasStreak := e.protectStreak["SBER"]
	_, hasWarned := e.protectWarned["SBER"]
	e.mu.Unlock()
	if hasStreak || hasWarned {
		t.Fatal("clearProtectErr должен сбросить и счётчик, и флаг предупреждения")
	}
}
