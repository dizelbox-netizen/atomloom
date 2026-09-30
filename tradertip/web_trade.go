package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"tradertip/internal/broker"
)

// Файл web_trade.go — торговые POST-обработчики дашборда: пополнение депозита,
// покупка/продажа/быстрая продажа и ручные заявки из интерфейса.

// apiPostHandler — общий обработчик мутирующих POST-эндпоинтов: разбирает тело,
// вызывает fn, при ошибке отвечает 400, при успехе — принудительно обновляет снимок.
// Контекст запроса передаётся в fn, чтобы выполняемая заявка отменялась вместе с запросом.
func (d *dashboard) apiPostHandler(fn func(ctx context.Context, body []byte) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "ошибка чтения тела", http.StatusBadRequest)
			return
		}
		if err := fn(r.Context(), body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		d.refreshOnce(d.ctx)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
}

func (d *dashboard) handleDeposit(ctx context.Context, body []byte) error {
	if d.liveBroker() {
		// Боевая торговля или песочница Т-Инвестиций: баланс там живёт на счёте брокера,
		// а не в локальном paper-портфеле. В песочнице пополняем виртуальный счёт через
		// SandboxPayIn; в боевом контуре менять баланс нельзя — только брокер/переводы.
		if tb, ok := d.br.(*broker.Tinkoff); ok {
			var in struct {
				Amount float64 `json:"amount"`
			}
			if err := json.Unmarshal(body, &in); err != nil {
				return fmt.Errorf("неверный JSON: %w", err)
			}
			return tb.SandboxTopUp(ctx, in.Amount)
		}
		return fmt.Errorf("при реальной торговле баланс берётся из API счёта — менять его нельзя")
	}
	var in struct {
		Amount float64 `json:"amount"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.pf.SetDeposit(in.Amount)
}

func (d *dashboard) handleBuy(ctx context.Context, body []byte) error {
	var in struct {
		Ticker string  `json:"ticker"`
		Qty    int     `json:"qty"`
		Price  float64 `json:"price"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	if d.liveBroker() {
		qty := roundToLot(d.br.Lot(in.Ticker), in.Qty)
		if qty <= 0 {
			return fmt.Errorf("%s: %d шт меньше одного лота (%d шт)", in.Ticker, in.Qty, d.br.Lot(in.Ticker))
		}
		if in.Price <= 0 {
			return fmt.Errorf("укажите цену лимитной заявки (в поле «Цена»)")
		}
		if err := d.placeManual(ctx, true, in.Ticker, qty, in.Price, "ручная покупка из веб-интерфейса"); err != nil {
			return friendlyOrderErr(in.Ticker, err)
		}
		return nil
	}
	return d.pf.Buy(in.Ticker, in.Qty, in.Price)
}

func (d *dashboard) handleSell(ctx context.Context, body []byte) error {
	var in struct {
		Ticker string `json:"ticker"`
		Qty    int    `json:"qty"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.sellPosition(ctx, in.Ticker, in.Qty, "ручная продажа из веб-интерфейса")
}

func (d *dashboard) sellPosition(ctx context.Context, ticker string, qty int, reason string) error {
	if d.liveBroker() {
		qty := roundToLot(d.br.Lot(ticker), qty)
		if qty <= 0 {
			return fmt.Errorf("%s: %d шт меньше одного лота (%d шт)", ticker, qty, d.br.Lot(ticker))
		}
		if err := d.placeManual(ctx, false, ticker, qty, 0, reason); err != nil {
			return friendlyOrderErr(ticker, err)
		}
		return nil
	}
	// Для бумажного портфеля ценой открытия (в т.ч. шорта) берём текущую по рынку.
	return d.pf.Sell(ticker, qty, d.quotePrice(ticker))
}

func (d *dashboard) quotePrice(ticker string) float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, q := range d.quotes {
		if q.Ticker == ticker {
			return q.Price
		}
	}
	return 0
}

func (d *dashboard) handleQuickSell(ctx context.Context, body []byte) error {
	var in struct {
		Ticker string `json:"ticker"`
		Qty    int    `json:"qty"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	// Снимаем текущие заявки по акции. Частичный/неудачный отзыв не блокирует продажу —
	// просто логируем; висящие заявки движок снимет в следующем цикле (expireWorking).
	if d.eng != nil {
		n, err := d.eng.CancelTicker(in.Ticker)
		if err != nil {
			fmt.Printf("[web] быстрая продажа: снято заявок по %s: %d (остальные с ошибкой): %v\n", in.Ticker, n, err)
		} else {
			debugf("быстрая продажа: снято заявок по %s: %d", in.Ticker, n)
		}
	}
	return d.sellPosition(ctx, in.Ticker, in.Qty, "быстрая продажа из веб-интерфейса")
}

func roundToLot(lot, qty int) int {
	if lot <= 0 {
		return qty
	}
	return (qty / lot) * lot
}

func friendlyOrderErr(ticker string, err error) error {
	msg := err.Error()
	if code, ok := parseTinkoffCode(msg); ok {
		if e, known := tinkoffErrCodes[code]; known {
			s := fmt.Sprintf("%s: заявка отклонена — код %d: %s", ticker, code, e.Desc)
			if e.Hint != "" {
				s += " " + e.Hint
			}
			return fmt.Errorf("%s", s)
		}
		// Код есть, но он не из нашего справочника — показываем код и исходный текст.
		return fmt.Errorf("%s: заявка отклонена (код %d): %s", ticker, code, msg)
	}
	if strings.Contains(msg, "недостаточно") || strings.Contains(msg, "INSUFFICIENT") {
		return fmt.Errorf("%s: недостаточно свободных средств на счёте", ticker)
	}
	return err
}

func (d *dashboard) placeManual(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason string) error {
	debugf("ручная заявка: %s %d шт по %.2f (%s)", ticker, qty, price, reason)
	if d.eng != nil {
		return d.eng.ManualOrder(ctx, isBuy, ticker, qty, price, reason)
	}
	var o *broker.Order
	var err error
	if isBuy {
		o, err = d.br.Buy(ticker, qty, price)
	} else {
		o, err = d.br.Sell(ticker, qty, price)
	}
	if err != nil {
		return err
	}
	if d.jn != nil {
		st := broker.StatusWorking
		if o != nil && o.Status != "" {
			st = o.Status
		}
		d.jn.Add(broker.Entry{Ticker: ticker, IsBuy: isBuy, Shares: qty, Price: price,
			FillPrice: price, Status: st, Message: reason})
	}
	return nil
}
