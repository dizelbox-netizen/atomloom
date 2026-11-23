package main

import (
	"context"
	"errors"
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
	return newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015},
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

// TestEnsureProtectsSkipsWhenExitSellWorking — по бумаге уже «висит» ОБЫЧНАЯ незаполненная
// продажа (выход из позиции), а в леджере позиция ещё длинная. ensureProtects НЕ должен
// выставлять поверх неё защиту: две продажи одной позиции резервируют одни и те же бумаги,
// и брокер отклоняет вторую кодом 30034 (TRNFP и др. — куча заявок на продажу + отказы).
func TestEnsureProtectsSkipsWhenExitSellWorking(t *testing.T) {
	e := NewEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015},
		&broker.Tinkoff{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["TRNFP"] = &ledgerPos{qty: 100, avg: 100}
	// Незаполненный обычный выход-продажа (не защита): позиция ещё длинная, продажа ждёт филла.
	e.mu.Lock()
	e.nextOrdID++
	e.pending = append(e.pending, &PendingOrder{
		ID: "exit1", Ticker: "TRNFP", IsBuy: false, Shares: 100, Price: 101, OrderID: "exit-oid",
		Status: statusWorking, Updated: time.Now(),
	})
	e.mu.Unlock()

	e.ensureProtects()

	e.mu.Lock()
	defer e.mu.Unlock()
	protects := 0
	for _, p := range e.pending {
		if p.Protect && p.Ticker == "TRNFP" &&
			(p.Status == statusWorking || p.Status == statusPartial) {
			protects++
		}
	}
	if protects != 0 {
		t.Fatalf("защита продублирована поверх висящего выхода: %d защит(ы), ждали 0", protects)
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
	assureCancelledOrderFixture(t, e)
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

// tinkoffFakeBroker — фейковый брокер, прикидывающийся Т-Инвестициями (поддерживает
// рыночные заявки), чтобы рыночная цена 0 реально доходила до Sell (place отдаёт брокеру
// brPrice=0 только брокеру с broker.MarketOrders), и запоминающий последнюю цену,
// переданную в Sell.
type tinkoffFakeBroker struct {
	fakeBroker
	lastSellPrice float64
	sellCalls     int
}

func (t *tinkoffFakeBroker) Name() string { return "tinkoff (песочница)" }

func (t *tinkoffFakeBroker) MarketOrderSupported() bool { return true }

func (t *tinkoffFakeBroker) Sell(ticker string, shares int, price float64) (*broker.Order, error) {
	t.sellCalls++
	t.lastSellPrice = price
	o, err := t.fakeBroker.Sell(ticker, shares, price)
	if err == nil && price == 0 {
		// Acceptance of a market order is not an execution at a zero price.
		o.Status, o.FilledShares = broker.StatusWorking, 0
	}
	return o, err
}

// TestProtectEscalatesToMarketSell — если лимитная защитная продажа отклоняется брокером
// protectMarketFallbackN раз подряд (напр. песочница, код 30034 — «недостаточно средств»),
// следующая попытка выставляется РЫНОЧНОЙ продажей (цена=0), чтобы прибыльная позиция не
// «зависала» и не скатывалась в убыток (DATA 25.09: защитный тейк +1.8% отклонялся весь
// день → −1.55%).
func TestProtectEscalatesToMarketSell(t *testing.T) {
	fb := &tinkoffFakeBroker{fakeBroker: fakeBroker{sellErr: errors.New("rpc error: 30034 недостаточно средств")}}
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015}, fb,
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["DATA"] = &ledgerPos{qty: 195, avg: 87.46}
	e.prevPrice["DATA"] = 89.0
	// Сессию фиксируем «открыта»: рыночная эскалация шлётся только в торговую сессию
	// (иначе тест зависел бы от времени суток, когда запущен).
	e.sessionOpen = func() bool { return true }

	// Первые N отклонений — ЛИМИТНАЯ (цена > 0) защита: каждая неудача копит серию.
	for i := 0; i < protectMarketFallbackN; i++ {
		e.placeProtect("DATA", 87.46)
		if fb.lastSellPrice <= 0 {
			t.Fatalf("попытка %d: до порога защита должна быть лимитной (цена>0), got %.2f", i+1, fb.lastSellPrice)
		}
	}
	if got := e.protectStreakCount("DATA"); got < protectMarketFallbackN {
		t.Fatalf("серия отклонений = %d, ожидали ≥ %d", got, protectMarketFallbackN)
	}

	// Снимаем блокировку брокера — следующая попытка уходит в РЫНОК (цена=0).
	fb.sellErr = nil
	e.placeProtect("DATA", 87.46)
	if fb.lastSellPrice != 0 {
		t.Fatalf("после %d отклонений защита должна выставиться РЫНОЧНОЙ (цена=0), got %.2f", protectMarketFallbackN, fb.lastSellPrice)
	}
	// После успеха серия сбрасывается — следующая обычная попытка снова лимитная.
	if got := e.protectStreakCount("DATA"); got != 0 {
		t.Fatalf("после успешного размещения серия должна сброситься, got %d", got)
	}
}

// TestPlaceProtectSkipsDuplicateWhenCovered — жёсткий анти-дубль: если по тикеру уже стоит
// активная защитная лимитная продажа, покрывающая текущую позицию, — вторая не выставляется
// ни при каких условиях. Иначе брокер отклоняет её как дубликат (30057), а зависшая защита
// резервирует бумаги и все последующие продажи упираются в 30034 (FLOT/TGKA 28.09).
func TestPlaceProtectSkipsDuplicateWhenCovered(t *testing.T) {
	b := &fakeBroker{}
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015}, b,
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["SBER"] = &ledgerPos{qty: 100, avg: 100}
	protectOrder(e, "SBER") // активная защита на 100 шт покрывает позицию целиком

	before := b.sells
	e.placeProtect("SBER", 100)
	if b.sells != before {
		t.Fatalf("защита продублировалась: sells=%d (было %d)", b.sells, before)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if n := len(e.pending); n != 1 {
		t.Fatalf("pending = %d, want 1 (защита не должна дублироваться)", n)
	}
}

// TestPlaceProtectAllowsTopUp — анти-дубль не мешает ДОбить защиту, когда позиция выросла
// сверх объёма уже стоящей защитной заявки (остаток лёгкой продажи покрывает не всё).
func TestPlaceProtectAllowsTopUp(t *testing.T) {
	b := &fakeBroker{}
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015}, b,
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["SBER"] = &ledgerPos{qty: 150, avg: 100}
	p := protectOrder(e, "SBER") // активная защита только на 100 шт
	e.mu.Lock()
	p.Shares = 100
	e.mu.Unlock()

	before := b.sells
	e.placeProtect("SBER", 100)
	if b.sells == before {
		t.Fatalf("защита на остаток (150>100) не должна пропускаться: sells=%d", b.sells)
	}
	orders := e.Orders()
	if len(orders) != 2 || orders[1].Shares != 50 || orders[0].Shares-orders[0].Filled+orders[1].Shares != 150 {
		t.Fatalf("top-up must cover only 50 unreserved shares: %+v", orders)
	}
}

// TestProtectEscalationSkipsWhenSessionClosed — рыночную эскалацию застрявшего выхода не
// шлём вне торговой сессии (наблюдали в 20:57+ — бессмысленные 30034 на «рыночная продажа
// после N отклонений» вплоть до 22:45). Сессия «закрыта» → эскалация не доходит до посылки.
func TestProtectEscalationSkipsWhenSessionClosed(t *testing.T) {
	fb := &tinkoffFakeBroker{fakeBroker: fakeBroker{sellErr: errors.New("rpc error: 30034 недостаточно средств")}}
	e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015}, fb,
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["DATA"] = &ledgerPos{qty: 195, avg: 87.46}
	e.prevPrice["DATA"] = 89.0
	e.sessionOpen = func() bool { return false } // торговая сессия закрыта

	// Накопили порог эскалации на лимитных попытках (до цели они блокируются сессией нельзя —
	// эскалация наступает только на market-ветке, а лимитные идут как обычно).
	for i := 0; i < protectMarketFallbackN; i++ {
		e.placeProtect("DATA", 87.46)
	}
	before := fb.sellCalls
	// Серию набираем вручную, чтобы выйти на именно рыночную ветку.
	e.mu.Lock()
	e.protectStreak["DATA"] = protectMarketFallbackN + 1
	e.mu.Unlock()

	// Брокер свободен — без гейта сессии защита ушла бы в РЫНОК; с гейтом — не шлём вовсе.
	fb.sellErr = nil
	e.placeProtect("DATA", 87.46)
	if fb.sellCalls != before {
		t.Fatalf("эскалация отправлена вне сессии: sellCalls=%d (было %d), lastPrice=%.2f",
			fb.sellCalls, before, fb.lastSellPrice)
	}
}

// TestReconcilePhantomOnRejectedProtect — защитная ПРОДАЖА отклонена 30034, а брокер бумаг
// не держит вовсе (движок числит позицию — «фантом»): тикер помечается, активные защиты
// снимаются, счётчики эскалации сбрасываются. Дальше входы по тикеру блокируются, пока
// расхождение не рассосётся.
func TestReconcilePhantomOnRejectedProtect(t *testing.T) {
	fb := &fakeBroker{positions: nil} // брокер не держит бумаги вообще
	e := NewEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015}, fb,
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["TGKA"] = &ledgerPos{qty: 1_000, avg: 0.1}
	e.mu.Lock()
	e.protectStreak["TGKA"] = 8
	e.protectErr["TGKA"] = time.Now()
	e.mu.Unlock()
	protectOrder(e, "TGKA")

	assureCancelledOrderFixture(t, e)
	e.reconcilePhantomForRejectedProtect("TGKA")

	if !e.phantomBlocked("TGKA") {
		t.Fatal("TGKA должен быть помечен фантомом (брокер бумаг не держит)")
	}
	// Backoff (protectErr) сохраняем: фантом-флаг и так не даёт ставить защиту повторно,
	// а счётчик защищает от повторных попыток в том же окне, если расхождение рассосётся.
	if e.protectErrAt("TGKA").IsZero() {
		t.Fatal("backoff защитной продажи должен сохраняться при фантоме")
	}
	e.mu.Lock()
	dead := false
	for _, p := range e.pending {
		if p.Ticker == "TGKA" && p.Status == statusCanceled {
			dead = true
		}
	}
	e.mu.Unlock()
	if !dead {
		t.Fatal("активная защитная продажа по фантому должна быть снята")
	}

	// Расхождение рассосалось: леджер опустел → флаг снимается, входы разблокированы.
	e.mu.Lock()
	delete(e.ledger, "TGKA")
	e.mu.Unlock()
	e.reconcilePhantom("TGKA")
	if e.phantomBlocked("TGKA") {
		t.Fatal("флаг фантома должен сняться после исчезновения позиции")
	}
}

// TestReconcilePhantomKeepsRealPosition — если брокер бумаги ДЕРЖИТ (helffffd>0), отклонение
// 30034 — это не фантом (бумаги временно зарезервированы), и флаг не выставляется: остаётся
// обычный backoff-цикл эскалации.
func TestReconcilePhantomKeepsRealPosition(t *testing.T) {
	fb := &fakeBroker{positions: []broker.Position{{Ticker: "SBER", Qty: 100, AvgPrice: 100}}}
	e := NewEngine(EngineConfig{ProtectTake: true, ProtectPct: 0.015}, fb,
		broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ledger["SBER"] = &ledgerPos{qty: 100, avg: 100}
	e.mu.Lock()
	e.protectStreak["SBER"] = 5
	e.mu.Unlock()

	e.reconcilePhantomForRejectedProtect("SBER")
	if e.phantomBlocked("SBER") {
		t.Fatal("брокер держит бумаги — это не фантом, флаг не должен выставиться")
	}
}
