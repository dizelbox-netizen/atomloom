package main

// Файл engine_orders.go — управление заявками и режимами: рабочие/предложенные
// заявки, подтверждение/отмена, live-цена, лимиты входов и приостановка при ошибках.

import (
	"context"
	"fmt"
	"log"
	"math"
	"time"
	"tradertip/internal/broker"
)

func (e *Engine) dedupeWorking(a *Action, held int) (skip bool, note string) {
	w := e.workingFor(a.Ticker, a.IsBuy)
	if w == nil {
		return false, "" // заявок «в работе» по этой бумаге нет — создаём
	}
	if a.IsBuy {
		if betterBuy(a.Price, w.Price) {
			if err := e.replaceOrder(w); err != nil {
				return true, fmt.Sprintf("покупка %s уже в работе — не удалось отменить старую: %v", a.Ticker, err)
			}
			return false, fmt.Sprintf("заменяем покупку %s: цена %.2f → %.2f (выгоднее)", a.Ticker, w.Price, a.Price)
		}
		return true, fmt.Sprintf("заявка на покупку %s уже в работе (по %.2f) — новая не нужна", a.Ticker, w.Price)
	}

	// Продажа: если существующая заявка покрывает позицию — ничего не создаём.
	if w.Shares >= held {
		return true, fmt.Sprintf("заявка на продажу %s уже покрывает позицию (%d шт)", a.Ticker, w.Shares)
	}
	// Позиция не покрыта: либо заменяем полной продажей по более выгодной цене,
	// либо добираем только недостающее количество отдельной заявкой.
	if betterSell(a.Price, w.Price) {
		if err := e.replaceOrder(w); err != nil {
			return true, fmt.Sprintf("продажа %s уже в работе — не удалось отменить старую: %v", a.Ticker, err)
		}
		return false, fmt.Sprintf("заменяем продажу %s: цена %.2f → %.2f (выгоднее)", a.Ticker, w.Price, a.Price)
	}
	rem := held - w.Shares
	if rem <= 0 {
		return true, fmt.Sprintf("заявка на продажу %s уже покрывает позицию", a.Ticker)
	}
	a.Shares = rem // оставляем старую, продаём только недостающее
	return false, fmt.Sprintf("заявка на продажу %s не покрывает позицию — добираем %d шт", a.Ticker, rem)
}

// workingFor возвращает первую «в работе»/«частично исполнена» заявку по тикеру
// и направлению с биржевым OrderID (или nil). ЗАЩИТНЫЕ продажи (Protect) пропускаются:
// это отдельная категория заявок, и дедупликация обычных входов/выходов их игнорирует
// (иначе висящая защитная продажа «покрывала бы позицию» и проглатывала реальные выходы).

func (e *Engine) workingFor(ticker string, isBuy bool) *PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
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
	if err := e.br.CancelOrder(w.OrderID); err != nil {
		log.Printf("[engine] ошибка отмены заявки %s (%s): %v", w.ID, w.Ticker, err)
		return err
	}
	e.mu.Lock()
	w.Status = statusCanceled
	w.Updated = time.Now()
	e.mu.Unlock()
	if e.jn != nil {
		e.jn.Add(broker.Entry{Ticker: w.Ticker, IsBuy: w.IsBuy, Shares: w.Shares, Price: w.Price,
			Status: statusCanceled, Message: "отменена — заменяется более выгодной заявкой"})
	}
	log.Printf("[engine] отменена заявка %s (%s): заменяется новой", w.ID, w.Ticker)
	return nil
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
		wasFilled := p.Status == statusFilled || p.Status == statusPartial
		if p.Status != internal {
			p.Updated = time.Now()
		}
		p.Status = internal
		if internal == statusFilled && p.IsBuy {
			e.lastTrade[p.Ticker] = time.Now()
		}
		e.mu.Unlock()
		// Заявка «в работе» перешла в исполненную — фиксируем факт покупки/продажи
		// для учёта P/L (в place учитываются только сразу исполнившиеся заявки).
		if (internal == statusFilled || internal == statusPartial) && !wasFilled && p.Shares > 0 {
			e.applyFill(p.Ticker, p.IsBuy, p.Shares, p.Price, 0, p.Reason, p.Strategy, p.Strats, time.Now())
		}
		if internal != st {
			log.Printf("[engine] заявка %s %s %s: %s", p.Ticker, arrow(p.IsBuy), p.OrderID, internal)
		}
	}
	_ = ctx
}

// expireWorking отменяет заявки, которые «висят» в работе/частично исполнена дольше
// orderMaxAge (30 мин) — лимитная цена могла не дойти до рынка; а также ПРИНУДИТЕЛЬНО
// снимает оставшиеся заявки НА ПОКУПКУ после 18:30 МСК — во внутридневном режиме к
// финалу дня входы уже не нужны, и деньги лучше освободить от резервирования, чтобы
// не тащить незаполненную заявку через ночь. Снятые заявки удаляем из списка движка;
// при ошибке отмены возвращаем в список — повторим в следующем цикле.

func (e *Engine) expireWorking(ctx context.Context, now time.Time) {
	// 18:30 МСК — рубеж, после которого висящие покупки снимаем принудительно.
	msk := now.In(time.FixedZone("MSK", 3*60*60))
	buyCut := msk.Hour()*60+msk.Minute() >= buyCutoffMinutes

	e.mu.Lock()
	type staleOrder struct {
		p   *PendingOrder
		why string
	}
	var stale []staleOrder
	kept := make([]*PendingOrder, 0, len(e.pending))
	for _, p := range e.pending {
		if (p.Status != statusWorking && p.Status != statusPartial) || p.OrderID == "" {
			kept = append(kept, p)
			continue
		}
		// Защитные лимитные продажи НЕ снимаем по времени и не трогаем на рубеже дня:
		// они держатся до срабатывания (+ProtectPct) или до выхода из позиции (см. place/
		// ensureProtects). Отменяются только по стоп-лоссу и другим выходам.
		if p.Protect {
			kept = append(kept, p)
			continue
		}
		switch {
		case p.IsBuy && buyCut:
			stale = append(stale, staleOrder{p, "снята после 18:30 — закрытие входов"})
		case time.Since(p.Updated) > orderMaxAge:
			stale = append(stale, staleOrder{p, "заявка висела дольше 30 минут — отменена"})
		default:
			kept = append(kept, p)
		}
	}
	e.pending = kept
	e.mu.Unlock()

	for _, so := range stale {
		p := so.p
		if err := e.br.CancelOrder(p.OrderID); err != nil {
			log.Printf("[engine] ошибка отмены застарелой заявки %s (%s): %v", p.ID, p.Ticker, err)
			e.mu.Lock()
			e.pending = append(e.pending, p)
			e.mu.Unlock()
			continue
		}
		log.Printf("[engine] отменена застарелая заявка %s: %s %d шт (%s): %s", p.ID, arrow(p.IsBuy), p.Shares, p.Ticker, so.why)
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares, Price: p.Price,
				Status: statusCanceled, Message: so.why})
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
	lev := e.cfg.Leverage
	if lev <= 0 {
		lev = 1
	}
	return lev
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

// orderMaxAge — срок «жизни» заявки в работе: если заявка не исполнилась за 30 минут,
// движок снимает её через брокера (лимитная цена могла не дойти до рынка) и убирает из
// списка, чтобы слот не был занят и средства не были зарезервированы впустую.

const orderMaxAge = 30 * time.Minute

// buyCutoffMinutes — минуты от полуночи МСК, после которых висящие заявки на покупку
// снимаются принудительно (18:30): во внутридневном режиме к финалу дня входы уже
// не нужны, оставлять покупку висеть нет смысла.

const buyCutoffMinutes = 18*60 + 30

// minBuyInterval — задержка между заявками на покупку. Сейчас 0 — движок не
// ограничивает частоту покупок (заявки по всем бумагам размещаются без пауз).
// Больше нуля — не более одной покупки за интервал (глобально по всем бумагам).

const minBuyInterval = 0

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
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg.AfterLossCooldown <= 0 {
		return false, 0
	}
	lt, ok := e.lastLoss[ticker]
	if !ok {
		return false, 0
	}
	d := now.Sub(lt)
	return d < e.cfg.AfterLossCooldown, d
}

// noteOrderError учитывает ещё одну ошибку размещения заявки брокером: при
// превышении MaxOrderErrors приостанавливает НОВЫЕ входы (защита от «тихой»
// автопоражения при сбое подключения/недоступности маржиналки).

func (e *Engine) noteOrderError(a Action) {
	limit := e.cfg.MaxOrderErrors
	if limit <= 0 {
		return // защита выключена
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.errStreak++
	if e.errStreak >= limit {
		e.errHalted = true
		e.errHaltAt = time.Now()
		e.errHaltReason = fmt.Sprintf("N ошибок заявок подряд (%d ≥ %d) — пауза новых входов", e.errStreak, limit)
		log.Printf("[engine] ВНИМАНИЕ: %s", e.errHaltReason)
	}
}

// clearOrderErrors сбрасывает счётчик ошибок и снимает паузу входов после
// успешного размещения заявки (самовосстановление при восстановлении связи).

func (e *Engine) clearOrderErrors() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.errStreak = 0
	e.errHalted = false
	e.errHaltReason = ""
	e.errHaltAt = time.Time{}
}

// ErrHalted возвращает состояние паузы входов из-за ошибок заявок (для UI/рисков).
// Пауза «липкая»: как только она включена, новые входы блокируются, и пока они
// заблокированы, успешного размещения заявки (которое сняло бы паузу) не происходит.
// Поэтому при заданном OrderErrorCooldown пауза снимается сама через это время
// (сброс счётчика), чтобы дать движку новую попытку входа. Если ошибки продолжаются —
// счётчик снова доберёт до предела и пауза включится вновь.

func (e *Engine) ErrHalted() (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cd := e.cfg.OrderErrorCooldown
	if e.errHalted && cd > 0 && !e.errHaltAt.IsZero() && time.Since(e.errHaltAt) >= cd {
		// Кулдаун истёк — пробуем входить снова: сбрасываем паузу и счётчик.
		e.errStreak = 0
		e.errHalted = false
		e.errHaltReason = ""
		e.errHaltAt = time.Time{}
		log.Printf("[engine] пауза входов снята автоматически по истечении %v — пробуем новые входы", cd)
		return false, ""
	}
	return e.errHalted, e.errHaltReason
}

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
			p.Updated = time.Now()
			e.mu.Unlock()
			return
		}
	}
	e.nextOrdID++
	po := &PendingOrder{
		ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		Reason: a.Reason, Status: statusProposed, Updated: time.Now(),
	}
	e.pending = append(e.pending, po)
	e.mu.Unlock()
	log.Printf("[engine] предложена %s: %s %d шт (%.2f) — %s", po.ID, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
	e.jn.Add(broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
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
	return e.place(ctx, act, po)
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
			p.Updated = time.Now()
			return nil
		}
	}
	return fmt.Errorf("заявка %s не найдена", id)
}

// CancelAllWorking отменяет и удаляет ВСЕ неисполненные заявки (кнопка «Очистить»):
// «в работе»/«частично исполнена» снимает через брокера, «предложена» и «ошибка»
// просто убирает из списка. Исполненные заявки остаются. Возвращает число удалённых
// заявок (или количество снятых через брокера при сбоях).

func (e *Engine) CancelAllWorking() (int, error) {
	// Кнопка «Очистить» снимает и удаляет ВСЕ неисполненные заявки: «в работе» и
	// «частично исполнена» снимаются через брокера (по OrderID), «предложена» и
	// «ошибка» (на счёт не ушли) просто удаляются из списка. Исполненные остаются.
	e.mu.Lock()
	var stale, kept []*PendingOrder
	for _, p := range e.pending {
		if p.Status == statusFilled {
			kept = append(kept, p)
		} else {
			stale = append(stale, p)
		}
	}
	e.pending = kept
	e.mu.Unlock()

	var firstErr error
	cancelled := 0
	for _, p := range stale {
		// Заявки, реально выставленные на счёт, снимаем через брокера.
		if (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			if err := e.br.CancelOrder(p.OrderID); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				log.Printf("[engine] ошибка отмены заявки %s (%s): %v", p.ID, p.Ticker, err)
				e.mu.Lock()
				e.pending = append(e.pending, p)
				e.mu.Unlock()
				continue
			}
		}
		cancelled++
		log.Printf("[engine] удалена заявка %s: %s %d шт (%s) — по запросу «очистить»",
			p.ID, arrow(p.IsBuy), p.Shares, p.Ticker)
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares, Price: p.Price,
				Status: statusCanceled, Message: "заявка удалена по запросу «очистить»"})
		}
	}
	return cancelled, firstErr
}

// CancelTicker отменяет и удаляет ВСЕ неисполненные заявки (покупки и продажи) по
// одной акции — нужно для «быстрой продажи»: перед выходом снимаем висящие заявки,
// чтобы они не мешали выставить продажу. «В работе»/«частично исполнена» снимаем
// через брокера, «предложена» и «ошибка» (на счёт не ушли) просто убираем из списка.
// Исполненные заявки данной акции остаются в истории. Возвращает число отменённых.

func (e *Engine) CancelTicker(ticker string) (int, error) {
	e.mu.Lock()
	var stale, kept []*PendingOrder
	for _, p := range e.pending {
		if p.Status == statusFilled || p.Ticker != ticker {
			kept = append(kept, p)
		} else {
			stale = append(stale, p)
		}
	}
	e.pending = kept
	e.mu.Unlock()

	var firstErr error
	cancelled := 0
	for _, p := range stale {
		// Заявки, реально выставленные на счёт, снимаем через брокера.
		if (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			if err := e.br.CancelOrder(p.OrderID); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				log.Printf("[engine] ошибка отмены заявки %s (%s): %v", p.ID, p.Ticker, err)
				e.mu.Lock()
				e.pending = append(e.pending, p)
				e.mu.Unlock()
				continue
			}
		}
		cancelled++
		log.Printf("[engine] снята заявка %s: %s %d шт (%s) — быстрая продажа", p.ID, arrow(p.IsBuy), p.Shares, p.Ticker)
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: p.Shares, Price: p.Price,
				Status: statusCanceled, Message: "снята по запросу «быстрая продажа»"})
		}
	}
	return cancelled, firstErr
}

// SyncWorking подгружает активные неисполненные заявки брокера в список движка.
// Вызывается при инициализации: после перезапуска движок «видит» заявки, уже
// выставленные на счёт, и учитывает зарезервированные ими средства. Уже известные
// заявки (по OrderID) не дублируются.

func (e *Engine) SyncWorking(ctx context.Context) error {
	ords, err := e.br.WorkingOrders()
	if err != nil {
		return err
	}
	if len(ords) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	existing := map[string]bool{}
	for _, p := range e.pending {
		if p.OrderID != "" {
			existing[p.OrderID] = true
		}
	}
	added := 0
	for _, o := range ords {
		if existing[o.ID] {
			continue
		}
		existing[o.ID] = true
		e.nextOrdID++
		po := &PendingOrder{
			ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
			Ticker: o.Ticker, IsBuy: o.IsBuy, Shares: o.Shares, Price: o.Price,
			Reason: "заявка в работе на счёте", Status: mapStatus(o.Status),
			OrderID: o.ID, Updated: time.Now(),
		}
		// После рестарта защитная лимитная продажа снова приходит из брокера как обычная
		// заявка. Восстанавливаем её признак: если это лимитная продажа по цене ≈ цене
		// входа × (1+ProtectPct) текущей длинной позиции — это защитный тейк-профит, и его
		// движок не должен снимать по времени и мешать дедупликации настоящих выходов.
		if !o.IsBuy && e.cfg.ProtectTake && e.cfg.ProtectPct > 0 {
			if lp := e.ledger[o.Ticker]; lp != nil && lp.qty > 0 && lp.avg > 0 && o.Price > 0 {
				target := lp.avg * (1 + e.cfg.ProtectPct)
				if math.Abs(o.Price-target)/target < 0.002 {
					po.Protect = true
					po.Reason = "защитный тейк-профит (восстановлено после рестарта)"
				}
			}
		}
		e.pending = append(e.pending, po)
		added++
		log.Printf("[engine] синхронизирована заявка %s: %s %d шт (%s)", o.ID, arrow(o.IsBuy), o.Shares, o.Ticker)
	}
	_ = ctx
	return nil
}

// Reserved возвращает сумму, зарезервированную активными заявками на покупку
// «в работе»/«частично исполнена» у брокера (с биржевым OrderID). Эти деньги уже
// заняты заявками и не могут быть потрачены на создание новых заявок.

func (e *Engine) Reserved() float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	var v float64
	for _, p := range e.pending {
		if p.IsBuy && (p.Status == statusWorking || p.Status == statusPartial) && p.OrderID != "" {
			v += float64(p.Shares) * p.Price
		}
	}
	return v
}

// ManualOrder — ручная заявка из веб-интерфейса: выставляет на брокерский счёт через
// API и отслеживает её в списке заявок и в журнале (как заявку автоторговли). Только
// для живого брокера; qty должно быть кратно лоту (лотирование делает вызывающий код).

func (e *Engine) ManualOrder(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason string) error {
	if qty <= 0 {
		return fmt.Errorf("некорректное количество: %d", qty)
	}
	a := Action{Ticker: ticker, IsBuy: isBuy, Shares: qty, Price: price, Reason: reason}
	return e.place(ctx, a, nil) // ref=nil → создаётся новая отслеживаемая заявка
}

// place выставляет заявку на брокерский счёт через API и отслеживает её: создаёт
// livePriceLift дотаскивает лимитную цену заявки до живой биржевой котировки
// («lift to fill»): если расчётный прогноз из свечей не пересекает реальный спред,
// покупку поднимаем до лучшего ask, продажу опускаем до лучшего bid — так заявка
// реально исполнится. Улучшает вероятность исполнения при минимальной деградации
// цены (лучше цена не становится хуже гарантированного уровня). Рыночные заявки
// (Price<=0) и недоступность L1 (ErrNoLiveQuote) не трогаем.

func (e *Engine) livePriceLift(a Action) Action {
	if !e.cfg.LivePrice || a.Price <= 0 {
		return a
	}
	q, err := e.br.Quote(a.Ticker)
	if err != nil {
		return a // живой котировки нет (paper/moex) — используем расчётную цену
	}
	if a.IsBuy && q.Ask > a.Price {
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
	// Защитная продажа «лежит» в стакане ВЫШЕ рынка — её цену НЕ тянем к живой котировке
	// (иначе она опустилась бы до best bid и тут же исполнилась). Обычные заявки — лифтим.
	if !a.Protect {
		a = e.livePriceLift(a)
	}
	// Обычная продажа = выход из позиции (стоп-лосс, тейк-профит, сигнал, ребаланс, рез):
	// снимаем висящую защитную продажу по этой бумаге, чтобы она не сработала по
	// уже закрываемой позиции.
	if !a.IsBuy && !a.Protect {
		e.cancelProtects(a.Ticker, "выход из позиции — защитная продажа снята")
	}
	debugf("создаю заявку на %s %s %d шт по %.2f (причина: %s)", a.Ticker, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
	// Блок исполнения: цена исполнения с учётом спреда/скольжения и комиссия.
	fill, fung := e.cost.TotalCost(a.Price, a.Shares, a.IsBuy)
	ent := broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		FillPrice: fill, Commission: fung, Message: a.Reason}
	var o *broker.Order
	var err error
	if a.IsBuy {
		o, err = e.br.Buy(a.Ticker, a.Shares, a.Price)
	} else {
		o, err = e.br.Sell(a.Ticker, a.Shares, a.Price)
	}
	if err != nil {
		errText := friendlyOrderErr(a.Ticker, err).Error()
		ent.Status = statusError
		ent.Message = a.Reason + " — ошибка: " + errText
		e.record(a, ref, statusError, "", errText)
		log.Printf("[engine] ошибка %s %s: %v", arrow(a.IsBuy), a.Ticker, err)
		e.jn.Add(ent)
		// Сбой защитной продажи не считается ошибкой входа и не паузит новые покупки.
		if !a.Protect {
			e.noteOrderError(a)
		}
		return err
	}
	// Успешное размещение — сбрасываем счётчик подряд идущих ошибок (восстановление).
	e.clearOrderErrors()
	brokerID := ""
	st := statusFilled
	if o != nil {
		brokerID = o.ID
		ent.OrderID = o.ID
		st = mapStatus(o.Status)
	}
	// Вход (покупка или открытие шорта), который сразу исполнился, запоминается
	// для cooldown между сделками.
	if st == statusFilled && (a.IsBuy || a.Short) {
		e.mu.Lock()
		e.lastTrade[a.Ticker] = time.Now()
		e.mu.Unlock()
	}
	// Фактическое исполнение — обновляем средневзвешенную позицию для расчёта P/L.
	// При закрытии позиции здесь формируется сделка и пишется в хранилище.
	if (st == statusFilled || st == statusPartial) && o != nil && o.Shares > 0 {
		fillPrice := o.Price
		if fillPrice <= 0 {
			fillPrice = a.Price
		}
		e.applyFill(a.Ticker, a.IsBuy, o.Shares, fillPrice, fung, a.Reason, a.Strategy, a.Strats, time.Now())
	}
	e.record(a, ref, st, brokerID, "")
	log.Printf("[engine] %s %s %d шт → %s (заявка %s)", arrow(a.IsBuy), a.Ticker, a.Shares, st, brokerID)
	ent.Status = st
	e.jn.Add(ent)
	return nil
}

// record создаёт новую отслеживаемую заявку в списке движка либо обновляет
// статус уже существующей (ref), сохраняя расшифрованную ошибку (errMsg).

func (e *Engine) record(a Action, ref *PendingOrder, st, brokerID, errMsg string) *PendingOrder {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ref != nil {
		ref.Status = st
		if brokerID != "" {
			ref.OrderID = brokerID
		}
		ref.ErrMsg = errMsg
		ref.Updated = time.Now()
		return ref
	}
	e.nextOrdID++
	po := &PendingOrder{
		ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
		Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		Reason: a.Reason, Status: st, OrderID: brokerID, ErrMsg: errMsg, Updated: time.Now(),
		Protect: a.Protect, Strategy: a.Strategy, Strats: a.Strats,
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
