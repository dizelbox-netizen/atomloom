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
	"math"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

// protectExitWarnN — после скольких подряд ОТКЛОНЁННЫХ брокером попыток выставить
// защитный/выходной ордер по тикеру логируем громкое предупреждение (один раз за эпизод).
// Случай из реальности (24.09): песочница весь день отклоняла защитную продажу SBER
// «код 30034: Недостаточно средств», из-за чего прибыльная позиция не выходила по тейку
// и в итоге закрылась в минус на жёстком резе. Порог — чтобы не спамить при разовом сбое,
// но вовремя показать оператору «позиция не закрывается».
const protectExitWarnN = 6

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

// protectedPosition — снимок длинной позиции для защитной заявки.
type protectedPosition struct {
	avg    float64
	shares int
}

// ensureProtects выставляет защитные лимитные продажи по всем открытым длинным
// позициям, у которых их ещё нет («сразу после покупки» — вызывается в конце каждого
// цикла, после исполнения заявок), и снимает защитные заявки по позициям, которые уже
// закрыты (страховка от висящей заявки по закрытой позиции).
func (e *Engine) ensureProtects() {
	if !e.protectActive() {
		return
	}
	// Вне торговых часов брокер отклоняет заявки с ошибкой 30079 («инструмент
	// недоступен для торгов»): не спамим — защита выставится на первом цикле
	// после открытия рынка. Снятие «осиротевших» защит работает всегда.
	if !risk.MarketOpen(time.Now()) {
		return
	}
	e.mu.Lock()
	longs := make(map[string]protectedPosition, 8)
	for t, lp := range e.ledger {
		if lp != nil && lp.qty > 0 && lp.avg > 0 {
			longs[t] = protectedPosition{avg: lp.avg, shares: lp.qty}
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
	for t, pos := range longs {
		shares := pos.shares
		if lot := e.br.Lot(t); lot > 1 {
			shares = (shares / lot) * lot
		}
		if shares <= 0 {
			continue
		}
		avg := pos.avg
		target := e.protectTarget(avg)
		rem, filled := e.protectRemainder(t)
		if rem == 0 && filled >= shares {
			// Защита уже частично исполнилась ровно на текущую позицию.
			continue
		}
		if rem == shares {
			// Объем совпадает. Если средняя изменилась, обновляем целевую цену;
			// при частичном филле это также приводит к замене остатка.
			existing := e.protectPrice(t)
			if existing <= 0 || math.Abs(existing-target)/target < 0.0002 {
				continue
			}
		}
		if rem > 0 {
			// Защитных заявок теоретически может быть несколько (например после
			// восстановления состояния). Перед новой защитой снимаем все активные;
			// если хотя бы одна не снялась, новую не ставим — иначе останется дубль.
			if e.cancelProtects(t, "замена защитной продажи") == 0 {
				continue
			}
			if left, _ := e.protectRemainder(t); left > 0 {
				log.Printf("[engine] защитная продажа %s не снята полностью — новая не выставляется", t)
				continue
			}
		}
		// Backoff после отклонения: пока прошлая попытка выставить защиту закончилась
		// ошибкой (напр. 30034 — недостаточно средств/бумаг на счёте), не повторяем её
		// каждый цикл. Иначе брокер отклоняет новую RTKMP-защиту раз в ~30с и блок
		// «Заявки» штампует свежие ошибки поверх неснятой старой заявки.
		if lastErr := e.protectErrAt(t); !lastErr.IsZero() && time.Since(lastErr) < protectRetryWait {
			continue
		}
		e.placeProtect(t, avg)
	}
}

// protectRemainder возвращает суммарный неисполненный остаток и уже исполненный
// объем активных защитных продаж по бумаге.
func (e *Engine) protectRemainder(ticker string) (remaining, filled int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if !p.Protect || p.Ticker != ticker ||
			(p.Status != statusWorking && p.Status != statusPartial) || p.OrderID == "" {
			continue
		}
		parts := p.Shares - p.Filled
		if parts > 0 {
			remaining += parts
		}
		if p.Filled > 0 {
			filled += p.Filled
		}
	}
	return remaining, filled
}

// protectPrice возвращает лимитную цену первой активной защитной продажи.
func (e *Engine) protectPrice(ticker string) float64 {
	for _, p := range e.protectsFor(ticker) {
		if p.Price > 0 {
			return p.Price
		}
	}
	return 0
}

// activeProtect возвращает первую активную защитную заявку по бумаге.
func (e *Engine) activeProtect(ticker string) *PendingOrder {
	if ps := e.protectsFor(ticker); len(ps) > 0 {
		return ps[0]
	}
	return nil
}

// placeProtect выставляет защитную лимитную продажу позиции по цене входа + ProtectPct.
// Используется прямой вызов place (не propose): это защитный выход и ставка не ждёт
// ручного подтверждения даже в ручном режиме входов.
func (e *Engine) placeProtect(ticker string, avg float64) {
	target := e.protectTarget(avg)
	if target <= 0 {
		return
	}
	// Sanity: целевая цена защиты должна быть реалистичной относительно котировки.
	// Битая средняя (fill price от брокера = 47 вместо 1039) давала target в разы
	// ниже рынка; такая заявка либо мгновенно исполнилась бы по bid, либо была
	// бы отклонена. Порог 0.5×..2× — внутридневная защита всегда близка к рынку.
	e.mu.Lock()
	quote := e.prevPrice[ticker]
	e.mu.Unlock()
	if quote > 0 && (target < quote*0.5 || target > quote*2.0) {
		log.Printf("[engine] SANITY защита %s: цель %.4f нереалистична (котировка %.4f) — пересчёт от котировки", ticker, target, quote)
		target = e.protectTarget(quote)
		if target <= 0 {
			return
		}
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
	// Повторную попытку не плодим в блок «Заявки» новой строкой: если по тикеру уже есть
	// защитная заявка, завершившаяся ошибкой (отклонена брокером), переиспользуем её как
	// ref — новая попытка лишь обновляет статус/ошибку этой же записи, а не штампует
	// очередной «RTKMP: заявка отклонена — код 30034».
	var ref *PendingOrder
	e.mu.Lock()
	for _, p := range e.pending {
		if p.Protect && p.Ticker == ticker && p.Status == statusError {
			ref = p
			break
		}
	}
	e.mu.Unlock()
	if err := e.place(context.Background(), a, ref); err != nil {
		log.Printf("[engine] защитная продажа %s: %v", ticker, err)
	}
}

// protectRetryWait — пауза между попытками выставить защитную продажу после того, как
// предыдущая была отклонена брокером. Повтор каждый цикл приводил к спаму ошибок и
// «новых» RTKMP-заявок поверх неснятых старых (код 30034 — недостаточно средств/бумаг).
const protectRetryWait = 10 * time.Minute

// protectErrAt возвращает момент последней ошибочной попытки выставить защиту по тикеру
// (zero — ошибок не было; protectActive выключен/новая заявка ещё не отклонялась).
func (e *Engine) protectErrAt(ticker string) time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.protectErr[ticker]
}

// setProtectErr отмечает, что защита по тикеру не выставилась из-за отклонения брокером.
func (e *Engine) setProtectErr(ticker string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.protectErr[ticker] = time.Now()
	// Позиция долго не может выставить защитный/выходной ордер (брокер отклоняет).
	// Один раз за эпизод громко предупреждаем: прибыль не фиксируется, риск ухода
	// через ночь или в убыток (инцидент SBER 24.09 — «Недостаточно средств» весь день).
	e.protectStreak[ticker]++
	if e.protectStreak[ticker] >= protectExitWarnN && !e.protectWarned[ticker] {
		e.protectWarned[ticker] = true
		log.Printf("[engine] ВНИМАНИЕ: выходной/защитный ордер по %s отклоняется брокером уже %d попыток подряд — позиция не закрывается (прибыль не фиксируется, риск ухода через ночь или в убыток). Проверьте счёт/маржу брокера.",
			ticker, e.protectStreak[ticker])
	}
}

// clearProtectErr сбрасывает backoff после успешной постановки защитной заявки.
func (e *Engine) clearProtectErr(ticker string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.protectErr, ticker)
	delete(e.protectStreak, ticker)
	delete(e.protectWarned, ticker)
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
func (e *Engine) cancelProtects(ticker, msg string) int {
	e.mu.Lock()
	var targets []*PendingOrder
	for _, p := range e.pending {
		if p.Protect && p.Ticker == ticker &&
			(p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			targets = append(targets, p)
		}
	}
	e.mu.Unlock()
	cancelled := 0
	for _, p := range targets {
		if err := e.br.CancelOrder(p.OrderID); err != nil {
			log.Printf("[engine] ошибка отмены защитной продажи %s (%s): %v", p.ID, p.Ticker, err)
			continue
		}
		e.refreshFinalFill(p)
		e.mu.Lock()
		p.Status = statusCanceled
		p.Updated = time.Now()
		e.mu.Unlock()
		cancelled++
		if msg != "" {
			log.Printf("[engine] снята защитная продажа %s (%s): %s", p.ID, p.Ticker, msg)
		}
		if e.jn != nil {
			remaining := p.Shares - p.Filled
			if remaining < 0 {
				remaining = 0
			}
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: false, Shares: remaining, Price: p.Price,
				Status: statusCanceled, Message: msg})
		}
	}
	return cancelled
}
