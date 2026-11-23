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
)

// protectExitWarnN — после скольких подряд ОТКЛОНЁННЫХ брокером попыток выставить
// защитный/выходной ордер по тикеру логируем громкое предупреждение (один раз за эпизод).
// Случай из реальности (24.09): песочница весь день отклоняла защитную продажу SBER
// «код 30034: Недостаточно средств», из-за чего прибыльная позиция не выходила по тейку
// и в итоге закрылась в минус на жёстком резе. Порог — чтобы не спамить при разовом сбое,
// но вовремя показать оператору «позиция не закрывается».
const protectExitWarnN = 6

// protectActive requires protective orders and fresh instrument availability.
// Tinkoff implements this capability in both broker environments.
func (e *Engine) protectActive() bool {
	if !e.cfg.ProtectTake || e.cfg.ProtectPct <= 0 {
		return false
	}
	_, ok := e.br.(broker.TradingAvailability)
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
	e.ensureProtectsContext(context.Background())
}

func (e *Engine) ensureProtectsContext(ctx context.Context) {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return
	}
	defer cancel()
	if !e.protectActive() {
		return
	}
	// Maintenance uses fresh instrument availability before changing cover.
	// Orphan cancellations remain reachable across exchange sessions.
	e.maintainPositionProtectsContext(ctx)
}

// Called after the broker capability check; tests use in-memory transports.
func (e *Engine) maintainPositionProtects() {
	e.maintainPositionProtectsContext(context.Background())
}

func (e *Engine) maintainPositionProtectsContext(ctx context.Context) {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return
	}
	defer cancel()
	e.mu.Lock()
	longs := make(map[string]protectedPosition, 8)
	for t, lp := range e.ledger {
		if _, closing := e.exitContinuations[t]; closing {
			continue
		}
		if lp != nil && lp.qty > 0 && lp.avg > 0 {
			longs[t] = protectedPosition{avg: lp.avg, shares: lp.qty}
		}
	}
	var stale []string
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Protect && (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			// Positions waiting for a full exit are omitted from maintenance.
			// Their existing protection stays in place until the exit can proceed.
			if held := e.ledger[p.Ticker]; held == nil || held.qty <= 0 {
				stale = append(stale, p.Ticker)
			}
		}
	}
	e.mu.Unlock()

	for _, t := range stale {
		if ctx.Err() != nil {
			return
		}
		e.cancelProtectsContext(ctx, t, "позиция закрыта — защитная продажа снята")
	}
	for t, pos := range longs {
		if ctx.Err() != nil {
			return
		}
		// По «фантомному» тикеру (движок числит позицию, а брокер бумаг не держит — 30034 на
		// защитной продаже, см. reconcilePhantomForRejectedProtect) защиту НЕ выставляем и не
		// эскалируем: иначе долбёжка брокера каждые protectRetryWait продолжалась бы до конца
		// окна (TGKA/FLOT 28.09: 14 отказов на тикер). Входы по тикеру тоже заблокированы.
		if e.phantomBlocked(t) {
			e.reconcilePhantomContext(ctx, t)
			continue
		}
		// АНТИ-ДУБЛЬ против висящего ВЫХОДА: если по бумаге уже стоит ОБЫЧНАЯ незаполненная
		// продажа (выход из позиции — стоп/тейк/сигнал/рез), защиту НЕ выставляем. Защита и
		// такой выход резервируют одни и те же бумаги позиции; вторая полнобъёмная продажа
		// поверх ждущего выхода отклоняется брокером кодом 30034 («недостаточно средств/
		// бумаг») — на одну позицию копились сразу две-три висящие продажи и весь день
		// сыпались отказы (TRNFP и др.). Позиция уйдёт по висящему выходу, а защита
		// (при необходимости) выставится на следующем цикле, когда он исполнится/отменится.
		// Сценарий: place() обычной продажи снимает прежнюю защиту, но позиция до филла ещё
		// длинная — без этой проверки ensureProtects тут же вернула бы защиту и снова
		// получилось бы две продажи параллельно.
		if e.hasWorkingSell(t) {
			// Помимо того что новую защиту не ставим, СНИМАЕМ уже висящую (если есть) —
			// после рестарта на брокере могут остаться обе сразу (защита из прошлой сессии
			// не опознана как таковая и числится обычным выходом). Две продажи одной позиции
			// резервируют одни и те же бумаги → брокер отклоняет вторую кодом 30034. Позиция
			// уйдёт по висящему выходу, а защита восстановится после его исполнения.
			if canceled := e.cancelProtectsContext(ctx, t, "висящий выход уже покрывает позицию — защита снята"); canceled > 0 {
				log.Printf("[engine] защита %s снята: висит обычный выход — две продажи одной позиции не держим (устранение дубля 30034)", t)
			}
			continue
		}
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
		// A successful scale-out placement owns its existing remainder. Cancelling
		// that order because it covers only half of the position removes cover:
		// placeProtect deliberately refuses a second scale-out for this lifecycle.
		e.mu.Lock()
		scaledCover := e.cfg.ProtectScale > 0 && e.cfg.ProtectScale < 1 && e.protectScaled[t]
		e.mu.Unlock()
		if scaledCover && rem > 0 && rem <= shares {
			continue
		}
		if rem == 0 && filled >= shares {
			// Защита уже частично исполнилась ровно на текущую позицию.
			continue
		}
		if rem > 0 {
			// Never remove an existing cover when a replacement price cannot be
			// verified. Use the same effective target as the initial placement.
			prepared, err := e.protectiveMinimumContext(ctx, t, target)
			if err != nil {
				e.noteReject(t, "SELL", "замена защитной продажи отложена: границы цены не подтверждены; действующая заявка сохранена")
				continue
			}
			target = prepared
		}
		if rem == shares {
			// Объем совпадает. Если средняя изменилась, обновляем целевую цену;
			// при частичном филле это также приводит к замене остатка.
			existing := e.protectPrice(t)
			if existing <= 0 || math.Abs(existing-target)/target < 0.0002 {
				continue
			}
		}
		// Preserve existing cover and avoid status requests during retry backoff.
		if lastErr := e.protectErrAt(t); !lastErr.IsZero() && time.Since(lastErr) < protectRetryWait {
			continue
		}
		if !e.protectionTradingAvailable(ctx, t, e.protectStreakCount(t) >= protectMarketFallbackN) {
			continue
		}
		if rem > 0 {
			// Защитных заявок теоретически может быть несколько (например после
			// восстановления состояния). Перед новой защитой снимаем все активные;
			// если хотя бы одна не снялась, новую не ставим — иначе останется дубль.
			if e.cancelProtectsContext(ctx, t, "замена защитной продажи") == 0 {
				continue
			}
			if left, _ := e.protectRemainder(t); left > 0 {
				log.Printf("[engine] защитная продажа %s не снята полностью — новая не выставляется", t)
				continue
			}
		}
		e.placeProtectContext(ctx, t, avg)
	}
}

func (e *Engine) protectionTradingAvailable(ctx context.Context, ticker string, market bool) bool {
	if availability, ok := e.br.(broker.TradingAvailability); ok {
		if err := availability.TradingAvailableContext(ctx, ticker, market); err != nil {
			debugf("[engine] статус защитной продажи %s недоступен: %v", ticker, err)
			return false
		}
		return true
	}
	return !market || e.sessionOpen == nil || e.sessionOpen() || e.sessionDecision(ticker, time.Now()).ReviewedOpen != nil
}

// hasWorkingSell возвращает true, если по тикеру «висит» ОБЫЧНАЯ (незащитная) заявка
// на продажу — незаполненный выход из позиции (стоп/тейк/сигнал/рез). Такая заявка и
// защитная продажа резервируют одни и те же бумаги позиции, поэтому параллельно их
// держать нельзя: ensureProtects пропускает выставление защиты, пока ждёт выхода
// (см. engine_protect.go::ensureProtects). Защитные заявки здесь не учитываются — для
// них своя дедупликация (activeProtect).
func (e *Engine) hasWorkingSell(ticker string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if !p.Protect && p.Ticker == ticker && !p.IsBuy &&
			(p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			return true
		}
	}
	return false
}

// protectRemainder возвращает суммарный неисполненный остаток и уже исполненный
// объем активных защитных продаж по бумаге.
func (e *Engine) protectRemainder(ticker string) (remaining, filled int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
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
// При ProtectScale<1 (scale-out, --protect-scale) защита закрывает только долю позиции
// (округлённую к лоту, минимум один лот) — остаток «едет» по обычной механике движка
// (трейлинг-стоп, контроль прибыли, вечерняя фиксация): сильный ход после первого тейка
// продолжается (AFLT/NLMK/MAGN 13.10: после тейка +1.8% цена дала ещё +1.9…+0.3%).
// Используется прямой вызов place (не propose): это защитный выход и ставка не ждёт
// ручного подтверждения даже в ручном режиме входов.
func (e *Engine) placeProtect(ticker string, avg float64) {
	e.placeProtectContext(context.Background(), ticker, avg)
}

func (e *Engine) placeProtectContext(ctx context.Context, ticker string, avg float64) {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return
	}
	defer cancel()
	streak := e.protectStreakCount(ticker)
	// Эскалация: после нескольких подряд отклонений ЛИМИТНОЙ защиты переходим на
	// РЫНОЧНУЮ продажу — иначе прибыльная позиция «зависает» и скатывается в убыток
	// (DATA 25.09: песочница весь день отклоняла защитный тейк +1.8% → −1.55%).
	market := streak >= protectMarketFallbackN
	target := e.protectTarget(avg)
	if target <= 0 {
		return
	}
	scaleOut := e.cfg.ProtectScale > 0 && e.cfg.ProtectScale < 1
	e.mu.Lock()
	var shares int
	if lp := e.ledger[ticker]; lp != nil && lp.qty > 0 {
		shares = lp.qty
	}
	// Scale-out: вторую защиту для этой жизни позиции НЕ ставим — остаток позиции
	// уже ведёт обычная механика (повторная защита «докупила» бы остаток в тейк,
	// что возвращает прежнее поведение целиком).
	if scaleOut && e.protectScaled[ticker] {
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()
	if shares <= 0 {
		return
	}
	lot := e.br.Lot(ticker)
	if lot <= 0 {
		return
	}
	if lot > 1 {
		shares = (shares / lot) * lot
	}
	if shares <= 0 {
		return
	}
	if scaleOut {
		want := int(float64(shares)*e.cfg.ProtectScale/float64(lot)) * lot
		if want >= shares {
			want = shares // доля ≥ позиции — закрываем всё
		}
		if want < lot {
			want = lot // меньше лота защита бессмысленна — берём один лот
		}
		if want > shares {
			want = shares
		}
		shares = want
	}
	// Защищаем только незарезервированный остаток целевого объёма. Все активные
	// продажи, включая частично исполненные и обычные выходы, резервируют акции.
	// Перед отправкой place повторно проверяет общий объём под orderMu.
	e.mu.Lock()
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Ticker == ticker && !p.IsBuy && (p.Status == statusWorking || p.Status == statusPartial) {
			shares -= min(shares, max(0, p.Shares-p.Filled))
		}
	}
	e.mu.Unlock()
	shares = (shares / lot) * lot
	if shares <= 0 {
		return
	}
	if !e.protectionTradingAvailable(ctx, ticker, market) {
		return
	}
	price := target
	reason := fmt.Sprintf("защитный тейк-профит %+.1f%% (скачок в прибыль)", e.cfg.ProtectPct*100)
	if market {
		// Fresh market-order availability was checked before escalation.
		// Диагностика фактического состояния брокера (пункт: баланс сверять через
		// брокера, а не только модель) + громкое оповещение о переходе на маркет.
		log.Printf("[engine] ⚠ ЭСКАЛАЦИЯ выхода %s: лимитная защита отклонена брокером %d раз подряд — переходим на РЫНОЧНУЮ продажу. %s",
			ticker, streak, e.brokerFundsDiagContext(ctx, ticker))
		price = 0 // 0 = рыночная заявка (ORDER_TYPE_MARKET), исполняет по текущему рынку
		reason = fmt.Sprintf("защитный выход: рыночная продажа после %d отклонений лимитки (застревание выхода)", streak)
	} else {
		// Sanity: целевая цена защиты должна быть реалистичной относительно котировки.
		// Битая средняя (fill price от брокера = 47 вместо 1039) давала target в разы
		// ниже рынка; такая заявка либо мгновенно исполнилась бы по bid, либо была
		// бы отклонена. Порог 0.5×..2× — внутридневная защита всегда близка к рынку.
		e.mu.Lock()
		quote := e.prevPrice[ticker]
		e.mu.Unlock()
		if quote > 0 && (price < quote*0.5 || price > quote*2.0) {
			log.Printf("[engine] SANITY защита %s: цель %.4f нереалистична (котировка %.4f) — пересчёт от котировки", ticker, price, quote)
			price = e.protectTarget(quote)
			if price <= 0 {
				return
			}
		}
		prepared, err := e.protectiveMinimumContext(ctx, ticker, price)
		if err != nil {
			e.noteReject(ticker, "SELL", "защитная продажа отложена: границы лимитной цены не подтверждены")
			debugf("[engine] защита %s отложена: границы лимитной цены не подтверждены: %v", ticker, err)
			return
		}
		if prepared > price {
			reason += "; цена повышена до допустимой биржевой границы"
		}
		price = prepared
	}
	a := Action{
		Ticker: ticker, IsBuy: false, Shares: shares, Price: price, Protect: true,
		Reason: reason,
	}
	// Повторную попытку не плодим в блок «Заявки» новой строкой: если по тикеру уже есть
	// защитная заявка, завершившаяся ошибкой (отклонена брокером), переиспользуем её как
	// ref — новая попытка лишь обновляет статус/ошибку этой же записи, а не штампует
	// очередной «RTKMP: заявка отклонена — код 30034».
	var ref *PendingOrder
	e.mu.Lock()
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Protect && p.Ticker == ticker && p.Status == statusError {
			ref = p
			break
		}
	}
	e.mu.Unlock()
	if err := e.place(ctx, a, ref); err != nil {
		log.Printf("[engine] защитная продажа %s: %v", ticker, err)
		return
	}
	// Scale-out: после успешной постановки частичной защиты остаток позиции
	// остаётся на обычной механике — вторую защиту не ставим (до закрытия позиции).
	if scaleOut {
		e.mu.Lock()
		e.protectScaled[ticker] = true
		e.mu.Unlock()
	}
}

// protectRetryWait — пауза между попытками выставить защитную продажу после того, как
// предыдущая была отклонена брокером. Повтор каждый цикл приводил к спаму ошибок и
// «новых» RTKMP-заявок поверх неснятых старых (код 30034 — недостаточно средств/бумаг).
const protectRetryWait = 10 * time.Minute

// protectMarketFallbackN — после скольких подряд отклонений ЛИМИТНОЙ защитной продажи
// переходим на РЫНОЧНУЮ продажу. Лимитка «висит в стакане» и ловит скачок в прибыль, но
// если брокер (песочница, код 30034) систематически её отклоняет — позиция в прибыли
// «зависает» и скатывается в убыток (DATA 25.09: +1.8% → −1.55%). ESKADLйия на маркет
// гарантирует фактический выход в момент эскалации, пока цена ещё у рынка.
const protectMarketFallbackN = 4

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

// protectStreakCount возвращает число подряд отклонённых брокером попыток выставить
// защитную продажу по тикеру (0 — отказов не было / backoff сброшен после успеха).
func (e *Engine) protectStreakCount(ticker string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.protectStreak[ticker]
}

// protectStreakLocked — то же, что protectStreakCount, но БЕЗ повторной блокировки e.mu:
// вызывается из-под уже удержанного e.mu (например makeClosedTrade в engine_ledger.go).
func (e *Engine) protectStreakLocked(ticker string) int {
	return e.protectStreak[ticker]
}

// brokerFundsDiag — диагностика фактического состояния счёта брокера на момент
// застрявшего защитного выхода (пункт: сверять баланс через брокера, а не только модель).
// Возвращает свободные рублёвые средства и признаваемую брокером позицию по тикеру, чтобы
// понять, почему песочница отдаёт 30034 («недостаточно средств») даже на SELL: модель может
// считать доступными одни средства, а брокер их не учитывает (резервы/заморозки/своя модель
// маржинальной доступности). Пустая строка — брокер не T-Инвестиции или прочитать не вышло.
func (e *Engine) brokerFundsDiag(ticker string) string {
	return e.brokerFundsDiagContext(context.Background(), ticker)
}

func (e *Engine) brokerFundsDiagContext(ctx context.Context, ticker string) string {
	t, ok := e.br.(*broker.Tinkoff)
	if !ok {
		return ""
	}
	bal, berr := t.BalanceContext(ctx)
	held := -1
	if ps, perr := t.PositionsContext(ctx); perr == nil {
		for _, p := range ps {
			if p.Ticker == ticker {
				held = p.Qty
				break
			}
		}
	}
	balStr := "ошибка чтения баланса"
	if berr == nil {
		balStr = fmt.Sprintf("%.2f ₽", bal)
	}
	heldStr := "нет данных"
	if held >= 0 {
		heldStr = fmt.Sprintf("%d шт", held)
	}
	return fmt.Sprintf("свободных средств брокера: %s; позиция %s по брокеру: %s", balStr, ticker, heldStr)
}

// protectsFor возвращает «в работе»/«частично исполнена» защитные заявки на продажу
// по тикеру (для избегания дублей и проверки наличия).
func (e *Engine) protectsFor(ticker string) []*PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []*PendingOrder
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Protect && p.Ticker == ticker &&
			(p.Status == statusWorking || p.Status == statusPartial) {
			out = append(out, p)
		}
	}
	return out
}

// cancelProtects снимает с брокера все защитные лимитные продажи по тикеру и помечает
// их «отменена». Вызывается при выходе из позиции (например по стоп-лоссу), чтобы
// оставшаяся в стакане защитная продажа не сработала по уже закрытой позиции.
func (e *Engine) cancelProtects(ticker, msg string) int {
	return e.cancelProtectsContext(context.Background(), ticker, msg)
}

func (e *Engine) cancelProtectsContext(ctx context.Context, ticker, msg string) int {
	ctx, cancel, err := engineOperationContext(ctx)
	if err != nil {
		return 0
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return 0
	}
	defer e.orderMu.Unlock()
	return e.cancelProtectsSerialContext(ctx, ticker, msg)
}

// Caller holds orderMu, including place and the rejected-protection handler.
func (e *Engine) cancelProtectsSerial(ticker, msg string) int {
	return e.cancelProtectsSerialContext(context.Background(), ticker, msg)
}

func (e *Engine) cancelProtectsSerialContext(ctx context.Context, ticker, msg string) int {
	e.mu.Lock()
	var targets []*PendingOrder
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Protect && p.Ticker == ticker &&
			(p.Status == statusWorking || p.Status == statusPartial) {
			targets = append(targets, p)
		}
	}
	e.mu.Unlock()
	cancelled := 0
	for _, p := range targets {
		if err := e.cancelOrderSerialContext(ctx, p, msg); err != nil {
			log.Printf("[engine] отмена защиты %s не подтверждена: %v", p.OrderID, err)
			continue
		}
		cancelled++
	}
	return cancelled
}

// phantomBlocked — блокированы ли новые входы по тикеру из-за подтверждённого расхождения
// брокер/леджер (движок числит длинную позицию, а брокер бумаг не держит вовсе — см. phantom).
func (e *Engine) phantomBlocked(ticker string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.phantom[ticker]
}

// brokerHeldQty возвращает количество акций тикера, которое брокер признаёт на счёте
// (знак как в Positions: >0 — длинная позиция). Отрицательное значение — позицию прочитать
// не удалось.
func (e *Engine) brokerHeldQty(ticker string) int {
	return e.brokerHeldQtyContext(context.Background(), ticker)
}

func (e *Engine) brokerHeldQtyContext(ctx context.Context, ticker string) int {
	ps, err := broker.ReadPositions(ctx, e.br)
	if err != nil {
		return -1
	}
	for _, p := range ps {
		if p.Ticker == ticker {
			return p.Qty
		}
	}
	return 0
}

// reconcilePhantomForRejectedProtect вызывается при отклонении ЗАЩИТНОЙ/ВЫХОДНОЙ ПРОДАЖИ
// кодом «недостаточно средств» (30034/30042). Сверяет позицию движка с позицией брокера:
// если движок числит длинную позицию по тикеру, а брокер бумаг не держит вообще — это
// «фантом» (расхождение), и бесконечная эскалация до рыночной продажи бесполезна (TGKA/FLOT
// 28.09: 14 отказов, позиции не выходили часами). Помечаем тикер фантомом (блок новых входов),
// снимаем активные защиты и сбрасываем счётчики, чтобы прекратить долбёжку брокера.
// Если брокер бумаги держит — это НЕ фантом (бумаги временно зарезервированы зависшей
// заявкой, чинит анти-дубль в placeProtect): оставляем обычный backoff-цикл.
func (e *Engine) reconcilePhantomForRejectedProtect(ticker string) {
	ctx, cancel, err := engineOperationContext(context.Background())
	if err != nil {
		return
	}
	defer cancel()
	if err := e.orderMu.LockContext(ctx); err != nil {
		return
	}
	defer e.orderMu.Unlock()
	e.reconcilePhantomForRejectedProtectSerialContext(ctx, ticker)
}

func (e *Engine) reconcilePhantomForRejectedProtectSerial(ticker string) {
	e.reconcilePhantomForRejectedProtectSerialContext(context.Background(), ticker)
}

func (e *Engine) reconcilePhantomForRejectedProtectSerialContext(ctx context.Context, ticker string) {
	e.mu.Lock()
	wantsLong := false
	if lp := e.ledger[ticker]; lp != nil && lp.qty > 0 {
		wantsLong = true
	}
	e.mu.Unlock()
	if !wantsLong {
		return // движок не числит длинную позицию — расхождение не в нашей зоне
	}
	held := e.brokerHeldQtyContext(ctx, ticker)
	if held < 0 {
		return // позицию прочитать не удалось — не экстраполируем
	}
	if held > 0 {
		return // брокер бумаги держит — не фантом, обычный backoff-цикл
	}
	e.mu.Lock()
	e.phantom[ticker] = true
	e.mu.Unlock()
	e.cancelProtectsSerialContext(ctx, ticker, "расхождение брокер/леджер (фантом) — защитная продажа снята, входы по тикеру заблокированы")
	// Счётчики backoff не трогаем: ensureProtects и так не ставит защиту и не эскалирует по
	// фантомному тикеру (см. phantomBlocked-пропуск), а protectErr продолжает защищать от
	// повторных попыток в том же окне, если расхождение внезапно рассосётся.
	log.Printf("[engine] ⚠ %s: брокер не держит бумаги, которые движок числит позицией (по брокеру %d шт) — защитная продажа отклонена 30034. Помечено фантомом: входы по тикеру заблокированы, активные защиты сняты.", ticker, held)
}

// reconcilePhantom снимает с тикера флаг «фантом», когда расхождение рассосалось: брокер снова
// признаёт позицию (held>0) либо леджер движка по тикеру опустел (ledger==0). Вызывается на
// входе в цикл (см. engine_cycle.go), чтобы разблокировать тикер после устранения расхождения.
func (e *Engine) reconcilePhantom(ticker string) {
	e.reconcilePhantomContext(context.Background(), ticker)
}

func (e *Engine) reconcilePhantomContext(ctx context.Context, ticker string) {
	e.mu.Lock()
	if !e.phantom[ticker] {
		e.mu.Unlock()
		return
	}
	ledQty := 0
	if lp := e.ledger[ticker]; lp != nil {
		ledQty = lp.qty
	}
	e.mu.Unlock()
	held := e.brokerHeldQtyContext(ctx, ticker)
	if ledQty == 0 || held > 0 {
		e.mu.Lock()
		delete(e.phantom, ticker)
		e.mu.Unlock()
		log.Printf("[engine] %s: подтверждённое расхождение (фантом) рассосалось — входы разблокированы (брокер %d шт, леджер %d шт)", ticker, held, ledQty)
	}
}
