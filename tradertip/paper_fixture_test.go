package main

// Test-only broker simulator. It is excluded from every application binary
// and cannot be selected through the CLI or web API.

import (
	"fmt"
	"math"
	"sync"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

type paperBroker struct {
	mu        sync.Mutex
	pf        *Portfolio
	lots      map[string]int
	cost      execution.CostModel
	leverage  float64
	nextOrder int
}

// SetCost подключает модель издержек к бумажному исполнению: без нее paper-счет
// завышал результат относительно живого брокера.
func (p *paperBroker) SetCost(cost execution.CostModel) { p.cost = cost }

// SetLeverage задает плечо для проверки маржи коротких позиций.
func (p *paperBroker) SetLeverage(lev float64) {
	if lev < 1 {
		lev = 1
	}
	p.leverage = lev
}

func (p *paperBroker) shortLeverage() float64 {
	if p.leverage < 1 {
		return 1
	}
	return p.leverage
}

// freeMargin — капитал, доступный под новую маржевую позицию. Длинные позиции
// уменьшают его по цене входа, короткие — по марже. Это не equity: у шорта
// proceeds компенсируются займом и не могут использоваться второй раз.
func (p *paperBroker) freeMargin() float64 {
	free := p.pf.GetDeposit()
	lev := p.shortLeverage()
	for _, pos := range p.pf.Snapshot() {
		if pos.Qty > 0 {
			free -= float64(pos.Qty) * pos.AvgPrice
		} else if pos.Qty < 0 {
			free -= float64(-pos.Qty) * pos.AvgPrice / lev
		}
	}
	if free < 0 {
		free = 0
	}
	return free
}

// SetLots задаёт реальные лоты MOEX. Без них бумажный портфель разрешал бы сделки
// по одному инструменту там, где реальный счёт требует целый лот.
func (p *paperBroker) SetLots(lots map[string]int) { p.lots = lots }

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

// Balance возвращает свободный капитал бумажного счёта. Deposit в Portfolio —
// общий капитал; если отдать его как баланс, движок добавит к нему позиции второй
// раз и разрешит торговать «воздухом». Лонг уменьшает свободные средства на цену
// входа, короткая продажа дает денежные средства от продажи, а обязательство видно
// как отрицательная позиция в Engine.
func (p *paperBroker) Balance() (float64, error) {
	balance := p.pf.GetDeposit()
	for _, pos := range p.pf.Snapshot() {
		if pos.Qty > 0 {
			balance -= float64(pos.Qty) * pos.AvgPrice
		} else if pos.Qty < 0 {
			balance += float64(-pos.Qty) * pos.AvgPrice
		}
	}
	if balance < 0 {
		balance = 0
	}
	return balance, nil
}

// chargeCommission уменьшает капитал на комиссию. Комиссия теоретически может
// сделать equity отрицательной; в paper-модели ограничиваем нулем, чтобы не
// «оживлять» счет бесконечным кредитом.
func (p *paperBroker) chargeCommission(comm float64) {
	if comm <= 0 {
		return
	}
	_ = p.pf.SetDeposit(math.Max(0, p.pf.GetDeposit()-comm))
}

func (p *paperBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if shares <= 0 {
		return nil, fmt.Errorf("количество должно быть > 0")
	}
	fill := p.cost.FillPrice(limit, true)
	if fill <= 0 {
		return nil, fmt.Errorf("цена должна быть > 0")
	}
	// Paper-брокер не должен «печатать деньги»: проверяем стоимость с комиссией
	// по свободному капиталу. Это защищает и ручные заявки, если движок почему-то
	// не отфильтровал слишком большой объем.
	if bal, err := p.Balance(); err == nil {
		need := fill * float64(shares) * (1 + p.cost.CommissionPct)
		if need > bal+1e-9 {
			return nil, fmt.Errorf("недостаточно свободных средств: нужно %.2f, доступно %.2f", need, bal)
		}
	}
	if err := p.pf.Buy(ticker, shares, fill); err != nil {
		return nil, err
	}
	// Комиссия входит в цену фактического филла; уменьшаем капитал сразу.
	if comm := p.cost.Commission(fill * float64(shares)); comm > 0 {
		p.chargeCommission(comm)
	}
	p.nextOrder++
	return &broker.Order{ID: fmt.Sprintf("test-%d", p.nextOrder), Ticker: ticker, IsBuy: true, Shares: shares, FilledShares: shares, Price: fill, Status: broker.StatusFilled}, nil
}

func (p *paperBroker) Sell(ticker string, shares int, limit float64) (*broker.Order, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// limit здесь — лимитная цена продажи; для paper служит ценой открытия (шорта).
	fill := p.cost.FillPrice(limit, false)
	if fill <= 0 {
		return nil, fmt.Errorf("цена должна быть > 0")
	}
	// Проверяем маржу только для новой/наращиваемой короткой части. Обычная продажа
	// лонга высвобождает деньги и в проверке не нуждается.
	held := p.pf.Held(ticker)
	newShort := shares
	if held > 0 {
		newShort = shares - held
	}
	if newShort > 0 {
		closedLong := 0
		if held > 0 {
			closedLong = shares
			if closedLong > held {
				closedLong = held
			}
		}
		need := fill*float64(newShort)/p.shortLeverage() +
			p.cost.Commission(fill*float64(newShort)) +
			p.cost.Commission(fill*float64(closedLong))
		avail := p.freeMargin()
		// Если заявка сначала закрывает длинную часть, продажа этой части
		// высвобождает деньги и может стать обеспечением для нового шорта.
		if held > 0 {
			avail += float64(held) * fill
		}
		if need > avail+1e-9 {
			return nil, fmt.Errorf("недостаточно маржи для шорта: нужно %.2f, доступно %.2f", need, avail)
		}
	}
	if err := p.pf.Sell(ticker, shares, fill); err != nil {
		return nil, err
	}
	if comm := p.cost.Commission(fill * float64(shares)); comm > 0 {
		p.chargeCommission(comm)
	}
	p.nextOrder++
	return &broker.Order{ID: fmt.Sprintf("test-%d", p.nextOrder), Ticker: ticker, IsBuy: false, Shares: shares, FilledShares: shares, Price: fill, Status: broker.StatusFilled}, nil
}

// OrderStatus — у «бумажного» портфеля исполнение происходит мгновенно.

func (p *paperBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }

// CancelOrder — «бумажные» заявки исполняются сразу и не «висят», отменять нечего.

func (p *paperBroker) CancelOrder(string) error { return nil }

// WorkingOrders — у «бумажного» брокера нет реальных брокерских заявок в работе.

func (p *paperBroker) WorkingOrders() ([]broker.Order, error) { return nil, nil }

func (p *paperBroker) Lot(ticker string) int {
	if lot := p.lots[ticker]; lot > 0 {
		return lot
	}
	return 1
}

// Quote — «бумажный» портфель живого L1 не даёт: считаем в движке по свечам MOEX.

func (p *paperBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{}, broker.ErrNoLiveQuote
}
