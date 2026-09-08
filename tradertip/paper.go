package main

// Файл paper.go — «бумажный» брокер: локальное моделирование депозита и позиций
// поверх portfolio.json, для тестов и режима без Т-Инвестиций.

import "tradertip/internal/broker"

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
	// limit здесь — лимитная цена продажи; для paper служит ценой открытия (шорта).
	if err := p.pf.Sell(ticker, shares, limit); err != nil {
		return nil, err
	}
	return &broker.Order{Ticker: ticker, IsBuy: false, Shares: shares, Price: limit, Status: broker.StatusFilled}, nil
}

// OrderStatus — у «бумажного» портфеля исполнение происходит мгновенно.

func (p *paperBroker) OrderStatus(string) (string, error) { return broker.StatusFilled, nil }

// CancelOrder — «бумажные» заявки исполняются сразу и не «висят», отменять нечего.

func (p *paperBroker) CancelOrder(string) error { return nil }

// WorkingOrders — у «бумажного» брокера нет реальных брокерских заявок в работе.

func (p *paperBroker) WorkingOrders() ([]broker.Order, error) { return nil, nil }

func (p *paperBroker) Lot(string) int { return 1 }

// Quote — «бумажный» портфель живого L1 не даёт: считаем в движке по свечам MOEX.

func (p *paperBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{}, broker.ErrNoLiveQuote
}
