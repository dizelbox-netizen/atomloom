package main

// Файл engine_protect.go — защитная лимитная продажа после покупки. Сразу после
// открытия длинной позиции на реальном счёте выставляется лимитная заявка на продажу
// по цене входа + ProtectPct (например +1.5%): если цена скачком уйдёт вверх — бумага
// мгновенно зафиксирует прибыль. Такая заявка «лежит» в стакане и НЕ снимается движком
// по времени (в отличие от обычных лимиток); её отменяют только при выходе из позиции
// (прежде всего по стоп-лоссу), чтобы она не сработала по закрытой позиции.
//
// Работает там, где лимитная продажа реально «висит» в стакане — на live-брокере
// Т-Инвестиций (на бумажном портфеле paper продажа исполняется сразу по лимитной
// цене, поэтому защиту включать нельзя — иначе позиция закрывалась бы мгновенно).

import (
	"context"
	"fmt"
	"log"
	"time"

	"tradertip/internal/broker"
)

// protectActive — включён ли механизм защитных продаж для этого движка: только при
// явно включённом ProtectTake, положительном ProtectPct и на live-брокере
// Т-Инвестиций (реальный лимитный стакан).
func (e *Engine) protectActive() bool {
	if !e.cfg.ProtectTake || e.cfg.ProtectPct <= 0 {
		return false
	}
	_, ok := e.br.(*broker.Tinkoff)
	return ok
}

// protectTarget — цена защитной лимитной продажи = цена входа × (1 + ProtectPct).
func (e *Engine) protectTarget(avg float64) float64 {
	return avg * (1 + e.cfg.ProtectPct)
}

// ProtectPct — настроенная надбавка защитной продажи (доля: 0.015 = +1.5%). Нужна
// дашборду, чтобы в бейдже защитной заявки показывать процент даже без портфельной
// средней цены (pfAvg может отсутствовать на живом счёте).
func (e *Engine) ProtectPct() float64 { return e.cfg.ProtectPct }

// ensureProtects выставляет защитные лимитные продажи по всем открытым длинным
// позициям, у которых их ещё нет («сразу после покупки» — вызывается в конце каждого
// цикла, после исполнения заявок), и снимает защитные заявки по позициям, которые уже
// закрыты (страховка от висящей заявки по закрытой позиции).
func (e *Engine) ensureProtects() {
	if !e.protectActive() {
		return
	}
	e.mu.Lock()
	longs := make(map[string]float64, 8) // тикер -> средняя цена входа
	for t, lp := range e.ledger {
		if lp != nil && lp.qty > 0 && lp.avg > 0 {
			longs[t] = lp.avg
		}
	}
	var stale []string
	for _, p := range e.pending {
		if p.Protect && (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			if _, ok := longs[p.Ticker]; !ok {
				stale = append(stale, p.Ticker) // позиции больше нет — защиту снимаем
			}
		}
	}
	e.mu.Unlock()

	for _, t := range stale {
		e.cancelProtects(t, "позиция закрыта — защитная продажа снята")
	}
	for t, avg := range longs {
		if len(e.protectsFor(t)) > 0 {
			continue // защитная продажа по этой позиции уже стоит
		}
		e.placeProtect(t, avg)
	}
}

// placeProtect выставляет защитную лимитную продажу позиции по цене входа + ProtectPct.
// Используется прямой вызов place (не propose): это защитный выход и ставка не ждёт
// ручного подтверждения даже в ручном режиме входов.
func (e *Engine) placeProtect(ticker string, avg float64) {
	target := e.protectTarget(avg)
	if target <= 0 {
		return
	}
	e.mu.Lock()
	var shares int
	if lp := e.ledger[ticker]; lp != nil && lp.qty > 0 {
		shares = lp.qty
	}
	e.mu.Unlock()
	if shares <= 0 {
		return
	}
	if lot := e.br.Lot(ticker); lot > 1 {
		shares = (shares / lot) * lot
	}
	if shares <= 0 {
		return
	}
	a := Action{
		Ticker: ticker, IsBuy: false, Shares: shares, Price: target, Protect: true,
		Reason: fmt.Sprintf("защитный тейк-профит %+.1f%% (скачок в прибыль)", e.cfg.ProtectPct*100),
	}
	if err := e.place(context.Background(), a, nil); err != nil {
		log.Printf("[engine] защитная продажа %s: %v", ticker, err)
	}
}

// protectsFor возвращает «в работе»/«частично исполнена» защитные заявки на продажу
// по тикеру (для избегания дублей и проверки наличия).
func (e *Engine) protectsFor(ticker string) []*PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []*PendingOrder
	for _, p := range e.pending {
		if p.Protect && p.Ticker == ticker &&
			(p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			out = append(out, p)
		}
	}
	return out
}

// cancelProtects снимает с брокера все защитные лимитные продажи по тикеру и помечает
// их «отменена». Вызывается при выходе из позиции (например по стоп-лоссу), чтобы
// оставшаяся в стакане защитная продажа не сработала по уже закрытой позиции.
func (e *Engine) cancelProtects(ticker, msg string) {
	e.mu.Lock()
	var targets []*PendingOrder
	for _, p := range e.pending {
		if p.Protect && p.Ticker == ticker &&
			(p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			targets = append(targets, p)
		}
	}
	e.mu.Unlock()
	for _, p := range targets {
		if err := e.br.CancelOrder(p.OrderID); err != nil {
			log.Printf("[engine] ошибка отмены защитной продажи %s (%s): %v", p.ID, p.Ticker, err)
			continue
		}
		e.mu.Lock()
		p.Status = statusCanceled
		p.Updated = time.Now()
		e.mu.Unlock()
		if msg != "" {
			log.Printf("[engine] снята защитная продажа %s (%s): %s", p.ID, p.Ticker, msg)
		}
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: false, Shares: p.Shares, Price: p.Price,
				Status: statusCanceled, Message: msg})
		}
	}
}
