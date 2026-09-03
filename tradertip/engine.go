package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// Action — решение автоторгового движка по одной бумаге.
type Action struct {
	Ticker string
	IsBuy  bool
	Shares int
	Price  float64 // лимитная цена (<=0 — рыночная)
	Reason string
}

// EngineConfig — настройки принятия решений (без состояния).
type EngineConfig struct {
	TakeProfit bool          // продавать также при достижении TakeProfit
	Cooldown   time.Duration // не пере-открывать покупку по бумаге чаще этого интервала
	MaxShare   float64       // верхняя доля свободного капитала на одну бумагу
	// Manual — не исполнять заявки автоматически, а выводить их в список
	// «предложенных» и ждать ручного подтверждения в веб-интерфейсе.
	Manual bool
}

// PendingOrder — заявка, предложенная движком (в ручном режиме — на
// подтверждение) либо уже выставленная на брокерском счёте. Хранит актуальный
// статус исполнения, чтобы секция «Заявки и автоторговля» отражала реальное
// состояние заявки на бирже.
type PendingOrder struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Ticker  string    `json:"ticker"`
	IsBuy   bool      `json:"isBuy"`
	Shares  int       `json:"shares"`
	Price   float64   `json:"price"`
	Reason  string    `json:"reason"`
	Status  string    `json:"status"` // предложена | в работе | исполнена | отменена | ошибка | частично исполнена
	// OrderID — биржевой идентификатор заявки, присвоенный брокерским API
	// (пустой, пока заявка ещё не выставлена на счёт).
	OrderID string `json:"orderId,omitempty"`
}

// Engine — автоторговый движок: получает сигналы стратегии по всему списку,
// сводит с реальными позициями и свободными деньгами брокера и исполняет
// решения (в ручном режиме — после подтверждения в веб-интерфейсе). Движок
// опирается на блоки: риски (стоп/тейк, лимит позиции, дневной стоп), исполнение
// (комиссии/спред) и адаптацию (режим рынка).
type Engine struct {
	cfg EngineConfig
	br  broker.Broker
	jn  *broker.Journal

	rk       *risk.Engine        // блок рисков (может быть nil → default)
	cost     execution.CostModel // модель издержек исполнения
	regimeOn bool                // учитывать режим рынка при размере позиции
	iday     *intraday.Session   // блок внутридневной торговли (nil → выключен)

	mu        sync.Mutex
	manual    bool
	lastTrade map[string]time.Time // тикер -> время последней покупки (для cooldown)
	pending   []*PendingOrder      // предложенные/обработанные заявки текущей сессии
	nextOrdID int
}

// NewEngine создаёт движок. Стартовый режим исполнения берётся из cfg.Manual.
// rk — рисковый движок (nil → конфиг по умолчанию), cost — модель издержек.
func NewEngine(cfg EngineConfig, br broker.Broker, jn *broker.Journal, rk *risk.Engine, cost execution.CostModel, regimeOn bool) *Engine {
	if rk == nil {
		rk = risk.New(risk.DefaultConfig())
	}
	return &Engine{cfg: cfg, br: br, jn: jn, manual: cfg.Manual,
		rk: rk, cost: cost, regimeOn: regimeOn,
		lastTrade: map[string]time.Time{}}
}

// RiskState возвращает копию текущего состояния рискового движка.
func (e *Engine) RiskState() risk.State { return e.rk.State() }

// RiskConfig возвращает копию конфигурации рискового движка.
func (e *Engine) RiskConfig() risk.Config { return e.rk.Config() }

// SetIntraday подключает блок внутридневной торговли (nil — выключить).
func (e *Engine) SetIntraday(s *intraday.Session) { e.iday = s }

// Intraday возвращает подключённый блок внутридневной торговли (nil — выключен).
func (e *Engine) Intraday() *intraday.Session { return e.iday }

// decide — чистая функция принятия решения. По котировкам (quotes, уже после
// baseQuote: Price/Score/Signal/StopLoss/TakeProfit), текущим позициям pos и
// свободным деньгам free возвращает список действий. lastTrade/lot используется
// для cooldown и лотности.
func decide(cfg EngineConfig, quotes []Quote, pos map[string]int, free float64,
	lot func(string) int, lastTrade map[string]time.Time, now time.Time) []Action {

	var acts []Action
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		held := pos[q.Ticker]
		l := lot(q.Ticker)
		if l < 1 {
			l = 1
		}

		// Защитный стоп: падение ниже StopLoss → немедленная продажа всего.
		if held > 0 && q.StopLoss > 0 && q.Price <= q.StopLoss {
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: fmt.Sprintf("стоп-лосс (цена %.2f ≤ %.2f)", q.Price, q.StopLoss)})
			continue
		}

		// Тейк-профит (по желанию).
		if held > 0 && cfg.TakeProfit && q.TakeProfit > 0 && q.Price >= q.TakeProfit {
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: fmt.Sprintf("тейк-профит (цена %.2f ≥ %.2f)", q.Price, q.TakeProfit)})
			continue
		}

		// Сигнал продажи — только по бумагам в наличии.
		if held > 0 && q.Signal == strategy.Sell {
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: q.SellLimit, Reason: "сигнал продажи"})
			continue
		}

		// Сигнал покупки — только по бумагам не в портфеле и с учётом cooldown.
		if held == 0 && q.Signal == strategy.Buy && q.Score > 0 {
			if lt, ok := lastTrade[q.Ticker]; ok && cfg.Cooldown > 0 && now.Sub(lt) < cfg.Cooldown {
				continue // ещё не прошёл интервал между покупками
			}
			// Лимит капитала на одну бумагу + ограничение свободными деньгами.
			budget := free * cfg.MaxShare
			if budget <= 0 || free <= 0 {
				continue
			}
			if budget > free {
				budget = free
			}
			shares := int(budget/q.Price/float64(l)) * l
			if shares <= 0 {
				continue
			}
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: shares,
				Price: q.BuyLimit, Reason: "сигнал покупки"})
		}
	}
	return acts
}

// Cycle — один цикл движка: получить котировки по всем бумагам, позиции и
// остаток, принять решения и исполнить их.
func (e *Engine) Cycle(ctx context.Context, client *moex.Client, ind strategy.Indicator,
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64) {

	quotes := fetchAllQuotes(ctx, client, ind, stocks, interval, daysBack, buyBuf, sellBuf)
	posList, err := e.br.Positions()
	if err != nil {
		log.Printf("[engine] позиции: %v", err)
		return
	}
	free, err := e.br.Balance()
	if err != nil {
		log.Printf("[engine] остаток: %v", err)
		return
	}
	pos := make(map[string]int, len(posList))
	priceBy := make(map[string]float64, len(quotes))
	for _, p := range posList {
		pos[p.Ticker] = p.Qty
	}
	for _, q := range quotes {
		if q.Price > 0 {
			priceBy[q.Ticker] = q.Price
		}
	}

	// Обновляем статусы ранее выставленных заявок («в работе» → «исполнена»),
	// чтобы секция «Заявки и автоторговля» отражала фактическое исполнение.
	e.refreshWorking(ctx)

	now := time.Now()
	// Капитал = свободные + стоимость позиций — для учёта дневной просадки.
	holdings := 0.0
	for t, qty := range pos {
		holdings += float64(qty) * priceBy[t]
	}
	e.rk.Update(free+holdings, now)
	canEnter := e.rk.CanEnter(now)

	e.mu.Lock()
	lastTrade := make(map[string]time.Time, len(e.lastTrade))
	for k, v := range e.lastTrade {
		lastTrade[k] = v
	}
	e.mu.Unlock()

	acts := decide(e.cfg, quotes, pos, free, e.br.Lot, lastTrade, now)

	// Внутридневной режим «максимального выхода до закрытия дня»: когда наступает
	// зона выхода (ExitBefore до закрытия MOEX), принудительно закрываем все
	// удерживаемые позиции, кроме разрешённых держать через ночь и тех, что уже
	// закрываются в этом цикле. Рыночная цена (Price=0) гарантирует заполнение.
	if e.iday != nil && e.iday.ExitZone(now) {
		acts = forceIntradayExit(e.iday, pos, acts)
	}

	for _, a := range acts {
		if a.IsBuy {
			// Блок рисков: не открываем новые позиции, если робот остановлен,
			// рынок закрыт или сегодня «чёрная» дата. Защитные продажи и стопы
			// не блокируются никогда.
			if !canEnter.Allow {
				log.Printf("[engine] пропуск покупки %s: %s", a.Ticker, canEnter.Reason)
				continue
			}
			// Внутридневной режим: новые входы разрешены только в торговые часы и
			// вне зоны запрета перед закрытием.
			if e.iday != nil {
				if ok, why := e.iday.EntryAllowed(now); !ok {
					log.Printf("[engine] пропуск покупки %s: %s", a.Ticker, why)
					continue
				}
			}
			a = applyRiskToBuy(e, a, quotes, free)
			if a.Shares <= 0 {
				continue
			}
		}
		if e.isManual() {
			e.propose(a) // ручной режим: выводим в список на подтверждение
		} else {
			e.place(ctx, a, nil) // создаём заявку на счёте через API и отслеживаем её
		}
	}
}

// forceIntradayExit дополняет список действий принудительными продажами позиций,
// которые не удерживаются через ночь и ещё не закрываются в этом цикле, — рыночной
// ценой (Price=0), чтобы гарантированно выйти из сделок до закрытия торгового дня.
func forceIntradayExit(s *intraday.Session, pos map[string]int, acts []Action) []Action {
	if s == nil {
		return acts
	}
	closing := map[string]bool{}
	for _, a := range acts {
		if !a.IsBuy {
			closing[a.Ticker] = true
		}
	}
	for t, qty := range pos {
		if qty > 0 && !closing[t] && !s.HoldOvernight(t) {
			acts = append(acts, Action{Ticker: t, IsBuy: false, Shares: qty,
				Price: 0, Reason: "выход до закрытия дня"})
		}
	}
	return acts
}

// applyRiskToBuy пересчитывает размер покупки по рисковому движку (риск на сделку
// + лимит позиции) и применяет множитель режима рынка (в волатильность — меньше).
func applyRiskToBuy(e *Engine, a Action, quotes []Quote, free float64) Action {
	for i := range quotes {
		q := &quotes[i]
		if q.Ticker != a.Ticker || q.Price <= 0 {
			continue
		}
		stopDist := e.rk.Config().StopPct // запас, если стоп не посчитан
		if q.StopLoss > 0 && q.Price > q.StopLoss {
			stopDist = (q.Price - q.StopLoss) / q.Price
		}
		shares, why := e.rk.PositionSize(q.Price, stopDist, free)
		if e.regimeOn && q.SizeFactor > 0 {
			shares = int(float64(shares) * q.SizeFactor)
		}
		a.Shares = shares
		a.Price = q.BuyLimit
		if shares > 0 {
			a.Reason = fmt.Sprintf("сигнал покупки — %s", why)
		}
		break
	}
	return a
}

// Orders возвращает копию всех отслеживаемых заявок текущей сессии (предложенные,
// в работе, исполненные, отменённые), новые — последними.
func (e *Engine) Orders() []*PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*PendingOrder, 0, len(e.pending))
	for _, p := range e.pending {
		cp := *p
		out = append(out, &cp)
	}
	return out
}

// refreshWorking опрашивает брокера о статусах выставленных заявок, которые ещё
// не исполнились, и обновляет их в списке.
func (e *Engine) refreshWorking(ctx context.Context) {
	e.mu.Lock()
	var working []*PendingOrder
	for _, p := range e.pending {
		if (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			working = append(working, p)
		}
	}
	e.mu.Unlock()
	for _, p := range working {
		st, err := e.br.OrderStatus(p.OrderID)
		if err != nil {
			log.Printf("[engine] статус заявки %s: %v", p.OrderID, err)
			continue
		}
		// Нормируем статус брокера к внутреннему и, если заявка исполнилась,
		// запоминаем время покупки для cooldown.
		internal := mapStatus(st)
		e.mu.Lock()
		p.Status = internal
		if internal == statusFilled && p.IsBuy {
			e.lastTrade[p.Ticker] = time.Now()
		}
		e.mu.Unlock()
		if internal != st {
			log.Printf("[engine] заявка %s %s %s: %s", p.Ticker, arrow(p.IsBuy), p.OrderID, internal)
		}
	}
	_ = ctx
}

// mapStatus приводит статус, сообщённый брокером, к внутреннему статусу движка.
func mapStatus(brStatus string) string {
	switch brStatus {
	case broker.StatusFilled:
		return statusFilled
	case broker.StatusPartial:
		return statusPartial
	case broker.StatusRejected:
		return statusError
	default:
		return statusWorking
	}
}

// isManual возвращает текущий режим исполнения (подтверждать вручную).
func (e *Engine) isManual() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.manual
}

// SetManual переключает режим исполнения: true — вручную, false — автоматически.
func (e *Engine) SetManual(m bool) {
	e.mu.Lock()
	e.manual = m
	e.mu.Unlock()
}

// Manual возвращает текущий режим (true — подтверждать вручную).
func (e *Engine) Manual() bool { return e.isManual() }

// Status записи в журнале/списке.
const (
	statusProposed = "предложена"         // вручную на подтверждение (на счёт не ушла)
	statusWorking  = broker.StatusWorking // выставлена на бирже, исполняется
	statusPartial  = broker.StatusPartial // частично исполнена на бирже
	statusFilled   = broker.StatusFilled  // полностью исполнена
	statusCanceled = "отменена"
	statusError    = "ошибка"
)

// propose добавляет заявку в список «предложенных» (вручную на подтверждение).
// Если для того же тикера и направления уже есть предложенная заявка, она
// обновляется (а не дублируется), чтобы движок не плодил одинаковые заявки.
func (e *Engine) propose(a Action) {
	e.mu.Lock()
	for _, p := range e.pending {
		if p.Status == statusProposed && p.Ticker == a.Ticker && p.IsBuy == a.IsBuy {
			p.Shares = a.Shares
			p.Price = a.Price
			p.Reason = a.Reason
			p.Created = time.Now()
			e.mu.Unlock()
			return
		}
	}
	e.nextOrdID++
	po := &PendingOrder{
		ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Shares: a.Shares, Price: a.Price,
		Reason: a.Reason, Status: statusProposed,
	}
	e.pending = append(e.pending, po)
	e.mu.Unlock()
	log.Printf("[engine] предложена %s: %s %d шт (%.2f) — %s", po.ID, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
	e.jn.Add(broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Shares: a.Shares, Price: a.Price,
		Status: statusProposed, Message: a.Reason})
}

// PendingOrders возвращает копию списка «предложенных» заявок.
func (e *Engine) PendingOrders() []*PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*PendingOrder, 0, len(e.pending))
	for _, p := range e.pending {
		if p.Status == statusProposed {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out
}

// Confirm исполняет предложенную заявку (по id) и помечает её как исполненную.
func (e *Engine) Confirm(ctx context.Context, id string) error {
	e.mu.Lock()
	var po *PendingOrder
	for _, p := range e.pending {
		if p.ID == id {
			po = p
			break
		}
	}
	if po == nil {
		e.mu.Unlock()
		return fmt.Errorf("заявка %s не найдена", id)
	}
	if po.Status != statusProposed {
		e.mu.Unlock()
		return fmt.Errorf("заявка %s уже обработана (%s)", id, po.Status)
	}
	act := Action{Ticker: po.Ticker, IsBuy: po.IsBuy, Shares: po.Shares, Price: po.Price, Reason: po.Reason}
	e.mu.Unlock()

	// Выставляем заявку на брокерский счёт через API; po получит фактический
	// статус исполнения (в работе / исполнена / ошибка).
	e.place(ctx, act, po)
	return nil
}

// Cancel отменяет предложенную заявку.
func (e *Engine) Cancel(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if p.ID == id {
			if p.Status != statusProposed {
				return fmt.Errorf("заявка %s уже обработана (%s)", id, p.Status)
			}
			p.Status = statusCanceled
			return nil
		}
	}
	return fmt.Errorf("заявка %s не найдена", id)
}

// place выставляет заявку на брокерский счёт через API и отслеживает её: создаёт
// (или обновляет, если передан ref) запись в списке заявок с фактическим статусом
// исполнения, сообщённым брокером, и фиксирует событие в журнале.
func (e *Engine) place(ctx context.Context, a Action, ref *PendingOrder) {
	// Блок исполнения: цена исполнения с учётом спреда/скольжения и комиссия.
	fill, fung := e.cost.TotalCost(a.Price, a.Shares, a.IsBuy)
	ent := broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Shares: a.Shares, Price: a.Price,
		FillPrice: fill, Commission: fung, Message: a.Reason}
	var o *broker.Order
	var err error
	if a.IsBuy {
		o, err = e.br.Buy(a.Ticker, a.Shares, a.Price)
	} else {
		o, err = e.br.Sell(a.Ticker, a.Shares, a.Price)
	}
	if err != nil {
		ent.Status = statusError
		ent.Message = a.Reason + " — ошибка: " + err.Error()
		e.record(a, ref, statusError, "")
		log.Printf("[engine] ошибка %s %s: %v", arrow(a.IsBuy), a.Ticker, err)
		e.jn.Add(ent)
		return
	}
	brokerID := ""
	st := statusFilled
	if o != nil {
		brokerID = o.ID
		ent.OrderID = o.ID
		st = mapStatus(o.Status)
	}
	// Покупка, которая сразу исполнилась, запоминается для cooldown.
	if st == statusFilled && a.IsBuy {
		e.mu.Lock()
		e.lastTrade[a.Ticker] = time.Now()
		e.mu.Unlock()
	}
	e.record(a, ref, st, brokerID)
	log.Printf("[engine] %s %s %d шт → %s (заявка %s)", arrow(a.IsBuy), a.Ticker, a.Shares, st, brokerID)
	ent.Status = st
	e.jn.Add(ent)
}

// record создаёт новую отслеживаемую заявку в списке движка либо обновляет
// статус уже существующей (ref).
func (e *Engine) record(a Action, ref *PendingOrder, st, brokerID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ref != nil {
		ref.Status = st
		if brokerID != "" {
			ref.OrderID = brokerID
		}
		return
	}
	e.nextOrdID++
	po := &PendingOrder{
		ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Shares: a.Shares, Price: a.Price,
		Reason: a.Reason, Status: st, OrderID: brokerID,
	}
	e.pending = append(e.pending, po)
}

func arrow(buy bool) string {
	if buy {
		return "ПОКУПАЮ"
	}
	return "ПРОДАЮ"
}

// fetchAllQuotes — параллельно загружает свечи по всем бумагам и считает
// baseQuote (цену, сигнал, балл, стоп/цель, лимиты).
func fetchAllQuotes(ctx context.Context, client *moex.Client, ind strategy.Indicator,
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64) []Quote {

	quotes := make([]Quote, len(stocks))
	from := time.Now().AddDate(0, 0, -daysBack)
	var wg sync.WaitGroup
	for i, s := range stocks {
		wg.Add(1)
		go func(i int, s Stock) {
			defer wg.Done()
			candles, err := client.Candles(ctx, s.Ticker, interval, from, time.Now())
			if err != nil {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Error: err.Error()}
				return
			}
			quotes[i] = baseQuote(ind, s, candles, buyBuf, sellBuf)
		}(i, s)
	}
	wg.Wait()
	return quotes
}

// runTrade — автоторговый цикл: каждые refresh делает Cycle до отмены ctx.
func runTrade(ctx context.Context, client *moex.Client, ind strategy.Indicator, stocks []Stock, e *Engine,
	refresh time.Duration, interval, daysBack int, buyBuf, sellBuf float64) {

	log.Printf("[engine] автоторговля запущена: брокер %s, цикл %v", e.br.Name(), refresh)
	for {
		select {
		case <-ctx.Done():
			log.Printf("[engine] остановка")
			return
		default:
		}
		e.Cycle(ctx, client, ind, stocks, interval, daysBack, buyBuf, sellBuf)
		select {
		case <-ctx.Done():
			log.Printf("[engine] остановка")
			return
		case <-time.After(refresh):
		}
	}
}

// paperBroker — адаптер существующего локального портфеля к интерфейсу Broker.
// Позволяет прогонять автоторговлю на «бумаге» без API.
type paperBroker struct {
	pf *Portfolio
}

func (p *paperBroker) Name() string { return "paper" }

func (p *paperBroker) Accounts() ([]broker.Account, error) {
	return []broker.Account{{ID: "paper", Name: "бумажный портфель"}}, nil
}

func (p *paperBroker) Positions() ([]broker.Position, error) {
	ps := p.pf.Snapshot()
	out := make([]broker.Position, 0, len(ps))
	for _, po := range ps {
		out = append(out, broker.Position{Ticker: po.Ticker, Qty: po.Qty, AvgPrice: po.AvgPrice})
	}
	return out, nil
}

func (p *paperBroker) Balance() (float64, error) { return p.pf.GetDeposit(), nil }

func (p *paperBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	if err := p.pf.Buy(ticker, shares, limit); err != nil {
		return nil, err
	}
	return &broker.Order{Ticker: ticker, IsBuy: true, Shares: shares, Price: limit, Status: broker.StatusFilled}, nil
}

func (p *paperBroker) Sell(ticker string, shares int, limit float64) (*broker.Order, error) {
	if err := p.pf.Sell(ticker, shares); err != nil {
		return nil, err
	}
	return &broker.Order{Ticker: ticker, IsBuy: false, Shares: shares, Price: limit, Status: broker.StatusFilled}, nil
}

// OrderStatus — у «бумажного» портфеля исполнение происходит мгновенно.
func (p *paperBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }

func (p *paperBroker) Lot(string) int { return 1 }
