package main

import (
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

// mskZone — часовой пояс МСК для проверки внутридневных рубежей (18:30 и др.).

var mskZone = time.FixedZone("MSK", 3*60*60)

func constLot(n string) func(string) int { return func(string) int { return 1 } }

func mkQuote(ticker string, price, stop, take float64, sig strategy.Signal) Quote {
	return Quote{
		Ticker:     ticker,
		Price:      price,
		Score:      0.5,
		Signal:     sig,
		StopLoss:   stop,
		TakeProfit: take,
		BuyLimit:   price * 0.995,
		SellLimit:  price * 1.005,
	}
}

type fakeBroker struct {
	buys, sells        int
	cancels            int
	positions          []broker.Position
	balance            float64
	working            []broker.Order
	bid, ask           float64  // живая котировка L1 (0 → ErrNoLiveQuote)
	quoteErr           error    // принудительная ошибка котировки
	buyErr             error    // принудительная ошибка размещения покупки
	sellErr            error    // принудительная ошибка размещения продажи
	reportedCommission *float64 // nil is unknown; an explicit zero is a confirmed fixture fact
}

func (f *fakeBroker) Name() string { return "fake" }

func (f *fakeBroker) Accounts() ([]broker.Account, error) { return nil, nil }

func (f *fakeBroker) Positions() ([]broker.Position, error) {
	return f.positions, nil
}

func (f *fakeBroker) Balance() (float64, error) { return f.balance, nil }

func (f *fakeBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	f.buys++
	if f.buyErr != nil {
		return nil, f.buyErr
	}
	return &broker.Order{ID: "b1", Ticker: t, IsBuy: true, Shares: s, FilledShares: s, Price: p, Commission: f.reportedCommission, Status: broker.StatusFilled}, nil
}

func (f *fakeBroker) Sell(t string, s int, p float64) (*broker.Order, error) {
	f.sells++
	if f.sellErr != nil {
		return nil, f.sellErr
	}
	return &broker.Order{ID: "s1", Ticker: t, Shares: s, FilledShares: s, Price: p, Commission: f.reportedCommission, Status: broker.StatusFilled}, nil
}

func (f *fakeBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }

func (f *fakeBroker) CancelOrder(string) error { f.cancels++; return nil }

func (f *fakeBroker) WorkingOrders() ([]broker.Order, error) { return f.working, nil }

func (f *fakeBroker) Lot(string) int { return 1 }

func (f *fakeBroker) Quote(string) (broker.Quote, error) {
	if f.quoteErr != nil {
		return broker.Quote{}, f.quoteErr
	}
	if f.bid <= 0 || f.ask <= 0 {
		return broker.Quote{}, broker.ErrNoLiveQuote
	}
	return broker.Quote{Bid: f.bid, Ask: f.ask}, nil
}

// TestBuyRateLimit — глобальный лимит «не более одной заявки на покупку в минуту»:
// первая покупка резервирует слот, вторая заявка в ту же минуту блокируется, после
// истечения минуты слот снова свободен.
// TestBuyRateLimit — задержка между заявками на покупку. При minBuyInterval == 0
// лимит выключен: слот всегда свободен, даже сразу после предыдущей покупки.

type workingBroker struct {
	fakeBroker
}

func (w *workingBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	w.buys++
	return &broker.Order{ID: "b-prime", Ticker: t, IsBuy: true, Shares: s, Price: p, Status: broker.StatusWorking}, nil
}

func (w *workingBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }

type hungBroker struct {
	fakeBroker
	cancels int
}

func (h *hungBroker) Buy(t string, s int, p float64) (*broker.Order, error) {
	h.buys++
	return &broker.Order{ID: "h1", Ticker: t, IsBuy: true, Shares: s, Price: p, Status: broker.StatusWorking}, nil
}

func (h *hungBroker) OrderStatus(string) (string, error) { return broker.StatusWorking, nil }

func (h *hungBroker) CancelOrder(string) error { h.cancels++; return nil }

// TestExpireWorking: заявка, «висящая» в работе дольше часа, отменяется и удаляется
// из списка; свежая «в работе» не трогается.

func addWorking(eng *Engine, id, ticker string, isBuy bool, shares int, price float64) {
	eng.mu.Lock()
	eng.pending = append(eng.pending, &PendingOrder{
		ID: id, Ticker: ticker, IsBuy: isBuy, Shares: shares, Price: price,
		Status: statusWorking, OrderID: "bx-" + id, Updated: time.Now(),
	})
	eng.mu.Unlock()
}

// TestDedupeBuyReplaceBetter — существующая покупка «в работе», новая с более низкой
// ценой: старую отменяем, новую создаём.

type lotBroker struct{ fakeBroker }

func (b *lotBroker) Lot(string) int { return 10 }

// TestApplyRiskToBuyRoundsToLot — количество при покупке должно быть кратно лоту,
// иначе брокер отклонит заявку как «меньше одного лота».

func fillVec(v float64) []float64 {
	out := make([]float64, 14)
	for i := range out {
		out[i] = v
	}
	return out
}

// mkSellQuote строит котировку с сигналом продажи и отрицательным баллом — кандидат
// на открытие шорта.

func mkSellQuote(ticker string, price float64) Quote {
	q := mkQuote(ticker, price, 0, 0, strategy.Sell)
	q.Score = -0.6 // сильная рекомендация продавать
	q.ShortStop = price * 1.05
	q.ShortCover = price * 0.94
	return q
}

// TestDecideOpensShort — при включённых шортах по сильной рекомендации продажи без
// позиции открывается шорт (IsBuy=false, Short=true).

func TestDebugfWritesToFile(t *testing.T) {
	// Проверяем, что при включённом --debug строка [debug] дублируется в файл лога.
	dir := t.TempDir()
	path := dir + "/debug.log"

	prev := debugEnabled
	debugEnabled = true
	defer func() { debugEnabled = prev }()

	InitDebugLog(path)
	defer CloseDebugLog()

	debugf("тест %s цена=%.2f", "AKRN", 18250.0)
	// В файл должен дублироваться ВЕСЬ консольный лог, а не только [debug].
	log.Printf("[engine] обычный лог по %s", "SBER")

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение файла лога: %v", err)
	}
	s := string(b)
	// Маркерная строка при инициализации: подтверждает, что файл открыт и приём
	// лога настроен (по ней и различают «лог не включён» и «лог включён, но пуст»).
	if !strings.Contains(s, "debug-лог включён: "+path) {
		t.Fatalf("в файле лога нет маркера инициализации, получено: %q", s)
	}
	if !strings.Contains(s, "[debug] тест AKRN цена=18250.00") {
		t.Fatalf("в файле лога нет отладочной строки, получено: %q", s)
	}
	if !strings.Contains(s, "[engine] обычный лог по SBER") {
		t.Fatalf("в файл должен попадать и обычный (не [debug]) лог, получено: %q", s)
	}
	if !strings.Contains(s, "20") || !strings.Contains(s, ":") {
		t.Fatalf("в строке лога ожидался временной префикс, получено: %q", s)
	}

	// Закрытый журнал → отключение файловой записи: строка не должна попасть в файл.
	CloseDebugLog()
	debugf("после закрытия")
	log.Printf("[engine] после закрытия")
	b2, _ := os.ReadFile(path)
	if strings.Contains(string(b2), "после закрытия") {
		t.Fatalf("после CloseDebugLog строка не должна попасть в файл")
	}
}

func TestOrderErrorHaltAutoRecovers(t *testing.T) {
	// "Липкая" пауза из-за ошибок заявок не должна висеть до конца запуска:
	// при заданном OrderErrorCooldown она снимается сама, давая движку новую попытку.
	// Счёт ошибок ПО ТИКЕРУ: серия одной бумаги не паузит входы по остальным.
	e := &Engine{cfg: EngineConfig{MaxOrderErrors: 2, OrderErrorCooldown: 5 * time.Minute}}

	// Две подряд ошибки по A → пауза по A; у B своей серии нет.
	e.noteOrderError(Action{Ticker: "A"})
	e.noteOrderError(Action{Ticker: "A"})
	if halted, _ := e.ErrHalted("A"); !halted {
		t.Fatalf("после 2 ошибок пауза входов по A должна быть включена")
	}
	if halted, _ := e.ErrHalted("B"); halted {
		t.Fatalf("ошибки по A не должны паузить входы по B")
	}

	// Истёк кулдаун — пауза снимается автоматически, счётчик сбрасывается.
	e.mu.Lock()
	e.errHaltAtBy["A"] = time.Now().Add(-10 * time.Minute) // кулдаун (5м) давно прошёл
	e.mu.Unlock()
	if halted, why := e.ErrHalted("A"); halted {
		t.Fatalf("по истечении кулдауна пауза должна сняться, осталось: %s", why)
	}
	e.mu.Lock()
	streak := e.errStreakBy["A"]
	halted := e.errHaltedBy["A"]
	e.mu.Unlock()
	if streak != 0 || halted {
		t.Fatalf("после автовосстановления счётчик должен сброситься (streak=%d halted=%v)", streak, halted)
	}

	// При cooldown == 0 автовосстановления нет: пауза держится.
	e2 := &Engine{cfg: EngineConfig{MaxOrderErrors: 1, OrderErrorCooldown: 0}}
	e2.noteOrderError(Action{Ticker: "A"})
	if halted, _ := e2.ErrHalted("A"); !halted {
		t.Fatalf("при OrderErrorCooldown=0 пауза должна держаться")
	}
}
