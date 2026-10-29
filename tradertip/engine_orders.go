package main

// Файл engine_orders.go — управление заявками и режимами: рабочие/предложенные
// заявки, подтверждение/отмена, live-цена, лимиты входов и приостановка при ошибках.

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

// staleSellGap — порог «зависшей» продажи для стоп-выходов: если рабочая заявка на
// продажу ждёт цену более чем на эту долю ВЫШЕ текущего выхода (стоп/тейк/сигнал),
// она не считается покрывающей позицию — снимается, и выставляется актуальный выход.
// Умеренный порог (0.5%) не даёт перечеркивать заявки на каждом микродрейфе стопа.
const staleSellGap = 0.005

func (e *Engine) dedupeWorking(a *Action, held int) (skip bool, note string) {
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
			if err := e.replaceOrder(w); err != nil {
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
		// СТОП-ВЫХОД против продажи выше рынка (AKRN 30.09): защитная заявка (+1.8%),
		// потерявшая после рестарта признак Protect, числилась «обычной продажей»,
		// «покрывала» позицию и глотала стоп-лосс/ранний выход весь день — сделка
		// закрылась на гэпе открытия (−3% вместо расчётных −1…−2%). Продажа, ждущая
		// цену заметно ВЫШЕ текущего выхода, стоп не защищает: снимаем её и пропускаем
		// реальный выход (place() дополнительно ужмёт объём под фактическую позицию).
		// РЫНОЧНЫЕ выходы (стоп-лосс/паника/EOD-рез — Price 0) сравниваем с последней
		// валидной ценой бумаги: прежнее условие a.Price > 0 пропускало проверку, и
		// рыночные стопы глотались висящей лимиткой весь день (LENT 01.10: заявка
		// +1.8% без признака Protect заблокировала стоп при −3.7%).
		exitRef := a.Price
		if exitRef <= 0 {
			e.mu.Lock()
			exitRef = e.prevPrice[a.Ticker]
			e.mu.Unlock()
		}
		if exitRef > 0 && w.Price > exitRef*(1+staleSellGap) {
			if err := e.replaceOrder(w); err != nil {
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
		if err := e.replaceOrder(w); err != nil {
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

// closingSwallowedByWorking — проглотит ли дедупликация (dedupeWorking) закрывающее
// действие из-за уже висящей рабочей заявки. Зеркало логики дедупликации для eodExit:
// жёсткий рез не должен считать «позиция уже закрывается в этом цикле» действие,
// которое на деле будет пропущено. Надёжны (false): выход без рабочей заявки, выход
// при непокрытой позиции (дедупликация добирает остаток), EOD-действия (идут в обход),
// и покупки-покрытия шорта — лимитная покупка не выше рынка исполняется сразу.
// Ненадёжна (true) продажа поверх рабочей продажи, покрывающей всю позицию и ждущей
// цену в пределах staleSellGap от выхода (для рыночных выходов — от последней валидной
// цены): такая лимитка исполнится, только если цена придёт к ней, — на падающем рынке
// позиция оставалась бы незакрытой (LENT 01.10).
func (e *Engine) closingSwallowedByWorking(a Action, held int) bool {
	if a.EODExit {
		return false // EOD-рез идёт в обход дедупликации — всегда надёжен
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
	e.refreshFinalFill(w)
	e.mu.Lock()
	w.Status = statusCanceled
	w.Updated = time.Now()
	e.mu.Unlock()
	remaining := w.Shares - w.Filled
	if remaining < 0 {
		remaining = 0
	}
	if e.jn != nil {
		e.jn.Add(broker.Entry{Ticker: w.Ticker, IsBuy: w.IsBuy, Shares: remaining, Price: w.Price,
			Status: statusCanceled, Message: "отменена — заменяется более выгодной заявкой"})
	}
	log.Printf("[engine] отменена заявка %s (%s): остаток %d шт заменяется новой", w.ID, w.Ticker, remaining)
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

// saneFillPrice защищает учёт P/L от битой цены исполнения. Для лимитной заявки
// фактическая цена филла не может отклоняться от лимита в разы; реальный случай —
// брокер вернул ExecutedOrderPrice в половину лимита (PHOR лимит 5043 → филл 2521.5),
// и P/L ушёл в фантомный −50% при реально плоском ходе цены. Если цена филла вне
// разумного коридора [0.5×, 2×] лимита — считаем её битой и берём лимитную цену
// (при полном филле лимитки это точная цена исполнения). orderPrice ≤ 0 (рыночная
// заявка без лимита) — защиту не применяем.
//
// Границы коридора даны С запасом (eps ≈ 2%): ровный обвал цену филла в ПОЛОВИНУ
// лимита (LKOH 23.09: лимит 5429.46 → филл 2715.75) ложится точно на границу 0.5×
// и со строгим сравнением (fill*2 ≤ orderPrice → 5431.5 > 5429.46) ускользал от
// проверки. Нормальный филл лимитки ≈ 0.999×лимита, поэтому допуск безопасен.
func saneFillPrice(fill, orderPrice float64, ticker string) float64 {
	if fill <= 0 || orderPrice <= 0 {
		return fill
	}
	const eps = 1.02
	if fill*2 <= orderPrice*eps || fill >= orderPrice*2*eps {
		log.Printf("[engine] WARN битая цена филла %s: %.4f vs лимит %.4f — беру лимитную цену", ticker, fill, orderPrice)
		return orderPrice
	}
	return fill
}

// refreshFinalFill догоняет исполнение, произошедшее непосредственно перед отменой
// заявки. Без этого частичный филл терялся из леджера и обучающей истории, хотя
// позиция у брокера уже изменилась.
func (e *Engine) refreshFinalFill(p *PendingOrder) {
	if p == nil || p.OrderID == "" {
		return
	}
	db, ok := e.br.(detailedOrderBroker)
	if !ok {
		return
	}
	os, err := db.OrderState(p.OrderID)
	if err != nil || os == nil {
		return
	}
	var newly int
	var fillPrice float64
	e.mu.Lock()
	filled := os.FilledShares
	if filled <= 0 && mapStatus(os.Status) == statusFilled {
		// Некоторые брокеры сообщают «исполнена» без фактически исполненного объема.
		filled = p.Shares
	}
	if filled > p.Shares {
		filled = p.Shares
	}
	if filled > p.Filled {
		newly = filled - p.Filled
		p.Filled = filled
	}
	e.mu.Unlock()
	if newly <= 0 {
		return
	}
	fillPrice = os.Price
	if fillPrice <= 0 {
		fillPrice = p.Price
	}
	fillPrice = saneFillPrice(fillPrice, p.Price, p.Ticker)
	_, commission := e.cost.TotalCost(fillPrice, newly, p.IsBuy)
	e.applyFill(p.Ticker, p.IsBuy, newly, fillPrice, commission,
		p.Reason, p.Strategy, p.Strats, time.Now(), !p.Short)
	// Поздний филл входа должен попадать в cooldown так же, как немедленный.
	// Иначе заявка, исполнившаяся прямо перед отменой/снятием, могла бы сразу
	// заменить новой заявкой и обойти защиту от повторного входа.
	if p.IsBuy || p.Short {
		e.mu.Lock()
		e.lastTrade[p.Ticker] = time.Now()
		e.mu.Unlock()
	}
}

// refreshWorking опрашивает брокера о статусах выставленных заявок и корректно
// применяет только новый исполненный объем. Это особенно важно для частичных филлов:
// без счетчика Filled первая часть применялась в place, а финальное исполнение
// могло либо не примениться, либо примениться полным объемом повторно.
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
		var internal string
		var brokerFilled = -1
		var brokerPrice float64
		if db, ok := e.br.(detailedOrderBroker); ok {
			os, err := db.OrderState(p.OrderID)
			if err != nil {
				log.Printf("[engine] расширенный статус заявки %s: %v", p.OrderID, err)
				continue
			}
			internal = mapStatus(os.Status)
			brokerFilled = os.FilledShares
			brokerPrice = os.Price
		} else {
			st, err := e.br.OrderStatus(p.OrderID)
			if err != nil {
				log.Printf("[engine] статус заявки %s: %v", p.OrderID, err)
				continue
			}
			internal = mapStatus(st)
		}

		var newly int
		var fillPrice float64
		e.mu.Lock()
		oldStatus := p.Status
		if p.Status != internal {
			p.Updated = time.Now()
		}
		p.Status = internal
		switch {
		case brokerFilled >= 0:
			// Филл нужно учитывать даже при финальном статусе «отменена»/«ошибка»:
			// часть могла исполниться непосредственно перед отменой заявки.
			if brokerFilled > p.Shares {
				brokerFilled = p.Shares
			}
			if brokerFilled > p.Filled {
				newly = brokerFilled - p.Filled
				p.Filled = brokerFilled
			}
			if brokerFilled == 0 && internal == statusFilled && p.Filled < p.Shares {
				// Некоторые брокеры сообщают «исполнена» без фактического объема.
				newly = p.Shares - p.Filled
				p.Filled = p.Shares
			}
		case internal == statusFilled && p.Filled < p.Shares:
			// Простая версия статуса не сообщает объем: считаем исполненным
			// только остаток. Уже учтенный частичный филл не дублируется.
			newly = p.Shares - p.Filled
			p.Filled = p.Shares
		}
		if newly > 0 || internal == statusFilled || internal == statusPartial {
			fillPrice = brokerPrice
			if fillPrice <= 0 {
				fillPrice = p.Price
			}
			fillPrice = saneFillPrice(fillPrice, p.Price, p.Ticker)
		}
		// lastTrade нужен не только лонгам, но и шорт-входам: cooldown проверяется
		// перед обоими направлениями. Покупка-покрытие тоже попадет сюда, но она
		// не проходит через ветку новых входов, поэтому вреда нет.
		if internal == statusFilled && (p.IsBuy || p.Short) {
			e.lastTrade[p.Ticker] = time.Now()
		}
		e.mu.Unlock()

		if newly > 0 {
			// Комиссию считаем только по новому объему. Для простого статуса без
			// фактической цены используем лимитную цену заявки.
			_, commission := e.cost.TotalCost(fillPrice, newly, p.IsBuy)
			e.applyFill(p.Ticker, p.IsBuy, newly, fillPrice, commission,
				p.Reason, p.Strategy, p.Strats, time.Now(), !p.Short)
		}
		if internal != oldStatus {
			log.Printf("[engine] заявка %s %s %s: %s", p.Ticker, arrow(p.IsBuy), p.OrderID, internal)
		}
	}
	_ = ctx
}

// expireWorking ПРИНУДИТЕЛЬНО снимает оставшиеся заявки НА ПОКУПКУ после 18:30 МСК —
// во внутридневном режиме к финалу дня входы уже не нужны, и деньги лучше освободить
// от резервирования, чтобы не тащить незаполненную заявку через ночь. Отмены «за
// возраст» (провисла неисполненной 30 минут) здесь нет: лимитная заявка держится, пока
// цена не дойдёт до неё (её снимают только защитные выходы/стопы или выход из позиции).
// Снятые заявки удаляем из списка движка; при ошибке отмены возвращаем в список —
// повторим в следующем цикле.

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
		// После рубежа закрытия входов (18:30 МСК) снимаем ВСЕ незаполненные ВХОДНЫЕ заявки —
		// и покупки, и открытие шортов (продажа без покрывающего лонга, p.Short). Такая
		// продажа — это вход (наращивание/открытие шорта), а не защитный выход, и держать её
		// через ночь (резервируя маржу) не нужно. Защитная продажа, прикрывающая реальный
		// длинный лонг (p.Short==false), к рубежу дня не относится и остаётся: она выйдет по
		// стопу/тейку или при выходе из позиции.
		if buyCut && (p.IsBuy || p.Short) {
			why := "снята после 18:30 — закрытие входов"
			if p.Short {
				why = "снята после 18:30 — закрытие входов (открытие шорта)"
			}
			stale = append(stale, staleOrder{p, why})
		} else {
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
		e.refreshFinalFill(p)
		remaining := p.Shares - p.Filled
		if remaining < 0 {
			remaining = 0
		}
		log.Printf("[engine] отменена застарелая заявка %s: %s %d шт (%s): %s", p.ID, arrow(p.IsBuy), remaining, p.Ticker, so.why)
		if e.jn != nil {
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: remaining, Price: p.Price,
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
	case "отменена":
		return statusCanceled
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

// aiStrongBuy — уверенная рекомендация ИИ-модуля на покупку (обученная модель, ACTION BUY,
// уверенность ≥ aiStrongBuyConf). Считается «сильным сигналом»: по выбору пользователя он
// перебивает осторожные фильтры — негативный bias модели сделок по тикеру (engine_cycle.go
// applyModelToQuotes) и композит-гейт (engine_decide.go) — чтобы не упускать выгодные входы,
// которые история бумаги/медвежий технофон придержали бы.
func (e *Engine) aiStrongBuy(ticker string) bool {
	if e.ai == nil {
		return false
	}
	r := e.ai.RecommendationByTicker(ticker)
	return r != nil && r.Trained && r.Action == "BUY" && r.Confidence >= aiStrongBuyConf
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
	e.mu.Lock()
	for _, p := range e.pending {
		if p.Status == statusProposed && p.Ticker == a.Ticker && p.IsBuy == a.IsBuy {
			p.Shares = a.Shares
			p.Price = a.Price
			p.Reason = a.Reason
			// Семантика заявки могла измениться: старая «покупка» была входом,
			// новая — покрытием шорта (или наоборот по направлению продажи).
			p.Short = a.Short
			p.Cover = a.Cover
			p.Strategy = a.Strategy
			p.Strats = append([]float64(nil), a.Strats...)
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
		Cover: a.Cover, Strategy: a.Strategy, Strats: append([]float64(nil), a.Strats...),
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
	act := Action{Ticker: po.Ticker, IsBuy: po.IsBuy, Short: po.Short, Cover: po.Cover,
		Shares: po.Shares, Price: po.Price, Reason: po.Reason,
		Strategy: po.Strategy, Strats: append([]float64(nil), po.Strats...)}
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
		e.mu.Lock()
		po.Status = statusCanceled
		po.Updated = time.Now()
		e.mu.Unlock()
		log.Printf("[engine] подтверждение заявки %s отменено: %v", po.ID, err)
		return err
	}

	// Выставляем заявку на брокерский счёт через API; po получит фактический
	// статус исполнения (в работе / исполнена / ошибка).
	err = e.place(ctx, act, po)
	if err == nil {
		// Ручное подтверждение тоже не должно оставлять окно без защитной заявки.
		e.ensureProtects()
	}
	return err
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
		if r := e.rk.CanEnter(time.Now()); !r.Allow {
			return a, fmt.Errorf("вход запрещен риск-блоком: %s", r.Reason)
		}
		if e.cfg.MaxOrderErrors > 0 {
			if halted, why := e.ErrHalted(a.Ticker); halted {
				return a, fmt.Errorf("вход запрещен: %s", why)
			}
		}
		if e.iday != nil {
			if ok, why := e.iday.EntryAllowed(time.Now()); !ok {
				return a, fmt.Errorf("вход запрещен: %s", why)
			}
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
			e.refreshFinalFill(p)
		}
		cancelled++
		log.Printf("[engine] удалена заявка %s: %s %d шт (%s) — по запросу «очистить»",
			p.ID, arrow(p.IsBuy), p.Shares, p.Ticker)
		if e.jn != nil {
			remaining := p.Shares - p.Filled
			if remaining < 0 {
				remaining = 0
			}
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: remaining, Price: p.Price,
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
			e.refreshFinalFill(p)
		}
		cancelled++
		log.Printf("[engine] снята заявка %s: %s %d шт (%s) — быстрая продажа", p.ID, arrow(p.IsBuy), p.Shares, p.Ticker)
		if e.jn != nil {
			remaining := p.Shares - p.Filled
			if remaining < 0 {
				remaining = 0
			}
			e.jn.Add(broker.Entry{Ticker: p.Ticker, IsBuy: p.IsBuy, Shares: remaining, Price: p.Price,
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
	// Брокерский Order не несет признака Short. После рестарта определяем его по
	// фактической позиции: продажа без достаточного лонга — это открытие/наращивание
	// шорта и должна резервировать маржу.
	posList, posErr := e.br.Positions()
	heldBy := map[string]int{}
	if posErr == nil {
		for _, p := range posList {
			heldBy[p.Ticker] = p.Qty
		}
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
		requested := o.Shares
		filled := o.FilledShares
		if requested <= 0 && filled > 0 {
			requested = filled
		}
		po := &PendingOrder{
			ID: fmt.Sprintf("ord%d", e.nextOrdID), Created: time.Now(),
			Ticker: o.Ticker, IsBuy: o.IsBuy, Shares: requested, Filled: filled, Price: o.Price,
			Reason: "заявка в работе на счёте", Status: mapStatus(o.Status),
			OrderID: o.ID, Updated: time.Now(),
		}
		// Продажа сверх текущей длинной позиции (или без нее) — это открытие/наращивание
		// шорта. После рестарта иначе активный шорт-вход терял признак Short и не
		// резервировал маржу.
		if !o.IsBuy {
			held := heldBy[o.Ticker]
			if lp := e.ledger[o.Ticker]; lp != nil && (posErr != nil || held == 0) {
				held = lp.qty
			}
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
	var v float64
	for _, p := range e.pending {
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
	if qty <= 0 {
		return fmt.Errorf("некорректное количество: %d", qty)
	}
	a := Action{Ticker: ticker, IsBuy: isBuy, Shares: qty, Price: price, Reason: reason}
	// Ручные входы не должны обходить дневной стоп и другие защитные гейты.
	// Выход из позиции (продажа лонга или выкуп шорта) продолжает работать всегда.
	held := 0
	e.mu.Lock()
	if lp := e.ledger[ticker]; lp != nil {
		held = lp.qty
	}
	// Дубль-гейт ручных/агентских заявок (инцидент 16.10.2026 VSEH): пока по
	// бумаге «в работе»/«частично исполнена» заявка того же направления (включая
	// защитные продажи), новую не ставим — повторное размещение при ошибке
	// предыдущего RPC исполняется у брокера вторично и уводит позицию в шорт/
	// переворот (две продажи 434 шт исполнились при позиции 434 → маржинальный
	// шорт −2170, покрытый с убытком и комиссиями; GAZP: входы 320+1280 шт).
	for _, p := range e.pending {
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
	// Ручная покупка при короткой позиции — покрытие (полное или с разворотом).
	if a.IsBuy && held < 0 {
		a.Cover = true
	}
	if manualShort(a, held) && !e.ShortEnabled() {
		return fmt.Errorf("шорты выключены — продажа сверх позиции запрещена")
	}
	if manualEntry(a, held) {
		if r := e.rk.CanEnter(time.Now()); !r.Allow {
			return fmt.Errorf("вход запрещен риск-блоком: %s", r.Reason)
		}
		if e.cfg.MaxOrderErrors > 0 {
			if halted, why := e.ErrHalted(ticker); halted {
				return fmt.Errorf("вход запрещен: %s", why)
			}
		}
		if e.iday != nil {
			if ok, why := e.iday.EntryAllowed(time.Now()); !ok {
				return fmt.Errorf("вход запрещен: %s", why)
			}
		}
		if lost, ago := e.lostRecently(ticker, time.Now()); lost {
			return fmt.Errorf("вход запрещен: недавний стоп-лосс %v назад", ago.Round(time.Second))
		}
	}
	err := e.place(ctx, a, nil) // ref=nil → создаётся новая отслеживаемая заявка
	if err == nil {
		// Владение и атрибуция заявок ИИ-агента (см. engine_agent.go): вход агента
		// помечает позицию owner=agent ДО ensureProtects, иначе первая же защита
		// движка уйдёт на агентскую позицию (наблюдение 14.10: защитная продажа
		// 80 шт ASTR выставлена движком в цикле покупки агента). ensureProtects
		// сам берёт мьютекс, поэтому метку ставим до него отдельным замком.
		if isAgentReason(reason) {
			e.mu.Lock()
			heldNow := 0
			if lp := e.ledger[ticker]; lp != nil {
				heldNow = lp.qty
			}
			if manualEntry(a, heldNow) || manualShort(a, heldNow) {
				e.agentOwned[ticker] = true
				e.prevStrat[ticker] = "ИИ-агент"
				e.prevStrats[ticker] = []float64{}
				if lp := e.ledger[ticker]; lp != nil {
					lp.entryStrat = "ИИ-агент"
				}
			} else if heldNow == 0 {
				delete(e.agentOwned, ticker)
			}
			e.mu.Unlock()
		}
		// Не ждем следующий цикл: после ручной покупки сразу ставим/чистим защиту.
		e.ensureProtects()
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
	// Защитная продажа «лежит» в стакане ВЫШЕ рынка — её цену НЕ тянем к живой котировке
	// (иначе она опустилась бы до best bid и тут же исполнилась). Обычные заявки — лифтим.
	if !a.Protect {
		a = e.livePriceLift(a)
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
	// Перед новым входом снимаем старую защитную продажу. Иначе заявка от
	// предыдущей позиции могла остаться в стакане (например после ошибки отмены)
	// и исполниться сразу после новой покупки.
	if a.IsBuy && !a.Protect {
		e.cancelProtects(a.Ticker, "новый вход — старая защита снята")
	}

	// Обычная продажа = выход из позиции (стоп-лосс, тейк-профит, сигнал, ребаланс, рез):
	// снимаем висящую защитную продажу по этой бумаге, чтобы она не сработала по
	// уже закрываемой позиции.
	if !a.IsBuy && !a.Protect {
		// Защитная заявка могла исполниться прямо перед отменой.refreshFinalFill
		// уже изменил леджер; ужимаем выход под фактическую позицию, иначе
		// повторная продажа/покрытие уйдет в переворот.
		if canceled := e.cancelProtects(a.Ticker, "выход из позиции — защитная продажа снята"); canceled > 0 {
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
	// Блок исполнения: цена исполнения с учётом спреда/скольжения и комиссия.
	fill, fung := e.cost.TotalCost(a.Price, a.Shares, a.IsBuy)
	ent := broker.Entry{Ticker: a.Ticker, IsBuy: a.IsBuy, Short: a.Short, Shares: a.Shares, Price: a.Price,
		FillPrice: fill, Commission: fung, Message: a.Reason}
	var o *broker.Order
	var err error
	// Брокеру передаём исходную цену: 0 = настоящая рыночная заявка (ORDER_TYPE_MARKET).
	// a.Price (заполненный из prevPrice) используется только для леджера и комиссии.
	// Умеет принимать limit=0 как маркет только Т-Инвестиции (broker.MarketOrders);
	// paper-брокеру нужна положительная цена — ему оставляем prevPrice-лимит. Раньше тут
	// было e.br.Name()=="tinkoff", но Name() у Т-Инвестиций возвращает «tinkoff (песочница)»/
	// «tinkoff (боевой)» — сравнение никогда не срабатывало, и «рыночная» продажа уходила
	// лимиткой по запомненной цене и не исполнялась на падающем рынке.
	brPrice := a.Price
	if market {
		if _, ok := e.br.(broker.MarketOrders); ok {
			brPrice = 0
		} else {
			brPrice = a.Price // paper: ему нужна положительная лимитка
		}
	}
	if a.IsBuy {
		o, err = e.br.Buy(a.Ticker, a.Shares, brPrice)
	} else {
		o, err = e.br.Sell(a.Ticker, a.Shares, brPrice)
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
				e.reconcilePhantomForRejectedProtect(a.Ticker)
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
	brokerID := ""
	st := statusFilled
	if o != nil {
		brokerID = o.ID
		ent.OrderID = o.ID
		st = mapStatus(o.Status)
	}
	// Фактическое исполнение — обновляем средневзвешенную позицию для расчёта P/L.
	// При закрытии позиции здесь формируется сделка и пишется в хранилище.
	filledShares := 0
	if o != nil {
		filledShares = o.FilledShares
		if o.Shares > 0 && filledShares > o.Shares {
			filledShares = o.Shares
		}
		if filledShares <= 0 && (st == statusFilled || st == statusPartial) {
			filledShares = o.Shares
		}
	}
	if filledShares > 0 {
		// Филл при размещении (24.10.2026, PHOR): если объём исполнен ПОЛНОСТЬЮ уже
		// в ответе брокера (рыночные заявки в песочнице возвращают Working с полным
		// FilledShares), статус для pending и журнала должен быть «исполнена», а не
		// сырой статус брокера. Иначе запись журнала навсегда остаётся «в работе»
		// (PHOR 22.10 15:25: fillPrice и комиссия записаны, статус не обновлён) —
		// FIFO-отчёты, фильтрующие по «исполнена», занижают результат дня.
		if filledShares >= a.Shares {
			st = statusFilled
		}
		fillPrice := o.Price
		if fillPrice <= 0 {
			fillPrice = a.Price
		}
		// Битый филл (напр. брокер вернул цену-номинал/половину лимита) чиним и для
		// мгновенно исполненной заявки, а не только на позднем опросе refreshFinalFill:
		// иначе лимитные сделки с плохим филлом шли бы в леджер/сделку напрямую, и
		// коррекцию подхватывала бы лишь котировочная SANITY в applyFill.
		fillPrice = saneFillPrice(fillPrice, a.Price, a.Ticker)
		// Комиссию пересчитываем по фактически исполненному объёму. Полная комиссия
		// заявки при частичном филле завышала бы P/L и обучала модель на ложных убытках.
		_, filledCommission := e.cost.TotalCost(fillPrice, filledShares, a.IsBuy)
		ent.FillPrice = fillPrice
		ent.Commission = filledCommission
		ent.Shares = filledShares // журнал и сделка должны относиться к фактическому филлу
		e.applyFill(a.Ticker, a.IsBuy, filledShares, fillPrice, filledCommission, a.Reason, a.Strategy, a.Strats, time.Now(), !a.Short)
		if tracked := e.record(a, ref, st, brokerID, ""); tracked != nil {
			// Запоминаем уже учтенный филл, чтобы refreshWorking не применил его повторно.
			e.mu.Lock()
			tracked.Filled += filledShares
			if tracked.Filled > tracked.Shares {
				tracked.Filled = tracked.Shares
			}
			e.mu.Unlock()
		}
	} else {
		e.record(a, ref, st, brokerID, "")
	}
	// Вход (покупка или открытие шорта), который сразу исполнился, запоминается
	// для cooldown между сделками. Проверка ПОСЛЕ коррекции статуса филлом:
	// рыночная заявка с полным FilledShares и сырым статусом Working — это
	// исполненный вход, cooldown должен сработать немедленно.
	if st == statusFilled && (a.IsBuy || a.Short) {
		e.mu.Lock()
		e.lastTrade[a.Ticker] = time.Now()
		e.mu.Unlock()
	}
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
		Protect: a.Protect, Cover: a.Cover, Strategy: a.Strategy, Strats: a.Strats,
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
