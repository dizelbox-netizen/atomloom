package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/strictjson"
)

// Файл web_trade.go — торговые POST-обработчики дашборда: пополнение депозита,
// покупка/продажа/быстрая продажа и ручные заявки из интерфейса.

// apiPostHandler — общий обработчик мутирующих POST-эндпоинтов: разбирает тело,
// вызывает fn, при ошибке отвечает 400, при успехе подтверждает известный результат.
// Контекст запроса передаётся в fn, чтобы выполняемая заявка отменялась вместе с запросом.
func (d *dashboard) apiPostHandler(fn func(ctx context.Context, body []byte) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
		if err != nil || len(body) > 1<<20 {
			http.Error(w, "ошибка чтения тела", http.StatusBadRequest)
			return
		}
		if err := fn(r.Context(), body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// The mutation is already acknowledged. A market-wide refresh must not
		// delay that acknowledgement or outlive the request. Normal refresh/SSE
		// and the next account GET publish current broker observations.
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
	return fmt.Errorf("брокер не подключён: локальное пополнение удалено")
}

func (d *dashboard) handleBuy(ctx context.Context, body []byte) error {
	var in struct {
		PositionRef string  `json:"positionRef"`
		Ticker      string  `json:"ticker"`
		Qty         int     `json:"qty"`
		Price       float64 `json:"price"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	if d.liveBroker() {
		qty := in.Qty
		if lot := d.br.Lot(in.Ticker); lot <= 0 || qty <= 0 || qty%lot != 0 {
			return fmt.Errorf("%s: количество должно быть положительным и кратным лоту (%d шт)", in.Ticker, lot)
		}
		if in.Price <= 0 {
			return fmt.Errorf("укажите цену лимитной заявки (в поле «Цена»)")
		}
		if err := d.placeManual(ctx, true, in.Ticker, qty, in.Price, "ручная покупка из веб-интерфейса", in.PositionRef); err != nil {
			return friendlyOrderErr(in.Ticker, err)
		}
		return nil
	}
	return fmt.Errorf("брокер не подключён: локальное исполнение удалено")
}

func (d *dashboard) handleSell(ctx context.Context, body []byte) error {
	var in struct {
		Ticker      string `json:"ticker"`
		Qty         int    `json:"qty"`
		PositionRef string `json:"positionRef"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.reduceObservedPosition(ctx, in.Ticker, in.Qty, "long", in.PositionRef)
}

// Explicit side makes a stale portfolio row fail closed instead of becoming a
// trade in the other direction. Legacy sell endpoints keep their sell semantics.
func (d *dashboard) handleReducePosition(ctx context.Context, body []byte) error {
	var in struct {
		Ticker      string          `json:"ticker"`
		Qty         int             `json:"qty"`
		Side        string          `json:"side"`
		PositionRef string          `json:"positionRef"`
		LimitPrice  json.RawMessage `json:"limitPrice"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	if len(in.LimitPrice) != 0 {
		var limit float64
		if err := json.Unmarshal(in.LimitPrice, &limit); err != nil {
			return fmt.Errorf("некорректная лимитная цена")
		}
		if !d.liveBroker() || d.eng == nil {
			return fmt.Errorf("торговый движок или брокер недоступен: заявка не отправлена")
		}
		if in.PositionRef == "" {
			return positionReferenceError()
		}
		if err := d.eng.ReduceObservedLimitPosition(ctx, in.Ticker, in.Qty, in.Side, in.PositionRef, limit); err != nil {
			return friendlyOrderErr(in.Ticker, err)
		}
		return nil
	}
	return d.reduceObservedPosition(ctx, in.Ticker, in.Qty, in.Side, in.PositionRef)
}

func decodePositionBody(body []byte, out any) error {
	if len(body) > 4096 || strictjson.Check(body) != nil {
		return fmt.Errorf("неверный или неоднозначный JSON поручения")
	}
	d := json.NewDecoder(strings.NewReader(string(body)))
	d.DisallowUnknownFields()
	return d.Decode(out)
}

func (d *dashboard) handleReconcileQuantity(ctx context.Context, body []byte) error {
	var in struct {
		Ticker  string `json:"ticker"`
		Account string `json:"account"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return err
	}
	if d.eng == nil {
		return fmt.Errorf("движок недоступен")
	}
	return d.eng.ReconcileJournalQuantity(ctx, in.Ticker, in.Account)
}

func (d *dashboard) handleVerifyImportedQuantity(ctx context.Context, body []byte) error {
	var in struct {
		Ticker  string `json:"ticker"`
		Account string `json:"account"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return err
	}
	if d.eng == nil {
		return fmt.Errorf("движок недоступен")
	}
	return d.eng.VerifyImportedJournalQuantity(ctx, in.Ticker, in.Account)
}

func (d *dashboard) handleReconcileAdaptiveAttribution(ctx context.Context, body []byte) error {
	var in struct {
		Account string `json:"account"`
		TradeID string `json:"tradeId"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return err
	}
	if d.eng == nil {
		return fmt.Errorf("движок недоступен")
	}
	return d.eng.ReconcileAdaptiveAttribution(ctx, in.Account, in.TradeID)
}

func (d *dashboard) handleReconcileStartupRead(ctx context.Context, body []byte) error {
	var in struct {
		Account string `json:"account"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return err
	}
	if d.eng == nil {
		return fmt.Errorf("движок недоступен")
	}
	return d.eng.ReconcileStartupRead(ctx, in.Account)
}

func (d *dashboard) reduceObservedPosition(ctx context.Context, ticker string, qty int, side, reference string) error {
	if !d.liveBroker() {
		return fmt.Errorf("брокер не подключён: локальное исполнение удалено")
	}
	if d.eng == nil {
		return fmt.Errorf("торговый движок недоступен: заявка не отправлена")
	}
	if reference == "" {
		return positionReferenceError()
	}
	if err := d.eng.ReduceObservedPosition(ctx, ticker, qty, side, reference); err != nil {
		return friendlyOrderErr(ticker, err)
	}
	return nil
}

func (d *dashboard) quotePrice(ticker string) float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, q := range d.quotes {
		if q.Ticker == ticker {
			if sourceQuotePriceIssue(q, time.Now(), d.liveBroker()) != "" {
				return 0
			}
			return q.Price
		}
	}
	return 0
}

func (d *dashboard) handleQuickSell(ctx context.Context, body []byte) error {
	var in struct {
		Ticker      string `json:"ticker"`
		Qty         int    `json:"qty"`
		PositionRef string `json:"positionRef"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.reduceObservedPosition(ctx, in.Ticker, in.Qty, "long", in.PositionRef)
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

func (d *dashboard) placeManual(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason string, references ...string) error {
	debugf("ручная заявка: %s %d шт по %.2f (%s)", ticker, qty, price, reason)
	if d.eng != nil {
		ref := ""
		if len(references) == 1 {
			ref = references[0]
		}
		return d.eng.ManualObservedOrder(ctx, isBuy, ticker, qty, price, reason, ref)
	}
	return fmt.Errorf("торговый движок недоступен: заявка не отправлена")
}
