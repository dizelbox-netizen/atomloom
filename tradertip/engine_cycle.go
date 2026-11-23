package main

// Файл engine_cycle.go — прогон движка: Cycle() (основной шаг), скользящие стопы,
// выход до закрытия, риск-размер и цикл реального времени.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// maxSharesPerOrder — жёсткий потолок количества акций в ОДНОЙ заявке. Сверхдешёвая
// бумага не должна уходить в позицию на МИЛЛИОНЫ штук: риск-размер по узкому стопу
// (2%) просит абсурдные лоты (MRKZ 29.09 → 2 697 580 шт), что раздувает размер и забивает
// капитал/отклонения «недостаточно средств». Кап штук оставляет объём позиции в разумных
// пределах для такого рода эмитентов. 500 000 акций × любую адекватную цену — крупная позиция.
const maxSharesPerOrder = 500_000

// maxCycleStuck — предельная длительность ОДНОГО цикла движка. Цикл дольше — он ЗАВИС
// (обычно на сетевом вызове брокера/источника без дедлайна, Tinkoff gRPC): тогда стопы,
// тейки и жёсткий EOD-рез перестают выполняться, а позиции остаются без защиты. Watchdog
// (runTrade) пишет стеки всех горутин в файл и завершает процесс — перезапуск восстанавливает
// состояние (RestoreState) и продолжает торговлю; молчащий вечный цикл хуже честного рестарта.
const maxCycleStuck = 5 * time.Minute

// nightStateSaveCycles — раз в сколько ночных пропусков сохранять состояние
// движка (персистентность без холостых полных циклов оценки).
const nightStateSaveCycles = 10

// isExitAction определяет, закрывает ли заявку текущую позицию (продажа лонга или
// выкуп шорта). Частичные выходы и ребаланс-триммы тоже считаются выходами.
func isExitAction(a Action, pos map[string]int) bool {
	return isExit(a, pos[a.Ticker])
}

// isExit — то же, но количество позиции передаётся напрямую (для вызовов без
// pos-карты, например из place() через Engine.exitByLedger).
func isExit(a Action, held int) bool {
	return (held > 0 && !a.IsBuy && a.Shares <= held) ||
		(held < 0 && a.IsBuy && a.Shares <= -held)
}

// sortActionsForExecution ставит выходы перед входами, а внутри входов поднимает
// приоритетные («голубые фишки»). Сортировка стабильная, чтобы сохранять исходный
// порядок внутри групп и повторяемость решений.

func sortActionsForExecution(acts []Action, pos map[string]int) {
	sort.SliceStable(acts, func(i, j int) bool {
		exitI, exitJ := isExitAction(acts[i], pos), isExitAction(acts[j], pos)
		if exitI != exitJ {
			return exitI
		}
		return acts[i].Priority && !acts[j].Priority
	})
}

// quoteJumpAdaptCycles — сколько ЦИКЛОВ ПОДРЯД котировка должна оставаться «фантомной»,
// чтобы движок принял новый уровень цены (сплит/легитимный гэп): иначе защита заперла бы
// торговлю тикером навсегда после односторонней коррекции данных. При интервале ~60с
// 3 цикла ≈ 3 минуты задержки на принятие легитимного нового уровня.
const quoteJumpAdaptCycles = 3

// sanityQuotes — гард «фантомных» котировок (EngineConfig.QuoteJumpPct): цена, отличающаяся
// от последней валидной больше порога, считается битой (glitch источника/смешение
// пре- и пост-сплит цен в данных). Инциденты сентября 2026: KMAZ выход 0.10₽ при входе
// 53.5₽ (−99.8% = −27.8k₽), PHOR и LKOH −49% (−10.3k₽) — фантомные убытки из-за плохих
// котировок. Поведение для битой котировки: Price подменяется последней валидной
// (решения и исполнения идут по валидной цене), SanityBad=true — decide() не откроет
// новых входов. Если бита длится quoteJumpAdaptCycles циклов подряд — новый уровень
// ПРИНИМАЕТСЯ (иначе сплит запер бы тикер навсегда).
func (e *Engine) sanityQuotes(quotes []Quote) {
	if e.cfg.QuoteJumpPct <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range quotes {
		q := &quotes[i]
		if q.Price <= 0 {
			continue
		}
		prev := e.prevPrice[q.Ticker]
		if prev <= 0 {
			continue // первой валидной цены ещё нет — запоминаем как есть
		}
		jump := q.Price/prev - 1
		if jump < 0 {
			jump = -jump
		}
		if jump <= e.cfg.QuoteJumpPct {
			e.sanityFails[q.Ticker] = 0 // цена вернулась в норму
			continue
		}
		e.sanityFails[q.Ticker]++
		n := e.sanityFails[q.Ticker]
		if n > quoteJumpAdaptCycles {
			// Устойчивый новый уровень: принимаем (сплит/реальный гэп), снимаем бэд-марку.
			log.Printf("[quote-гард] %s: %.2f₽ стабильно отличается от %.2f₽ %d циклов — принимаю новый уровень (сплит/гэп)",
				q.Ticker, q.Price, prev, n-1)
			delete(e.sanityFails, q.Ticker)
			continue
		}
		log.Printf("[engine] %s: фантомная котировка %.2f₽ (последняя валидная %.2f₽, гэп %.0f%%) — цикл решаю по последней валидной цене, входы заблокированы",
			q.Ticker, q.Price, prev, jump*100)
		q.Price = prev // решения и исполнения — по последней валидной цене
		q.SanityBad = true
	}
}

func (e *Engine) Cycle(ctx context.Context, src CandleSource, ind interface{},
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64) {
	e.cycleWithDecisionClock(ctx, src, ind, stocks, interval, daysBack, buyBuf, sellBuf, time.Now)
}

// Only planning and expiry use this clock. Broker, transport and evidence
// freshness always use their own actual observation clocks.
func (e *Engine) cycleWithDecisionClock(owner context.Context, src CandleSource, ind interface{},
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64, clock func() time.Time) {
	ctx, cancel, contextErr := engineCycleContext(owner)
	if contextErr != nil {
		// A refused caller must not overwrite an existing owner's observation.
		// Retain the established cancelled status when the engine is otherwise idle.
		if e.cycleMu.TryLock() {
			e.beginCycleObservation().finish("cancelled", "context")
			e.cycleMu.Unlock()
		}
		log.Printf("[engine] цикл отменён до запуска: %v", contextErr)
		return
	}
	defer cancel()
	// The original cycle deadline includes waiting. Cancelled admission leaves
	// no queued goroutine that can later obtain ownership and perform I/O.
	if err := e.cycleMu.LockContext(ctx); err != nil {
		log.Printf("[engine] ожидание предыдущего цикла отменено: %v", err)
		return
	}
	defer e.cycleMu.Unlock()
	_, closedSandboxCandles := src.(*sandboxTradingCandles)
	sandboxConfirmation := closedSandboxCandles && e.execLayerEnabled()
	confirmationsEvaluated := false
	if sandboxConfirmation {
		defer func() {
			if !confirmationsEvaluated {
				e.clearSandboxExecObservations()
			}
		}()
	}
	observation := e.beginCycleObservation()
	if closedSandboxCandles {
		observation.update(func(s *cycleObservation) { s.ClosedSandboxCandles = true })
	}
	defer observation.end(ctx)

	e.sessionSchedule.refreshWithClock(clock)
	cycleStart := time.Now() // для длительности цикла в сайдбаре TUI
	observation.stage("account_precheck")
	if e.hasActiveWorkingEntries() {
		// An existing entry can fill while the candle source is busy. Observe
		// closing fills and apply the current expiry and budget before fetching.
		if _, err := e.readCycleAccount(ctx, nil, clock); err != nil {
			stage := "account_precheck"
			if errors.Is(err, errWorkingEntryCancellation) {
				stage = "entry_cancellation"
			}
			observation.finish("blocked", stage)
			log.Printf("[engine] проверка рабочих входов до котировок: %v", err)
			return
		}
	}
	observation.stage("quotes")
	quoteStart := time.Now()
	e.prefetchBehaviorHistory(owner, src, stocks, quoteStart)
	var entryQuoteUntil time.Time
	if closedSandboxCandles && interval == int(sandboxConfirmationInterval/time.Minute) {
		entryQuoteUntil = e.sandboxEntryQuoteUntil(quoteStart)
	}
	quoteCtx, cancelQuotes := engineQuoteContext(ctx, quoteStart, entryQuoteUntil)
	cancelExitQuotes := func() {}
	if e.mandatoryCycleExitsDue(clock()) {
		// Closing a position on schedule or continuing an attributed exit
		// does not depend on a fresh strategy bar.
		quoteCtx, cancelExitQuotes = context.WithDeadline(quoteCtx, quoteStart.Add(mandatoryExitPriceReadBudget))
	}
	quotes, candlesBy := fetchAllQuotes(quoteCtx, src, ind, stocks, interval, daysBack, buyBuf, sellBuf, e.cfg.TrendBars, e.cfg.HTFBars, e.cfg.H1Bars, e.cfg.MinStopPct, e.cfg.MTFBreakout && interval < 1440, e.cfg.GrindMins, e.cfg.DayCloseEntry)
	quotesFinishedAt := time.Now()
	quoteDeadlineReached := errors.Is(quoteCtx.Err(), context.DeadlineExceeded)
	cancelExitQuotes()
	cancelQuotes()
	observation.update(func(s *cycleObservation) {
		s.QuoteElapsedMS = quotesFinishedAt.Sub(quoteStart).Milliseconds()
		s.QuoteDeadlineReached = quoteDeadlineReached
	})
	if ctx.Err() != nil {
		observation.finish("cancelled", "quotes")
		return
	}
	if closedSandboxCandles && interval == 5 && e.onSandboxRangeCandles != nil {
		e.onSandboxRangeCandles(quotes, candlesBy)
	}
	e.sanitizeSourceQuotes(quotes, time.Now())
	// Гард фантомных котировок ДО использования цен: битая свеча источника (глюк/сплит)
	// не должна ни исполняться, ни двигать стопы/оценку позиций.
	e.sanityQuotes(quotes)
	e.rememberEntryMarkets(quotes)
	observation.quotes(quotes, time.Now(), e.entryFreshnessRequired())
	// Observe fills and compare positions under the local submission boundary.
	// A remote position snapshot cannot replace an attributed execution.
	observation.stage("account")
	var accountObservation *cycleAccountObservation
	var accountTarget **cycleAccountObservation
	if e.decisionAudit != nil {
		accountTarget = &accountObservation
	}
	accountCtx, cancelAccount := context.WithTimeout(ctx, broker.OperationTimeout)
	snapshot, err := e.readCycleAccount(accountCtx, accountTarget, clock)
	cancelAccount()
	if err != nil {
		observation.finish("blocked", "account")
		log.Printf("[engine] состояние счёта не подтверждено: %v", err)
		return
	}
	e.sanitizeSourceQuotes(quotes, time.Now())
	e.rememberEntryMarkets(quotes)
	priceBy := make(map[string]float64, len(quotes))
	for _, q := range quotes {
		if sourceQuotePriceIssue(q, time.Now(), e.entryFreshnessRequired()) == "" {
			priceBy[q.Ticker] = q.Price
		}
	}
	for ticker := range candlesBy {
		if _, ok := priceBy[ticker]; !ok {
			delete(candlesBy, ticker)
		}
	}
	observation.quotes(quotes, time.Now(), e.entryFreshnessRequired())
	observation.stage("behavior")
	if err := e.updateCycleBehavior(ctx, owner, src, stocks, candlesBy, time.Now(), interval); err != nil {
		observation.finish("blocked", "behavior")
		log.Printf("[engine] обновление контекста поведения отменено: %v", err)
		return
	}
	e.attachBehaviorQuotes(quotes, time.Now())
	// Запоминаем признаки рынка по бумагам последнего цикла — для сделок, открытых
	// в этом цикле (индикаторы на момент входа идут в запись сделки для самообучения).
	e.mu.Lock()
	// Широта рынка последнего цикла — снимок контекста сделки (атрибуция): та же
	// метрика, что в risk-офф фильтре широты (decide: доля бумаг с индикаторами
	// выше своего тренда), но считается КАЖДЫЙ цикл независимо от включённости
	// фильтра — иначе в сделках был бы контекст только при cfg.BreadthMin > 0.
	var brUp, brTot int
	for _, q := range quotes {
		if sourceQuotePriceIssue(q, time.Now(), e.entryFreshnessRequired()) != "" {
			continue
		}
		if q.EntryDataIssue == "" {
			e.prevRegime[q.Ticker] = q.Regime
			e.prevInd[q.Ticker] = append([]float64(nil), q.Indicators...)
			e.prevStrats[q.Ticker] = append([]float64(nil), q.Strats...)
			e.prevStrat[q.Ticker] = q.Strategy
			e.prevVol[q.Ticker] = q.Volatility
			e.prevScore[q.Ticker] = q.Score
			e.prevRvol[q.Ticker] = q.RVOL
			e.prevDrop[q.Ticker] = q.DropPct
			e.prevVwap[q.Ticker] = q.Vwap
			e.prevTrendOK[q.Ticker] = q.TrendOK
			e.prevHTFOK[q.Ticker] = q.HTFOK
			e.prevHTFDown[q.Ticker] = q.HTFDown
			e.prevTurnover[q.Ticker] = q.TurnoverPM
			if len(q.Indicators) > 0 {
				brTot++
				if q.TrendOK && !q.TrendDown {
					brUp++
				}
			}
		}
		if q.Price > 0 && !q.SanityBad {
			e.prevPrice[q.Ticker] = q.Price // последняя известная ВАЛИДНАЯ цена (фантомные не запоминаем)
		}
	}
	if brTot > 0 {
		e.prevBreadth = float64(brUp) / float64(brTot)
		e.prevBreadthOK = true
	} else {
		e.prevBreadth, e.prevBreadthOK = 0, false
	}
	e.mu.Unlock()

	// Forward-метрики качества сигналов: проверяем открытые входы по текущей цене
	// (достигли целевой прибыли / ушли к стопу / истёк горизонт).
	if e.sigTr != nil {
		e.sigTr.Refresh(priceBy, time.Now())
	}

	// A long fetch can expire an entry. Reconcile final fills before removing
	// its remaining quantity; buy-to-cover and protective exits are retained.
	e.sessionSchedule.refreshWithClock(clock)
	if changed, err := e.expireWorking(ctx, clock()); err != nil {
		observation.finish("blocked", "entry_cancellation")
		return
	} else if changed {
		// A late fill changes both cash and positions. Plan and record this
		// cycle using the reconciled account after the cancellation.
		snapshot, err = e.readCycleAccount(ctx, accountTarget, clock)
		if err != nil {
			observation.finish("blocked", "account_after_entry_cancellation")
			log.Printf("[engine] сверка после отмены: %v", err)
			return
		}
	}
	posList := snapshot.Positions
	free := snapshot.AvailableCash
	pos := make(map[string]int, len(posList))
	for _, p := range posList {
		pos[p.Ticker] = p.Qty
	}

	now := clock()

	// Адаптация: новый торговый день сбрасывает серию убытков (анти-мартингейл не
	// «висит» на вчерашних потерях). Каждый цикл дёшев — меняется только день.
	if ad := e.adaptiveSource(); ad != nil {
		ad.onDayStart(now)
	}

	var cycleInputs *cycleInputsObservation
	if e.decisionAudit != nil {
		cycleInputs = &cycleInputsObservation{Schema: cycleInputsSchema, Account: accountObservation}
	}
	reserved := 0.0
	if cycleInputs == nil {
		reserved = e.Reserved()
	} else {
		reserved = e.reservedObserved(&cycleInputs.Reservations)
	}
	// Broker market equity already includes both signs of positions and cash.
	// Never add working-order reserves to it, or value missing quotes at zero.
	total := snapshot.Equity
	var riskUpdate *risk.UpdateObservation
	if cycleInputs != nil {
		riskUpdate = &cycleInputs.RiskUpdate
	}
	_, checkpointErr := e.updateRiskCheckpointObserved(snapshot, now, riskUpdate)
	if checkpointErr == nil {
		e.proactiveCycle(quotes, candlesBy, interval, now)
	}
	if cycleInputs != nil {
		cycleInputs.CheckpointStatus = "PERSISTED"
		if e.statePath == "" {
			cycleInputs.CheckpointStatus = "NOT_CONFIGURED"
		}
		if checkpointErr != nil {
			cycleInputs.CheckpointStatus = "FAILED"
		}
	}
	if err := checkpointErr; err != nil {
		log.Printf("[risk] cannot persist equity observation: %v", err)
	}
	var canEnter risk.EntryResult
	cycleVenue := e.sessionDecision("", now)
	if cycleInputs == nil {
		canEnter = e.rk.CanEnterWithSession(now, cycleVenue.ReviewedOpen != nil)
	} else {
		canEnter, cycleInputs.RiskEntry = e.rk.CanEnterObservedWithSession(now, cycleVenue.ReviewedOpen != nil)
		cycleInputs.RiskReceivedAt = time.Now()
	}
	if checkpointErr != nil {
		canEnter = risk.EntryResult{Reason: "обновление состояния риска не подтверждено"}
	}
	shortPrices := make(map[string]float64, len(posList))
	e.mu.Lock()
	for _, p := range posList {
		shortPrices[p.Ticker] = priceBy[p.Ticker]
		if shortPrices[p.Ticker] <= 0 {
			shortPrices[p.Ticker] = e.prevPrice[p.Ticker]
		}
	}
	e.mu.Unlock()
	shortLeverage := e.ShortLeverage()
	shortNotional, shortMargin := broker.ShortCollateral(posList, shortPrices, shortLeverage)
	spendable := snapshot.Spendable(reserved, shortNotional, shortMargin)
	if cycleInputs != nil {
		cycleInputs.DecisionAt = now
		cycleInputs.ShortPrices = shortPrices
		cycleInputs.ShortLeverage = shortLeverage
		cycleInputs.ShortNotional = shortNotional
		cycleInputs.ShortMargin = shortMargin
		cycleInputs.Spendable = spendable
	}

	e.mu.Lock()
	lastTrade := make(map[string]time.Time, len(e.lastTrade))
	for k, v := range e.lastTrade {
		lastTrade[k] = v
	}
	// Возраст позиций и метки повторного входа — для гейтов decide():
	// PosSince — возраст позиции (молчание grind-триггера для свежей позиции),
	// ReentryAbove — цена прибыльного выхода сегодня, выше которой повторный вход
	// разрешён несмотря на «боковик», но после настроенной паузы входов.
	posSince := make(map[string]time.Time, len(e.ledger))
	for t, lp := range e.ledger {
		if lp == nil || lp.qty <= 0 {
			continue
		}
		if !lp.lastAdd.IsZero() {
			posSince[t] = lp.lastAdd
		} else if !lp.entryTime.IsZero() {
			posSince[t] = lp.entryTime
		}
	}
	e.mu.Unlock()

	// Разметка котировок повторным входом и возрастом позиции (под mu не нужна:
	// reentryActive/posSince — снимки, котировки локальны для цикла).
	for i := range quotes {
		q := &quotes[i]
		if q.PosSince.IsZero() {
			if s, ok := posSince[q.Ticker]; ok {
				q.PosSince = s
			}
		}
		if q.ReentryAbove == 0 && e.reentryActive(q.Ticker, q.Price, now) {
			e.mu.Lock()
			m := e.reentry[q.Ticker]
			ll, has := e.lastLoss[q.Ticker]
			e.mu.Unlock()
			// Метка действительна только пока она НОВЕЕ последнего убыточного
			// закрытия тикера (иначе прибыльный выход давно перекрыт свежим стопом).
			if !has || m.at.After(ll) {
				q.ReentryAbove = m.price
			}
		}
	}

	// Freeze auxiliary AI inputs before any experience-model adjustment.
	e.stampAITradeInputs(quotes, time.Now(), e.decisionAudit != nil || e.portfolioProfile != nil)

	// Трассировка решения для подробного debug-лога рекомендации: фиксируем «чистый»
	// сигнал и балл индикаторов (до смещений моделью и новостями), чтобы в логе
	// показать вклад каждого этапа цепочки в итоговый вердикт.
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		q.traceSignal = q.Raw
		q.traceScore = q.Score
		// Детализация по стратегиям: какая сработала и с какой силой (для --debug).
		if debugEnabled && len(q.StratsMap) > 0 {
			debugf("[стратегии] %s: %s | сработала: %s | причина: %s", q.Ticker, stratsLine(q.StratsMap), q.Strategy, q.Reason)
		}

	}

	// Самообучаемый анализатор: применяем его смещения к котировкам.
	// Общие методы — те же для движка и web-дашборда (см. applyModelToQuotes).
	if cycleInputs == nil {
		e.applyModelToQuotes(quotes, now)
	} else {
		cycleInputs.experienceObservation = e.applyModelToQuotesObserved(quotes, now, true)
	}

	// Эффективная конфигурация: runtime-переключатель шортов (e.short) перекрывает
	// стартовый cfg.Short, чтобы тумблер в интерфейсе вступал в силу немедленно.
	e.mu.Lock()
	effCfg := e.cfg
	effCfg.ProactBranches = maps.Clone(e.cfg.ProactBranches)
	effCfg.ProactExits = proactive.CloneEntryExits(e.cfg.ProactExits)
	// Правила «ведения по ветвям» и карта одноразовых частичных выходов: карта
	// передаётся по ссылке — отметки в decide() сразу видны движку (этап 3 ТЗ).
	effCfg.ProactiveRules = e.proactiveRules
	effCfg.ProactiveScaled = e.proactScaled
	effCfg.ProactivePeak = e.s2Peak
	effCfg.BehaviorPriors = e.behaviorPriorsAtLocked(now)
	effCfg.Short = e.short
	e.mu.Unlock()
	// Средняя цена входа по позициям — для защиты выхода по разворотному сигналу
	// только в прибыли (StockHero). Источник истины — брокерские позиции.
	avgp := make(map[string]float64, len(posList))
	for _, p := range posList {
		if p.AvgPrice > 0 {
			avgp[p.Ticker] = p.AvgPrice
		}
	}
	// Скользящий/фиксированный стоп должен знать среднюю цену входа. При выключенном
	// trailing иначе q.StopLoss из baseQuote пересчитывался бы от текущей цены и
	// фактически «уезжал» вниз вместе с убытком.
	e.trailStops(quotes, pos, avgp)
	// Порог «прибыли после издержек» — тот же, что в eodExit (комиссия+спред+скольжение).
	hurdle := 1 + 2*(e.cost.CommissionPct+e.cost.SpreadPct+e.cost.SlippagePct)
	if hurdle < 1.001 {
		hurdle = 1.001
	}
	// Состояние каскадного тейка и контроля прибыли передаём копией (Cycle и web могут
	// трогать e.scaled/e.winPeak из разных горутин) и записываем результат обратно под мутексом.
	e.mu.Lock()
	scaled := make(map[string]bool, len(e.scaled))
	for k, v := range e.scaled {
		scaled[k] = v
	}
	winPk := make(map[string]float64, len(e.winPeak))
	for k, v := range e.winPeak {
		winPk[k] = v
	}
	e.mu.Unlock()
	// Адаптивная обратная связь: заранее вычисляем тикеры, по которым запрещены
	// новые входы (устойчиво убыточные бумаги), и передаём в decide через cfg.
	blocked, adaptiveObservation := e.adaptiveBlocksObserved(quotes, now, cycleInputs != nil)
	if cycleInputs != nil {
		cycleInputs.adaptiveObservation = adaptiveObservation
	}
	for i := range quotes {
		if blocked[quotes[i].Ticker] {
			quotes[i].traceBlocked = true
		}
	}
	effCfg.BlockedTickers = blocked
	// Активные unfilled заявки занимают слоты топ-N так же, как позиции. Иначе
	// несколько лимитных заявок в работе могли обойти MaxPositions/MaxShorts.
	e.mu.Lock()
	activeLongs, activeShorts := 0, 0
	seenActive := map[string]bool{}
	for _, p := range e.pending {
		if !e.pendingUsableLocked(p) {
			continue
		}
		if p.Protect || seenActive[p.Ticker] {
			continue
		}
		if p.Status != statusWorking && p.Status != statusPartial && p.Status != statusProposed {
			continue
		}
		if p.Filled >= p.Shares {
			continue
		}
		if p.IsBuy && !p.Short && pos[p.Ticker] == 0 {
			activeLongs++
			seenActive[p.Ticker] = true
		} else if p.Short && !p.IsBuy && pos[p.Ticker] == 0 {
			activeShorts++
			seenActive[p.Ticker] = true
		}
	}
	e.mu.Unlock()
	effCfg.ActiveLongOrders = activeLongs
	effCfg.ActiveShortOrders = activeShorts
	// Стабилизация ИИ-модуля (--ai-confirm): считаем подряд идущие циклы с одинаковым
	// направленным сигналом ИИ (BUY/SELL) по тикеру. Флип знака или выход в нейтраль
	// сбрасывают серию. Серия обновляется по КАЖДОЙ котировке, чтобы «мигающий»
	// 100%BUY↔100%SELL не открывал вход на единственном флипе (SBER 28.09).
	if effCfg.MinAIConfirm > 0 {
		e.mu.Lock()
		for i := range quotes {
			q := &quotes[i]
			dir := 0
			if s := q.StratsMap[strategy.AIStrategyName]; s > 0 {
				dir = 1
			} else if s < 0 {
				dir = -1
			}
			st := e.aiStreak[q.Ticker]
			if st == nil {
				st = &aiSignalStreak{}
				e.aiStreak[q.Ticker] = st
			}
			switch {
			case dir == 0:
				st.dir, st.n = 0, 0
			case dir == st.dir:
				st.n++
			default:
				st.dir, st.n = dir, 1
			}
		}
		e.mu.Unlock()
	}
	// gateMu: decide() пишет в карту контекста защитных отклонений (gateRec),
	// а web-дашборд читает её снимок (applyModelToQuotes → snapshotGateCtx).
	// Держим замок на весь decide — запись в карту атомарна относительно снимка.
	observation.stage("decision")
	e.gateMu.Lock()
	e.mu.Lock()
	decisionProvider := e.tuneP
	e.mu.Unlock()
	var decisionPolicy *tune.ExecutionSnapshot
	var policyErr error
	effCfg, decisionProvider, decisionPolicy, policyErr = prepareDecisionProfile(effCfg, decisionProvider)
	if cycleVenue.ReviewedOpen != nil && cycleVenue.configuredWindowReason(effCfg, now) == "" {
		// The reviewed opening delay has elapsed. Capture the effective
		// configuration so replay makes the same proposal at this clock.
		effCfg.NoEntryFirstMin = 0
	}
	if policyErr != nil {
		e.HoldNewEntries("cannot capture execution profile: " + policyErr.Error())
	}
	decisionObservedAt := time.Now()
	observation.update(func(s *cycleObservation) {
		s.DecisionAfterQuotesMS = decisionObservedAt.Sub(quotesFinishedAt).Milliseconds()
	})
	e.sanitizeSourceQuotes(quotes, decisionObservedAt)
	observation.quotes(quotes, decisionObservedAt, e.entryFreshnessRequired())
	decisions := newCycleDecisionBuilder(quotes, now)
	observation.decisions = decisions
	effCfg.NoteReject = func(ticker, direction, reason string) {
		decisions.reject(ticker, direction, reason)
		e.noteReject(ticker, direction, reason)
	}
	dependencies := productionDecisionDependencies(effCfg)
	if dependencies.Proactive != nil {
		checks := make([]cyclePlanCheck, 0)
		decisions.planChecks = &checks
		dependencies.PlanCheck = func(check cyclePlanCheck) {
			checks = append(checks, check)
		}
	}
	dependencies.Candidate = func(q *Quote, direction, tag string, at time.Time) {
		decisions.candidate(q, direction, tag)
		candJournalWrite(q, direction, tag, at)
	}
	e.rememberPolicyContexts(quotes, now)
	entryInputs := e.entryDecisionInputs(quotes, now, decisionPolicy)
	var acts []Action
	var decisionTrace *decisionCycleAudit
	if e.decisionAudit == nil {
		acts = decideWithDependencies(effCfg, quotes, pos, spendable, total, e.br.Lot, lastTrade, now, avgp, scaled, hurdle, winPk, e.gateCtx, dependencies, decisionProvider)
	} else {
		acts, decisionTrace = e.decisionAudit.decide(decisionArguments{At: now, Config: effCfg, Quotes: quotes,
			Positions: pos, Average: avgp, LastTrade: lastTrade, Scaled: scaled, Peak: winPk, Gates: e.gateCtx,
			Free: spendable, Equity: total, Hurdle: hurdle}, e.br.Lot, dependencies, decisionProvider, cycleInputs)
	}
	if decisionPolicy != nil {
		e.mu.Lock()
		for i := range acts {
			if manualEntry(acts[i], pos[acts[i].Ticker]) {
				acts[i].PolicyID = decisionPolicy.Info().ID
				if observed, ok := e.policyContexts[acts[i].Ticker]; ok {
					acts[i].PolicyContextID = policyContextID(observed.Context)
				}
			}
		}
		e.mu.Unlock()
	}
	e.recordCycleEntryDecisions(acts, pos, entryInputs, quotes)
	decisions.strategyActions(acts, pos)
	observation.update(func(s *cycleObservation) { s.Decisions = len(acts) })
	e.gateMu.Unlock()
	defer decisionTrace.end()
	// Ребаланс-гистерезис: не подрезаем позицию, которую САМИ только что наращивали
	// (VSEH 01.10: докупка 1043 шт, через 40 секунд собственный ребаланс срезал
	// 455 — чистый churn на издержках; сетапу нужна пауза, чтобы проявиться).
	// Защитные выходы/стопы не трогаются — фильтр только «ребаланс»-действий.
	if e.cfg.RebalanceQuiet > 0 {
		acts = e.filterFreshRebalance(acts, now)
	}
	decisionTrace.stage("after_rebalance", acts)
	e.mu.Lock()
	e.scaled = scaled
	e.winPeak = winPk
	e.mu.Unlock()

	// Поток решений: снимок котировок/состояния/действий — сырьё для
	// детерминистического реплея и перебора конфигураций на истории.
	if e.stream != nil {
		e.recordCycle(quotes, acts, pos, spendable, total, hurdle, avgp, winPk, scaled, lastTrade, now)
	}

	priceCtx := ctx
	cancelPrices := func() {}
	if e.mandatoryCycleExitsDue(now) {
		priceCtx, cancelPrices = context.WithTimeout(ctx, mandatoryExitPriceReadBudget)
	}
	positionMarks := e.positionPriceObservations(priceCtx, quotes, pos)
	cancelPrices()

	// Внутридневной режим «максимального выхода до закрытия дня»: в зоне фиксации
	// прибыли сметаем рыночной ценой прибыльные позиции (убыточным даём шанс), а с
	// наступлением жёсткого реза закрываем все удерживаемые позиции, кроме разрешённых
	// держать через ночь и тех, что уже закрываются в этом цикле.
	// ExitOverdue дополнительно срабатывает и ВНЕ торговой сессии (после 22:45 либо
	// при рестарте после закрытия): невыкупленные вовремя внутридневные позиции —
	// гарантированно продаём, а не оставляем через ночь.
	if len(pos) != 0 && e.iday != nil {
		acts = e.eodExit(now, pos, positionMarks, acts)
	}

	// Time-stop (топ-500: выход по времени удержания): позиция, открытая дольше
	// cfg.TimeStop, принудительно закрывается рыночной ценой — независимо от сигнала
	// и не дожидаясь стопа. Срезает «зависшие» позиции без хода, не выпуская из капитала.
	// Включён только явным флагом --time-stop (по умолч. выключен — поведение не меняется).
	if e.cfg.TimeStop > 0 {
		acts = e.timeStopExit(now, pos, quotes, acts)
	}

	// Буфер заявок ИИ-прогноза (см. engine_aibuf.go): отложенные вход/выход по РЕКОМЕНДОВАННОМУ
	// ВРЕМЕНИ ПРОГНОЗА — цена не фиксируется. Пополняем буфер новыми рекомендациями (не чаще
	// bufRefresh=15 мин по тикеру), обновляем позиции и добавляем сигнальные ВЫХОДЫ, чьё время
	// выхода по прогнозу наступило. Вход предлагается через 13-ю стратегию набора (offerEntry
	// в провайдере aiProg на этапе fetchAllQuotes) и потому идёт через ВСЕ обычные гейты входа;
	// здесь, до «слоя наблюдения», добавляем лишь отложенные выходы — они тоже берутся под
	// наблюдение (obsKind exitLong/exitShort) и исполняются по живой цене после подтверждения.
	if e.forecastBuf != nil && e.ai != nil {
		e.forecastBuf.setHeld(pos)
		dn := now.In(risk.MSK)
		day := time.Date(dn.Year(), dn.Month(), dn.Day(), 0, 0, 0, 0, risk.MSK)
		prices := make(map[string]float64, len(quotes))
		for _, q := range quotes {
			if q.Error != "" || q.Price <= 0 {
				continue
			}
			prices[q.Ticker] = q.Price
			e.forecastBuf.refresh(e.ai, q.Ticker, day, now)
		}
		if ex := e.forecastBuf.exitActions(now, prices, avgp); len(ex) > 0 {
			acts = append(acts, ex...)
		}
		// Планы ИИ2 (python-ансамбль): путь реплеится на живую цену, по нему ищется
		// свинг-цепочка — второй источник буферных заявок (не чаще bufRefresh/тикер).
		if e.ai2Store != nil {
			for _, q := range quotes {
				if q.Error != "" || q.Price <= 0 {
					continue
				}
				e.forecastBuf.refreshAI2(e.ai2Store, q.Ticker, q.Price, now)
			}
		}
	}

	// Agent conditions add reduce-only market exits to the same durable pipeline.
	acts = e.agentProtectionActionsFromPrices(positionMarks, pos, acts)
	acts = e.positionPriceStopActions(positionMarks, pos, avgp, acts)

	// «Слой наблюдения» (trade execution layer): дискреционные рекомендации (новые
	// лонг/шорт, сигнальные выходы) не исполняем сразу, а берём под наблюдение и
	// исполняем после подтверждения (N циклов подряд + минимальное время). Защитные
	// действия (стоп/тейк/контроль прибыли/жёсткий рез) идут в обход — всегда мгновенно.
	var sandboxBars map[string]sandboxExecBar
	observedAt := now
	if sandboxConfirmation {
		observedAt = clock()
		sandboxBars = e.sandboxExecBars(observedAt, quotes, canEnter.Allow && policyErr == nil && ctx.Err() == nil, blocked, seenActive)
	}
	beforeConfirmation := acts
	acts = e.applyExecObservation(observedAt, pos, acts, sandboxBars, decisions)
	confirmationsEvaluated = true
	waitingEntries := e.observedSnapshot(observedAt)
	e.sampleCandidateBooks(decisionTrace, observedAt, sandboxBars, beforeConfirmation, waitingEntries, decisions.confirmedEntries)
	for _, waiting := range waitingEntries {
		symbol := decisions.symbol(waiting.Ticker)
		symbol.Awaiting = append(symbol.Awaiting, waiting)
	}
	acts = e.exitContinuationActions(acts, pos)

	// Сначала исполняем выходы, затем приоритет «голубых фишек». Без этого
	// приоритетная покупка могла обогнать неприоритетный стоп/тейк и временно
	// увеличить экспозицию вместо сокращения.
	sortActionsForExecution(acts, pos)
	decisionTrace.executionCandidates(e, now, acts)
	recordExecutionOutcome := func(index int, action Action, outcome string) {
		decisionTrace.action(index, action, outcome)
		decisions.execution(action, pos[action.Ticker], outcome, nil)
	}

	// Закрыт ли рынок сейчас — вне торговой сессии подавляем шумные построчные
	// «пропуск …: рынок закрыт» (они дублируются для каждой бумаги в каждом цикле).
	marketClosed := !cycleVenue.marketOpen(now)
	// entryFree — остаток свободных средств внутри этого цикла. Без последовательного
	// резервирования несколько заявок рассчитывались от одного и того же free и могли
	// вместе превысить доступный капитал.
	entryFree := spendable
	entryDeposit := total
	lastEntryReserve := 0.0
	// Котировки цикла по тикеру: перекрытия самонастройки (дневной лимит входов,
	// cooldown после убытка, ai-confirm) считаются по контексту тикера действия.
	qByT := make(map[string]*Quote, len(quotes))
	for i := range quotes {
		if q := &quotes[i]; q.Error == "" && q.Price > 0 {
			qByT[q.Ticker] = q
		}
	}

	// Новым входом считаем только открытие лонга при нулевой позиции или открытие
	// шорта. Покупка при held<0 — это покрытие шорта, а не новый лонг: раньше такой
	// выход ошибочно проходил через гейты и риск-размер новых входов и мог быть
	// заблокирован дневным circuit breaker.
	observation.stage("execution")
	for i := range acts {
		a := &acts[i]
		if !e.filterAgentOwned(*a) {
			recordExecutionOutcome(i, *a, "agent_owned_entry")
			continue
		}
		isLongEntry := isNewEntry(*a, pos[a.Ticker])
		// Выход количеством меньше одного лота исполнить нельзя: брокер отклонит
		// заявку («меньше одного лота»), а каждая попытка накручивала счётчик
		// ошибок заявок и включала паузу новых входов (FESH 05.10.2026: хвост
		// 9 шт при лоте 10 — 40 отказов стоп-лосса подряд после частичного филла).
		// Такой хвост не продаём вовсе: один раз в час подсказываем закрыть его
		// вручную; после докупки целого лота выход снова станет исполнимым.
		if !isLongEntry && e.exitBelowLot(*a, pos[a.Ticker]) {
			recordExecutionOutcome(i, *a, "exit_below_lot")
			continue
		}
		// Kill-switch выходов (ExitRejectHalt, аудит 22.10.2026): при стопе повторов
		// не перевыставляем одну и ту же отклонённую заявку каждый цикл (AVAN:
		// шторм 3171 заявок с кодом 30079). CRITICAL-лог сделан при включении стопа.
		if !isLongEntry && isExitAction(*a, pos) {
			if halted, _ := e.ExitHalted(a.Ticker); halted {
				debugf("[engine] пропуск %s %s: повторы выхода остановлены (kill-switch, до конца дня)", a.Ticker, arrow(a.IsBuy))
				recordExecutionOutcome(i, *a, "exit_retry_halted")
				continue
			}
		}
		if isLongEntry {
			// Блок рисков: не открываем новые позиции, если робот остановлен,
			// рынок закрыт или сегодня «чёрная» дата. Защитные продажи, стопы и
			// покрытие шортов не блокируются никогда.
			if !canEnter.Allow {
				// Вне торговой сессии причина — «рынок закрыт»: она дублируется для
				// каждой бумаги в каждом цикле десятками строк, поэтому такие логи
				// подавляем. Остановку робота и «чёрные даты» продолжаем показывать.
				if !marketClosed {
					log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), canEnter.Reason)
				}
				recordExecutionOutcome(i, *a, "risk_entry_denied")
				continue
			}
			// Пауза входов из-за подряд идущих ошибок размещения заявок брокером
			// («Max not hedged») — ПО ТИКЕРУ: ошибки одной бумаги не паузят входы
			// по остальным. Новые входы по проблемной бумаге не предлагаются, пока
			// её заявки не начнут проходить (успешная заявка снимает паузу).
			// Защитные выходы не трогаем.
			if e.cfg.MaxOrderErrors > 0 {
				if halted, why := e.ErrHalted(a.Ticker); halted {
					log.Printf("[engine] пропуск %s %s: пауза входов — %s", a.Ticker, arrow(a.IsBuy), why)
					recordExecutionOutcome(i, *a, "order_error_cooldown")
					continue
				}
			}
			// Кратковременный кулдаун после отказа «недостаточно средств/активов» (30034/30042):
			// переоценённую из-за запаздывающего cash покупку не перевыставляем каждый цикл
			// (иначе день превращается в спам отклонённых заявок — 29.09: 112/127 отказов).
			if t, ok := e.entryDeniedUntil(a.Ticker); ok && now.Before(t) {
				debugf("[engine] пропуск %s %s: недостаточно средств (кулдаун до %v)", a.Ticker, arrow(a.IsBuy), t.Round(time.Second))
				recordExecutionOutcome(i, *a, "insufficient_funds_cooldown")
				continue
			}
			// Подтверждённый «фантом» — движок числит позицию по тикеру, а брокер бумаг не
			// держит (см. reconcilePhantomForRejectedProtect): новые входы по такому тикеру
			// не открываем, пока расхождение не рассосётся. Иначе входили бы в бумагу, из
			// которой защитные продажи физически не выходят (30034) — TGKA/FLOT 28.09.
			if e.phantomBlocked(a.Ticker) {
				e.reconcilePhantomContext(ctx, a.Ticker)
				if e.phantomBlocked(a.Ticker) {
					log.Printf("[engine] пропуск %s %s: подтверждённое расхождение брокер/леджер (фантом) — входы по тикеру заблокированы до устранения",
						a.Ticker, arrow(a.IsBuy))
					recordExecutionOutcome(i, *a, "accounting_mismatch")
					continue
				}
			}
			// Дневной лимит НОВЫХ входов (--max-entries-day): сентябрь 2026 — 46 сделок
			// в день при PF 0.31; комиссии 20k₽/мес съедали 12% от оборота. Лимит режет
			// «шумовые» входы и издержки. Защитные выходы/стопы не трогаются. 0 — выкл.
			// Самонастройка может ужесточить лимит по ячейке контекста тикера действия.
			entryLimit := e.cfg.MaxEntriesDay
			if entryLimit > 0 {
				if th := e.tuneThresholds(qByT[a.Ticker], now); th.EntriesDaySub > 0 {
					entryLimit -= th.EntriesDaySub
					if entryLimit < 1 {
						entryLimit = 1
					}
				}
			}
			if e.entryQuotaExhaustedLimit(now, entryLimit) {
				if !marketClosed {
					log.Printf("[engine] пропуск %s %s: дневной лимит новых входов исчерпан (%d/%d)",
						a.Ticker, arrow(a.IsBuy), e.entryCountSnapshot(), entryLimit)
				}
				recordExecutionOutcome(i, *a, "daily_entry_limit")
				continue
			}
			// Дневной circuit breaker по убыточным выходам (--max-daily-losers,
			// кейс 28.09: ~50 входов в падающее дно, −75k ₽ за день): при пороге
			// убыточных закрытий новых входов до конца дня нет. 0 — выключено.
			if e.dayLosersExceeded(now) {
				if !marketClosed {
					log.Printf("[engine] пропуск %s %s: дневной circuit breaker по убыточным выходам (%d) — новые входы до конца дня",
						a.Ticker, arrow(a.IsBuy), e.cfg.MaxDailyLosers)
				}
				recordExecutionOutcome(i, *a, "daily_loss_breaker")
				continue
			}
			if reason := e.pilotQuotaRestriction(*a, now); reason != "" {
				log.Printf("[engine] пропуск %s: %s", a.Ticker, reason)
				recordExecutionOutcome(i, *a, reason)
				continue
			}
			// Внутридневной режим: новые входы разрешены только в торговые часы и
			// вне зоны запрета перед закрытием.
			if w := e.sessionDecision(a.Ticker, now); !w.EntryAllowed {
				log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), w.Reason)
				decisionTrace.sessionRefused(i, *a, w)
				decisions.execution(*a, pos[a.Ticker], "session_entry_denied", nil)
				continue
			}
			// Пауза после недавнего убыточного закрытия (стоп-лосс): не входим повторно
			// в только что «слитую» бумагу (защита от «покупки падающего ножа»).
			// Самонастройка может удлинить паузу множителем ячейки контекста.
			cooldown := e.cfg.AfterLossCooldown
			if cooldown > 0 {
				if th := e.tuneThresholds(qByT[a.Ticker], now); th.CooldownMult > 1 {
					cooldown = policyCooldownDuration(cooldown, th.CooldownMult)
				}
			}
			if lost, ago := e.lostRecentlyFor(a.Ticker, now, cooldown); lost {
				// Re-entry: свежий прибыльный выход новее убыточного, цена вернулась
				// выше цены выхода — ход продолжился, кулдаун после убытка не мешает
				// повторному входу (метки прибыльных выходов младше стопа не байпасят).
				if a.IsBuy && !a.Short && e.reentryActive(a.Ticker, a.Price, now) {
					e.mu.Lock()
					m := e.reentry[a.Ticker]
					ll, has := e.lastLoss[a.Ticker]
					e.mu.Unlock()
					if !has || m.at.After(ll) {
						log.Printf("[engine] [re-entry] %s: цена %.2f вернулась выше прибыльного выхода %.2f — кулдаун после убытка обходится", a.Ticker, a.Price, m.price)
					} else {
						log.Printf("[engine] пропуск %s %s: недавний стоп-лосс (%v назад) — повторный вход запрещён на %v",
							a.Ticker, arrow(a.IsBuy), ago.Round(time.Second), cooldown)
						recordExecutionOutcome(i, *a, "after_loss_cooldown")
						continue
					}
				} else {
					log.Printf("[engine] пропуск %s %s: недавний стоп-лосс (%v назад) — повторный вход запрещён на %v",
						a.Ticker, arrow(a.IsBuy), ago.Round(time.Second), cooldown)
					recordExecutionOutcome(i, *a, "after_loss_cooldown")
					continue
				}
			}
			// Цена не восстановилась после убыточного выхода (--loss-recover-pct): повторный
			// вход в тикер разрешаем только когда цена вернулась выше (для лонга) / ниже
			// (для шорта) уровня прежнего убыточного входа. Таймер-кулдаун мог уже истечь,
			// но бумага так и не отскочила — это всё та же «ловля падающего ножа» (SBER 28.09:
			// повторный вход 273.08 при прежнем убыточном входе 276.01, цена не вернулась).
			if e.cfg.AfterLossCooldown > 0 && e.cfg.LossRecoverPct >= 0 {
				if lv := e.lastLossPriceFor(a.Ticker); lv > 0 {
					var ok bool
					if a.Short {
						ok = a.Price <= lv*(1+e.cfg.LossRecoverPct)
					} else {
						ok = a.Price > lv*(1+e.cfg.LossRecoverPct)
					}
					if !ok {
						log.Printf("[engine] пропуск %s %s: цена %.2f не вернулась к уровню убыточного входа %.2f — повторная ловля ножа",
							a.Ticker, arrow(a.IsBuy), a.Price, lv)
						recordExecutionOutcome(i, *a, "loss_recovery_level")
						continue
					}
				}
			}
			// Стабильность ИИ-модуля (--ai-confirm): вход по ИИ-модулю допускаем только когда
			// его направленный сигнал держится N циклов подряд. Одиночный «мигающий» BUY/SELL
			// (100%BUY↔100%SELL за минуты, SBER 28.09) не ведём в позицию — ждём подтверждения.
			// Самонастройка может удлинить требуемую серию (AIConfirmAdd ячейки).
			if effCfg.MinAIConfirm > 0 && (a.AIDriven || a.Strategy == strategy.AIStrategyName) {
				confirmN := effCfg.MinAIConfirm
				if th := e.tuneThresholds(qByT[a.Ticker], now); th.AIConfirmAdd > 0 {
					confirmN += th.AIConfirmAdd
				}
				wantDir := 1
				if a.Short {
					wantDir = -1
				}
				st := e.aiSignal(a.Ticker)
				if st.dir != wantDir || st.n < confirmN {
					log.Printf("[engine] пропуск %s %s: ИИ-сигнал нестабилен (серия %d из %d) — ждём подтверждения ИИ-модуля",
						a.Ticker, arrow(a.IsBuy), st.n, confirmN)
					recordExecutionOutcome(i, *a, "ai_confirmation_pending")
					continue
				}
			}

			var sizing adaptiveSizingResult
			var sizingIssue string
			if isLongEntry {
				*a, sizing, sizingIssue = applyRiskToBuyObserved(e, *a, quotes, entryFree, entryDeposit, decisionTrace != nil)
			} else {
				// Existing short compatibility only; no new short permission.
				*a, sizing, sizingIssue = applyRiskToShortObserved(e, *a, quotes, entryFree, entryDeposit, decisionTrace != nil)
			}
			decisionTrace.adaptiveSizing(i, *a, sizing.read)
			if a.Shares <= 0 {
				if sizingIssue == "" {
					sizingIssue = "risk_size_zero"
				}
				decisionTrace.action(i, *a, sizingIssue)
				decisions.execution(*a, pos[a.Ticker], sizingIssue, sizing.limit)
				continue
			}
			// Лифтим цену до резерва: live ask может быть выше расчетного BuyLimit.
			// Иначе резерв был по старой цене, а реальная заявка могла превысить его.
			*a = e.livePriceLiftContext(ctx, *a)
			// Монте-Карло при входе: после окончательной оценки цены:
			// P(стоп раньше тейка) выше порога — заявка не ставится; иначе масштаб
			// размера. MCSim=0 (дефолт) — гейт молчит. После Filter, до исполнения.
			var mcReport *proactive.MCGate
			if e.cfg.Proactive != nil && a.ProactMul > 0 && e.cfg.ProactiveCfg != nil && e.cfg.ProactiveCfg.MCSim != 0 {
				br := a.ProactExit.Branch()
				stopDist := a.StopDist
				if stopDist <= 0 && e.cfg.MinStopPct > 0 {
					stopDist = e.cfg.MinStopPct
				}
				observation := proactive.MCObservation{Ticker: a.Ticker, AsOf: now, IntervalMinutes: interval}
				if market := qByT[a.Ticker].EntryMarket; market != nil {
					observation.ObservedAt = market.ObservedAt
				}
				report := proactiveMCReport(e.cfg.ProactiveCfg, candlesBy[a.Ticker], a.Price, br, stopDist, isLongEntry, 0, observation)
				if report.Result.Available {
					e.cfg.Proactive.NoteMC(report.PStop, report.Status == "NO_TRADE")
				}
				if err := e.recordProactiveMC(report); err != nil {
					e.HoldNewEntries("MC audit unavailable: " + err.Error())
					recordExecutionOutcome(i, *a, "monte_carlo_audit_unavailable")
					continue
				}
				if report.Status == "NO_TRADE" {
					e.cfg.Proactive.NoteMCRefusal(a.Ticker, now, report.Reason)
					log.Printf("[план-дня] %s: MC NO_TRADE: %s (данные %s, приращений %d)", a.Ticker, report.Reason, report.Input.DataID, len(report.Input.Increments))
					recordExecutionOutcome(i, *a, "monte_carlo_gate:"+report.Reason)
					continue
				}
				mcReport = &report
				sc := report.Scale

				if sc < 1 {
					debugf("[план-дня] %s: MC-масштаб размера ×%.0f%% (P(стоп)=%.2f)", a.Ticker, sc*100, report.PStop)
					a.ProactMul *= sc
					lot := e.br.Lot(a.Ticker)
					if lot <= 0 {
						recordExecutionOutcome(i, *a, "monte_carlo_lot_unavailable")
						continue
					}
					a.Shares = (int(float64(a.Shares)*sc) / lot) * lot
				}
			}
			adaptiveLimit := capEntryToRisk(e, a, entryDeposit, sizing.scale)
			if a.Shares <= 0 {
				outcome := "risk_cap_zero"
				if adaptiveLimit != nil {
					outcome = "adaptive_cap_below_minimum"
				}
				decisionTrace.action(i, *a, outcome)
				decisions.execution(*a, pos[a.Ticker], outcome, adaptiveLimit)
				continue
			}
			reserve := entryCashReserve(e, a, entryFree)
			if reserve <= 0 {
				recordExecutionOutcome(i, *a, "cash_reserve_zero")
				continue
			}
			if mcReport != nil {
				id, err := e.bindProactiveMC(*a, *mcReport, time.Now())
				if err != nil {
					recordExecutionOutcome(i, *a, "monte_carlo_binding_unavailable")
					log.Printf("[план-дня] %s: MC binding unavailable: %v", a.Ticker, err)
					continue
				}
				a.ProactMCID = id
			}
			entryFree -= reserve
			lastEntryReserve = reserve
		} else {
			lastEntryReserve = 0
		}
		debugf("решение по %s: %s %d шт по %.2f (%s)", a.Ticker, arrow(a.IsBuy), a.Shares, a.Price, a.Reason)
		// Открытие лонга по BUY-рекомендации ИИ: запоминаем источник и уровень тейка ИИ,
		// чтобы trailStops ставил такому лонгу цель по правилам ИИ, а не по 2×стоп.
		// Каждое новое открытие лонга перезаписывает признак (a.AIDriven=false сбросит
		// устаревшее значение от прежней позиции того же тикера).
		if a.IsBuy && isLongEntry {
			e.mu.Lock()
			e.aiDriven[a.Ticker] = a.AIDriven
			e.aiTarget[a.Ticker] = a.AITarget
			e.seedAIEntryStop(*a) // под e.mu: пишет в e.stops
			e.mu.Unlock()
		}
		// Метка реверс-входа для forward-метрик сигналов (и лонг, и шорт): applyFill
		// (recordEntrySignal) читает её под тем же мьютексом. Пишем ТОЛЬКО на новых
		// входах — защитные выходы метку не сбрасывают (иначе заявка входа, зависшая
		// до следующего цикла, потеряла бы признак реверса).
		if isLongEntry {
			e.mu.Lock()
			e.prevRev[a.Ticker] = a.Rev
			e.mu.Unlock()
		}
		if e.isManual() && !automaticRiskReduction(*a, pos[a.Ticker]) {
			decisionTrace.action(i, *a, "manual_proposal")
			proposalErr := e.proposeContext(decisionTrace.context(ctx, i), *a)
			observation.proposal(proposalErr)
			if err := proposalErr; err != nil {
				decisionTrace.actionFailure(i, *a, "proposal_unavailable", err)
				decisions.executionFailure(*a, pos[a.Ticker], err, "proposal_unavailable")
				log.Printf("[engine] предложение %s не опубликовано: %v", a.Ticker, err)
				continue
			}
			decisions.execution(*a, pos[a.Ticker], "proposal_published", nil)
		} else {
			// Urgent exits reconcile all conflicting limits and late fills inside
			// place's serialized submission boundary; no separate EOD cancellation.
			if !a.EODExit {
				skip, note := e.dedupeWorkingContext(ctx, a, pos[a.Ticker])
				if skip {
					entryFree += lastEntryReserve
					log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), note)
					recordExecutionOutcome(i, *a, "working_order_deduplicated")
					continue
				}
				if note != "" {
					log.Printf("[engine] %s", note)
				}
			}
			// Глобальный лимит частоты покупок в АВТОТОРГОВЛЕ: не более одной заявки
			// на покупку в секунду. Ручные сделки (по кнопкам в веб-интерфейсе) лимит
			// не касается.
			if isLongEntry && a.IsBuy && !e.buyAllowed() {
				entryFree += lastEntryReserve
				log.Printf("[engine] пропуск покупки %s: задержка между заявками ещё не истекла (%v)", a.Ticker, minBuyInterval)
				recordExecutionOutcome(i, *a, "order_rate_limit")
				continue
			}
			observation.update(func(s *cycleObservation) { s.PlacementAttempts++ })
			placeErr := decisionTrace.place(ctx, e, i, *a)
			observation.placement(placeErr)
			if err := placeErr; err != nil { // создаём заявку на счёте через API
				if errIsInsufficientFunds(err) {
					// Кратковременный кулдаун тикера: не перевыставлять эту же покупку в
					// каждом следующем цикле (см. entryDeniedUntil/denyEntry).
					e.denyEntry(a.Ticker)
					// Достигнут потолок свободных средств: резерв отклонённой заявки НЕ
					// возвращаем в entryFree и дальнейшие новые входы цикла отсекаем
					// (entryCashReserve с free=0 вернёт 0). Иначе каждая следующая покупка
					// цикла уходила бы на тот же переоценённый из-за запаздывающего cash
					// бюджет и тоже отклонялась бы кодом 30034 («покупаем слишком много,
					// плодя новые заявки вместо остановки»). Выходы/защиты цикл не трогает.
					log.Printf("[engine] %v — новые входы в этом цикле остановлены (недостаточно средств)", err)
					entryFree = 0
					recordExecutionOutcome(i, *a, "insufficient_funds_after_placement")
					continue
				}
				decisions.executionFailure(*a, pos[a.Ticker], err, "placement_refused")
				entryFree += lastEntryReserve
				log.Printf("[engine] %v", err)
				continue
			}
			decisions.execution(*a, pos[a.Ticker], "placement_finished", nil)
			if isLongEntry {
				// Заявка нового входа успешно размещена. tuneIdleEntry — счётчик
				// входов дня для контура ослабления простоя (IdleRelax): безусловно,
				// иначе при MaxEntriesDay=0 контур считал бы день «простойным».
				// Общая квота входов уже учтена внутри placeSerial.
				e.mu.Lock()
				e.tuneIdleEntry++
				e.mu.Unlock()
			}
		}
	}
	// Защитные лимитные продажи после покупок: выставляем по открытым длинным позициям,
	// снимаем по закрытым. Выполняется в конце каждого цикла — сразу после исполнения
	// заявок на покупку (см. engine_protect.go).
	observation.stage("checkpoint")
	e.ensureProtectsContext(ctx)
	// Подчищаем конечные заявки старше часа: блок «Заявки» не тонет в отменах/ошибках.
	e.pruneOrders(now)
	e.tuneIdleObserve(now) // агрегат завершённого дня → контур ослабления простоя
	e.saveState()          // персистентность: состояние движка после цикла/обработки заявок
	if e.forecastBuf != nil {
		e.forecastBuf.save() // буферные заявки ИИ-прогноза переживают рестарт
	}
	// Снимок для консольного сайдбара (OpenCode-TUI): капитал, позиции с живыми ценами,
	// широта рынка, состояние gardов. Читается рендером TUI из другой горутины.
	e.mu.Lock()
	// errStreak — САМАЯ ДЛИННАЯ серия ошибок заявок среди бумаг (для TUI).
	errStreak := 0
	for _, s := range e.errStreakBy {
		if s > errStreak {
			errStreak = s
		}
	}
	phantoms := len(e.phantom)
	sanity := len(e.sanityFails)
	entriesToday := e.entryCount
	e.mu.Unlock()
	con := ConStats{At: now, Free: free, Total: total, CycleDur: time.Since(cycleStart),
		LastCycle: time.Now(), Entries: entriesToday, MaxEnries: e.cfg.MaxEntriesDay,
		ErrStreak: errStreak, Phantoms: phantoms, SanityBlocks: sanity}
	e.mu.Lock()
	for t, lp := range e.ledger {
		if lp.qty == 0 {
			continue
		}
		con.PosTick = append(con.PosTick, t)
		con.PosQty = append(con.PosQty, lp.qty)
		con.PosAvg = append(con.PosAvg, lp.avg)
		positionPrice := priceBy[t]
		if mark, ok := positionMarks[t]; ok {
			positionPrice = mark.Price
		}
		con.PosPx = append(con.PosPx, positionPrice)
	}
	e.mu.Unlock()
	// Широта рынка: доля бумаг рабочего списка выше своего тренда (TrendOK из baseQuote).
	tok, tval := 0, 0
	for i := range quotes {
		if quotes[i].Price > 0 {
			tval++
			if quotes[i].TrendOK {
				tok++
			}
		}
	}
	if tval > 0 {
		con.TrendShare = float64(tok) / float64(tval)
	}
	e.setConsoleStats(func(s *ConStats) {
		day := now.In(risk.MSK).Format("2006-01-02")
		if s.Day != day {
			s.Day = day
			s.DayPnL, s.DayTrades, s.DayWins = 0, 0, 0
		}
		s.At = con.At
		s.Free = con.Free
		s.Total = con.Total
		s.PosTick = con.PosTick
		s.PosQty = con.PosQty
		s.PosAvg = con.PosAvg
		s.PosPx = con.PosPx
		s.Entries = con.Entries
		s.MaxEnries = con.MaxEnries
		s.ErrStreak = con.ErrStreak
		s.SanityBlocks = con.SanityBlocks
		s.Phantoms = con.Phantoms
		s.CycleDur = con.CycleDur
		s.LastCycle = con.LastCycle
		s.TrendShare = con.TrendShare
	})
	if ctx.Err() == nil {
		observation.finish("completed", "finished")
		if closedSandboxCandles && e.onSandboxCycleQuotes != nil {
			e.onSandboxCycleQuotes(quotes)
		}
		if len(waitingEntries)+len(decisions.confirmedEntries) == 0 && len(sandboxBars) != 0 {
			decisionTrace.end()
			e.sampleRejectedBook(decisionTrace, time.Now(), sandboxBars)
		}
	}
}

// tuneIdleObserve — кормит контур ослабления простоя (IdleRelax, tune/relax.go)
// итогами ЗАВЕРШЁННОГО торгового дня: успешные новые входы (tuneIdleEntry) и
// пороговые отклонения из журнала кандидатов (tuneRejCounter). Вызывается раз
// в цикл; агрегат завершённого дня отдаётся провайдеру один раз — на первом
// цикле после смены МСК-дня (ночью циклы пропускуются — агрегат уйдёт утром
// с открытием сессии, ObserveIdle дедуплицирует по дню сам).
func (e *Engine) tuneIdleObserve(now time.Time) {
	if e.tuneP == nil {
		return
	}
	lp, ok := e.tuneP.(*tune.LiveProvider)
	if !ok {
		return // сторонний провайдер (тесты) — контур простоя не трогаем
	}
	d := now.In(risk.MSK).Format("2006-01-02")
	if d == e.tuneIdleDay {
		return // день ещё идёт
	}
	if e.tuneIdleDay != "" {
		// Отдаём агрегат ЗАВЕРШЁННОГО дня. Отклонения берём из пакетного
		// счётчика, только если он ещё держит тот же день (новый decide мог
		// уже сбросить его на сегодняшний день — тогда считаем 0).
		day, rej := tuneRejSnapshot()
		if day != e.tuneIdleDay {
			rej = 0
		}
		if note := lp.ObserveIdle(now, e.tuneIdleEntry, rej); note != "" {
			log.Printf("[auto-tune] простой: %s", note)
		}
	}
	e.tuneIdleDay = d
	e.tuneIdleEntry = 0
}

// entryQuotaExhausted — исчерпан ли дневной лимит НОВЫХ входов (--max-entries-day).
// Счётчик (принятые заявки входа, engine_orders.go::placeSerial) ведётся на
// торговый день по МСК и сбрасывается на смене даты; выключен при MaxEntriesDay=0.
func (e *Engine) entryQuotaExhausted(now time.Time) bool {
	return e.entryQuotaExhaustedLimit(now, e.cfg.MaxEntriesDay)
}

// entryQuotaExhaustedLimit — то же с перекрытым лимитом самонастройки
// (EntriesDaySub ячейки контекста тикера действия; лимит клампится к ≥1).
func (e *Engine) entryQuotaExhaustedLimit(now time.Time, limit int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.advanceEntryDayLocked(now)
	if e.cfg.MaxEntriesDay <= 0 {
		return false
	}
	if limit < 1 {
		limit = 1
	}
	return e.entryHistoryUnknownLocked(now) || e.entryCount >= limit
}

const (
	dailyLossClockBeforeHistory = "DAILY_LOSS_CLOCK_BEFORE_HISTORY"
	dailyLosingTradesLimit      = "DAILY_LOSING_TRADES_LIMIT"
)

func (e *Engine) dayLosersExceeded(now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dailyLossRestrictionLocked(now) != ""
}

// Read-only for both the order gate and the dashboard. Only a recorded loss
// on a later date moves the counter; a clock rollback cannot erase history.
func (e *Engine) dailyLossRestrictionLocked(now time.Time) string {
	if e.cfg.MaxDailyLosers <= 0 {
		return ""
	}
	day := now.In(risk.MSK).Format(time.DateOnly)
	if e.dayLosersDay > day {
		return dailyLossClockBeforeHistory
	}
	if e.dayLosersDay == day && e.dayLosers >= e.cfg.MaxDailyLosers {
		return dailyLosingTradesLimit
	}
	return ""
}

// tuneThresholds — активные добавки самонастройки по контексту тикера
// (час МСК|режим|ликв|волат); nil-провайдер/котировка — нулевые добавки.
func (e *Engine) tuneThresholds(q *Quote, now time.Time) tune.Thresholds {
	if e.tuneP == nil || q == nil {
		return tune.Thresholds{}
	}
	return e.tuneP.Active(tune.EntryCtx{
		Hour:     now.In(risk.MSK).Hour(),
		Regime:   q.Regime,
		Turnover: q.TurnoverPM,
		Vol:      q.Volatility,
		Ticker:   q.Ticker,
	})
}

// trailStops обновляет скользящий стоп-лосс по удерживаемым позициям: стоп берётся
// из текущей волатильности (не теснее MinStopPct) и никогда не опускается ниже
// прежнего значения — движется только вверх за ценой. Так прибыль «защёлкивается»,
// а ложные стопы на малой 1-минутной волатильности отсекаются нижней границей.

// seedAIEntryStop сеет собственный стоп ИИ-модуля как первичный якорь трейлинга
// для ИИ-входа (--ai-entry-stop). Гейт глубины: стоп обязан быть НЕ мельче
// min-stop-pct от входа — более мелкий ИИ-стоп (IRKT 01.10: −0.25% при минимуме
// 1%) игнорируется, чтобы не выбивать позицию микрошагом цены. Поверх живого
// стопа не пишем. Вызывается из Cycle под e.mu.
func (e *Engine) seedAIEntryStop(a Action) {
	if !e.cfg.AIEntryStop || !a.AIDriven || a.AIStop <= 0 || a.AIStop >= a.Price {
		return
	}
	if e.stops[a.Ticker] != 0 {
		return
	}
	if minPct := e.cfg.MinStopPct; minPct > 0 && a.AIStop > a.Price*(1-minPct) {
		return
	}
	e.stops[a.Ticker] = a.AIStop
}

func (e *Engine) trailStops(quotes []Quote, pos map[string]int, avgp map[string]float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range quotes {
		q := &quotes[i]
		if sourceQuotePriceIssue(*q, time.Now(), e.entryFreshnessRequired()) != "" || q.StopInputsIssue != "" || math.IsNaN(q.Volatility) || math.IsInf(q.Volatility, 0) || q.Volatility < 0 {
			continue
		}
		held := pos[q.Ticker]
		if held == 0 {
			// Транзиентный «0-счёт» брокера (краткий сбой чтения позиций) не должен затирать
			// накопленный ратчет и скользящий уровень стопа: удаляем стоп ТОЛЬКО когда и леджер
			// не считает позицию открытой. Иначе на пологом снижении стоп пересчитывался бы
			// заново чуть ниже текущей цены и «догонял» падение, не фиксируя жёсткий уровень
			// (инцидент SMLT 29.09: стоп 245.59 → 244.41 → … → 242 без срабатывания, убыток −3.7%).
			if lp := e.ledger[q.Ticker]; lp != nil && lp.qty != 0 {
				held = lp.qty // позиция по леджеру открыта — 0 брокера транзиторен, стоп сохраняем
			} else {
				delete(e.stops, q.Ticker)
				delete(e.shortStops, q.Ticker)
				delete(e.entryStops, q.Ticker)
				continue
			}
		}
		floor := e.cfg.MinStopPct
		if floor <= 0 {
			floor = 0.008 // запас по умолчанию, если не задан
		}
		stopPct := 2 * (q.Volatility / 100) // 2× волатильности (как в baseQuote)
		if stopPct < floor {
			stopPct = floor
		}
		// Первая дистанция стопа фиксируется на время жизни позиции. Иначе при
		// trailing цель/стоп пересчитывались бы от текущей цены и цель «убегала»
		// от уже прибыльной позиции. После рестарта значение восстанавливается.
		// При смене знака позиции нельзя наследовать ни уровень старого стопа,
		// ни дистанцию от другой стороны: разворот должен начать новую жизнь сделки.
		_, hasLongStop := e.stops[q.Ticker]
		_, hasShortStop := e.shortStops[q.Ticker]
		if (held < 0 && hasLongStop) || (held > 0 && hasShortStop) {
			delete(e.stops, q.Ticker)
			delete(e.shortStops, q.Ticker)
			delete(e.entryStops, q.Ticker)
		}
		entryPct, ok := e.entryStops[q.Ticker]
		if !ok || entryPct <= 0 {
			entryPct = stopPct
			e.entryStops[q.Ticker] = entryPct
		}
		if held < 0 {
			if !e.cfg.Trailing {
				// Фиксированный стоп шорта считаем от текущей средней цены открытия
				// и зафиксированной дистанции входа. Это особенно важно после усреднения:
				// старая абсолютная цена стопа больше не соответствует новому риску.
				base := avgp[q.Ticker]
				if base <= 0 {
					base = q.Price
				}
				cand := base * (1 + entryPct)
				e.shortStops[q.Ticker] = cand
				q.ShortStop = cand
				if avg := avgp[q.Ticker]; avg > 0 {
					takePct := 2 * entryPct
					if takePct < 0.02 {
						takePct = 0.02
					}
					q.ShortCover = avg * (1 - takePct)
				}
				continue
			}
			// Шорт: стоп при росте цены наверх, ратчет движется ВНИЗ за ценой падения.
			cand := q.Price * (1 + stopPct)
			// Зеркало лонга: жёсткая верхняя граница стопа шорта — от средней цены входа,
			// чтобы затяжной рост не «утаскивал» стоп вверх бесконечно без фиксации.
			if base := avgp[q.Ticker]; base > 0 {
				if fp := base * (1 + entryPct); cand > fp {
					cand = fp
				}
			} else if fp := q.Price * (1 + entryPct); cand > fp {
				cand = fp
			}
			if prev, ok := e.shortStops[q.Ticker]; ok && prev < cand {
				cand = prev
			}
			e.shortStops[q.Ticker] = cand
			q.ShortStop = cand
			if avg := avgp[q.Ticker]; avg > 0 {
				takePct := 2 * entryPct
				if takePct < 0.02 {
					takePct = 0.02
				}
				q.ShortCover = avg * (1 - takePct)
			}
			continue
		}
		if !e.cfg.Trailing {
			// Фиксированный стоп лонга строится от текущей средней цены открытия и
			// зафиксированной дистанции входа. Без этого усреднение могло оставить
			// стоп от старой базы, а dynamic StopLoss — позволять глубокий убыток.
			base := avgp[q.Ticker]
			if base <= 0 {
				base = q.Price
			}
			cand := base * (1 - entryPct)
			// A sizing declaration belongs to the executed position. A fixed stop
			// may not undo that bound or a protection already tightened above it.
			if lp := e.ledger[q.Ticker]; lp != nil && lp.sizingStop > 0 {
				cand = math.Max(cand, math.Max(lp.sizingStop, e.stops[q.Ticker]))
			}
			e.stops[q.Ticker] = cand
			q.StopLoss = cand
			// Покупка по рекомендации ИИ: цель (тейк-профит) ставим по правилам ИИ,
			// а не по волатильности. Стоп оставляем прежним.
			if held > 0 && e.aiDriven[q.Ticker] && e.aiTarget[q.Ticker] > 0 {
				q.TakeProfit = roundPrice(e.aiTarget[q.Ticker])
			} else if e.cfg.TakeAnchor {
				// Свинг-профиль (фаза 8.4): фиксированная цель ОТ СРЕДНЕЙ ВХОДА, как стоп.
				// Иначе в non-trailing ветке TakeProfit остаётся из baseQuote от ТЕКУЩЕЙ
				// цены (плавает и на многодневной удержании не срабатывает — «всегда выше
				// рынка»). takePct = 2× ширины стопа (цель 2R при R = стоп).
				if avg := avgp[q.Ticker]; avg > 0 {
					q.TakeProfit = avg * (1 + 2*entryPct)
				}
			}
			continue
		}
		cand := q.Price * (1 - stopPct)
		if lp := e.ledger[q.Ticker]; lp != nil && lp.sizingStop > 0 {
			cand = math.Max(cand, lp.sizingStop)
		}
		// Жёсткая нижняя граница — от средней цены ВХОДА (а не от текущей цены): на пологом
		// затяжном снижении стоп не должен «уезжать» вниз вместе с ценой, теряя зафиксированный
		// уровень (SMLT 29.09: стоп «догонял» падение и не сработал, пока цена не ушла до −3.7%).
		// Якорь к входу даёт гарантированный стоп entry×(1−entryPct) независимо от темпа снижения.
		if base := avgp[q.Ticker]; base > 0 {
			if fp := base * (1 - entryPct); cand < fp {
				cand = fp
			}
		} else if fp := q.Price * (1 - entryPct); cand < fp {
			cand = fp
		}
		// Ратчет: стоп не опускаем, даже если волатильность/цена снизились.
		if prev, ok := e.stops[q.Ticker]; ok && prev > cand {
			cand = prev
		}
		if debugEnabled && e.stops[q.Ticker] != cand {
			debugf("[стоп] %s: скользящий стоп = %.2f (2×волатильности %.2f%%) — движемся за ценой и защёлкиваем прибыль", q.Ticker, cand, q.Volatility)
		}
		e.stops[q.Ticker] = cand
		q.StopLoss = cand
		if avg := avgp[q.Ticker]; avg > 0 {
			takePct := 2 * entryPct
			if takePct < 0.02 {
				takePct = 0.02
			}
			// Покупка по рекомендации ИИ: цель ставим по правилам ИИ (уровень
			// MinProfitPct), а не по волатильности; стоп остаётся прежним.
			if held > 0 && e.aiDriven[q.Ticker] && e.aiTarget[q.Ticker] > 0 {
				q.TakeProfit = roundPrice(e.aiTarget[q.Ticker])
			} else {
				q.TakeProfit = avg * (1 + takePct)
			}
		}
	}
}

// eodExit дополняет список действий выходом к закрытию дня. В зоне фиксации прибыли
// (ProfitExitBefore) сметает рыночной ценой внутридневные позиции, прибыльные после
// издержек: убыточным даёт шанс до жёсткого реза. При наступлении жёсткого реза
// (ExitZone, последние ExitBefore минут) закрывает ВСЕ удерживаемые позиции, кроме
// разрешённых держать через ночь и тех, что уже закрываются в этом цикле.

func (e *Engine) eodExit(now time.Time, pos map[string]int, marks map[string]positionPriceObservation, acts []Action) []Action {
	if e.iday == nil || (e.sessionSchedule == nil && !e.iday.ProfitExitZone(now) && !e.iday.ExitOverdue(now)) {
		return acts
	}
	// Считаем не только факт «тикер уже закрывается», но и фактически
	// запланированный объем. Частичный выход (например первый каскадный тейк)
	// не должен отменять жесткий EOD-рез остатка, иначе позиция уйдет через ночь.
	// Закрывающим считаем только НАДЁЖНОЕ действие: дедупликация (dedupeWorking)
	// глотает выход, если по тикеру уже висит рабочая продажа, «покрывающая» всю
	// позицию и не стале-выше рынка. Раньше рез доверял стоп-лоссу из acts, который
	// потом проглатывался висящей лимиткой выше рынка (LENT 01.10: стоп-выход каждый
	// цикл съедала защитная заявка +1.8% без признака Protect, а жёсткий рез считал
	// позицию уже закрывающейся — позиция ушла в ночь с −3.7%).
	closingShares := map[string]int{}
	for _, a := range acts {
		qty := pos[a.Ticker]
		if (qty > 0 && !a.IsBuy) || (qty < 0 && a.IsBuy) {
			limit := qty
			if limit < 0 {
				limit = -limit
			}
			shares := a.Shares
			if shares > limit {
				shares = limit
			}
			if shares > 0 && !e.closingSwallowedByWorking(a, limit) {
				closingShares[a.Ticker] += shares
			}
		}
	}
	// Сохраняем запас к средней цене входа для фиксации прибыли.
	hurdle := 1 + 2*(e.cost.CommissionPct+e.cost.SpreadPct+e.cost.SlippagePct)
	if hurdle < 1.001 {
		hurdle = 1.001
	}
	for t, qty := range pos {
		absQty := qty
		if absQty < 0 {
			absQty = -absQty
		}
		if qty == 0 || closingShares[t] >= absQty || e.iday.HoldOvernight(t) {
			continue
		}
		window := e.sessionDecision(t, now)
		if !window.HardExit && !window.ProfitExit {
			continue
		}
		// Диагностика рассогласования брокер/леджер: жёсткий рез идёт по брокерской стороне
		// (pos), но если леджер движка считает позицию по этому тикеру противоположной или
		// пустой — это признак «фантомной» позиции (напр. остаточный шорт SBER 24.09, который
		// движок за день не открывал, но брокер считал открытым и пришлось закрывать на резе).
		e.mu.Lock()
		edQty := 0
		var avg, bookedNet float64
		if lp := e.ledger[t]; lp != nil {
			edQty = lp.qty
			avg, bookedNet = lp.avg, lp.realized-lp.commission
		}
		e.mu.Unlock()
		if (qty > 0 && edQty <= 0) || (qty < 0 && edQty >= 0) {
			debugf("[интрадей] %s: брокерская позиция %d противоречит леджеру движка (%d) — жёсткий рез по стороне брокера (возможна фантомная/унаследованная позиция)", t, qty, edQty)
		}
		remaining := absQty - closingShares[t]
		if window.HardExit {
			if qty < 0 {
				debugf("[интрадей] %s: жёсткий рез до закрытия дня — покрываю шорт %d шт", t, remaining)
				// Шорт закрывается до конца дня без исключений: покрываем заёмные бумаги.
				acts = append(acts, Action{Ticker: t, IsBuy: true, Cover: true, Short: qty < 0,
					Shares: remaining, Price: 0, EODExit: true, Reason: "выход до закрытия дня (жёсткий рез, шорт)"})
			} else {
				debugf("[интрадей] %s: жёсткий рез до закрытия дня — продаю %d шт (позиция не для овернайта)", t, remaining)
				acts = append(acts, Action{Ticker: t, IsBuy: false, Shares: remaining,
					Price: 0, EODExit: true, Reason: "выход до закрытия дня (жёсткий рез)"})
			}
			continue
		}
		mark := marks[t]
		if edQty != qty || avg <= 0 || !usablePositionObservation(mark, qty, time.Now(), e.entryFreshnessRequired()) {
			continue
		}
		short := qty < 0
		if (short && mark.Price >= avg/hurdle) || (!short && mark.Price <= avg*hurdle) {
			continue
		}
		cost := e.cost
		if mark.Basis != "source_bar" {
			// Bid and ask already incorporate the spread.
			cost.SpreadPct = 0
		}
		exitPrice, exitFee := cost.TotalCost(mark.Price, absQty, short)
		net, profitable := execution.ProjectedExitNet(qty, avg, bookedNet, exitPrice, exitFee)
		if !profitable {
			continue
		}
		reason := "фиксация прибыли к закрытию дня"
		if short {
			reason = "фиксация прибыли шорта к закрытию дня"
		}
		debugf("[интрадей] %s: %s, %s %.4f, расчётный итог %.2f ₽", t, reason, mark.Basis, mark.Price, net)
		acts = append(acts, Action{Ticker: t, IsBuy: short, Cover: short, Short: short, Shares: remaining,
			Reason: fmt.Sprintf("%s (расчётный итог %.2f ₽)", reason, net)})
	}
	return acts
}

// filterFreshRebalance откладывает ребаланс тикеров, в которые был недавний вход
// (lastAdd/entryTime в пределах cfg.RebalanceQuiet): позиция только что выросла —
// даем сетапу отработать. Возвращает отфильтрованный список действий.
func (e *Engine) filterFreshRebalance(acts []Action, now time.Time) []Action {
	if len(acts) == 0 {
		return acts
	}
	out := acts[:0]
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, a := range acts {
		if !strings.Contains(a.Reason, "ребаланс") {
			out = append(out, a)
			continue
		}
		lp := e.ledger[a.Ticker]
		start := time.Time{}
		if lp != nil {
			start = lp.entryTime
			if lp.lastAdd.After(start) {
				start = lp.lastAdd
			}
		}
		if !start.IsZero() && now.Sub(start) < e.cfg.RebalanceQuiet {
			debugf("[ребаланс] %s: позиция наращена %v назад — подрезка отложена (тишина %v)", a.Ticker, now.Sub(start).Round(time.Second), e.cfg.RebalanceQuiet)
			continue
		}
		out = append(out, a)
	}
	return out
}

// timeStopExit дополняет список действий принудительным выходом из позиций, открытых
// дольше cfg.TimeStop (time-stop). Читает entryTime из леджера (момент открытия последней
// ноги); позиции с неизвестным временем входа (например унаследованные на реконсиле) не
// трогает. Выход — рыночный с EODExit-семантикой (гарантированно, с отменой конфликтующей
// рабочей заявки) — по образцу жёсткого реза. По умолчанию cfg.TimeStop = 0 → ничего не делает.
func (e *Engine) timeStopExit(now time.Time, pos map[string]int, quotes []Quote, acts []Action) []Action {
	if e.cfg.TimeStop <= 0 {
		return acts
	}
	// Тикеры, которые уже закрываются в этом цикле полностью, не дублируем (частичный
	// каскадный тейк не отменяет time-stop остатка).
	closingShares := map[string]int{}
	for _, a := range acts {
		qty := pos[a.Ticker]
		if (qty > 0 && !a.IsBuy) || (qty < 0 && a.IsBuy) {
			limit := qty
			if limit < 0 {
				limit = -limit
			}
			shares := a.Shares
			if shares > limit {
				shares = limit
			}
			if shares > 0 {
				closingShares[a.Ticker] += shares
			}
		}
	}
	e.mu.Lock()
	for t, lp := range e.ledger {
		if lp == nil || lp.qty == 0 || lp.entryTime.IsZero() {
			continue
		}
		absQty := lp.qty
		if absQty < 0 {
			absQty = -absQty
		}
		if closingShares[t] >= absQty {
			continue
		}
		// Срок удержания считается от ПОСЛЕДНЕЙ ДОГРУППЫ (усреднения позиции): докупка
		// начинает свой срок заново и не умирает через минуты после исполнения
		// (ALRS 01.10: докупки 14:14/14:24 унаследовали вход 11:26 и были срезаны
		// time-stop'ом в 14:26). Аналитике входа остаётся lp.entryTime.
		holdStart := lp.entryTime
		if lp.lastAdd.After(holdStart) {
			holdStart = lp.lastAdd
		}
		if !now.After(holdStart.Add(e.cfg.TimeStop)) {
			continue // ещё не вышел срок удержания
		}
		// «Доведение важнее time-stop»: time-stop — срез позиций БЕЗ хода, он не
		// должен перебивать контроль прибыли и срезать ход в худшей точке плато
		// (ALRS 01.10: контроль по пику держал позицию с откатом в пределах
		// колебаний, time-stop на 3-м часу закрыл её в −0.23%, включая докупки,
		// унаследовавшие время входа). Пропускаем позиции: (а) под контролем
		// прибыли (winPeak>0 — трейлинг сам продаст при откате от пика), (б)
		// прибыльных после издержек (их к закрытию заберёт фиксация прибыли).
		// Позиция в минусе без контроля режется как раньше.
		if wp, ok := e.winPeak[t]; ok && wp > 0 {
			if debugEnabled {
				debugf("[time-stop] %s: срок удержания %v превышен, но позиция под контролем прибыли (пик %.2f) — time-stop пропущен", t, now.Sub(holdStart).Round(time.Minute), wp)
			}
			continue
		}
		price, avg := 0.0, lp.avg
		for _, q := range quotes {
			if q.Ticker == t && q.Price > 0 {
				price = q.Price
				break
			}
		}
		hurdle := 1 + 2*(e.cost.CommissionPct+e.cost.SpreadPct+e.cost.SlippagePct)
		if hurdle < 1.001 {
			hurdle = 1.001
		}
		if price > 0 && avg > 0 &&
			((lp.qty > 0 && price > avg*hurdle) || (lp.qty < 0 && price < avg/hurdle)) {
			if debugEnabled {
				debugf("[time-stop] %s: срок удержания %v превышен, но позиция в прибыли после издержек — time-stop пропущен", t, now.Sub(holdStart).Round(time.Minute))
			}
			continue
		}
		remaining := absQty - closingShares[t]
		hold := now.Sub(holdStart).Round(time.Minute)
		if lp.qty < 0 {
			debugf("[time-stop] %s: время удержания %v превышено — покрываю шорт %d шт", t, hold, remaining)
			acts = append(acts, Action{Ticker: t, IsBuy: true, Cover: true, Short: true,
				Shares: remaining, Price: 0, EODExit: true, Reason: "time-stop: превышено время удержания (шорт)"})
		} else {
			debugf("[time-stop] %s: время удержания %v превышено — закрываю лонг %d шт", t, hold, remaining)
			acts = append(acts, Action{Ticker: t, IsBuy: false, Shares: remaining,
				Price: 0, EODExit: true, Reason: "time-stop: превышено время удержания"})
		}
	}
	e.mu.Unlock()
	return acts
}

// isNewEntry отличает открытие новой позиции от защитного выхода/покрытия. Покупка
// при короткой позиции — это покрытие шорта, а не новый лонг.
func isNewEntry(a Action, held int) bool {
	return (a.IsBuy && !a.Short && held == 0) || (a.Short && !a.IsBuy && held == 0)
}

// lotWarnCooldown — как часто напоминаем о непродаваемом хвосте позиции
// (меньше лота). Повторные напоминания — на случай, если хвост дожил до
// следующего часа/дня, но не спамим в каждый цикл (их было бы ~сотня в день).
const lotWarnCooldown = time.Hour

// exitBelowLot — выход (продажа лонга / покрытие шорта) количеством меньше одного
// лота: брокер такую заявку отклонит («меньше одного лота»), и каждая попытка
// накручивала счётчик ошибок заявок с паузой новых входов по бумаге (FESH
// 05.10.2026: хвост 9 шт при лоте 10 — 40 отказов стоп-лосса подряд; хвост остался
// от частичного филла). Заявку не создаём вовсе — продать меньше лота через биржу
// нельзя; напоминание о ручном закрытии хвоста — не чаще раза в lotWarnCooldown.
// Возвращает true, если выход надо пропустить.
func (e *Engine) exitBelowLot(a Action, held int) bool {
	if a.Shares <= 0 {
		return false
	}
	// Выход — продажа при длинной позиции либо покрытие при короткой. Новые входы
	// уже кратны лоту (applyRiskToBuy/applyRiskToShort), их не трогаем.
	isExit := (!a.IsBuy && !a.Short && held > 0) || (a.IsBuy && a.Cover && held < 0)
	if !isExit {
		return false
	}
	lot := e.br.Lot(a.Ticker)
	if lot <= 1 || a.Shares >= lot {
		return false
	}
	e.mu.Lock()
	if e.lotWarnAt == nil { // движок собран без NewEngine (тесты)
		e.lotWarnAt = map[string]time.Time{}
	}
	prev := e.lotWarnAt[a.Ticker]
	e.lotWarnAt[a.Ticker] = time.Now()
	e.mu.Unlock()
	if prev.IsZero() || time.Since(prev) >= lotWarnCooldown {
		log.Printf("[engine] выход %s %d шт меньше одного лота (%d шт) невозможен — хвост позиции (обычно от частичного филла) закройте вручную либо докупите целый лот, тогда выход снова заработает", a.Ticker, a.Shares, lot)
	}
	return true
}

// heldShares — текущее количество бумаг тикера по леджеру (0 — позиции нет).
func (e *Engine) heldShares(ticker string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if lp := e.ledger[ticker]; lp != nil {
		return lp.qty
	}
	return 0
}

// inverseVolFactor — множитель риск-парити из Composer: низковолатильным бумагам
// достается больше капитала. Диапазон сознательно ограничен, чтобы один «тихий»
// сигнал не превращался в концентрированную позицию.
func inverseVolFactor(volPct float64) float64 {
	if volPct <= 0 {
		return 1
	}
	f := 3.5 / (0.5 + volPct)
	if f > 2 {
		return 2
	}
	if f < 0.5 {
		return 0.5
	}
	return f
}

// repriceLongStopDistance never narrows the percentage floor or moves the
// implied absolute sizing stop down when the entry price increases. Invalid
// inputs remain invalid and must be rejected by the risk/submission boundary.
func repriceLongStopDistance(oldPrice, newPrice, distance float64) float64 {
	if oldPrice <= 0 || newPrice <= 0 || distance <= 0 || newPrice <= oldPrice {
		return distance
	}
	// Add the price change to the old monetary distance. Subtracting an implied
	// stop (oldPrice*(1-distance)) magnifies cancellation at lot boundaries.
	return math.Max(distance, (newPrice-oldPrice+oldPrice*distance)/newPrice)
}

// capEntryToRisk повторно применяет жесткий лимит позиции после live-лифтинга цены.
// Риск-движок считал размер до того, как стал известен финальный ask/bid.
func capEntryToRisk(e *Engine, a *Action, deposit, adaptiveScale float64) *adaptiveOrderLimit {
	if a == nil {
		return nil
	}
	if e == nil || e.rk == nil || e.br == nil {
		a.Shares = 0
		return nil
	}
	rc := e.rk.Config()
	lot := e.br.Lot(a.Ticker)
	hadSize := a.Shares > 0
	minimum := e.cfg.MinPositionValue
	*a = calculateEntryRiskBudget(*a, rc, e.cfg.MaxShare, minimum, deposit, e.heldShares(a.Ticker), lot, adaptiveScale)
	if !hadSize || a.Shares > 0 || lot <= 0 || !nonnegativeEntryAmount(minimum) || !nonnegativeEntryAmount(a.Price) || a.Price == 0 {
		return nil
	}
	fraction := rc.MaxPosShare
	if a.Short {
		fraction = rc.MaxShortShare
	}
	return adaptiveEntryLimitBelow(deposit, entryCapitalFraction(e.cfg.MaxShare, fraction), adaptiveScale, math.Max(minimum, float64(lot)*a.Price))
}

// entryCashReserve оценивает и при необходимости ужимает заявку до свободных средств.
// Для лонга резервируем полную стоимость с комиссией/спредом/скольжением, для шорта —
// маржу и полную комиссию входа. Возвращает сумму резерва; 0 означает «заявка не проходит».
func entryCashReserve(e *Engine, a *Action, free float64) float64 {
	if a == nil {
		return 0
	}
	if e == nil || e.br == nil || a.Short && e.rk == nil {
		a.Shares = 0
		return 0
	}
	leverage := 1.0
	if a.Short {
		leverage = e.rk.Config().ShortLeverage
	}
	var reserve float64
	*a, reserve = calculateEntryCashBudget(*a, e.cost, e.cfg.MinPositionValue, free, leverage, e.br.Lot(a.Ticker))
	return reserve
}

// aiAccSizeFactor — множитель размера байпасного входа по исторической точности
// ИИ-модуля по тикеру ([T320] пункт 5): размер ∝ точности. Пол 0.5: точность
// ниже монетки уже отсечена гейтом AIEarlyMinAcc, сюда доходит только ≥0.5.
// Нулевая точность при известной выборке запрещает байпасный размер.
// Отсутствие выборки определяется AIAccN до вызова этой функции.
func aiAccSizeFactor(acc float64) float64 {
	switch {
	case acc <= 0:
		return 0
	case acc < 0.5:
		return 0.5
	case acc > 1:
		return 1
	}
	return acc
}

// applyRiskToBuy пересчитывает размер покупки по рисковому движку (риск на сделку
// + лимит суммы сделки — не более MaxPosShare от общего депозита) и применяет
// множитель режима рынка (в волатильность — меньше). deposit = свободные + позиции.

func applyRiskToBuy(e *Engine, a Action, quotes []Quote, free, deposit float64) Action {
	result, _, _ := applyRiskToBuyObserved(e, a, quotes, free, deposit, false)
	return result
}

func applyRiskToBuyObserved(e *Engine, a Action, quotes []Quote, free, deposit float64, capture bool) (Action, adaptiveSizingResult, string) {
	sizing := adaptiveSizingResult{scale: 1}
	for i := range quotes {
		q := &quotes[i]
		if q.Ticker != a.Ticker || q.Price <= 0 {
			continue
		}
		if issue := quoteLiquidityIssue(e.cfg, q); issue != "" {
			a.Shares, a.Reason = 0, issue
			return a, sizing, ""
		}
		stopDist := e.rk.Config().StopPct // запас, если стоп не посчитан
		if q.StopLoss > 0 && q.Price > q.StopLoss {
			stopDist = (q.Price - q.StopLoss) / q.Price
		}
		// Стоп для расчёта размера не должен быть «теснее» нижней границы MinStopPct:
		// иначе риск на сделку пересчитывается по слишком узкому стопу (частые ложные
		// стопы на малой 1-минутной волатильности → размер позиции завышен).
		if e.cfg.MinStopPct > 0 && stopDist < e.cfg.MinStopPct {
			stopDist = e.cfg.MinStopPct
		}
		riskShares, why := e.rk.PositionSize(q.Price, stopDist, free, deposit)
		shares := riskShares
		if e.regimeOn && q.SizeFactor > 0 {
			shares = int(float64(shares) * q.SizeFactor)
		}
		// Мягкий режим-фильтр «боковика»: если вход в боковике всё же допустим (входы
		// не запрещены AvoidSideways), режем размер в RangeFactor раз или не входим вовсе
		// (RangeFactor==0). По живым данным боковик убыточен, поэтому уменьшаем риск туда.
		if e.cfg.RangeGuard && q.Regime == "боковик" {
			if e.cfg.RangeFactor <= 0 {
				shares = 0
			} else if e.cfg.RangeFactor < 1 {
				shares = int(float64(shares) * e.cfg.RangeFactor)
			}
		}
		// Фаза 4 (07.10.2026): «смена режима» бумаги — крупнейшая статья убытков
		// атрибуции (240 сделок, −111k ₽). Вместо порогов входа — режимозависимый
		// размер: режим изменился с прошлого известного → размер ×RegimeSizeScale.
		if e.cfg.RegimeSizeScale > 0 && e.cfg.RegimeSizeScale < 1 {
			if prev := e.prevRegime[q.Ticker]; prev != "" && prev != q.Regime {
				debugf("[режим-размер] %s: смена режима «%s» → «%s» — размер входа ×%.0f%%", q.Ticker, prev, q.Regime, e.cfg.RegimeSizeScale*100)
				shares = int(float64(shares) * e.cfg.RegimeSizeScale)
			}
		}
		// ПРОБНЫЙ вход при блокировке адаптацией (Action.Trial, 05.10.2026, ALRS):
		// сильный сетап допускается урезанным размером (см. EngineConfig.AdvTrialScore/
		// AdvTrialSize) — контур адаптации получает доказательства и по сильным сигналам.
		trialScale := 1.0
		if a.Trial && e.cfg.AdvTrialSize > 0 && e.cfg.AdvTrialSize < 1 {
			trialScale = e.cfg.AdvTrialSize
			debugf("[адаптация] %s: пробный вход — размер ×%.0f%%", a.Ticker, e.cfg.AdvTrialSize*100)
			shares = int(float64(shares) * trialScale)
		}
		// Ранний вход по сильному сигналу ИИ-модуля (Action.AIEarly): вход разрешён
		// гейтами на уверенности ИИ до подтверждения трендом/объёмом — платим за это
		// урезанным размером (см. EngineConfig.AIEarlyEntry; SBER 01.10 10:57).
		if a.AIEarly && e.cfg.AIEarlyEntry > 0 && e.cfg.AIEarlyEntry < 1 {
			shares = int(float64(shares) * e.cfg.AIEarlyEntry)
		}
		// Пер-тикерная точность ИИ ([T320] пункт 5, уточнение «Сделать»): размер
		// байпасного входа (ai-early / ИИ-конфирм) пропорционален исторической
		// точности ИИ по тикеру — модель с точностью 60% по бумаге торгует байпас
		// ×60% размера, с 90% — почти полным. Тикеры без достаточной выборки не
		// штрафуются (гейт AIEarlyMinAcc отсекает доказанно плохие до размера).
		if a.AIEarly || a.AIConfirm {
			if acc, n := q.AIAcc, q.AIAccN; n > 0 {
				minN := e.cfg.AIAccMinSamples
				if minN <= 0 {
					minN = 10
				}
				if n >= minN {
					if f := aiAccSizeFactor(acc); f < 0.999 {
						debugf("[ai-точность] %s: размер байпасного входа ×%.0f%% (точность ИИ по тикеру %.0f%%, %d прогнозов)", a.Ticker, f*100, acc*100, n)
						shares = int(float64(shares) * f)
					}
				}
			}
		}
		// Противофоновый вход (Action.Contrarian, 06.10.2026, OZON 10:25): проход
		// сквозь гейты фона на сильном сигнале ИИ платится урезанным размером
		// (×AIEarlyRelaxSize). Для ai-early множитель уже применён — не дублируем.
		if a.Contrarian && !a.AIEarly && e.cfg.AIEarlyRelaxSize > 0 && e.cfg.AIEarlyRelaxSize < 1 {
			shares = int(float64(shares) * e.cfg.AIEarlyRelaxSize)
		}
		// Пилот-тренд ([пилот-тренд]; 22.10.2026): вход в тренде со слабым фоном
		// платит урезанным размером (×TrendPilotSize). Нано-каскад (24.10.2026):
		// совсем слабый балл платит ещё меньшим (×TrendPilotNanoSize).
		if a.TrendPilotNano && e.cfg.TrendPilotNanoSize > 0 && e.cfg.TrendPilotNanoSize < 1 {
			debugf("[пилот-тренд] %s: нано-каскад — размер входа ×%.0f%%", a.Ticker, e.cfg.TrendPilotNanoSize*100)
			shares = int(float64(shares) * e.cfg.TrendPilotNanoSize)
		} else if a.TrendPilot && e.cfg.TrendPilotSize > 0 && e.cfg.TrendPilotSize < 1 {
			debugf("[пилот-тренд] %s: размер входа ×%.0f%%", a.Ticker, e.cfg.TrendPilotSize*100)
			shares = int(float64(shares) * e.cfg.TrendPilotSize)
		}
		// Пилот-боковик ([пилот-боковик]; 23.10.2026): mean-reversion вход в
		// боковике/волатильности платит урезанным размером (×SidePilotSize).
		if a.SidePilot && e.cfg.SidePilotSize > 0 && e.cfg.SidePilotSize < 1 {
			debugf("[пилот-боковик] %s: размер входа ×%.0f%%", a.Ticker, e.cfg.SidePilotSize*100)
			shares = int(float64(shares) * e.cfg.SidePilotSize)
		}
		// ИИ-конфирм ([ИИ-конфирм]; 27.10.2026): двойное подтверждение ИИ в
		// боковике/запрещённой ячейке платит урезанным размером
		// (×AIPilotConfirmSize).
		if a.AIConfirm && e.cfg.AIPilotConfirmSize > 0 && e.cfg.AIPilotConfirmSize < 1 {
			debugf("[ИИ-конфирм] %s: размер входа ×%.0f%%", a.Ticker, e.cfg.AIPilotConfirmSize*100)
			shares = int(float64(shares) * e.cfg.AIPilotConfirmSize)
		}
		// Квота ячеек ([квота ячеек]; 27.10.2026, расширение T285): пилотная проба
		// запрещённой ячейки, не идущая другим пилотом (пилот-тренд уже заплатил
		// ×TrendPilotSize), платит тем же размером — иначе проба в «боковике»
		// (главный запрещённый режим дня 27.10) входила бы полным размером.
		if a.CellPilot && !a.TrendPilot && !a.SidePilot && !a.AIConfirm &&
			e.cfg.TrendPilotSize > 0 && e.cfg.TrendPilotSize < 1 {
			debugf("[квота-ячеек] %s: размер пробы запрещённой ячейки ×%.0f%%", a.Ticker, e.cfg.TrendPilotSize*100)
			shares = int(float64(shares) * e.cfg.TrendPilotSize)
		}
		// множитель контура (ветка/мягкий режим/суженный день/MC-масштаб) платится
		// размером; >1 контур не выставляет никогда (только урезание).
		if a.ProactMul > 0 && a.ProactMul < 1 {
			shares = int(float64(shares) * a.ProactMul)
		}
		// Адаптивная обратная связь: после серии убытков входим мельче (анти-мартингейл).
		shares, sizing = e.adaptiveSizeObserved(shares, capture)
		sizing.scale *= trialScale
		// Самообучаемая модель уже перевзвешивает вход по историческому эджу сетапа.
		// Это не «угадывание», а контроль размера: сильный позитивный опыт получает
		// больше капитала, сомнительный — меньше.
		if q.ModelFactor > 0 && q.ModelFactor != 1 {
			shares = int(float64(shares) * q.ModelFactor)
		}
		// Kelly-кап (дробный Келли, топ-500 №406): предел размера по фактическому
		// эджу недавних сделок — уменьшает при слабом эдже, никогда не увеличивает.
		var kellyRead *kellySizingRead
		shares, kellyRead = e.applyKellySizeObserved(shares, capture)
		if sizing.read != nil {
			sizing.read.Schema, sizing.read.Kelly = adaptiveKellySizingSchema, kellyRead
		}
		// Риск-парити должно работать в автоторговле так же, как в корзинном бэктесте.
		if e.cfg.InverseVol {
			shares = int(float64(shares) * inverseVolFactor(q.Volatility))
		}
		// Модель может усиливать сетап, но не имеет права отменять жесткий лимит
		// капитала на одну позицию. Пересчитываем потолок по фактической цене заявки.
		entryPrice := q.BuyLimit
		if entryPrice <= 0 {
			entryPrice = q.Price
		}
		// A wider entry/stop gap is monetary risk even when the old percentage
		// distance barely changes. Retain the quote's absolute stop reference.
		stopDist = repriceLongStopDistance(q.Price, entryPrice, stopDist)
		// Модель/риск-парити могут лишь уменьшать размер, но не увеличивать риск
		// на сделку. Пересчитываем базовый риск-потолок по финальной цене заявки.
		rc := e.rk.Config()
		if entryPrice > 0 && stopDist > 0 {
			riskCap := int(rc.PerTradeRisk * deposit / (entryPrice * stopDist))
			if shares > riskCap {
				shares = riskCap
			}
		}
		a.StopDist = stopDist
		if rc.MaxPosShare > 0 && entryPrice > 0 {
			if maxShares := int(deposit * rc.MaxPosShare / entryPrice); shares > maxShares {
				shares = maxShares
			}
		}
		// Сверхдешёвая бумага не должна уходить в позицию на миллионы штук (см. const
		// maxSharesPerOrder): кап количества держит объём позиции в разумных пределах.
		if shares > maxSharesPerOrder {
			shares = maxSharesPerOrder
		}
		limit := entryCapitalFraction(e.cfg.MaxShare, rc.MaxPosShare)
		if sizing.limit = adaptiveEntryLimitBelow(deposit, limit, sizing.scale, e.cfg.MinPositionValue); sizing.limit != nil {
			a.Shares, a.Price = 0, entryPrice
			return a, sizing, "adaptive_cap_below_minimum"
		}
		shares = constrainAdaptiveEntryQuantity(shares, deposit, limit, sizing.scale, entryPrice)
		// Количество должно быть кратно лоту — иначе брокер отклонит заявку
		// как «меньше одного лота». Округляем вниз после всех множителей.
		if lot := e.br.Lot(a.Ticker); lot > 0 {
			shares = (shares / lot) * lot
			if sizing.limit = adaptiveEntryLimitBelow(deposit, limit, sizing.scale, float64(lot)*entryPrice); sizing.limit != nil {
				a.Shares, a.Price = 0, entryPrice
				return a, sizing, "adaptive_cap_below_minimum"
			}
		}
		// Кап доли дневного оборота (NKNC 02.10): ордер, крупнее доли дневного
		// оборота бумаги, сам становится рынком — после входа цену диктует наш
		// выход. Такой вход не урезаем, а ОТМЕНЯЕМ: хвост размера — микрочасти,
		// дробящие портфель (см. MinPositionValue ниже).
		if e.cfg.MaxOrderShare > 0 && q.DayTurnover > 0 &&
			float64(shares)*entryPrice > e.cfg.MaxOrderShare*q.DayTurnover {
			debugf("[ликвидность] вход %s отменён: ордер %.0f ₽ > %.0f%% дневного оборота %.0f ₽ — наш размер двигал бы цену", a.Ticker, float64(shares)*entryPrice, e.cfg.MaxOrderShare*100, q.DayTurnover)
			shares = 0
		}
		a.Shares = shares
		a.Price = entryPrice
		// Минимальный размер позиции: заявку, чья стоимость съедается спредом и
		// комиссией, не открываем — иначе портфель фрагментируется на «мелочь».
		if a.Shares > 0 && e.cfg.MinPositionValue > 0 && float64(a.Shares)*a.Price < e.cfg.MinPositionValue {
			debugf("[мин-позиция] вход %s отклонён: стоимость %.0f ₽ < минимальной %.0f ₽", a.Ticker, float64(a.Shares)*a.Price, e.cfg.MinPositionValue)
			a.Shares = 0
			return a, sizing, "position_below_minimum"
		}
		if shares > 0 {
			a.Reason = fmt.Sprintf("сигнал покупки — %s", why)
		}
		break
	}
	return a, sizing, ""
}

// applyRiskToShort пересчитывает размер ШОРТА по маржевому движку риска (зеркало
// applyRiskToBuy): риск на сделку + плечо маржи + доля депозита на бумагу MaxShortShare.
// Стоп берётся из ShortStop (при росте цены), поэтому расстояние тоже инвертировано.

func applyRiskToShort(e *Engine, a Action, quotes []Quote, free, deposit float64) Action {
	result, _, _ := applyRiskToShortObserved(e, a, quotes, free, deposit, false)
	return result
}

func applyRiskToShortObserved(e *Engine, a Action, quotes []Quote, free, deposit float64, capture bool) (Action, adaptiveSizingResult, string) {
	sizing := adaptiveSizingResult{scale: 1}
	for i := range quotes {
		q := &quotes[i]
		if q.Ticker != a.Ticker || q.Price <= 0 {
			continue
		}
		if issue := quoteLiquidityIssue(e.cfg, q); issue != "" {
			a.Shares, a.Reason = 0, issue
			return a, sizing, ""
		}
		// Запас стопа шорта, если посчитанный ShortStop недоступен.
		stopDist := e.rk.Config().StopPct
		if q.ShortStop > 0 && q.ShortStop > q.Price {
			stopDist = (q.ShortStop - q.Price) / q.Price
		}
		if e.cfg.MinStopPct > 0 && stopDist < e.cfg.MinStopPct {
			stopDist = e.cfg.MinStopPct
		}
		riskShares, why := e.rk.ShortSize(q.Price, stopDist, free, deposit)
		shares := riskShares
		if e.regimeOn && q.SizeFactor > 0 {
			shares = int(float64(shares) * q.SizeFactor)
		}
		// Мягкий режим-фильтр «боковика» для шорта (зеркально): режем размер/не входим.
		if e.cfg.RangeGuard && q.Regime == "боковик" {
			if e.cfg.RangeFactor <= 0 {
				shares = 0
			} else if e.cfg.RangeFactor < 1 {
				shares = int(float64(shares) * e.cfg.RangeFactor)
			}
		}
		// ПРОБНЫЙ шорт при блокировке адаптацией (зеркало лонга, 05.10.2026).
		trialScale := 1.0
		if a.Trial && e.cfg.AdvTrialSize > 0 && e.cfg.AdvTrialSize < 1 {
			trialScale = e.cfg.AdvTrialSize
			debugf("[адаптация] %s: пробный шорт — размер ×%.0f%%", a.Ticker, e.cfg.AdvTrialSize*100)
			shares = int(float64(shares) * trialScale)
		}
		// Адаптивная обратная связь: после серии убытков входим мельче (анти-мартингейл).
		shares, sizing = e.adaptiveSizeObserved(shares, capture)
		sizing.scale *= trialScale
		// Проактивный контур «план сессии» (зеркало лонга): множитель контура.
		if a.ProactMul > 0 && a.ProactMul < 1 {
			shares = int(float64(shares) * a.ProactMul)
		}
		if q.ModelFactor > 0 && q.ModelFactor != 1 {
			shares = int(float64(shares) * q.ModelFactor)
		}
		// Kelly-кап для шорта (зеркало лонга): предел размера по эджу сделок.
		var kellyRead *kellySizingRead
		shares, kellyRead = e.applyKellySizeObserved(shares, capture)
		if sizing.read != nil {
			sizing.read.Schema, sizing.read.Kelly = adaptiveKellySizingSchema, kellyRead
		}
		if e.cfg.InverseVol {
			shares = int(float64(shares) * inverseVolFactor(q.Volatility))
		}
		// Шорт-пилот ([шорт-пилот]; 27.10.2026): сильный SELL ИИ, прошедший
		// боковик/запрет ячейки/конфликт, платит урезанным размером
		// (×ShortPilotSize).
		if a.ShortPilot && e.cfg.ShortPilotSize > 0 && e.cfg.ShortPilotSize < 1 {
			debugf("[шорт-пилот] %s: размер входа ×%.0f%%", a.Ticker, e.cfg.ShortPilotSize*100)
			shares = int(float64(shares) * e.cfg.ShortPilotSize)
		}
		// Усиление моделью тоже не должно обходить лимит номинала шорта.
		entryPrice := q.SellLimit
		if entryPrice <= 0 {
			entryPrice = q.Price
		}
		// Модель/риск-парити могут лишь уменьшать размер, но не увеличивать риск
		// на маржу. Пересчитываем базовый риск-потолок по финальной цене заявки.
		rc := e.rk.Config()
		if entryPrice > 0 && stopDist > 0 {
			riskCap := int(rc.PerTradeRisk * deposit / (entryPrice * stopDist))
			if shares > riskCap {
				shares = riskCap
			}
		}
		a.StopDist = stopDist
		if rc.MaxShortShare > 0 && entryPrice > 0 {
			if maxShares := int(deposit * rc.MaxShortShare / entryPrice); shares > maxShares {
				shares = maxShares
			}
		}
		limit := entryCapitalFraction(e.cfg.MaxShare, rc.MaxShortShare)
		if sizing.limit = adaptiveEntryLimitBelow(deposit, limit, sizing.scale, e.cfg.MinPositionValue); sizing.limit != nil {
			a.Shares, a.Price = 0, entryPrice
			return a, sizing, "adaptive_cap_below_minimum"
		}
		shares = constrainAdaptiveEntryQuantity(shares, deposit, limit, sizing.scale, entryPrice)
		// Шорт тоже обязан быть кратен лоту после всех множителей размера.
		if lot := e.br.Lot(a.Ticker); lot > 0 {
			shares = (shares / lot) * lot
			if sizing.limit = adaptiveEntryLimitBelow(deposit, limit, sizing.scale, float64(lot)*entryPrice); sizing.limit != nil {
				a.Shares, a.Price = 0, entryPrice
				return a, sizing, "adaptive_cap_below_minimum"
			}
		}
		// Кап доли дневного оборота для шорта (зеркало лонга, NKNC 02.10).
		if e.cfg.MaxOrderShare > 0 && q.DayTurnover > 0 &&
			float64(shares)*entryPrice > e.cfg.MaxOrderShare*q.DayTurnover {
			debugf("[ликвидность] шорт %s отменён: ордер %.0f ₽ > %.0f%% дневного оборота %.0f ₽ — наш размер двигал бы цену", a.Ticker, float64(shares)*entryPrice, e.cfg.MaxOrderShare*100, q.DayTurnover)
			shares = 0
		}
		a.Shares = shares
		a.Price = entryPrice
		// Минимальный размер позиции (зеркало applyRiskToBuy): мелочь не открываем.
		if a.Shares > 0 && e.cfg.MinPositionValue > 0 && float64(a.Shares)*a.Price < e.cfg.MinPositionValue {
			debugf("[мин-позиция] шорт %s отклонён: стоимость %.0f ₽ < минимальной %.0f ₽", a.Ticker, float64(a.Shares)*a.Price, e.cfg.MinPositionValue)
			a.Shares = 0
			return a, sizing, "position_below_minimum"
		}
		if shares > 0 {
			a.Reason = fmt.Sprintf("открытие шорта — %s", why)
		}
		break
	}
	return a, sizing, ""
}

// dedupeWorking перед созданием новой заявки проверяет, нет ли уже «в работе»
// заявки по той же бумаге и направлению, и решает, что делать:
//   - покупка: если новая цена выгоднее (ниже) — отменяет старую и разрешает новую;
//     иначе — пропускает (заявка уже стоит);
//   - продажа: если размер существующей заявки покрывает позицию в портфеле —
//     пропускает; иначе — заменяет на более выгодную (по цене) либо, если новая не
//     выгоднее, уменьшает новую до недостающего до покрытия количества («добор»).
//
// Возвращает skip=true, если создавать заявку не нужно. Может изменять action:
// для продажи при «доборе» корректирует Shares.

// applyModelToQuotes применяет к котировкам смещение самообучаемой модели сделок
// (гибрид пер-тикерного опыта 70% + нейросеть 30%): на основе накопленного опыта сеть
// отвечает «стоит ли покупать сейчас по этому сетапу» — положительный опыт усиливает
// до покупки, негативный придерживает/разворачивает в шорт. Дополнительно проставляет
// ModelFactor (риск-ориентированный размер входа) и traceModel/traceEdge для UI.

// modelBiasHoldThr — порог негативного bias модели (гибрид пер-тикерного опыта 70% +
// нейросети 30%), ниже которого рекомендация покупки придерживается (Raw→Hold), а при
// включённых шортах — разворачивается в шорт. Значение −0.5 (ранее −0.3): −0.48 (SBER
// 29.09) — это исторически «пограничный» негатив, который не должен блокировать выгодный
// вход, тогда как явно убыточные сетапы (−0.6…−0.8) по-прежнему придерживаются.
const modelBiasHoldThr = -0.5

// aiStrongBuyConf — уверенность ИИ-модуля, при которой рекомендация BUY считается
// «сильной» и перебивает осторожные фильтры (негативный bias модели по тикеру и
// композит-гейт), чтобы не упускать выгодные входы, которые история бумаги/технофон
// придержали бы. По выбору пользователя; риск: пропустить шумный вход при разогретой
// ИИ-рекомендации (SBER 28.09: реверс-лонг по ИИ BUY 100% при композите −0.27…−0.41).
const aiStrongBuyConf = 0.9

// ЕДИНАЯ точка вызова для движка (Cycle) и web-дашборда (refreshOnce): иначе в карточках
// дашборда «Нейросеть сделок» всегда показывала бы +0.00 (признаки не считались).
func (e *Engine) applyModelToQuotes(quotes []Quote, now time.Time) {
	e.applyModelToQuotesObserved(quotes, now, false)
}

// historyFrom расширяет минимальный запрос свечей так, чтобы выходные и праздники
// не приводили к пустой или слишком короткой выборке. Даже один календарный день
// недостаточен для большинства индикаторов композита (нужно >=37 баров).
func historyFrom(now time.Time, interval, daysBack int) time.Time {
	if interval <= 0 {
		interval = 5
	}
	// Composite использует SMA26, MACD, Bollinger и RSI14; 37 баров — минимальный
	// непустой расчет. Один торговый день на внутридневных свечах — ~12 часов.
	minBars := 37
	tradingDays := minBars
	if interval < 1440 {
		tradingDays = (minBars*interval + 12*60 - 1) / (12 * 60)
	}
	// 40% запас на выходные/праздники плюс еще 3 дня, чтобы если самый последний
	// бар еще не закрылся, в выборке оставались рабочие свечи.
	calendarDays := tradingDays*14/10 + 3
	if daysBack > calendarDays {
		calendarDays = daysBack
	}
	// Для коротких интрадей-интервалов 7 дней создают несколько страниц на каждую
	// бумагу; этого не нужно для 37 баров. Двух-трех дней достаточно даже через
	// выходные, а это ускоряет первый цикл загрузки 112 бумаг.
	if interval <= 5 {
		if daysBack < 2 {
			calendarDays = 2
		} else {
			calendarDays = daysBack
		}
	} else if interval <= 10 {
		if calendarDays < 3 {
			calendarDays = 3
		}
	} else if calendarDays < 7 {
		calendarDays = 7
	}
	return now.AddDate(0, 0, -calendarDays)
}

func quoteHistoryStart(at time.Time, interval, daysBack int, shareM5 bool) time.Time {
	from := historyFrom(at, interval, daysBack)
	if mtfFrom := at.AddDate(0, 0, -3); shareM5 && mtfFrom.Before(from) {
		return mtfFrom
	}
	return from
}

// fetchAllQuotes параллельно грузит свечи по всем бумагам и считает Quote для каждой.
// useMTF — дополнительно догружать три таймфрейма (дневной/15м/5м) для трёхшагового
// «пробой-ретеста» (breakout.EvaluateMTF); в этом случае дневную выборку берём из
// MTF-пути, чтобы не качать 1440 дважды при активном старшем ТФ.
// h1Bars > 0 — дополнительно догружать ЧАСОВЫЕ свечи (MTF-H1, фильтр «чёткого»
// тренда по EMA на часовом ТФ): 30 календарных дней ≈ 300 часовых баров.
func fetchAllQuotes(ctx context.Context, src CandleSource, ind interface{},
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64, trendBars, htfBars, h1Bars int, minStopPct float64, useMTF bool, grindMins int, dayCloseEntry bool) ([]Quote, map[string][]moex.Candle) {

	windowAt := time.Now()
	inWindow := breakoutWindow(windowAt)
	if set, ok := ind.(*strategy.Set); ok {
		set.SetBreakoutWindow(inWindow)
	}
	return fetchAllQuotesForWindow(ctx, windowAt, src, ind, stocks, interval, daysBack, buyBuf, sellBuf,
		trendBars, htfBars, h1Bars, minStopPct, useMTF && inWindow, grindMins, dayCloseEntry)
}

func fetchAllQuotesForWindow(ctx context.Context, windowAt time.Time, src CandleSource, ind interface{},
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64, trendBars, htfBars, h1Bars int, minStopPct float64, useMTF bool, grindMins int, dayCloseEntry bool) ([]Quote, map[string][]moex.Candle) {

	quotes := make([]Quote, len(stocks))
	_, closedSandboxCandles := src.(*sandboxTradingCandles)
	preparedDaily, _ := ctx.Value(sandboxDailyQuoteKey{}).(sandboxDailyQuoteBatch)
	candlesBy := map[string][]moex.Candle{}
	var cbMu sync.Mutex // защита записи из параллельных горутин (см. инцидент 15.10)
	from := historyFrom(windowAt, interval, daysBack)
	useHTF := htfBars > 0 && interval < 1440
	// MTF-окна: дневные — за ~6 дней (нужен вчерашний завершённый бар), внутридневные
	// 15м/5м — за ~3 дня (закрытие за границей + ретест + разворотная свеча).
	mtfIntraFrom := windowAt.AddDate(0, 0, -3)
	shareM5 := closedSandboxCandles && interval == 5 && useMTF
	readFrom := quoteHistoryStart(windowAt, interval, daysBack, shareM5)
	// Дневную выборку конвертируем один раз на бумагу (за пределами MTF-окна она всё
	// равно приходит той же выборкой 1440): когда включён старший ТФ — широкое окно
	// ~400 дней для его длинной SMA (в нём есть и вчерашний завершённый бар для MTF),
	// иначе для MTF хватает короткого окна ~6 дней.
	dFrom := dailyQuoteHistoryStart(windowAt, useHTF, useMTF)
	var wg sync.WaitGroup
	for i, s := range stocks {
		wg.Add(1)
		go func(i int, s Stock) {
			defer wg.Done()
			observation, volumeReceiptID, err := readQuoteCandles(ctx, src, s.Ticker, interval, readFrom, time.Now())
			missingBreakoutM5 := err != nil && shareM5 && readFrom.Before(from)
			if missingBreakoutM5 && ctx.Err() == nil {
				// A wider history can fail on an old candle. Preserve an
				// independently verified primary quote for existing positions.
				observation, volumeReceiptID, err = readQuoteCandles(ctx, src, s.Ticker, interval, from, time.Now())
			}
			if err != nil {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Priority: s.Priority, Error: err.Error(), PriceDataIssue: candleReadPriceIssue(err)}
				return
			}
			candles, receivedAt := observation.Candles, observation.ObservedAt
			if shareM5 && readFrom.Before(from) {
				// Keep the primary window and the breakout window distinct.
				// Both come from the same durable, closed observation.
				candles = candlesStartingAt(candles, from)
			}
			contextBars := candles
			if observation.Reused {
				// A cached partial bar cannot become a closed observation merely because the clock advanced.
				cutoff := receivedAt.Add(-time.Duration(interval) * time.Minute)
				n := sort.Search(len(candles), func(i int) bool { return candles[i].Begin.After(cutoff) })
				contextBars = candles[:n]
			}
			// candlesBy заполняется из 112 параллельных горутин — запись только
			// под мьютексом (иначе fatal error: concurrent map writes, инцидент
			// старта 15.10). Чтение в Cycle — после wg.Wait(), безопасно.
			cbMu.Lock()
			candlesBy[s.Ticker] = contextBars
			cbMu.Unlock()
			// Каузальность дневного решения (свинг-профиль фазы 8.4): на интервале 1440
			// при --day-close-entry оставляем ТОЛЬКО закрытые дневные бары. Формирующаяся
			// сегодняшняя свеча (Begin = текущие сутки МСК, финализируется вечерней
			// сессией ~18:45–23:50) исключается из индикаторов, сигнала и живой цены —
			// сигнал считается по вчерашнему закрытию, вход исполняется на следующей сессии
			// (тот же бар, по которому входила симуляция 8.3). Внутридневных ТФ не касается.
			if dayCloseEntry && interval == 1440 {
				candles = closedDayCandles(candles)
			}
			marketData, marketIssue := entryMarketFromCandles(candles, interval, receivedAt)
			if marketData != nil {
				marketData.VolumeReceiptID = volumeReceiptID
			}
			priceIssue := marketIssue
			if closedSandboxCandles && priceIssue != "" {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector, Priority: s.Priority,
					EntryMarket: marketData, EntryDataIssue: priceIssue, PriceDataIssue: priceIssue, Raw: strategy.Hold, Signal: strategy.Hold}
				return
			}
			readDependency := func(tf int, from time.Time) ([]moex.Candle, error) {
				at := time.Now()
				obs, prepared := preparedDaily.observation(ctx, s.Ticker, tf, from, at)
				var receiptID string
				var err error
				if !prepared {
					obs, receiptID, err = readCandleObservation(ctx, src, s.Ticker, tf, from, at)
				}
				if marketIssue == "" {
					marketIssue = moex.ShareVolumeIssue(obs.Candles)
					if marketIssue == "" {
						marketIssue = recordEntryMarketDependency(marketData, obs.Candles, tf, obs.ObservedAt, receiptID, err)
					}
				}
				return obs.Candles, err
			}
			var htfCloses []float64
			var h1Closes []float64
			var mtf strategy.MTFCandles
			if h1Bars > 0 {
				// Часовой ТФ: при рабочем интервале 60м свечи уже часовые — не качаем
				// повторно; иначе догружаем 60м за ~30 дней (EMA(200) + запас на наклон).
				switch {
				case interval == 60:
					h1Closes = hourlyCloses(candles)
				case interval < 60:
					h1, herr := readDependency(60, time.Now().AddDate(0, 0, -30))
					if herr == nil {
						h1Closes = hourlyCloses(h1)
					}
				}
			}
			if !dFrom.IsZero() {
				daily, derr := readDependency(1440, dFrom)
				if derr == nil {
					if useHTF {
						htfCloses = mtfDailyCloses(daily)
					}
					if useMTF {
						mtf.Daily = completedDaily(daily)
					}
				}
			}
			if useMTF {
				var sharedCandles []moex.Candle
				if shareM5 && !missingBreakoutM5 {
					sharedCandles = candlesStartingAt(observation.Candles, mtfIntraFrom)
					mtf.M5 = toStrategyCandles(sharedCandles)
				}
				set, hasSet := ind.(*strategy.Set)
				canProveHold := shareM5 && hasSet && marketIssue == "" && len(mtf.Daily) != 0 &&
					len(mtf.M5) >= 2 && !set.BreakoutNeedsM15(mtf.Daily, mtf.M5)
				if !canProveHold {
					m15, merr := readDependency(15, mtfIntraFrom)
					if merr == nil {
						mtf.M15 = toStrategyCandles(m15)
					}
				}
				if missingBreakoutM5 {
					if marketIssue == "" {
						marketIssue = "entry_dependency_read_failed"
					}
				} else if shareM5 {
					if marketIssue == "" {
						marketIssue = recordEntryMarketDependency(marketData, sharedCandles, 5, receivedAt, volumeReceiptID, nil)
					}
				} else if m5, err := readDependency(5, mtfIntraFrom); err == nil {
					mtf.M5 = toStrategyCandles(m5)
				}
			}
			quotes[i] = baseQuote(ind, s, candles, buyBuf, sellBuf, trendBars, htfBars, htfCloses, h1Bars, h1Closes, minStopPct, mtf,
				intraday.VWAPContext{IntervalMinutes: interval, AsOf: receivedAt})
			quotes[i].EntryMarket = marketData
			if marketIssue != "" || quotes[i].EntryDataIssue == "" {
				quotes[i].EntryDataIssue = marketIssue
			}
			quotes[i].PriceDataIssue = priceIssue
			// «Медленное сползание» за GrindMins минут — второй признак завершения хода
			// в контроле прибыли (см. EngineConfig.GrindPct/GrindMins).
			quotes[i].GrindDrop = grindDropOf(candles, grindMins)
		}(i, s)
	}
	wg.Wait()
	return quotes, candlesBy
}

func candlesStartingAt(candles []moex.Candle, from time.Time) []moex.Candle {
	return candles[sort.Search(len(candles), func(i int) bool { return !candles[i].Begin.Before(from) }):]
}

// closedDayCandles оставляет в дневной выборке ТОЛЬКО завершённые торговые дни:
// бар, чья метка Begin приходится на текущие сутки МСК, считается формирующимся
// (финализируется только вечерней сессией ~18:45–23:50) и отбрасывается. Нужен для
// каузального «входа по закрытию дневного бара» на интервале 1440 (--day-close-entry,
// свинг-профиль фазы 8.4): сигнал строится по вчерашнему закрытому бару.
func closedDayCandles(cs []moex.Candle) []moex.Candle {
	msk := time.FixedZone("MSK", 3*60*60)
	now := time.Now().In(msk)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, msk)
	out := make([]moex.Candle, 0, len(cs))
	for _, c := range cs {
		if c.Begin.In(msk).Before(todayStart) {
			out = append(out, c)
		}
	}
	return out
}

// completedDaily отбрасывает текущий незавершённый дневной бар (сегодня), оставляя
// только завершённые дни — именно вчерашний диапазон High/Low нужен «пробою-ретесту»
// как основа уровня.
func completedDaily(cs []moex.Candle) []strategy.Candle {
	msk := time.FixedZone("MSK", 3*60*60)
	now := time.Now().In(msk)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, msk)
	out := make([]strategy.Candle, 0, len(cs))
	for _, c := range cs {
		if c.Begin.In(msk).Before(todayStart) {
			out = append(out, strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)})
		}
	}
	return out
}

// toStrategyCandles переводит свечи MOEX в стратегическую модель (High/Low/Close/Volume).
func toStrategyCandles(cs []moex.Candle) []strategy.Candle {
	if moex.ShareVolumeIssue(cs) != "" {
		return nil
	}
	out := make([]strategy.Candle, len(cs))
	for i, c := range cs {
		out[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	return out
}

// breakoutWindow — true, если сейчас первые 30 минут торговой сессии МСК (10:00–10:30).
// «Пробой-ретест» строится по уже закрытому вчерашнему дню и имеет смысл сразу после
// открытия: дальше пробойный уровень устаревает, и стратегию выключаем.
func breakoutWindow(now time.Time) bool {
	msk := time.FixedZone("MSK", 3*60*60)
	t := now.In(msk)
	open := time.Date(t.Year(), t.Month(), t.Day(), 10, 0, 0, 0, msk)
	return !t.Before(open) && t.Before(open.Add(30*time.Minute))
}

// mtfDailyCloses возвращает закрытия дневных свечей — для старшего ТФ-фильтра,
// когда дневная выборка уже загружена.
// hourlyCloses — закрытия часовых свечей для MTF-H1 (EMA/наклон). Текущий
// незавершённый часовой бар включаем: перекос репейнта в пределах часа несравним
// с дневным (там бар «зреет» весь день), а прочие внутридневные данные (M5/M15)
// обрабатываются так же.
func hourlyCloses(h1 []moex.Candle) []float64 {
	out := make([]float64, 0, len(h1))
	for _, c := range h1 {
		out = append(out, c.Close)
	}
	return out
}

func mtfDailyCloses(daily []moex.Candle) []float64 {
	return mtfDailyClosesAt(daily, time.Now())
}

// mtfDailyClosesAt — чистая версия фильтра старшего ТФ с подставляемым временем.
// Незавершённый сегодняшний дневной бар отбрасываем: иначе HTF-фильтр « repaint'ит »
// тренд внутри дня и live-решения расходятся с бэктестом.
func mtfDailyClosesAt(daily []moex.Candle, now time.Time) []float64 {
	msk := time.FixedZone("MSK", 3*60*60)
	todayStart := time.Date(now.In(msk).Year(), now.In(msk).Month(), now.In(msk).Day(), 0, 0, 0, 0, msk)
	out := make([]float64, 0, len(daily))
	for _, d := range daily {
		if d.Begin.In(msk).Before(todayStart) {
			out = append(out, d.Close)
		}
	}
	return out
}

// runTrade — автоторговый цикл: каждые refresh делает Cycle до отмены ctx.

func runTrade(ctx context.Context, src CandleSource, ind interface{}, stocks []Stock, e *Engine,
	refresh time.Duration, interval, daysBack int, buyBuf, sellBuf float64) {

	log.Printf("[engine] автоторговля запущена: брокер %s, цикл %v", e.br.Name(), refresh)
	e.restoreBehaviorHistory(ctx, src, stocks, time.Now())
	var preparedDaily sandboxDailyQuoteBatch
	nightSkipLogged := false
	nightCycles := 0
	var metadataWarmup sandboxMetadataWarmup
	for {
		select {
		case <-ctx.Done():
			log.Printf("[engine] остановка")
			return
		default:
		}
		cycleCtx := ctx
		if len(preparedDaily.observations) > 0 {
			cycleCtx = context.WithValue(ctx, sandboxDailyQuoteKey{}, preparedDaily)
			preparedDaily = sandboxDailyQuoteBatch{}
		}
		// Ночной пропуск холостых циклов (24.10.2026, разбор «регресса»: 320 МБ
		// лога в сутки, треть из них — ночная оценка 112 бумаг по стоящим
		// котировкам). Биржа закрыта (пн–пт 10:00–22:45 МСК) и торговать нечего
		// (нет позиций и рабочих заявок) — полный Cycle бессмысленен: котировки
		// стоят, входы/выходы невозможны. При необходимости сверяем счёт и
		// до открытия читаем дневную историю. При появлении позиции или заявки
		// обычный цикл возобновляется немедленно.
		now := time.Now()
		if s := e.sessionSchedule; s != nil && s.reviewedSessionHours && !risk.MarketOpen(now) {
			s.refreshWithClock(time.Now)
			now = time.Now()
		}
		if e.maintainClosedMarket(ctx, src, stocks, now) {
			metadataWarmup.prepare(ctx, src, now, interval, daysBack, e.cfg.MTFBreakout, e.sessionSchedule.behaviorPreparationWindow(now))
			nightCycles++
			if nightCycles%nightStateSaveCycles == 0 {
				e.saveState() // персистентность состояния (останов/сбои не теряют день)
			}
			if !nightSkipLogged {
				log.Printf("[engine] нет открытого торгового окна и позиций — полные циклы оценки возобновятся при открытии окна или появлении позиции/заявки")
				nightSkipLogged = true
			}
			select {
			case <-ctx.Done():
				log.Printf("[engine] остановка")
				return
			case <-time.After(refresh):
			}
			continue
		}
		nightSkipLogged = false
		// Спиннер в стиле OpenAI (Codex CLI): на время цикла движка рисуем `⠙ Анализ
		// рынка…`, по завершении — dim-итог «готово за N с». Лог-строки цикла не
		// ломают анимацию: oaiWriter стирает спиннер перед каждой строкой лога.
		started := time.Now()
		sp := oaiStartSpinner("анализ рынка")
		// Цикл — в отдельной горутине: watchdog ниже не даст зависшему Cycle (сетевой
		// вызов без дедлайна) остановить торговлю навсегда. Паника в цикле тоже не
		// проскакивает мимо лога: дамп стеков + завершение (рестарт = чистое состояние).
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer func() {
				if r := recover(); r != nil {
					buf := make([]byte, 1<<20)
					n := runtime.Stack(buf, true)
					dump := fmt.Sprintf("стеки-цикла-%s.txt", time.Now().Format("20060102-150405"))
					_ = os.WriteFile(dump, buf[:n], 0o644)
					log.Printf("[engine] ПАНИКА в цикле: %v — стеки горутин: %s, процесс завершается", r, dump)
					sp.Stop("● анализ рынка — ПАНИКА цикла, процесс завершается")
					os.Exit(1)
				}
			}()
			if !e.maintainSandboxCandleGap(cycleCtx, src, time.Now) {
				e.Cycle(cycleCtx, src, ind, stocks, interval, daysBack, buyBuf, sellBuf)
			}
		}()
		select {
		case <-done:
		case <-time.After(maxCycleStuck):
			buf := make([]byte, 4<<20)
			n := runtime.Stack(buf, true)
			dump := fmt.Sprintf("стеки-цикла-%s.txt", time.Now().Format("20060102-150405"))
			_ = os.WriteFile(dump, buf[:n], 0o644)
			log.Printf("[engine] КРИТИЧЕСКАЯ ОШИБКА: цикл не завершился за %v (старт %s) — зависший вызов. "+
				"Стеки всех горутин: %s. Завершаю процесс: перезапуск восстановит состояние и продолжит торговлю.",
				maxCycleStuck, started.Format("15:04:05"), dump)
			sp.Stop("● анализ рынка — ЦИКЛ ЗАВИС, процесс завершается")
			os.Exit(1)
		}
		sp.Stop(fmt.Sprintf("● анализ рынка — готово за %.1fs", time.Since(started).Seconds()))
		busy := e.busyTrading() || e.requiresReconciliation()
		now = time.Now()
		delay := tradeCycleDelay(src, refresh, started, now, busy, e.tradingMarketOpen(now), e.CycleObservation())
		preparedDaily = waitForTradeCycle(ctx, src, stocks, now.Add(delay), interval, e.cfg.HTFBars, e.cfg.MTFBreakout)
	}
}
