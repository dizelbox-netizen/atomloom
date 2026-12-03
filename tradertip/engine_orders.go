package main

// Файл engine_orders.go — управление заявками и режимами: рабочие/предложенные
// заявки, подтверждение/отмена, live-цена, лимиты входов и приостановка при ошибках.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// staleSellGap limits repricing of ordinary limit exits. Market reductions
// resolve competing orders under orderMu in prepareUrgentExitSerial.
const staleSellGap = 0.005

func (e *Engine) dedupeWorking(a *Action, held int) (skip bool, note string) {
	return e.dedupeWorkingContext(context.Background(), a, held)
}

func (e *Engine) dedupeWorkingContext(ctx context.Context, a *Action, held int) (skip bool, note string) {
	if urgentMarketExit(*a) {
		// Cancellation, final fills and submission must share orderMu. A nearby
		// unfilled limit is not a substitute for an immediate exit.
		return false, ""
	}
	w := e.workingFor(a.Ticker, a.IsBuy)
	if w == nil {
		return false, "" // заявок «в работе» по этой бумаге нет — создаём
	}
	if a.IsBuy {
		remaining := w.Shares - w.Filled
		if remaining < 0 {
			remaining = 0
		}
		desiredShares := a.Shares
		if betterBuy(a.Price, w.Price) {
			oldFilled := w.Filled
			if err := e.replaceOrderContext(ctx, w); err != nil {
				return true, fmt.Sprintf("покупка %s уже в работе — не удалось отменить старую: %v", a.Ticker, err)
			}
			// После отмены читаем актуальный леджер: филл мог произойти прямо перед
			// отменой, и переданный held уже мог устареть.
			actualHeld := 0
			e.mu.Lock()
			if lp := e.ledger[a.Ticker]; lp != nil {
				actualHeld = lp.qty
			}
			e.mu.Unlock()
			fillDelta := w.Filled - oldFilled
			if actualHeld < 0 {
				a.Shares = -actualHeld
			} else if actualHeld > 0 {
				// Уже исполненная часть уменьшает только желаемый полный объем,
				// но не подменяет его размером остатка маленькой старой заявки.
				a.Shares = desiredShares - actualHeld
			} else {
				a.Shares = desiredShares
			}
			if a.Shares <= 0 || (actualHeld == 0 && fillDelta > 0) {
				return true, fmt.Sprintf("покупка %s исполнилась при замене — новая заявка не нужна (позиция %d шт)", a.Ticker, w.Filled-oldFilled)
			}
			return false, fmt.Sprintf("заменяем покупку %s: цена %.2f → %.2f (выгоднее)", a.Ticker, w.Price, a.Price)
		}
		// Для покрытия шорта сравниваем остаток старой покупки с размером шорта.
		// Если она покрывает только часть, добираем остаток отдельной заявкой;
		// полная замена допустима только по более выгодной цене выше.
		if held < 0 {
			need := -held - remaining
			if need <= 0 {
				return true, fmt.Sprintf("покупка %s уже покрывает шорт (остаток %d шт)", a.Ticker, remaining)
			}
			a.Shares = need
			return false, fmt.Sprintf("покупка %s не покрывает шорт — добираем %d шт", a.Ticker, need)
		}
		return true, fmt.Sprintf("заявка на покупку %s уже в работе (по %.2f) — новая не нужна", a.Ticker, w.Price)
	}

	// Продажа: учитываем только неисполненный остаток старой заявки, а не ее
	// исходный объем. Иначе частичный филл приводил к лишнему объему в доборе.
	remaining := w.Shares - w.Filled
	if remaining < 0 {
		remaining = 0
	}
	if remaining >= held && !(held < 0 && a.Short) {
		// A stale limit above the requested exit price must not block repricing.
		exitRef := a.Price
		if exitRef <= 0 {
			e.mu.Lock()
			exitRef = e.prevPrice[a.Ticker]
			e.mu.Unlock()
		}
		if exitRef > 0 && w.Price > exitRef*(1+staleSellGap) {
			if err := e.replaceOrderContext(ctx, w); err != nil {
				return true, fmt.Sprintf("продажа %s выше рынка (%.2f против выхода %.2f) — не удалось отменить: %v", a.Ticker, w.Price, a.Price, err)
			}
			// Заявка могла исполниться прямо перед отменой (refreshFinalFill уже
			// обновил леджер) — выходим по фактическому остатку позиции.
			actualHeld := held
			e.mu.Lock()
			if lp := e.ledger[a.Ticker]; lp != nil {
				actualHeld = lp.qty
			}
			e.mu.Unlock()
			if actualHeld <= 0 {
				return true, fmt.Sprintf("продажа %s исполнилась при отмене — новая не нужна", a.Ticker)
			}
			if a.Shares > actualHeld {
				a.Shares = actualHeld
			}
			return false, fmt.Sprintf("заменяем продажу %s: висящая заявка %.2f ждёт цену выше выхода %.2f — выходим по актуальной цене", a.Ticker, w.Price, a.Price)
		}
		return true, fmt.Sprintf("заявка на продажу %s уже покрывает позицию (остаток %d шт)", a.Ticker, remaining)
	}
	// Позиция не покрыта: либо заменяем продажей текущего объема по более выгодной
	// цене, либо добираем только недостающее количество отдельной заявкой.
	if betterSell(a.Price, w.Price) {
		oldFilled := w.Filled
		if err := e.replaceOrderContext(ctx, w); err != nil {
			return true, fmt.Sprintf("продажа %s уже в работе — не удалось отменить старую: %v", a.Ticker, err)
		}
		// Частичный филл старой продажи уже уменьшил позицию. Замена должна
		// закрыть только фактический остаток, без дублирования исполненного объема.
		// Продажа при короткой позиции — это наращивание шорта, а не выход:
		// учитываем только филл при отмене, но не превращаем заявку в покрытие.
		actualHeld := 0
		fillDelta := w.Filled - oldFilled
		e.mu.Lock()
		if lp := e.ledger[a.Ticker]; lp != nil {
			actualHeld = lp.qty
		}
		e.mu.Unlock()
		switch {
		case actualHeld > 0:
			a.Shares = actualHeld
		case actualHeld < 0 && a.Short:
			a.Shares -= w.Filled - oldFilled
		case actualHeld < 0:
			a.Shares = -actualHeld
		default:
			a.Shares -= w.Filled - oldFilled
		}
		if a.Shares <= 0 || (actualHeld == 0 && fillDelta > 0) {
			return true, fmt.Sprintf("продажа %s исполнилась при замене — новая заявка не нужна", a.Ticker)
		}
		return false, fmt.Sprintf("заменяем продажу %s: цена %.2f → %.2f (выгоднее)", a.Ticker, w.Price, a.Price)
	}
	rem := held - remaining
	if rem <= 0 {
		return true, fmt.Sprintf("заявка на продажу %s уже покрывает позицию", a.Ticker)
	}
	a.Shares = rem // оставляем старую, продаём только недостающее
	return false, fmt.Sprintf("заявка на продажу %s не покрывает позицию — добираем %d шт", a.Ticker, rem)
}

// closingSwallowedByWorking mirrors planning-time deduplication for eodExit.
// Nearby limit exits may be skipped; urgent market exits reach the serialized
// submission boundary. This says nothing about guaranteed broker execution.
func (e *Engine) closingSwallowedByWorking(a Action, held int) bool {
	if a.EODExit || urgentMarketExit(a) {
		return false // urgent exits are reconciled at the submission boundary
	}
	w := e.workingFor(a.Ticker, a.IsBuy)
	if w == nil {
		return false
	}
	remaining := w.Shares - w.Filled
	if remaining < 0 {
		remaining = 0
	}
	if remaining < held {
		return false // позиция не покрыта — дедупликация добирает остаток, выход уйдёт
	}
	if a.IsBuy {
		return false // рабочая покупка-покрытие не выше рынка — исполнится сама
	}
	ref := a.Price
	if ref <= 0 {
		e.mu.Lock()
		ref = e.prevPrice[a.Ticker]
		e.mu.Unlock()
	}
	if ref <= 0 {
		return true // цену выхода не знаем — считаем действие ненадёжным
	}
	return w.Price <= ref*(1+staleSellGap)
}

// workingFor возвращает первую «в работе»/«частично исполнена» заявку по тикеру
// и направлению с биржевым OrderID (или nil). ЗАЩИТНЫЕ продажи (Protect) пропускаются:
// это отдельная категория заявок, и дедупликация обычных входов/выходов их игнорирует
// (иначе висящая защитная продажа «покрывала бы позицию» и проглатывала реальные выходы).

func (e *Engine) workingFor(ticker string, isBuy bool) *PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Protect {
			continue
		}
		if p.Ticker == ticker && p.IsBuy == isBuy &&
			(p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			return p
		}
	}
	return nil
}

// replaceOrder отменяет у брокера «в работе» заявку, помечает её «отменена» и пишет
// событие в журнал. Используется, когда новую заявку выгоднее создать вместо старой.

func (e *Engine) replaceOrder(w *PendingOrder) error {
	return e.replaceOrderContext(context.Background(), w)
}

func (e *Engine) replaceOrderContext(ctx context.Context, w *PendingOrder) error {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.orderMu.Unlock()
	return e.cancelOrderSerialContext(ctx, w, "отменена — заменяется более выгодной заявкой")
}

// betterBuy — новая лимитная цена покупки выгоднее старой («ниже»). Рыночная (<=0)
// считается выгоднее любой лимитной, т.к. гарантирует немедленное исполнение.

func betterBuy(newPrice, oldPrice float64) bool {
	if oldPrice <= 0 {
		return false // у нас уже рыночная — заполнится, заменять не нужно
	}
	if newPrice <= 0 {
		return true // новая рыночная
	}
	return newPrice < oldPrice
}

// betterSell — новая цена продажи выгоднее старой («выше»).

func betterSell(newPrice, oldPrice float64) bool {
	if oldPrice <= 0 {
		return false
	}
	if newPrice <= 0 {
		return true
	}
	return newPrice > oldPrice
}

// Orders возвращает копию всех отслеживаемых заявок текущей сессии (предложенные,
// в работе, исполненные, отменённые), новые — последними.
func (e *Engine) Orders() []*PendingOrder {
	selectionErr := e.checkPortfolioSelection()
	e.mu.Lock()
	defer e.mu.Unlock()
	stateErr := e.checkPendingStateLocked()
	out := make([]*PendingOrder, 0, len(e.pending))
	for i, p := range e.pending {
		view := e.pendingViewLocked(p, i, selectionErr)
		if stateErr != nil && view.StateIssue == "" {
			view.StateIssue, view.Revision = "Состояние заявок требует сверки с брокером", ""
		}
		out = append(out, view)
	}
	return out
}

// pruneOrdersTTL — сколько держать в списке движка заявку в КОНЕЧНОМ статусе
// (исполнена/отменена/ошибка): 15 минут после изменения статуса. Исполненные и так
// скрываются из блока «Заявки» через минуту, а отменённые/ошибочные копились
// в списке весь день (до рестарта).
const pruneOrdersTTL = 15 * time.Minute

// pruneOrders удаляет из списка движка заявки, НЕ находящиеся в работе (конечные
// статусы: исполнена/отменена/ошибка), которым больше 15 минут — блок «Заявки и
// автоторговля» не тонет в отменах и ошибках. История не теряется: журнал
// journal.json и лента событий хранят всё без фильтра. Рабочие («в работе»/
// «частично исполнена») и предложенные вручную заявки не трогаются — предложенная
// ждёт решения пользователя, снимать её молча нельзя.
func (e *Engine) pruneOrders(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cutoff := now.Add(-pruneOrdersTTL)
	kept := e.pending[:0]
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			kept = append(kept, p) // preserve disputed evidence regardless of age
			continue
		}
		if p.Status != statusProposed && p.Status != statusWorking && p.Status != statusPartial &&
			p.Updated.Before(cutoff) {
			continue // конечный статус старше часа — удаляем из списка
		}
		kept = append(kept, p)
	}
	e.pending = kept
}

// detailedOrderBroker умеет отдавать не только статус, но и исполненный объем заявки.
type detailedOrderBroker interface {
	OrderState(orderID string) (*broker.OrderState, error)
}

// refreshFinalFill догоняет исполнение, произошедшее непосредственно перед отменой
// заявки. Без этого частичный филл терялся из леджера и обучающей истории, хотя
// позиция у брокера уже изменилась.
func (e *Engine) refreshFinalFill(p *PendingOrder) error {
	return e.refreshFinalFillContext(context.Background(), p)
}

func (e *Engine) readOrderStateContext(ctx context.Context, id string) (*broker.OrderState, error) {
	if ctx == nil {
		return nil, fmt.Errorf("order-state context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A read that has already completed may contain a known financial fact.
	// Do not discard its valid reply solely because the caller cancelled while
	// waiting; normal observation checks and durable holds still apply.
	if b, ok := e.br.(broker.ContextDetailedOrderBroker); ok {
		return b.OrderStateContext(ctx, id)
	}
	if b, ok := e.br.(detailedOrderBroker); ok {
		return b.OrderState(id)
	}
	return nil, fmt.Errorf("broker cannot confirm cumulative final order state")
}

func (e *Engine) refreshFinalFillContext(ctx context.Context, p *PendingOrder) error {
	if e.fillRecoveryBlocked() {
		return fmt.Errorf("fill checkpoint requires reconciliation")
	}
	if p == nil || p.OrderID == "" {
		return nil
	}
	var os *broker.OrderState
	var err error
	if b, ok := e.br.(broker.ContextPostCancelOrderBroker); ok {
		var order *broker.Order
		order, err = b.OrderStateAfterCancelContext(ctx, p.OrderID)
		if err == nil && order != nil {
			if order.ID != p.OrderID || order.Ticker != p.Ticker || order.IsBuy != p.IsBuy || order.Shares != p.Shares {
				err = fmt.Errorf("cancellation state differs from the recorded order")
			} else {
				os = &broker.OrderState{Status: order.Status, FilledShares: order.FilledShares, Price: order.FilledPrice, Commission: order.Commission}
			}
		}
	} else {
		os, err = e.readOrderStateContext(ctx, p.OrderID)
	}
	if err != nil || os == nil {
		e.mu.Lock()
		e.uncertainExecutionLocked(p.Ticker, p.OrderID)
		e.mu.Unlock()
		if err == nil {
			err = fmt.Errorf("missing final order state")
		}
		return fmt.Errorf("cannot confirm final fill for %s: %w", p.OrderID, err)
	}
	return e.applyFinalFillObservation(p, os)
}

// Caller holds orderMu. A terminal observation must be accounted for and
// checkpointed before the broker adapter can release an ambiguous cancel.
func (e *Engine) applyFinalFillObservation(p *PendingOrder, os *broker.OrderState) error {
	return e.applyPreflightFillObservation(p, os, 0)
}

// A positive listedFill allows a still-active order to advance its checkpoint.
// An unlisted order or a cancellation requires a terminal observation.
func (e *Engine) applyPreflightFillObservation(p *PendingOrder, os *broker.OrderState, listedFill int) error {
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	var newly int
	var fillPrice float64
	e.mu.Lock()
	status, observationErr := checkedEngineObservation(p, os)
	if observationErr == nil && os.FilledShares < listedFill {
		observationErr = fmt.Errorf("addressed observation precedes the listed cumulative fill")
	}
	if observationErr != nil {
		source := "final_fill"
		if listedFill > 0 {
			source = "exit_preflight"
		}
		e.rejectOrderObservationLocked(p, os, source, observationErr)
		e.mu.Unlock()
		return fmt.Errorf("cannot confirm fill for %s: %w", p.OrderID, observationErr)
	}
	filled := os.FilledShares
	newly, fillPrice = e.advanceFillLocked(p, filled, os.Price)
	commission, feeSource := e.cumulativeFeeLocked(p, newly, fillPrice, os.Commission)
	observedAt := time.Now()
	terminal := status == statusFilled || status == statusCanceled || status == statusError
	confirmed := p.Filled == filled && (listedFill > 0 || terminal)
	if confirmed {
		p.Status, p.Updated = status, observedAt
		p.statusReadPending = false
		e.settleExitContinuationLocked(p)
	} else {
		// The unresolved remainder needs a durable hold before a new fill
		// can checkpoint the updated position.
		e.uncertainExecutionLocked(p.Ticker, p.OrderID)
	}
	if newly > 0 && (p.IsBuy || p.Short) {
		// The fill checkpoint must include the cooldown, even when the
		// cancellation itself is still unresolved.
		e.lastTrade[p.Ticker] = observedAt
	}
	evidence := orderFillEvidenceLocked(p)
	e.mu.Unlock()
	if newly > 0 {
		e.applyFillRecordedSerial(p.Ticker, p.IsBuy, newly, fillPrice, commission,
			p.Reason, p.Strategy, p.Strats, observedAt, !p.Short, feeSource, evidence)
	}
	if !confirmed {
		return fmt.Errorf("final order state is not confirmed for %s", p.OrderID)
	}
	return e.saveStateSerial()
}

// refreshWorking опрашивает брокера о статусах выставленных заявок и корректно
// применяет только новый исполненный объем. Это особенно важно для частичных филлов:
// без счетчика Filled первая часть применялась в place, а финальное исполнение
// могло либо не примениться, либо примениться полным объемом повторно.
func (e *Engine) refreshWorking(ctx context.Context) {
	if err := e.orderMu.LockContext(ctx); err != nil {
		return
	}
	defer e.orderMu.Unlock()
	e.refreshWorkingSerial(ctx)
}

// Caller holds orderMu, including account-observation cycles.
func (e *Engine) refreshWorkingSerial(ctx context.Context) {
	if e.fillRecoveryBlocked() {
		return
	}
	defer e.reconcileCheckpointedSubmissions(ctx, false)
	e.refreshWorkingOrdersSerial(ctx, nil)
}

// Caller holds orderMu. Retry only on the path that can recover cumulative fills.
func (e *Engine) recordDetailedOrderReadFailure(p *PendingOrder, err error) {
	account := submissionAccountSHA256(e.br)
	retryable := transientBrokerReadError(err) || sandboxWorkingReadUnavailable(e.br, err)
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.checkpointedOrderHoldLocked(p, account) {
		return
	}
	if retryable {
		if p.statusReadPending {
			return
		}
		p.statusReadPending = true
		if e.saveStateLocked(false, nil) == nil {
			return
		}
	}
	e.uncertainExecutionLocked(p.Ticker, p.OrderID)
}

// A non-nil subset limits reads to the selected working orders.
func (e *Engine) refreshWorkingOrdersSerial(ctx context.Context, selectedRequests map[string]broker.OrderRequest) {
	e.mu.Lock()
	if err := e.checkPendingStateLocked(); err != nil {
		e.mu.Unlock()
		return
	}
	var working []*PendingOrder
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Status != statusWorking && p.Status != statusPartial || p.OrderID == "" {
			continue
		}
		if selectedRequests != nil {
			request, known := selectedRequests[p.OrderID]
			if !known || !pendingMatchesSubmission(p, request) {
				continue
			}
		}
		working = append(working, p)
	}
	e.mu.Unlock()

	for _, p := range working {
		if ctx.Err() != nil {
			return
		}
		var internal string
		var brokerFilled = -1
		var brokerPrice float64
		var reportedFee *float64
		var observation *broker.OrderState
		var observationErr error
		_, detailed := e.br.(detailedOrderBroker)
		_, contextual := e.br.(broker.ContextDetailedOrderBroker)
		if detailed || contextual {
			os, err := e.readOrderStateContext(ctx, p.OrderID)
			if err != nil || os == nil {
				log.Printf("[engine] расширенный статус заявки %s: %v", p.OrderID, err)
				e.recordDetailedOrderReadFailure(p, err)
				continue
			}
			observation = os
			brokerFilled = os.FilledShares
			brokerPrice = os.Price
			reportedFee = os.Commission
		} else {
			st, err := e.br.OrderStatus(p.OrderID)
			if err != nil {
				log.Printf("[engine] статус заявки %s: %v", p.OrderID, err)
				e.mu.Lock()
				e.uncertainExecutionLocked(p.Ticker, p.OrderID)
				e.mu.Unlock()
				continue
			}
			internal = mapStatus(st)
			if internal == "" {
				observation = &broker.OrderState{Status: st}
				observationErr = fmt.Errorf("unsupported order status")
			}
		}

		e.fillMu.Lock()
		var newly int
		var fillPrice float64
		e.mu.Lock()
		if observation != nil && observationErr == nil {
			internal, observationErr = checkedEngineObservation(p, observation)
		}
		if observationErr != nil {
			e.rejectOrderObservationLocked(p, observation, "refresh", observationErr)
			e.mu.Unlock()
			e.fillMu.Unlock()
			continue
		}
		oldStatus := p.Status
		if brokerFilled >= 0 {
			newly, fillPrice = e.advanceFillLocked(p, brokerFilled, brokerPrice)
		} else if internal == statusFilled {
			newly, fillPrice = e.advanceFillLocked(p, p.Shares, 0)
		}
		if (brokerFilled >= 0 && p.Filled != brokerFilled) || (internal == statusFilled && p.Filled != p.Shares) {
			e.rejectOrderObservationLocked(p, observation, "refresh", fmt.Errorf("execution could not be accounted"))
			e.mu.Unlock()
			e.fillMu.Unlock()
			continue
		}
		if p.Status != internal {
			p.Updated = time.Now()
		}
		p.Status = internal
		commission, feeSource := e.cumulativeFeeLocked(p, newly, fillPrice, reportedFee)
		readRecovered := p.statusReadPending
		p.statusReadPending = false
		evidence := orderFillEvidenceLocked(p)
		// Every newly observed fill starts the pause, including a partial fill
		// or a fill discovered with cancellation. Status-only changes do not.
		if newly > 0 && (p.IsBuy || p.Short) {
			e.lastTrade[p.Ticker] = time.Now()
		}
		e.mu.Unlock()

		if newly > 0 {
			// Комиссию считаем только по новому объему. Для простого статуса без
			// фактической цены используем лимитную цену заявки.
			e.applyFillRecordedSerial(p.Ticker, p.IsBuy, newly, fillPrice, commission,
				p.Reason, p.Strategy, p.Strats, time.Now(), !p.Short, feeSource, evidence)
		}
		e.mu.Lock()
		e.settleExitContinuationLocked(p)
		e.mu.Unlock()
		if p.ExitIntentID != "" || (newly == 0 && (internal != oldStatus || readRecovered)) {
			// A status-only observation can release a reservation. Persist it
			// here because there is no new fill to trigger a checkpoint.
			if err := e.saveStateSerial(); err != nil {
				e.fillMu.Unlock()
				return
			}
		}
		e.fillMu.Unlock()
		if internal != oldStatus {
			log.Printf("[engine] заявка %s %s %s: %s", p.Ticker, arrow(p.IsBuy), p.OrderID, internal)
		}
	}
}

// Cancel remaining entries when their original decision, trading window or
// portfolio selection is no longer current. The cancellation path reconciles
// terminal fills and retains pending state on uncertain outcomes.

func (e *Engine) expireWorking(ctx context.Context, now time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	selectionErr := e.checkPortfolioSelection()
	if !e.hasExpiredWorkingEntries(now, selectionErr) {
		return false, nil
	}
	_, err := e.cancelSelectedOrdersContext(ctx, func(p *PendingOrder) (string, bool) {
		reason := e.workingEntryCancellationReasonLocked(p, now, selectionErr)
		return reason, reason != ""
	}, false)
	if err != nil {
		log.Printf("[engine] отмена устаревших входов: %v", err)
	}
	return true, err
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
	case "отменена":
		return statusCanceled
	case broker.StatusWorking:
		return statusWorking
	default:
		return "" // Never interpret an unsupported status as a working order.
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
	if err := e.SetManualContext(context.Background(), m); err != nil {
		log.Printf("[engine] режим исполнения не сохранён; ручное подтверждение сохранено")
	}
}

// Manual возвращает текущий режим (true — подтверждать вручную).

func (e *Engine) Manual() bool { return e.isManual() }

// SetShort включает/выключает маржинальную торговлю (шорты) в рантайме.

func (e *Engine) SetShort(v bool) {
	e.mu.Lock()
	e.short = v
	e.mu.Unlock()
}

// ShortEnabled — разрешены ли шорты прямо сейчас.

func (e *Engine) ShortEnabled() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.short
}

// ShortLeverage — плечо для расчёта маржевого бюджета шорта.

func (e *Engine) ShortLeverage() float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ShortLeverageLocked()
}

// Status записи в журнале/списке.

const (
	statusProposed = "предложена"         // вручную на подтверждение (на счёт не ушла)
	statusWorking  = broker.StatusWorking // выставлена на бирже, исполняется
	statusPartial  = broker.StatusPartial // частично исполнена на бирже
	statusFilled   = broker.StatusFilled  // полностью исполнена
	statusCanceled = "отменена"
	statusError    = "ошибка"
)

// buyCutoffMinutes — минуты от полуночи МСК, после которых висящие заявки на покупку
// снимаются принудительно (18:30): во внутридневном режиме к финалу дня входы уже
// не нужны, оставлять покупку висеть нет смысла.

const buyCutoffMinutes = 18*60 + 30

// minBuyInterval — задержка между заявками на покупку. Сейчас 0 — движок не
// ограничивает частоту покупок (заявки по всем бумагам размещаются без пауз).
// Больше нуля — не более одной покупки за интервал (глобально по всем бумагам).

const minBuyInterval = 0

// entryDeniedCooldown — на сколько приостанавливаются НОВЫЕ входы по тикеру после
// отклонения его заявки «недостаточно средств/активов» (30034/30042). Краткий кулдаун,
// чтобы переоценённая из-за запаздывающего cash покупка не перевыставлялась каждый
// 5-секундный цикл (29.09: 112/127 покупок отклонены песочницей весь день). За это
// время средства могли освободиться от проданных позиций — тогда вход вернётся.
const entryDeniedCooldown = time.Minute

// entryDeniedUntil возвращает момент, до которого новые входы по тикеру заблокированы
// из-за недавнего отказа «недостаточно средств/активов» (false — тикер не в кулдауне).
func (e *Engine) entryDeniedUntil(ticker string) (time.Time, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.entryDenied[ticker]
	return t, ok
}

// denyEntry блокирует новые входы по тикеру на entryDeniedCooldown после отказа
// «недостаточно средств/активов». Защитные выходы и стопы не затрагиваются.
func (e *Engine) denyEntry(ticker string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.entryDenied[ticker] = time.Now().Add(entryDeniedCooldown)
}

// buyAllowed резервирует «слот» на заявку на покупку по глобальному ограничению
// «не более одной покупки за minBuyInterval». Возвращает true, если слот свободен
// (и сразу резервирует его). При minBuyInterval == 0 лимит выключен — всегда true.

func (e *Engine) buyAllowed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lastBuyAt.IsZero() || time.Since(e.lastBuyAt) >= minBuyInterval {
		e.lastBuyAt = time.Now()
		return true
	}
	return false
}

// lostRecently равно true, если по тикеру был убыточный выход (обычно стоп-лосс)
// меньше AfterLossCooldown назад: новые входы в эту бумагу временно запрещены.
// Возвращает прошедшее с момента убытка время. ПослеLossCooldown==0 — false.
func (e *Engine) lostRecently(ticker string, now time.Time) (bool, time.Duration) {
	return e.lostRecentlyFor(ticker, now, e.cfg.AfterLossCooldown)
}

// lostRecentlyFor — lostRecently с перекрытым порогом самонастройки (cooldown
// ячейки контекста тикера). Флаговый порог 0 — выключено независимо от добавки.
func (e *Engine) lostRecentlyFor(ticker string, now time.Time, cooldown time.Duration) (bool, time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if cooldown <= 0 {
		return false, 0
	}
	lt, ok := e.lastLoss[ticker]
	if !ok {
		return false, 0
	}
	d := now.Sub(lt)
	return d < cooldown, d
}

// aiSignal возвращает текущую серию одинаковых сигналов ИИ-модуля по тикеру (MinAIConfirm).
func (e *Engine) aiSignal(ticker string) aiSignalStreak {
	e.mu.Lock()
	defer e.mu.Unlock()
	if st := e.aiStreak[ticker]; st != nil {
		return *st
	}
	return aiSignalStreak{}
}

// lastLossPriceFor возвращает уровень входа позиции, закрытой в последний раз по тикеру
// В УБЫТОК (0 — убытка/уровня нет). Используется для запрета повторного входа в «падающий
// нож», пока цена не вернулась к этому уровню (LossRecoverPct).
func (e *Engine) lastLossPriceFor(ticker string) float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastLossPrice[ticker]
}

// setLossRecoverRecord запоминает уровень входа позиции, закрытой по тикеру в убыток.
func (e *Engine) setLossRecoverRecord(ticker string, entryPrice float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if entryPrice > 0 {
		e.lastLossPrice[ticker] = entryPrice
	} else {
		delete(e.lastLossPrice, ticker)
	}
}

// noteOrderError учитывает ещё одну ошибку размещения заявки брокером ПО ТИКЕРУ:
// при превышении MaxOrderErrors приостанавливает НОВЫЕ входы по ЭТОЙ бумаге
// (защита от «тихой» автопоражения при сбое подключения/недоступности маржиналки).
// Счёт у каждой бумаги свой: сбой одной (например, отклонение «меньше одного лота»)
// не влияет на входы по остальным бумагам.

func (e *Engine) noteOrderError(a Action) {
	limit := e.cfg.MaxOrderErrors
	if limit <= 0 {
		return // защита выключена
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.errStreakBy == nil { // движок собран без NewEngine (тесты) — карты не инициализированы
		e.errStreakBy = map[string]int{}
		e.errHaltedBy = map[string]bool{}
		e.errHaltReasonBy = map[string]string{}
		e.errHaltAtBy = map[string]time.Time{}
	}
	e.errStreakBy[a.Ticker]++
	if e.errStreakBy[a.Ticker] == limit {
		// Логируем и ставим паузу один раз — на переходе через порог (иначе
		// каждый повторный отказ долбил бы лог одной и той же строкой).
		e.errHaltedBy[a.Ticker] = true
		e.errHaltAtBy[a.Ticker] = time.Now()
		e.errHaltReasonBy[a.Ticker] = fmt.Sprintf("%d ошибок заявок подряд (≥ %d) — пауза новых входов по бумаге", limit, limit)
		log.Printf("[engine] ВНИМАНИЕ: %s: %s", a.Ticker, e.errHaltReasonBy[a.Ticker])
	}
}

// clearOrderErrors сбрасывает счётчик ошибок и снимает паузу входов ПО ТИКЕРУ
// после успешного размещения заявки по нему (самовосстановление при
// восстановлении связи); сбрасывает и стоп повторов выходов (ExitRejectHalt).

func (e *Engine) clearOrderErrors(ticker string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.errStreakBy, ticker)
	delete(e.errHaltedBy, ticker)
	delete(e.errHaltReasonBy, ticker)
	delete(e.errHaltAtBy, ticker)
	// Успешная заявка размораживает тикер и от выхода (kill-switch снят).
	delete(e.exitRejectStreakBy, ticker)
	delete(e.exitHaltedBy, ticker)
	delete(e.exitHaltReasonBy, ticker)
	delete(e.exitHaltDayBy, ticker)
}

// ErrHalted возвращает состояние паузы входов из-за ошибок заявок по тикеру
// (для UI/рисков). Пауза «липкая»: как только она включена, новые входы по бумаге
// блокируются, и пока они заблокированы, успешного размещения заявки по ней
// (которое сняло бы паузу) не происходит. Поэтому при заданном
// OrderErrorCooldown пауза снимается сама через это время (сброс счётчика),
// чтобы дать движку новую попытку входа. Если ошибки продолжаются — счётчик
// снова доберёт до предела и пауза включится вновь.

func (e *Engine) ErrHalted(ticker string) (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if reason := e.accountingIssues[ticker]; reason != "" {
		return true, reason
	}
	if e.submissionHoldLocked(ticker) {
		return true, "ожидается сверка заявки с брокером"
	}
	cd := e.cfg.OrderErrorCooldown
	if e.errHaltedBy[ticker] && cd > 0 {
		if at := e.errHaltAtBy[ticker]; !at.IsZero() && time.Since(at) >= cd {
			// Кулдаун истёк — пробуем входить снова: сбрасываем паузу и счётчик.
			delete(e.errStreakBy, ticker)
			delete(e.errHaltedBy, ticker)
			delete(e.errHaltReasonBy, ticker)
			delete(e.errHaltAtBy, ticker)
			log.Printf("[engine] пауза входов по %s снята автоматически по истечении %v — пробуем новые входы", ticker, cd)
			return false, ""
		}
	}
	return e.errHaltedBy[ticker], e.errHaltReasonBy[ticker]
}

// ErrHaltedTickers — список бумаг, у которых сейчас пауза новых входов из-за
// ошибок заявок (для карточки «Риски»): ошибки одной бумаги не паузят остальные,
// поэтому сводка стала перечнем тикеров, а не одним глобальным флагом.
func (e *Engine) ErrHaltedTickers() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for t, h := range e.errHaltedBy {
		if h {
			out = append(out, t)
		}
	}
	issues, _ := e.accountingOrderViewLocked()
	for ticker := range issues {
		if !e.errHaltedBy[ticker] {
			out = append(out, ticker)
		}
	}
	sort.Strings(out)
	return out
}

// exitByLedger — закрывает ли заявка текущую позицию по леджеру движка
// (логика isExitAction, но количество — из леджера: в place() нет pos-карты).
// По таким заявкам действует kill-switch (ExitRejectHalt).
func (e *Engine) exitByLedger(a Action) bool {
	e.mu.Lock()
	held := 0
	if lp := e.ledger[a.Ticker]; lp != nil {
		held = lp.qty
	}
	e.mu.Unlock()
	return isExit(a, held)
}

// noteExitReject — отказ брокера по заявке ВЫХОДА: только отказы с кодом брокера
// (parseTinkoffCode) накручивают счётчик; сетевые сбои/троттлинг не замораживают.
// На пороге ExitRejectHalt подряд идущих отказов тикер «замораживается»: повторы
// выхода не выставляются до конца дня (CRITICAL — нужна ручная сверка).
func (e *Engine) noteExitReject(a Action, err error) {
	limit := e.cfg.ExitRejectHalt
	if limit <= 0 {
		return
	}
	if _, ok := parseTinkoffCode(err.Error()); !ok {
		return // без кода брокера (сеть/троттлинг) — не замораживать
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.exitRejectStreakBy == nil { // движок собран без NewEngine (тесты)
		e.exitRejectStreakBy = map[string]int{}
		e.exitHaltedBy = map[string]bool{}
		e.exitHaltReasonBy = map[string]string{}
		e.exitHaltDayBy = map[string]string{}
	}
	e.exitRejectStreakBy[a.Ticker]++
	if e.exitRejectStreakBy[a.Ticker] == limit {
		e.exitHaltedBy[a.Ticker] = true
		e.exitHaltDayBy[a.Ticker] = time.Now().In(risk.MSK).Format("2006-01-02")
		e.exitHaltReasonBy[a.Ticker] = fmt.Sprintf("%d отказов брокером заявок на выход подряд (≥ %d) — повторы остановлены до конца дня", limit, limit)
		log.Printf("[engine] CRITICAL %s: %s — позиция заморожена, выход не повторяется до конца дня (нужна ручная сверка брокер/леджер)", a.Ticker, e.exitHaltReasonBy[a.Ticker])
	}
}

// ExitHalted — действует ли kill-switch повторов ВЫХОДА по тикеру (для гейта
// place() и циклов решений). На смене дня (МСК) стоп снимается автоматически:
// новый день — новая попытка выхода.
func (e *Engine) ExitHalted(ticker string) (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.exitHaltedBy[ticker] {
		return false, ""
	}
	if day := e.exitHaltDayBy[ticker]; day != "" && day != time.Now().In(risk.MSK).Format("2006-01-02") {
		delete(e.exitRejectStreakBy, ticker)
		delete(e.exitHaltedBy, ticker)
		delete(e.exitHaltReasonBy, ticker)
		delete(e.exitHaltDayBy, ticker)
		log.Printf("[engine] %s: стоп повторов выхода снят на смене дня — выход снова пробуем", ticker)
		return false, ""
	}
	return true, e.exitHaltReasonBy[ticker]
}

// propose добавляет заявку в список «предложенных» (вручную на подтверждение).
// Если для того же тикера и направления уже есть предложенная заявка, она
// обновляется (а не дублируется), чтобы движок не плодил одинаковые заявки.

func (e *Engine) propose(a Action) {
	if err := e.proposeContext(context.Background(), a); err != nil {
		log.Printf("[engine] предложение не опубликовано: %v", err)
	}
}

func (e *Engine) proposeContext(ctx context.Context, a Action) (result error) {
	defer func(original context.Context) { e.observeExecutionFailure(original, a, "proposal", result) }(ctx)
	link := decisionLink(ctx)
	if !validDecisionCorrelation(link) {
		return fmt.Errorf("invalid proposal decision origin")
	}
	a.ProactExit = proactive.CopyEntryExit(a.ProactExit)
	if err := e.validateProactiveExitAction(a, time.Now()); err != nil {
		return err
	}
	// A shown proposal cannot be rewritten while its confirmation is in flight.
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.orderMu.Unlock()
	// A proposal is actionable in the main UI. Do not advertise a research
	// entry that the common submission boundary necessarily refuses. This is
	// only an early denial; confirmation still repeats every safety check.
	e.mu.Lock()
	if err := e.checkPendingStateLocked(); err != nil {
		e.mu.Unlock()
		return err
	}
	held := 0
	if lp := e.ledger[a.Ticker]; lp != nil {
		held = lp.qty
	}
	e.mu.Unlock()
	if manualEntry(a, held) {
		if err := e.checkProactiveMCEntry(a, time.Now()); err != nil {
			return err
		}
		if err := e.checkEntryRelease(time.Now(), a); err != nil {
			return err
		}
		if err := e.checkHistoricalRegime(a, time.Now()); err != nil {
			return err
		}
		if err := e.checkAIEntryTarget(a, held); err != nil {
			return err
		}
	}
	e.mu.Lock()
	if lp := e.ledger[a.Ticker]; lp != nil && !manualEntry(a, lp.qty) && a.PositionLifeID == "" {
		a.PositionLifeID = e.positionLifeLocked(a.Ticker)
	}
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Status == statusProposed && p.Ticker == a.Ticker && p.IsBuy == a.IsBuy {
			if !localExitProposal(p) && p.PortfolioSelectionID != e.portfolioSelectionID() {
				p.Status, p.Updated, p.ErrMsg = statusCanceled, time.Now(), stalePortfolioProposal
				continue
			}
			if p.PositionLifeID != a.PositionLifeID {
				p.Status = statusCanceled
				p.Updated = time.Now()
				p.ErrMsg = "позиция изменилась; предложение устарело"
				continue
			}
			p.PositionLifeID = a.PositionLifeID
			p.pilotFlags, p.legacyPilotEntry = pilotClassified|entryPilotFlags(a), false
			p.CycleID, p.DecisionActionID = link.CycleID, link.ActionID
			p.Trial = a.Trial
			p.PolicyID, p.PolicyContextID = a.PolicyID, a.PolicyContextID
			p.PortfolioSelectionID = e.portfolioSelectionID()
			p.EntryDecision = trades.CopyEntryDecision(a.EntryDecision)
			p.Shares = a.Shares
			p.Price = a.Price
			p.StopDist = a.StopDist
			p.Reason = a.Reason
			// Семантика заявки могла измениться: старая «покупка» была входом,
			// новая — покрытием шорта (или наоборот по направлению продажи).
			p.Short = a.Short
			p.Cover = a.Cover
			p.ExitIntentID = a.ExitIntentID
			p.Strategy = a.Strategy
			p.Strats = append([]float64(nil), a.Strats...)
			p.ProactMCID = a.ProactMCID
			p.ProactBranch, p.ProactMul = a.ProactBranch, a.ProactMul
			p.ProactExit = proactive.CopyEntryExit(a.ProactExit)
			p.Created = time.Now()
			p.Updated = time.Now()
			e.mu.Unlock()
			return nil
		}
	}
	pendingID := e.nextPendingIDLocked()
	po := &PendingOrder{
		pilotFlags: pilotClassified | entryPilotFlags(a),
		CycleID:    link.CycleID, DecisionActionID: link.ActionID,
		PositionLifeID: a.PositionLifeID, Trial: a.Trial,
		EntryDecision: trades.CopyEntryDecision(a.EntryDecision), PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID,
		PortfolioSelectionID: e.portfolioSelectionID(),
		ExitIntentID:         a.ExitIntentID,
		ID:                   pendingID, Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price, StopDist: a.StopDist,
		Reason: a.Reason, Status: statusProposed, Updated: time.Now(),
		Cover: a.Cover, Strategy: a.Strategy, Strats: append([]float64(nil), a.Strats...),
		ProactMCID: a.ProactMCID, ProactBranch: a.ProactBranch, ProactMul: a.ProactMul, ProactExit: proactive.CopyEntryExit(a.ProactExit),
	}
	e.pending = append(e.pending, po)
	e.mu.Unlock()
	log.Printf("[engine] предложена %s: %s %d шт (%.2f) — %s", po.ID, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
	e.jn.Add(broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		Status: statusProposed, Message: a.Reason})

	return nil
}

// PendingOrders возвращает копию списка «предложенных» заявок.

func (e *Engine) PendingOrders() []*PendingOrder {
	selectionErr := e.checkPortfolioSelection()
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*PendingOrder, 0, len(e.pending))
	if e.checkPendingStateLocked() != nil {
		return out
	}
	for i, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Status == statusProposed {
			view := e.pendingViewLocked(p, i, selectionErr)
			if view.StateIssue != "" {
				return []*PendingOrder{}
			}
			if view.Status == statusProposed {
				out = append(out, view)
			}
		}
	}
	return out
}

// Confirm исполняет предложенную заявку (по id) и помечает её как исполненную.

func (e *Engine) Confirm(ctx context.Context, id string, revisions ...string) error {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	err = e.withOrderLock(ctx, func() error { return e.confirmSerial(ctx, id, revisions...) })
	if err == nil {
		e.ensureProtectsContext(ctx)
	}
	return err
}

// Validation and reference consumption share the submission lock: a second
// confirmation must not cancel or reuse an order submitted by the first one.
func (e *Engine) confirmSerial(ctx context.Context, id string, revisions ...string) error {
	e.mu.Lock()
	var po *PendingOrder
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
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
	if po.legacyPilotEntry {
		e.mu.Unlock()
		return fmt.Errorf("%s: %s", po.Ticker, legacyPilotProposal)
	}
	if len(revisions) > 1 || len(revisions) == 1 && (len(revisions[0]) != 64 || revisions[0] != proposalRevision(po)) {
		e.mu.Unlock()
		return fmt.Errorf("предложение изменилось; обновите список заявок")
	}
	act := Action{Ticker: po.Ticker, IsBuy: po.IsBuy, Short: po.Short, Cover: po.Cover,
		PositionLifeID: po.PositionLifeID, Trial: po.Trial,
		EntryDecision: trades.CopyEntryDecision(po.EntryDecision), PolicyID: po.PolicyID, PolicyContextID: po.PolicyContextID,
		ExitIntentID: po.ExitIntentID,
		Shares:       po.Shares, Price: po.Price, StopDist: po.StopDist, Reason: po.Reason,
		Strategy: po.Strategy, Strats: append([]float64(nil), po.Strats...), ProactMCID: po.ProactMCID, ProactBranch: po.ProactBranch, ProactMul: po.ProactMul, ProactExit: proactive.CopyEntryExit(po.ProactExit)}
	po.pilotFlags.apply(&act)
	origin := decisionCorrelation{po.CycleID, po.DecisionActionID}
	// Заявка могла ждать подтверждения долго. Перед исполнением обязательно
	// перепроверяем риск-гейты и фактическую позицию: иначе устаревшее «предложено»
	// может открыть вход при остановленном роботе или продать уже закрытый лонг.
	held := 0
	if lp := e.ledger[po.Ticker]; lp != nil {
		held = lp.qty
	}
	e.mu.Unlock()

	act, err := e.validateConfirmed(act, held)
	if err != nil {
		e.fillMu.Lock()
		e.mu.Lock()
		po.Status = statusCanceled
		po.Updated = time.Now()
		po.ErrMsg = err.Error()
		e.mu.Unlock()
		saveErr := e.saveStateSerial()
		e.fillMu.Unlock()
		log.Printf("[engine] подтверждение заявки %s отменено: %v", po.ID, err)
		if saveErr != nil {
			return fmt.Errorf("%v; cannot persist rejected confirmation: %w", err, saveErr)
		}
		return err
	}

	// Выставляем заявку на брокерский счёт через API; po получит фактический
	// статус исполнения (в работе / исполнена / ошибка).
	// Confirmed late fills during cancellation can shrink this accepted exit.
	// Its owner retains the reference; only other waiting proposals expire.
	e.mu.Lock()
	e.confirmingProposal = po
	e.mu.Unlock()
	defer func() { e.mu.Lock(); e.confirmingProposal = nil; e.mu.Unlock() }()
	return e.placeSerial(context.WithValue(ctx, decisionCorrelationKey{}, origin), act, po)
}

// validateConfirmed повторно проверяет устаревшую предложенную заявку перед выходом
// на брокера. Возвращает действие, ужатое до фактического объема выхода.

func (e *Engine) validateConfirmed(a Action, held int) (Action, error) {
	// Предложенное покрытие шорта нельзя исполнять, если шорта уже нет:
	// иначе покупка станет незапланированным открытием лонга.
	if a.Cover && held >= 0 {
		return a, fmt.Errorf("позиция %s уже закрыта", a.Ticker)
	}
	// Предложенный шорт стал недоступен в рантайме — исполнять его нельзя.
	if a.Short && !a.IsBuy && !e.ShortEnabled() {
		return a, fmt.Errorf("шорты выключены")
	}
	// Открытие шорта — отдельный вход. Если за время ожидания подтверждения
	// позиция уже изменилась, нельзя превращать его в выход или наращивание.
	if a.Short && !a.IsBuy && held != 0 {
		return a, fmt.Errorf("позиция %s уже открыта (%d шт)", a.Ticker, held)
	}
	// Proposed-лонг не должен превращаться в покрытие шорта, если за время
	// ожидания подтверждения позиция изменилась. Явное покрытие имеет Cover=true.
	if a.IsBuy && !a.Cover && !a.Short && held < 0 {
		return a, fmt.Errorf("позиция %s уже открыта (%d шт)", a.Ticker, held)
	}
	if manualEntry(a, held) {
		if err := e.checkEntryFreshness(a, time.Now()); err != nil {
			return a, err
		}
		now := time.Now()
		venue := e.sessionDecision(a.Ticker, now)
		if r := e.rk.CanEnterWithSession(now, venue.ReviewedOpen != nil); !r.Allow {
			return a, fmt.Errorf("вход запрещен риск-блоком: %s", r.Reason)
		}
		if e.cfg.MaxOrderErrors > 0 {
			if halted, why := e.ErrHalted(a.Ticker); halted {
				return a, fmt.Errorf("вход запрещен: %s", why)
			}
		}
		if err := venue.entryError(); err != nil {
			return a, err
		}
		if lost, ago := e.lostRecently(a.Ticker, time.Now()); lost {
			return a, fmt.Errorf("вход запрещен: недавний стоп-лосс %v назад", ago.Round(time.Second))
		}
		if held != 0 {
			return a, fmt.Errorf("позиция %s уже открыта (%d шт)", a.Ticker, held)
		}
		return a, nil
	}

	// Для выхода ужимаем заявку до фактической позиции. Это защищает от частичного
	// исполнения, произошедшего, пока заявка ждала ручного подтверждения.
	switch {
	case held > 0 && !a.IsBuy:
		if a.Shares > held {
			a.Shares = held
		}
	case held < 0 && a.IsBuy:
		if a.Shares > -held {
			a.Shares = -held
		}
	default:
		return a, fmt.Errorf("позиция %s уже закрыта", a.Ticker)
	}
	if a.Shares <= 0 {
		return a, fmt.Errorf("позиция %s уже закрыта", a.Ticker)
	}
	return a, nil
}

type orderCancelResult struct {
	Status          string `json:"status"`
	RequestedShares int    `json:"requestedShares"`
	FilledShares    int    `json:"filledShares"`
	Proposal        bool   `json:"proposal"`
}

// Cancel cancels one local proposal or one broker-backed working order.
func (e *Engine) Cancel(id string) error {
	return e.CancelContext(context.Background(), id)
}

func (e *Engine) CancelContext(ctx context.Context, id string) error {
	_, err := e.cancelObservedContext(ctx, id, nil)
	return err
}

func (e *Engine) CancelObservedContext(ctx context.Context, id, brokerID, revision string) error {
	_, err := e.cancelObservedContext(ctx, id, &orderCancelObservation{BrokerID: brokerID, Revision: revision})
	return err
}

func (e *Engine) cancelObservedContext(ctx context.Context, id string, observed *orderCancelObservation) (orderCancelResult, error) {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return orderCancelResult{}, err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return orderCancelResult{}, err
	}
	defer e.orderMu.Unlock()
	// The broker cancellation path owns its own fill checkpoints. Do not hold
	// fillMu while calling it: terminal/late fills must use the shared pipeline.
	e.mu.Lock()
	if err := e.checkPendingStateLocked(); err != nil {
		e.mu.Unlock()
		return orderCancelResult{}, err
	}
	var working *PendingOrder
	suspended := false
	for _, p := range e.pending {
		if p.ID == id && observed != nil && !observed.matches(p) {
			e.mu.Unlock()
			return orderCancelResult{}, fmt.Errorf("заявка изменилась; обновите список перед отменой")
		}
		if p.ID == id && (p.Status == statusWorking || p.Status == statusPartial) {
			working = p
			if p.ExitIntentID != "" {
				e.suspendExitLocked(p.Ticker, "owner canceled working continuation")
				suspended = true
			}
			break
		}
	}
	e.mu.Unlock()
	if working != nil {
		if suspended {
			e.fillMu.Lock()
			err := e.saveStateSerial()
			e.fillMu.Unlock()
			if err != nil {
				return orderCancelResult{}, err
			}
		}
		if err := e.cancelOrderSerialContext(ctx, working, "ручная отмена одной рабочей заявки"); err != nil {
			return orderCancelResult{}, err
		}
		e.mu.Lock()
		result := orderCancelResult{Status: working.Status, RequestedShares: working.Shares, FilledShares: working.Filled}
		e.mu.Unlock()
		return result, nil
	}
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.mu.Lock()
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.ID == id {
			if p.Status != statusProposed {
				e.mu.Unlock()
				return orderCancelResult{}, fmt.Errorf("заявка %s уже обработана (%s)", id, p.Status)
			}
			p.Status = statusCanceled
			p.Updated = time.Now()
			if p.ExitIntentID != "" {
				e.suspendExitLocked(p.Ticker, "owner canceled proposed continuation")
			}
			result := orderCancelResult{Status: p.Status, RequestedShares: p.Shares, Proposal: true}
			e.mu.Unlock()
			if err := e.saveStateSerial(); err != nil {
				return orderCancelResult{}, err
			}
			return result, nil
		}
	}
	e.mu.Unlock()
	return orderCancelResult{}, fmt.Errorf("заявка %s не найдена", id)
}

// CancelAllWorking отменяет и удаляет ВСЕ неисполненные заявки (кнопка «Очистить»):
// «в работе»/«частично исполнена» снимает через брокера, «предложена» и «ошибка»
// просто убирает из списка. Исполненные заявки остаются. Возвращает число удалённых
// заявок (или количество снятых через брокера при сбоях).

func (e *Engine) CancelAllWorking() (int, error) {
	return e.CancelAllWorkingContext(context.Background())
}

func (e *Engine) CancelAllWorkingContext(ctx context.Context) (int, error) {
	return e.cancelMatchingContext(ctx, func(p *PendingOrder) bool { return p.Status != statusFilled }, "заявка удалена по запросу очистить", true)
}

// CancelTicker retains broker orders until cancellation and the final fill have
// been observed. A concurrent checkpoint can never lose an in-flight order.
func (e *Engine) CancelTicker(ticker string) (int, error) {
	return e.CancelTickerContext(context.Background(), ticker)
}

func (e *Engine) CancelTickerContext(ctx context.Context, ticker string) (int, error) {
	return e.cancelMatchingContext(ctx, func(p *PendingOrder) bool { return p.Ticker == ticker && p.Status != statusFilled }, "снята по запросу быстрая продажа", false)
}

// SyncWorking подгружает активные неисполненные заявки брокера в список движка.
// Вызывается при инициализации: после перезапуска движок «видит» заявки, уже
// выставленные на счёт, и учитывает зарезервированные ими средства. Уже известные
// заявки (по OrderID) не дублируются.

func (e *Engine) SyncWorking(ctx context.Context) error {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.orderMu.Unlock()
	return e.syncWorkingSerial(ctx)
}

func (e *Engine) needsWorkingOrderSync() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.workingSyncPending
}

// Caller holds orderMu from the first read through checkpoint publication.
func (e *Engine) syncWorkingSerial(ctx context.Context) (result error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer func() {
		if result == nil {
			e.reconcileCheckpointedSubmissions(ctx, true)
			e.mu.Lock()
			e.workingSyncPending = false
			e.mu.Unlock()
		}
	}()
	fail := func(err error) error {
		e.mu.Lock()
		e.workingSyncPending = false
		e.uncertainExecutionLocked("*", "working-order reconciliation: "+err.Error())
		e.mu.Unlock()
		return err
	}
	readFailed := func(err error) error {
		if !transientBrokerReadError(err) && !sandboxWorkingReadUnavailable(e.br, err) {
			return fail(err)
		}
		e.mu.Lock()
		e.workingSyncPending = true
		e.mu.Unlock()
		return err
	}
	ords, err := broker.ReadWorkingOrders(ctx, e.br)
	if err != nil {
		return readFailed(err)
	}
	if err := ctx.Err(); err != nil {
		return readFailed(err)
	}
	// Validate the complete list before adopting anything. A malformed suffix
	// must not leave apparently valid but incomplete reservations in the engine.
	seen := make(map[string]bool, len(ords))
	e.mu.Lock()
	existing := map[string]*PendingOrder{}
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p != nil && p.OrderID != "" {
			existing[p.OrderID] = p
		}
	}
	for i := range ords {
		o := &ords[i]
		p := &PendingOrder{OrderID: o.ID, Ticker: o.Ticker, IsBuy: o.IsBuy, Shares: o.Shares}
		os := &broker.OrderState{Status: o.Status, FilledShares: o.FilledShares, Price: o.FilledPrice, Commission: o.Commission}
		st, validationErr := checkedEngineObservation(p, os)
		if validationErr == nil && (strings.TrimSpace(o.ID) == "" || strings.TrimSpace(o.Ticker) == "" || seen[o.ID] ||
			math.IsNaN(o.Price) || math.IsInf(o.Price, 0) || o.Price < 0 || (st != statusWorking && st != statusPartial)) {
			validationErr = fmt.Errorf("invalid or duplicate working-order identity, price or status")
		}
		if validationErr == nil && o.ExecutionType != "" && o.ExecutionType != broker.OrderTypeLimit && o.ExecutionType != broker.OrderTypeMarket {
			validationErr = fmt.Errorf("invalid working order execution type")
		}
		if known := existing[o.ID]; validationErr == nil && known != nil {
			p = known
			if known.Ticker != o.Ticker || known.IsBuy != o.IsBuy || known.Shares != o.Shares ||
				(known.ExecutionType != "" && o.ExecutionType != "" && known.ExecutionType != o.ExecutionType) ||
				(known.Status != statusWorking && known.Status != statusPartial) {
				validationErr = fmt.Errorf("working order contradicts local identity, execution type or terminal state")
			} else {
				_, validationErr = checkedEngineObservation(known, os)
			}
		}
		if validationErr != nil {
			e.recordRejectedObservationLocked(p, os, "working_list", validationErr, o)
			e.mu.Unlock()
			return fail(validationErr)
		}
		seen[o.ID] = true
		o.Status = st
	}
	e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return readFailed(err)
	}
	if len(ords) == 0 {
		return nil
	}
	// Брокерский Order не несет признака Short. После рестарта определяем его по
	// фактической позиции: продажа без достаточного лонга — это открытие/наращивание
	// шорта и должна резервировать маржу.
	posList, posErr := broker.ReadPositions(ctx, e.br)
	if posErr != nil {
		return readFailed(fmt.Errorf("positions unavailable during order reconciliation: %w", posErr))
	}
	heldBy := map[string]int{}
	for _, p := range posList {
		if _, duplicate := heldBy[p.Ticker]; duplicate || strings.TrimSpace(p.Ticker) == "" ||
			math.IsNaN(p.AvgPrice) || math.IsInf(p.AvgPrice, 0) || (p.Qty != 0 && p.AvgPrice <= 0) {
			return fail(fmt.Errorf("invalid position snapshot during order reconciliation"))
		}
		heldBy[p.Ticker] = p.Qty
	}
	e.mu.Lock()
	if err := ctx.Err(); err != nil {
		e.mu.Unlock()
		return readFailed(err)
	}
	const restoredOrderReason = "заявка в работе на счёте"
	const restoredProtectionReason = "защитный тейк-профит (восстановлено после рестарта)"
	for _, o := range ords {
		if known := existing[o.ID]; known != nil {
			// Older checkpoints did not keep the execution type of orders
			// recovered from the broker. Use only the broker's explicit type.
			if known.ExecutionType == "" && o.ExecutionType != "" {
				known.ExecutionType = o.ExecutionType
				if known.ExecutionType == broker.OrderTypeMarket && known.Protect {
					known.Protect = false
					if known.Reason == restoredProtectionReason {
						known.Reason = restoredOrderReason
					}
				}
			}
			continue
		}
		pendingID := e.nextPendingIDLocked()
		requested := o.Shares
		filled := o.FilledShares
		po := &PendingOrder{
			ID: pendingID, Created: time.Now(),
			Ticker: o.Ticker, IsBuy: o.IsBuy, Shares: requested, Filled: filled, FilledNotional: float64(filled) * o.FilledPrice, Price: o.Price,
			Reason: restoredOrderReason, Status: mapStatus(o.Status), ExecutionType: o.ExecutionType,
			OrderID: o.ID, Updated: time.Now(),
		}
		if filled > 0 {
			e.accountingHaltLocked(o.Ticker, "adopted partial execution requires trade-history reconciliation")
			if o.Commission != nil && !math.IsNaN(*o.Commission) && !math.IsInf(*o.Commission, 0) {
				po.FilledCommission, po.FeeSource = *o.Commission, "broker"
			}
		}
		// Продажа сверх текущей длинной позиции (или без нее) — это открытие/наращивание
		// шорта. После рестарта иначе активный шорт-вход терял признак Short и не
		// резервировал маржу.
		if !o.IsBuy {
			held := heldBy[o.Ticker]
			// Сравниваем с неисполненным остатком, а не с исходным объемом:
			// частично исполненная продажа лонга не должна превращаться в шорт.
			remaining := o.Shares - o.FilledShares
			if remaining < 0 {
				remaining = 0
			}
			po.Short = held < remaining
		}
		// После рестарта защитная лимитная продажа снова приходит из брокера как обычная
		// заявка. Восстанавливаем её признак: если это лимитная продажа по цене ≈ цене
		// входа × (1+ProtectPct) текущей длинной позиции — это защитный тейк-профит, и его
		// движок не должен снимать по времени и мешать дедупликации настоящих выходов.
		if !o.IsBuy && o.ExecutionType != broker.OrderTypeMarket && e.cfg.ProtectTake && e.cfg.ProtectPct > 0 {
			if lp := e.ledger[o.Ticker]; lp != nil && lp.qty > 0 && lp.avg > 0 && o.Price > 0 {
				target := lp.avg * (1 + e.cfg.ProtectPct)
				if math.Abs(o.Price-target)/target < 0.002 {
					po.Protect = true
					po.Reason = restoredProtectionReason
				}
			}
		}
		e.pending = append(e.pending, po)
		log.Printf("[engine] синхронизирована заявка %s: %s %d шт (%s)", o.ID, arrow(o.IsBuy), o.Shares, o.Ticker)
	}
	e.mu.Unlock()
	e.fillMu.Lock()
	err = e.saveStateSerial()
	e.fillMu.Unlock()
	if err != nil {
		return fail(err)
	}
	return nil
}

// Reserved возвращает сумму, зарезервированную активными заявками на покупку
// «в работе»/«частично исполнена» у брокера (с биржевым OrderID). Эти деньги уже
// заняты заявками и не могут быть потрачены на создание новых заявок.

func (e *Engine) Reserved() float64 { return e.reservedObserved(nil) }

func (e *Engine) reservedObserved(observation *cycleReservationObservation) float64 {
	e.mu.Lock()
	invalid := false
	if observation != nil {
		observation.Costs = e.cost
		observation.Leverage = e.ShortLeverageLocked()
	}
	var v float64
	for _, p := range e.pending {
		if p == nil {
			invalid = true
			continue
		}
		if observation != nil {
			observation.append(p)
		}
		working := p.Status == statusWorking || p.Status == statusPartial
		if working && (p.OrderID == "" || p.Shares <= 0 || p.Filled < 0 || p.Filled > p.Shares || p.Price <= 0 || math.IsNaN(p.Price) || math.IsInf(p.Price, 0)) {
			invalid = true
			continue
		}
		if p.Shares <= 0 || p.Price <= 0 {
			continue
		}
		active := (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != ""
		if !active {
			continue
		}
		// Для частично исполненной заявки резервируется только остаток; уже
		// исполненная часть учтена в позиции и свободном капитале.
		remaining := p.Shares - p.Filled
		if remaining <= 0 {
			continue
		}
		if p.IsBuy {
			v += float64(remaining) * p.Price * (1 + e.cost.CommissionPct + e.cost.SpreadPct + e.cost.SlippagePct)
		} else if p.Short {
			// Активная продажа без бумаги резервирует маржу, а не номинал. Комиссия
			// и буфер исполнения платятся полностью.
			costPct := e.cost.CommissionPct + e.cost.SpreadPct + e.cost.SlippagePct
			v += float64(remaining) * p.Price * (1/e.ShortLeverageLocked() + costPct)
		}
	}
	e.mu.Unlock()
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		invalid = true
	}
	if invalid {
		e.HoldNewEntries("invalid local pending reservation")
		if observation != nil {
			observation.Issue = "invalid_pending_reservation"
		}
		return 0
	}
	if observation != nil {
		observation.Value = v
	}
	return v
}

// ShortLeverageLocked возвращает эффективное плечо шорта. Источник истины —
// рисковый движок: он использует то же значение и при расчете размера, и при
// контроле маржи. Вызывается при удержании e.mu, но собственный mutex rk безопасен.
func (e *Engine) ShortLeverageLocked() float64 {
	lev := e.rk.Config().ShortLeverage
	if lev < 1 {
		return 1
	}
	return lev
}

// ManualOrder — ручная заявка из веб-интерфейса: выставляет на брокерский счёт через
// API и отслеживает её в списке заявок и в журнале (как заявку автоторговли). Только
// для живого брокера; qty должно быть кратно лоту (лотирование делает вызывающий код).

func (e *Engine) ManualOrder(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason string) error {
	return e.manualOrder(ctx, isBuy, ticker, qty, price, reason, "", false)
}

func (e *Engine) ManualObservedOrder(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason, reference string) error {
	return e.manualOrder(ctx, isBuy, ticker, qty, price, reason, reference, true)
}

func (e *Engine) manualOrder(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason, reference string, observed bool) error {
	ctx, cancel, operationErr := engineOperationContext(ctx)
	if operationErr != nil {
		return operationErr
	}
	defer cancel()
	receivedAt := time.Now()
	if qty <= 0 {
		return fmt.Errorf("некорректное количество: %d", qty)
	}
	a := Action{Ticker: ticker, IsBuy: isBuy, Shares: qty, Price: price, Reason: reason}
	a.preserveLimit = price > 0
	a.PositionRef = reference
	a.positionClient = observed
	// Ручные входы не должны обходить дневной стоп и другие защитные гейты.
	// Выход из позиции (продажа лонга или выкуп шорта) продолжает работать всегда.
	held := 0
	e.mu.Lock()
	if lp := e.ledger[ticker]; lp != nil {
		held = lp.qty
	}
	a.manualRoleKnown = true
	a.positionExpectedReduction = !manualEntry(a, held)
	if a.positionExpectedReduction {
		a.positionRequired = true
		if !observed {
			a.PositionLifeID = e.positionLifeLocked(ticker)
			a.positionMaxShares = qty
			a.positionAccepted = true
		}
	}
	// Дубль-гейт ручных/агентских заявок (инцидент 16.10.2026 VSEH): пока по
	// бумаге «в работе»/«частично исполнена» заявка того же направления (включая
	// защитные продажи), новую не ставим — повторное размещение при ошибке
	// предыдущего RPC исполняется у брокера вторично и уводит позицию в шорт/
	// переворот (две продажи 434 шт исполнились при позиции 434 → маржинальный
	// шорт −2170, покрытый с убытком и комиссиями; GAZP: входы 320+1280 шт).
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p != nil && p.Ticker == ticker && p.IsBuy == isBuy &&
			(p.Status == statusWorking || p.Status == statusPartial) {
			e.mu.Unlock()
			return fmt.Errorf("%s: уже есть активная заявка (%s %d шт, %s) — дождитесь её исхода или отмените",
				ticker, arrow(isBuy), p.Shares, p.Status)
		}
	}
	e.mu.Unlock()
	if manualShort(a, held) {
		a.Short = true
	}
	// Ручная покупка при короткой позиции — только покрытие. Новый лонг после
	// покрытия требует отдельной заявки и повторной проверки риска.
	if a.IsBuy && held < 0 {
		a.Cover = true
	}
	if manualShort(a, held) && !e.ShortEnabled() {
		return fmt.Errorf("шорты выключены — продажа сверх позиции запрещена")
	}
	if manualEntry(a, held) {
		var err error
		a, err = e.stampRequestedEntry(a, receivedAt)
		if err != nil {
			return err
		}
		now := time.Now()
		venue := e.sessionDecision(a.Ticker, now)
		if r := e.rk.CanEnterWithSession(now, venue.ReviewedOpen != nil); !r.Allow {
			return fmt.Errorf("вход запрещен риск-блоком: %s", r.Reason)
		}
		if e.cfg.MaxOrderErrors > 0 {
			if halted, why := e.ErrHalted(ticker); halted {
				return fmt.Errorf("вход запрещен: %s", why)
			}
		}
		if err := venue.entryError(); err != nil {
			return err
		}
		if lost, ago := e.lostRecently(ticker, time.Now()); lost {
			return fmt.Errorf("вход запрещен: недавний стоп-лосс %v назад", ago.Round(time.Second))
		}
	}
	err := e.place(ctx, a, nil) // ref=nil → создаётся новая отслеживаемая заявка
	if err == nil {
		// Ownership and attribution follow confirmed fills, including delayed fills.
		// Не ждем следующий цикл: после ручной покупки сразу ставим/чистим защиту.
		e.ensureProtectsContext(ctx)
	}
	return err
}

// manualShort определяет, открывает ли ручная продажа новый шорт или разворот.
// Обычный выход из лонга (в том числе частичный) к ней не относится.

func manualShort(a Action, held int) bool {
	return !a.IsBuy && (held <= 0 || a.Shares > held)
}

// manualEntry отличает ручной вход/наращивание от обычного выхода. Частичный выход
// и разворот с объемом больше текущей позиции тоже считаются входом по риску.

func manualEntry(a Action, held int) bool {
	if held > 0 && !a.IsBuy && a.Shares <= held {
		return false
	}
	if held < 0 && a.IsBuy && a.Shares <= -held {
		return false
	}
	return true
}

// place выставляет заявку на брокерский счёт через API и отслеживает её: создаёт
// livePriceLift дотаскивает лимитную цену заявки до живой биржевой котировки
// («lift to fill»): если расчётный прогноз из свечей не пересекает реальный спред,
// покупку поднимаем до лучшего ask, продажу опускаем до лучшего bid — так заявка
// реально исполнится. Улучшает вероятность исполнения при минимальной деградации
// цены (лучше цена не становится хуже гарантированного уровня). Рыночные заявки
// (Price<=0) и недоступность L1 (ErrNoLiveQuote) не трогаем.

func (e *Engine) livePriceLift(a Action) Action {
	return e.livePriceLiftContext(context.Background(), a)
}

func (e *Engine) livePriceLiftContext(ctx context.Context, a Action) Action {
	if !e.cfg.LivePrice || a.Price <= 0 || a.preserveLimit {
		return a
	}
	q, err := broker.ReadQuote(ctx, e.br, a.Ticker)
	if err != nil {
		return a // живой котировки нет (paper/moex) — используем расчётную цену
	}
	if _, accountBacked := e.br.(broker.AccountSnapshotter); accountBacked && !broker.ValidEntryQuote(q, time.Now()) {
		e.mu.Lock()
		held := 0
		if p := e.ledger[a.Ticker]; p != nil {
			held = p.qty
		}
		e.mu.Unlock()
		if manualEntry(a, held) {
			// A later valid quote cannot undo a limit already widened here.
			return a
		}
	}
	if a.IsBuy && q.Ask > a.Price {
		if !a.Cover && !a.Short {
			a.StopDist = repriceLongStopDistance(a.Price, q.Ask, a.StopDist)
		}
		a.Price = q.Ask
	} else if !a.IsBuy && q.Bid > 0 && q.Bid < a.Price {
		a.Price = q.Bid
	}
	return a
}

// (или обновляет, если передан ref) запись в списке заявок с фактическим статусом
// исполнения, сообщённым брокером, и фиксирует событие в журнале. Возвращает ошибку
// брокера, если заявку не удалось выставить (запись в списке и журнале всё равно
// фиксируется со статусом ошибки).

func (e *Engine) place(ctx context.Context, a Action, ref *PendingOrder) error {
	a.ProactExit = proactive.CopyEntryExit(a.ProactExit)
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return err
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return err
	}
	defer e.orderMu.Unlock()
	return e.placeSerial(ctx, a, ref)
}

// Caller holds orderMu for the complete check, cancellation and submission.
func (e *Engine) placeSerial(ctx context.Context, a Action, ref *PendingOrder) error {
	a.decisionOrigin = decisionLink(ctx)
	if !validDecisionCorrelation(a.decisionOrigin) {
		return fmt.Errorf("invalid submission decision origin")
	}
	a.ProactExit = proactive.CopyEntryExit(a.ProactExit)
	a.EntryDecision = trades.CopyEntryDecision(a.EntryDecision)
	if d := a.EntryDecision; d != nil {
		if d.Validate() != nil || d.Ticker != a.Ticker || d.Buy != a.IsBuy || d.PolicyID != a.PolicyID || d.PolicyContextID != a.PolicyContextID || d.At.After(time.Now()) {
			return fmt.Errorf("invalid original entry decision")
		}
	}
	if err := ctx.Err(); err != nil {
		return unsentReductionError(a, err)
	}
	if err := e.validateOrderInput(a); err != nil {
		return err
	}
	if err := e.acceptPositionAction(&a, ref, time.Now()); err != nil {
		return err
	}
	e.mu.Lock()
	if err := e.checkExitContinuationLocked(a); err != nil {
		e.mu.Unlock()
		return err
	}
	heldBefore := 0
	var beforeExitPreparation positionObservationBasis
	if p := e.ledger[a.Ticker]; p != nil {
		heldBefore = p.qty
		if a.ExitIntentID != "" {
			beforeExitPreparation = positionObservationBasis{quantity: p.qty, average: p.avg}
		}
	}
	if err := e.checkAutomaticManualControlLocked(a, heldBefore); err != nil {
		e.mu.Unlock()
		return err
	}
	e.mu.Unlock()
	if manualEntry(a, heldBefore) {
		if err := e.checkSubmissionRisk(a, ref, time.Now()); err != nil {
			return err
		}
	}
	if err := e.checkHistoricalRegime(a, time.Now()); err != nil {
		return err
	}
	if err := e.checkAccountingOrder(a); err != nil {
		return err
	}
	// Kill-switch выходов (ExitRejectHalt, аудит 22.10.2026): если повторы выхода
	// по тикеру остановлены (например, 30079 «Инструмент недоступен для торгов»),
	// не перевыставляем одну и ту же отклонённую заявку каждый цикл (AVAN: шторм
	// 3171 заявок) — позиция «заморожена» до конца дня, расхождение устраняется
	// ручной сверкой брокер/леджер.
	if e.exitByLedger(a) {
		if halted, why := e.ExitHalted(a.Ticker); halted {
			return fmt.Errorf("%s: повторы выхода остановлены (%s)", a.Ticker, why)
		}
	}
	if _, verifiedBroker := e.br.(broker.AccountSnapshotter); verifiedBroker && !manualEntry(a, heldBefore) {
		// Keep an existing protection intact when the competing-order set
		// cannot be verified. Do not cancel first and discover that later.
		if _, err := e.verifyExitOrderSetContext(ctx, a, false); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return unsentReductionError(a, err)
	}
	if urgentMarketExit(a) {
		skip, err := e.prepareUrgentExitSerial(ctx, &a, ref)
		if err != nil || skip {
			return err
		}
	}
	// Защитная продажа «лежит» в стакане ВЫШЕ рынка — её цену НЕ тянем к живой котировке
	// (иначе она опустилась бы до best bid и тут же исполнилась). Обычные заявки — лифтим.
	if !a.Protect {
		a = e.livePriceLiftContext(ctx, a)
	}
	if err := e.checkAIEntryTarget(a, heldBefore); err != nil {
		return err
	}
	// Для рынка без стакана и для учетного fallback рыночной live-заявки берем
	// последнюю расчетную цену ДЛЯ ЛЕДЖЕРА (оценка стоимости и комиссии).
	// НО брокеру передаём исходную цену (0 = рыночная заявка): заполнение a.Price
	// из prevPrice превращало рыночный стоп в лимитную заявку, которая на
	// падающем рынке не исполнялась и «ползла» вниз (инцидент 17.09).
	market := a.Price <= 0
	// estPrice больше не нужен: a.Price заполняется prevPrice только для леджера
	if a.Price <= 0 {
		e.mu.Lock()
		last := e.prevPrice[a.Ticker]
		e.mu.Unlock()
		if last > 0 {
			a.Price = last // цена для леджера и оценки комиссии; брокеру — 0
		}
	}
	// The ledger keeps its reference price. Only adapters supporting market
	// orders receive a zero limit. Check the actual type before touching protection.
	brPrice := a.Price
	if _, ok := e.br.(broker.MarketOrders); market && ok {
		brPrice = 0
	}
	executionType := "limit"
	if brPrice == 0 {
		executionType = "market"
	}
	if manualEntry(a, heldBefore) {
		if err := e.checkEntryTimeWithClock(a.Ticker, brPrice > 0, time.Now); err != nil {
			return err
		}
	}
	// Remove orphaned sell protection before a buy without a long position.
	// For an addition, the current position owns its protection until the
	// maintenance pass can resize it against confirmed fills.
	if a.IsBuy && !a.Protect && heldBefore <= 0 {
		if err := e.checkPositionAction(a); err != nil {
			return err
		}
		e.cancelProtectsSerialContext(ctx, a.Ticker, "новый вход — старая защита снята")
	}

	// Обычная продажа = выход из позиции (стоп-лосс, тейк-профит, сигнал, ребаланс, рез):
	// снимаем висящую защитную продажу по этой бумаге, чтобы она не сработала по
	// уже закрываемой позиции.
	if !a.IsBuy && !a.Protect {
		if err := e.checkPositionAction(a); err != nil {
			return err
		}
		// Защитная заявка могла исполниться прямо перед отменой.refreshFinalFill
		// уже изменил леджер; ужимаем выход под фактическую позицию, иначе
		// повторная продажа/покрытие уйдет в переворот.
		if canceled := e.cancelProtectsSerialContext(ctx, a.Ticker, "выход из позиции — защитная продажа снята"); canceled > 0 {
			e.mu.Lock()
			var held int
			if lp := e.ledger[a.Ticker]; lp != nil {
				held = lp.qty
			}
			e.mu.Unlock()
			// Выход должен соответствовать фактическому знаку позиции. Если защитная
			// заявка уже закрыла её, повторный выход не выставляем.
			if (!a.IsBuy && held > 0 && a.Shares > held) ||
				(a.IsBuy && held < 0 && a.Shares > -held) {
				if !a.IsBuy {
					a.Shares = held
				} else {
					a.Shares = -held
				}
			}
			if a.Shares <= 0 || (!a.IsBuy && held <= 0) || (a.IsBuy && held >= 0) {
				log.Printf("[engine] пропуск выхода %s: позиция уже закрыта защитной заявкой", a.Ticker)
				return nil
			}
		}
	}
	debugf("создаю заявку на %s %s %d шт по %.2f (причина: %s)", a.Ticker, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
	ent := broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		Message: a.Reason}
	var o *broker.Order
	var err error
	if err := e.checkAccountingOrder(a); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return unsentReductionError(a, err)
	}
	if err := e.validateOrderInput(a); err != nil {
		return err
	}
	if err := e.checkSubmissionRisk(a, ref, time.Now()); err != nil {
		return err
	}
	// Cancellation may have confirmed additional entry fills and expanded a
	// full exit. Classify and account for submission against the new position.
	heldBeforeSubmission := e.heldShares(a.Ticker)
	entry := manualEntry(a, heldBeforeSubmission)
	if a.ExitIntentID != "" && entry {
		return fmt.Errorf("%s: automatic exit would increase exposure", a.Ticker)
	}
	brokerObservedAt := time.Now()
	brokerBasis, err := e.checkBrokerAccountEvidenceContext(ctx, a, market, beforeExitPreparation)
	if err != nil {
		if entry && e.openingRangeRequestID(a) != "" {
			return unsentOpeningRangeReadError(err)
		}
		return err
	}
	// Account/quote reads may have taken time while another worker recorded a
	// risk or accounting hold. Recheck local gates before committing the intent.
	if err := e.checkAccountingOrderEvidence(a, brokerBasis, "after_broker_evidence"); err != nil {
		return err
	}
	if err := e.checkSubmissionRisk(a, ref, time.Now()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return unsentReductionError(a, err)
	}
	var requestID string
	if entry {
		if err := e.checkAdaptiveCapital(a, brokerBasis, time.Now()); err != nil {
			return err
		}
		if err := e.checkKellyCapital(a, brokerBasis, time.Now()); err != nil {
			return err
		}
		if err := e.checkEntryTimeWithClock(a.Ticker, brPrice > 0, time.Now); err != nil {
			return err
		}
		requestID, err = e.openingRangeSubmissionID(ctx, a, time.Now())
		if err != nil {
			return err
		}
		if err := e.reserveEntryAttempt(time.Now()); err != nil {
			return err
		}
	}
	request, intentErr := e.beginSubmissionWithID(a, brPrice, requestID, a.decisionOrigin)
	if intentErr != nil {
		return intentErr
	}
	prepared, preflightErr := e.prepareEntryPreflight(ctx, a, request, brokerBasis)
	if preflightErr != nil {
		e.finishSubmission(request.RequestID, a.Ticker, "")
		return preflightErr
	}
	var responseAt time.Time
	var responseOrder *broker.Order
	adapterCalled := false
	defer func() { e.finishEntryPreflight(prepared, brokerBasis, adapterCalled, responseAt, responseOrder, err) }()
	a.proactMCRequestID = request.RequestID
	submissionID := request.RequestID
	// Checkpoint/intent I/O can outlast any earlier authorization. A risk halt,
	// policy revision or uncertain execution recorded during those writes must
	// be observed before the broker call, for entries and reductions alike.
	// The current attempt is already reserved: rechecking its rate limit would
	// reject itself. A locally rejected intent is completed without an order;
	// its conservative spent attempt is retained.
	o, adapterCalled, err = e.dispatchOrder(ctx, a, request, ref, heldBeforeSubmission, brokerBasis, brokerObservedAt)
	if !adapterCalled {
		e.finishSubmission(submissionID, a.Ticker, "")
		return e.unsentSubmissionError(a, prepared, err)
	}
	responseAt = time.Now()
	if o != nil {
		copy := copyPreflightOrder(*o)
		responseOrder = &copy
	}
	var unsent *broker.UnsentSubmissionError
	if errors.As(err, &unsent) {
		// The adapter's final local guard refused before PostOrder. Complete
		// this intent without inventing a broker reject or penalising exits.
		e.finishSubmission(submissionID, a.Ticker, "")
		if o == nil {
			return e.unsentSubmissionError(a, prepared, err)
		}
		return unsentReductionError(a, err)
	}
	var st string
	if err == nil {
		var observationErr error
		st, observationErr = checkedSubmittedOrder(request, o)
		if observationErr != nil {
			e.mu.Lock()
			e.recordRejectedObservationLocked(&PendingOrder{EntryDecision: trades.CopyEntryDecision(a.EntryDecision), PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID, OrderID: request.RequestID, Ticker: a.Ticker, IsBuy: a.IsBuy, Shares: a.Shares}, submittedObservation(o), "submission", observationErr, o)
			e.mu.Unlock()
			err = &broker.UncertainExecutionError{RequestID: request.RequestID, Cause: observationErr}
		}
	}
	if err != nil {
		var uncertain *broker.UncertainExecutionError
		if errors.As(err, &uncertain) {
			e.mu.Lock()
			e.uncertainExecutionLocked(a.Ticker, uncertain.RequestID)
			e.mu.Unlock()
		} else {
			e.finishSubmission(submissionID, a.Ticker, "")
		}
		errText := friendlyOrderErr(a.Ticker, err).Error()
		ent.Status = statusError
		ent.Message = a.Reason + " — ошибка: " + errText
		e.recordExecution(a, ref, statusError, "", errText, executionType)
		log.Printf("[engine] ошибка %s %s: %v", arrow(a.IsBuy), a.Ticker, err)
		e.jn.Add(ent)
		// Сбой защитной продажи не считается ошибкой входа и не паузит новые покупки.
		if !a.Protect {
			e.noteOrderError(a)
			// Отказ брокера по заявке ВЫХОДА (стоп/тейк/жёсткий рез/EOD) идёт в
			// стоп повторов выхода (ExitRejectHalt); входы паузит MaxOrderErrors.
			if e.exitByLedger(a) {
				e.noteExitReject(a, err)
			}
		} else {
			// Backoff повторных попыток защитной продажи (см. ensureProtects/protectRetryWait):
			// отклонённую заявку не перевыставляем каждый цикл.
			e.setProtectErr(a.Ticker)
			// 30034 на защитную ПРОДАЖУ — «бумаг нет на счёте» даже при числящейся позиции.
			// Сверяемся с брокером: если движок держит длинную позицию, а брокер бумаг не
			// имеет — это фантом, и эскалация до рыночной продажи бесполезна (TGKA/FLOT 28.09:
			// 14 отказов, позиции не выходили часами). Флаг «фантом» блокирует новые входы,
			// снимает активные защиты и прекращает долбёжку брокера.
			if !a.IsBuy && errIsInsufficientFunds(err) {
				e.reconcilePhantomForRejectedProtectSerialContext(ctx, a.Ticker)
			}
		}
		return err
	}
	// Успешное размещение — сбрасываем счётчик подряд идущих ошибок ПО ЭТОЙ бумаге
	// (восстановление); чужие тикеры свою серию ошибок сохраняют.
	e.clearOrderErrors(a.Ticker)
	if a.Protect {
		e.clearProtectErr(a.Ticker)
	}
	brokerID := o.ID
	ent.OrderID = o.ID
	// Count once at the serialized submission boundary, before any fill/checkpoint
	// can be saved. Manual, agent and confirmed requests share this boundary.
	if brokerID != "" && (st == statusWorking || st == statusPartial || st == statusFilled || st == statusCanceled) && entry {
		e.fillMu.Lock()
		admittedAt := responseAt
		e.mu.Lock()
		e.advanceEntryDayLocked(admittedAt)
		e.entryCount++
		e.recordPilotAdmissionLocked(a, admittedAt)
		e.mu.Unlock()
		e.recordProactivePlacement(a, nil, admittedAt)
		e.fillMu.Unlock()
	}
	// Фактическое исполнение — обновляем средневзвешенную позицию для расчёта P/L.
	// При закрытии позиции здесь формируется сделка и пишется в хранилище.
	filledShares := o.FilledShares
	if filledShares > 0 {
		// checkedSubmittedOrder normalises lagging active statuses only after
		// validating the complete observation, including quantity and price.
		e.fillMu.Lock()
		progress := &PendingOrder{EntryDecision: trades.CopyEntryDecision(a.EntryDecision), PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID, Ticker: a.Ticker, OrderID: brokerID, Shares: a.Shares, Price: a.Price, StopDist: a.StopDist, IsBuy: a.IsBuy, ProactMCID: a.ProactMCID, ProactBranch: a.ProactBranch, ProactMul: a.ProactMul, ProactExit: proactive.CopyEntryExit(a.ProactExit)}
		e.mu.Lock()
		newly, fillPrice := e.advanceFillLocked(progress, filledShares, submittedObservation(o).Price)
		filledCommission, feeSource := e.cumulativeFeeLocked(progress, newly, fillPrice, o.Commission)
		evidence := orderFillEvidenceLocked(progress)
		e.mu.Unlock()
		if newly == 0 {
			e.fillMu.Unlock()
			return fmt.Errorf("execution recorded with invalid price; reconciliation required")
		}
		// Комиссию пересчитываем по фактически исполненному объёму. Полная комиссия
		// заявки при частичном филле завышала бы P/L и обучала модель на ложных убытках.
		ent.FillPrice = fillPrice
		ent.Commission = filledCommission
		ent.CommissionSource = feeSource
		ent.Shares = filledShares // журнал и сделка должны относиться к фактическому филлу
		tracked := e.recordExecution(a, ref, st, brokerID, "", executionType)
		if tracked != nil {
			// Запоминаем уже учтенный филл, чтобы refreshWorking не применил его повторно.
			e.mu.Lock()
			tracked.Filled = progress.Filled
			tracked.FilledNotional = progress.FilledNotional
			tracked.FilledCommission = progress.FilledCommission
			tracked.FeeSource = progress.FeeSource
			e.mu.Unlock()
		}
		e.applyFillRecordedSerial(a.Ticker, a.IsBuy, filledShares, fillPrice, filledCommission, a.Reason, a.Strategy, a.Strats, time.Now(), !a.Short, feeSource, evidence)
		e.mu.Lock()
		e.settleExitContinuationLocked(tracked)
		e.mu.Unlock()
		e.fillMu.Unlock()
	} else {
		tracked := e.recordExecution(a, ref, st, brokerID, "", executionType)
		e.mu.Lock()
		if o.Commission != nil && *o.Commission > 0 {
			// No shares to allocate the fee to. Preserve the broker observation
			// and hold new exposure until it can be attributed.
			e.cumulativeFeeLocked(tracked, 0, 0, o.Commission)
		}
		e.settleExitContinuationLocked(tracked)
		e.mu.Unlock()
		e.saveState()
	}
	// A partial fill already creates exposure. Its timestamp must survive
	// cancellation/restart just like a complete fill, regardless of raw status.
	if filledShares > 0 && (a.IsBuy || a.Short) {
		e.mu.Lock()
		e.lastTrade[a.Ticker] = time.Now()
		e.mu.Unlock()
	}
	log.Printf("[engine] %s %s %d шт → %s (заявка %s)", arrow(a.IsBuy), a.Ticker, a.Shares, st, brokerID)
	receipt := e.submissionReceipt(submissionID, brokerID, st)
	// Seal the original preflight before checkpointing an accepted request.
	// A restart can then acknowledge that request without reconstructing checks.
	if receipt.AccountSHA256 != "" {
		e.finishEntryPreflight(prepared, brokerBasis, adapterCalled, responseAt, responseOrder, err)
		prepared = nil
	}
	e.fillMu.Lock()
	e.mu.Lock()
	e.stageSubmissionReceiptLocked(submissionID, receipt)
	e.mu.Unlock()
	checkpointErr := e.saveStateSerial()
	e.fillMu.Unlock()
	if checkpointErr != nil {
		return checkpointErr
	}
	e.finishSubmission(submissionID, a.Ticker, brokerID)
	ent.Status = st
	e.jn.Add(ent)
	return nil
}

// record создаёт новую отслеживаемую заявку в списке движка либо обновляет
// статус уже существующей (ref), сохраняя расшифрованную ошибку (errMsg).

func (e *Engine) record(a Action, ref *PendingOrder, st, brokerID, errMsg string) *PendingOrder {
	return e.recordExecution(a, ref, st, brokerID, errMsg, "")
}

func (e *Engine) recordExecution(a Action, ref *PendingOrder, st, brokerID, errMsg, executionType string) *PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ref != nil {
		ref.CycleID, ref.DecisionActionID = a.decisionOrigin.CycleID, a.decisionOrigin.ActionID
		ref.Status = st
		if executionType != "" {
			ref.ExecutionType = executionType
			ref.ExitIntentID = a.ExitIntentID
			ref.Shares, ref.Price = a.Shares, a.Price
			ref.StopDist = a.StopDist
		}
		ref.ProactMCID = a.ProactMCID
		ref.ProactBranch, ref.ProactMul = a.ProactBranch, a.ProactMul
		ref.ProactExit = proactive.CopyEntryExit(a.ProactExit)
		ref.PositionLifeID = a.PositionLifeID
		ref.Trial = a.Trial
		ref.pilotFlags = pilotClassified | entryPilotFlags(a)
		if brokerID != "" {
			ref.OrderID = brokerID
		}
		ref.ErrMsg = errMsg
		ref.EntryDecision = trades.CopyEntryDecision(a.EntryDecision)
		ref.Updated = time.Now()
		return ref
	}
	pendingID := e.nextPendingIDLocked()
	po := &PendingOrder{EntryDecision: trades.CopyEntryDecision(a.EntryDecision), PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID,
		pilotFlags: pilotClassified | entryPilotFlags(a),
		CycleID:    a.decisionOrigin.CycleID, DecisionActionID: a.decisionOrigin.ActionID,
		PositionLifeID: a.PositionLifeID, Trial: a.Trial,
		ExecutionType: executionType,
		ExitIntentID:  a.ExitIntentID,
		ID:            pendingID, Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price, StopDist: a.StopDist,
		Reason: a.Reason, Status: st, OrderID: brokerID, ErrMsg: errMsg, Updated: time.Now(),
		Protect: a.Protect, Cover: a.Cover, Strategy: a.Strategy, Strats: a.Strats,
		ProactMCID: a.ProactMCID, ProactBranch: a.ProactBranch, ProactMul: a.ProactMul, ProactExit: proactive.CopyEntryExit(a.ProactExit),
	}
	if e.workingOrderEntryLocked(po) {
		po.PortfolioSelectionID = e.portfolioSelectionID()
	}
	e.pending = append(e.pending, po)
	return po
}

func arrow(buy bool) string {
	if buy {
		return "ПОКУПАЮ"
	}
	return "ПРОДАЮ"
}

// fetchAllQuotes — параллельно загружает свечи по всем бумагам и считает
// baseQuote (цену, сигнал, балл, стоп/цель, лимиты).
// fetchAllQuotes параллельно загружает свечи по всем бумагам и считает Quote.
// При htfBars>0 и рабочем интервале < 1440 дополнительно подтягивает ДНЕВНЫЕ свечи
// (старший таймфрейм, MTF): дневные закрытия передаются в baseQuote для фильтра
// направления новых входов. Дневные свечи меняются раз в день — выборка допустима.
