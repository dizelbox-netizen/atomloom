package main

// Файл engine_cycle.go — прогон движка: Cycle() (основной шаг), скользящие стопы,
// выход до закрытия, риск-размер и цикл реального времени.

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"tradertip/internal/model"
	"tradertip/internal/moex"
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

	cycleStart := time.Now() // для длительности цикла в сайдбаре TUI
	quotes, candlesBy := fetchAllQuotes(ctx, src, ind, stocks, interval, daysBack, buyBuf, sellBuf, e.cfg.TrendBars, e.cfg.HTFBars, e.cfg.H1Bars, e.cfg.MinStopPct, e.cfg.MTFBreakout && interval < 1440, e.cfg.GrindMins, e.cfg.DayCloseEntry)
	// Гард фантомных котировок ДО использования цен: битая свеча источника (глюк/сплит)
	// не должна ни исполняться, ни двигать стопы/оценку позиций.
	e.sanityQuotes(quotes)
	// Сначала обновляем статусы и применяем новые филлы, затем читаем позиции.
	// Иначе reconcile уже подтянул филл из брокера, а refreshWorking применил его
	// к леджеру второй раз.
	e.refreshWorking(ctx)

	posList, err := e.br.Positions()
	if err != nil {
		log.Printf("[engine] позиции: %v", err)
		return
	}
	free, err := e.br.Balance()
	if err != nil {
		log.Printf("[engine] остаток: %v", err)
		return
	}
	// Проактивный контур «план сессии» (живая интеграция): скормить завершённые
	// бары, при смене дня — RollDay с результатом вчерашнего дня, обновить
	// приоритеты бумаг и риск-бюджет дня (до decide() — фильтр видит свежие планы).
	posValue := 0.0
	for _, p := range posList {
		for _, q := range quotes {
			if q.Ticker == p.Ticker && q.Price > 0 {
				posValue += float64(p.Qty) * q.Price
				break
			}
		}
	}
	e.proactiveCycle(quotes, candlesBy, interval, free+posValue, time.Now())
	// Поведенческий слой: раз в торговый день пересчитать priors из дневного
	// контекста (гэп/серия/просадка) против 10-летних паспортов бумаг.
	e.behaviorUpdate(candlesBy, time.Now())
	pos := make(map[string]int, len(posList))
	priceBy := make(map[string]float64, len(quotes))
	for _, p := range posList {
		pos[p.Ticker] = p.Qty
	}
	for _, q := range quotes {
		if q.Price > 0 {
			priceBy[q.Ticker] = q.Price
		}
	}
	// Сверяем средневзвешенные позиции движка с фактическими позициями брокера
	// (защита от дрейфа при частичных исполнениях и ручных сделках).
	e.reconcile(posList)
	// Запоминаем признаки рынка по бумагам последнего цикла — для сделок, открытых
	// в этом цикле (индикаторы на момент входа идут в запись сделки для самообучения).
	e.mu.Lock()
	// Широта рынка последнего цикла — снимок контекста сделки (атрибуция): та же
	// метрика, что в risk-офф фильтре широты (decide: доля бумаг с индикаторами
	// выше своего тренда), но считается КАЖДЫЙ цикл независимо от включённости
	// фильтра — иначе в сделках был бы контекст только при cfg.BreadthMin > 0.
	var brUp, brTot int
	for _, q := range quotes {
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
		if q.Price > 0 && !q.SanityBad {
			e.prevPrice[q.Ticker] = q.Price // последняя известная ВАЛИДНАЯ цена (фантомные не запоминаем)
		}
	}
	if brTot > 0 {
		e.prevBreadth = float64(brUp) / float64(brTot)
		e.prevBreadthOK = true
	}
	e.mu.Unlock()

	// Forward-метрики качества сигналов: проверяем открытые входы по текущей цене
	// (достигли целевой прибыли / ушли к стопу / истёк горизонт).
	if e.sigTr != nil {
		e.sigTr.Refresh(priceBy, time.Now())
	}

	// Заявки, «висящие» в работе дольше 30 минут или оставшиеся к покупке после
	// 18:30 МСК, снимаем через брокера и убираем из списка.
	e.expireWorking(ctx, time.Now())

	now := time.Now()

	// Адаптация: новый торговый день сбрасывает серию убытков (анти-мартингейл не
	// «висит» на вчерашних потерях). Каждый цикл дёшев — меняется только день.
	if e.ad != nil {
		e.ad.onDayStart(now)
	}

	// Средства, зарезервированные активными заявками на покупку у брокера
	// («в работе»/«частично исполнена»): их нельзя потратить на новые заявки.
	// При этом они всё ещё на счёте и учитываются в общем капитале для просадки.
	reserved := e.Reserved()
	// Капитал = свободные + стоимость позиций — для учёта дневной просадки.
	// Позицию без текущей котировки оцениваем по последней известной цене
	// (prevPrice), а не в 0: транзиентный сбой котировки не должен превращаться
	// в фантомную дневную просадку и останавливать робота.
	// holdings — знаковая рыночная стоимость позиций: лонг увеличивает equity,
	// шорт уменьшает его на текущую стоимость обязательства. Брокерский cash часто
	// уже содержит proceeds от короткой продажи; если сложить его только с лонгами,
	// при шортах получилось бы «воздушное» equity.
	holdings := 0.0
	e.mu.Lock()
	for t, qty := range pos {
		price := priceBy[t]
		if price <= 0 {
			price = e.prevPrice[t]
		}
		holdings += float64(qty) * price
	}
	e.mu.Unlock()
	e.rk.Update(free+holdings, now)
	canEnter := e.rk.CanEnter(now)
	// Открытые шорты тоже занимают маржу. Брокерский cash часто включает proceeds
	// от короткой продажи; без вычета Robot мог использовать эти деньги повторно и
	// нарастить gross exposure сверх разрешенного плеча. Для live это консервативная
	// оценка, для paper — корректная.
	shortMargin := 0.0
	shortNotional := 0.0
	e.mu.Lock()
	for t, qty := range pos {
		if qty >= 0 {
			continue
		}
		price := priceBy[t]
		if price <= 0 {
			price = e.prevPrice[t]
		}
		if price > 0 {
			shortNotional += float64(-qty) * price
			shortMargin += shortNotional / e.ShortLeverageLocked()
		}
	}
	e.mu.Unlock()
	// Брокерский остаток часто включает выручку от короткой продажи. Она уже
	// обеспечена займом: нельзя считать и выручку, и текущую стоимость шорта
	// доступной для новых заявок. Вычитаем обеспеченное плечо и сам номинал займа.
	spendable := free - reserved - shortNotional - shortMargin
	// Полный депозит (equity): свободные средства + знаковая стоимость позиций.
	// Шорт уменьшает equity на текущую стоимость обязательства; это не дает
	// использовать proceeds от короткой продажи второй раз при риск-сайте.
	total := free + holdings

	e.mu.Lock()
	lastTrade := make(map[string]time.Time, len(e.lastTrade))
	for k, v := range e.lastTrade {
		lastTrade[k] = v
	}
	// Возраст позиций и метки повторного входа — для гейтов decide():
	// PosSince — возраст позиции (молчание grind-триггера для свежей позиции),
	// ReentryAbove — цена прибыльного выхода сегодня, выше которой повторный вход
	// разрешён несмотря на «боковик»/cooldown.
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
		// Справочный сигнал ИИ-модуля (Блоки 4/5): он работает независимым фоном и не
		// управляет заявками, но его рекомендацию показываем в debug-логе рядом с
		// композитным баллом, чтобы было видно расхождение «что говорит набор vs ИИ».
		if debugEnabled && e.ai != nil {
			if r := e.ai.RecommendationByTicker(q.Ticker); r != nil {
				mx := "нет"
				if r.Trained {
					mx = "обучена"
				}
				debugf("[ИИ] %s: сигнал=%s увер=%.2f (b=%.2f/s=%.2f/h=%.2f) цена=%.2f цель=%.2f стоп=%.2f модель=%s",
					q.Ticker, r.Action, r.Confidence, r.Probs.Buy, r.Probs.Sell, r.Probs.Hold,
					r.Price, r.TargetPrice, r.StopLoss, mx)
			}
		}
	}

	// Самообучаемый анализатор: применяем его смещения к котировкам.
	// Общие методы — те же для движка и web-дашборда (см. applyModelToQuotes).
	e.applyModelToQuotes(quotes, now)

	// Эффективная конфигурация: runtime-переключатель шортов (e.short) перекрывает
	// стартовый cfg.Short, чтобы тумблер в интерфейсе вступал в силу немедленно.
	effCfg := e.cfg
	// Правила «ведения по ветвям» и карта одноразовых частичных выходов: карта
	// передаётся по ссылке — отметки в decide() сразу видны движку (этап 3 ТЗ).
	effCfg.ProactiveRules = e.proactiveRules
	effCfg.ProactiveScaled = e.proactScaled
	effCfg.ProactivePeak = e.s2Peak
	effCfg.BehaviorPriors = e.behPriors
	effCfg.Short = e.ShortEnabled()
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
	blocked := map[string]bool{}
	if e.ad != nil {
		for i := range quotes {
			q := &quotes[i]
			if e.ad.blocked(q.Ticker) {
				blocked[q.Ticker] = true
				q.traceBlocked = true // для трассировки решения (см. traceDesc)
			}
		}
	}
	effCfg.BlockedTickers = blocked
	// Журнал отклонений входов (причины гейтов для UI, /api/adaptive).
	effCfg.NoteReject = e.noteReject
	// Активные unfilled заявки занимают слоты топ-N так же, как позиции. Иначе
	// несколько лимитных заявок в работе могли обойти MaxPositions/MaxShorts.
	e.mu.Lock()
	activeLongs, activeShorts := 0, 0
	seenActive := map[string]bool{}
	for _, p := range e.pending {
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
	// Покупки по рекомендации ИИ: помечаем котировки, по которым ИИ-модуль (обученная
	// модель) сейчас даёт BUY с уровнем цели, и запоминаем его тейк-профит. Движок
	// ставит такому лонгу цель по правилам ИИ (см. trailStops), а не по общему 2×стоп.
	if e.ai != nil {
		for i := range quotes {
			q := &quotes[i]
			if r := e.ai.RecommendationByTicker(q.Ticker); r != nil {
				// Сильный BUY ИИ-модуля (высокая уверенность): по выбору пользователя разрешает
				// вход даже при негативном технофоне (см. composite-gate в decide) и не даёт
				// негативному bias модели придержать покупку (см. applyModelToQuotes).
				q.AIStrongBuy = r.Trained && r.Action == "BUY" && r.Confidence >= aiStrongBuyConf
				if r.Trained && r.Action == "BUY" && r.TargetPrice > 0 {
					q.AIDriven = true
					q.AITarget = r.TargetPrice
				}
			}
			// Пер-тикерная историческая точность ИИ ([T320] пункт 5): штампуется в
			// котировку для decide() (гейт AIEarlyMinAcc) и applyRiskToBuy (вес
			// размера байпаса) — Engine в decide() недоступен, как и для AIStrongBuy.
			if acc, n, ok := e.ai.TickerAccuracy(q.Ticker); ok {
				q.AIAcc = acc
				q.AIAccN = n
			}
		}
	}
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
	e.gateMu.Lock()
	acts := decide(effCfg, quotes, pos, spendable, total, e.br.Lot, lastTrade, now, avgp, scaled, hurdle, winPk, e.gateCtx, e.tuneP)
	e.gateMu.Unlock()
	// Ребаланс-гистерезис: не подрезаем позицию, которую САМИ только что наращивали
	// (VSEH 01.10: докупка 1043 шт, через 40 секунд собственный ребаланс срезал
	// 455 — чистый churn на издержках; сетапу нужна пауза, чтобы проявиться).
	// Защитные выходы/стопы не трогаются — фильтр только «ребаланс»-действий.
	if e.cfg.RebalanceQuiet > 0 {
		acts = e.filterFreshRebalance(acts, now)
	}
	e.mu.Lock()
	e.scaled = scaled
	e.winPeak = winPk
	e.mu.Unlock()

	// Поток решений: снимок котировок/состояния/действий — сырьё для
	// детерминистического реплея и перебора конфигураций на истории.
	if e.stream != nil {
		e.recordCycle(quotes, acts, pos, spendable, total, hurdle, avgp, winPk, scaled, lastTrade, now)
	}

	// Внутридневной режим «максимального выхода до закрытия дня»: в зоне фиксации
	// прибыли сметаем рыночной ценой прибыльные позиции (убыточным даём шанс), а с
	// наступлением жёсткого реза закрываем все удерживаемые позиции, кроме разрешённых
	// держать через ночь и тех, что уже закрываются в этом цикле.
	// ExitOverdue дополнительно срабатывает и ВНЕ торговой сессии (после 22:45 либо
	// при рестарте после закрытия): невыкупленные вовремя внутридневные позиции —
	// гарантированно продаём, а не оставляем через ночь.
	if e.iday != nil && (e.iday.ProfitExitZone(now) || e.iday.ExitOverdue(now)) {
		acts = e.eodExit(now, pos, quotes, acts)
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

	// «Слой наблюдения» (trade execution layer): дискреционные рекомендации (новые
	// лонг/шорт, сигнальные выходы) не исполняем сразу, а берём под наблюдение и
	// исполняем после подтверждения (N циклов подряд + минимальное время). Защитные
	// действия (стоп/тейк/контроль прибыли/жёсткий рез) идут в обход — всегда мгновенно.
	acts = e.applyExecObservation(now, pos, acts)

	// Сначала исполняем выходы, затем приоритет «голубых фишек». Без этого
	// приоритетная покупка могла обогнать неприоритетный стоп/тейк и временно
	// увеличить экспозицию вместо сокращения.
	sortActionsForExecution(acts, pos)

	// Закрыт ли рынок сейчас — вне торговой сессии подавляем шумные построчные
	// «пропуск …: рынок закрыт» (они дублируются для каждой бумаги в каждом цикле).
	marketClosed := !risk.MarketOpen(now)
	// entryFree — остаток свободных средств внутри этого цикла. Без последовательного
	// резервирования несколько заявок рассчитывались от одного и того же free и могли
	// вместе превысить доступный капитал.
	entryFree := spendable
	entryDeposit := free + holdings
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
	for i := range acts {
		a := &acts[i]
		isLongEntry := isNewEntry(*a, pos[a.Ticker])
		// Выход количеством меньше одного лота исполнить нельзя: брокер отклонит
		// заявку («меньше одного лота»), а каждая попытка накручивала счётчик
		// ошибок заявок и включала паузу новых входов (FESH 05.10.2026: хвост
		// 9 шт при лоте 10 — 40 отказов стоп-лосса подряд после частичного филла).
		// Такой хвост не продаём вовсе: один раз в час подсказываем закрыть его
		// вручную; после докупки целого лота выход снова станет исполнимым.
		if !isLongEntry && e.exitBelowLot(*a, pos[a.Ticker]) {
			continue
		}
		// Kill-switch выходов (ExitRejectHalt, аудит 22.10.2026): при стопе повторов
		// не перевыставляем одну и ту же отклонённую заявку каждый цикл (AVAN:
		// шторм 3171 заявок с кодом 30079). CRITICAL-лог сделан при включении стопа.
		if !isLongEntry && isExitAction(*a, pos) {
			if halted, _ := e.ExitHalted(a.Ticker); halted {
				debugf("[engine] пропуск %s %s: повторы выхода остановлены (kill-switch, до конца дня)", a.Ticker, arrow(a.IsBuy))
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
					continue
				}
			}
			// Кратковременный кулдаун после отказа «недостаточно средств/активов» (30034/30042):
			// переоценённую из-за запаздывающего cash покупку не перевыставляем каждый цикл
			// (иначе день превращается в спам отклонённых заявок — 29.09: 112/127 отказов).
			if t, ok := e.entryDeniedUntil(a.Ticker); ok && now.Before(t) {
				debugf("[engine] пропуск %s %s: недостаточно средств (кулдаун до %v)", a.Ticker, arrow(a.IsBuy), t.Round(time.Second))
				continue
			}
			// Подтверждённый «фантом» — движок числит позицию по тикеру, а брокер бумаг не
			// держит (см. reconcilePhantomForRejectedProtect): новые входы по такому тикеру
			// не открываем, пока расхождение не рассосётся. Иначе входили бы в бумагу, из
			// которой защитные продажи физически не выходят (30034) — TGKA/FLOT 28.09.
			if e.phantomBlocked(a.Ticker) {
				e.reconcilePhantom(a.Ticker)
				if e.phantomBlocked(a.Ticker) {
					log.Printf("[engine] пропуск %s %s: подтверждённое расхождение брокер/леджер (фантом) — входы по тикеру заблокированы до устранения",
						a.Ticker, arrow(a.IsBuy))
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
						a.Ticker, arrow(a.IsBuy), e.entryCount, entryLimit)
				}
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
				continue
			}
			// Противофоновые входы: не более одного на тикер в день (риск-контроль).
			if a.Contrarian {
				tk := a.Ticker
				day := now.In(risk.MSK).Format("2006-01-02")
				if e.contrarianDay == nil {
					e.contrarianDay = map[string]string{}
				}
				if e.contrarianDay[tk] == day {
					log.Printf("[engine] пропуск %s: противофоновый вход уже был сегодня (лимит 1/день на тикер)", tk)
					continue
				}
			} // Квота ячеек ([квота ячеек]; 27.10.2026): не более CellPilotQuota
			// пилотных проб запрещённых ячеек самонастройки в день.
			if a.CellPilot && e.cellPilotQuotaExhausted(now) {
				log.Printf("[engine] пропуск %s: дневная квота пилотных проб запрещённых ячеек исчерпана (%d)", a.Ticker, e.cfg.CellPilotQuota)
				continue
			} // Пилот-тренд (включая нано-каскад): не более TrendPilotMaxDay урезанных
			// входов в день ([пилот-тренд]; решение владельца 22.10.2026; каскад 24.10).
			if (a.TrendPilot || a.TrendPilotNano) && e.pilotQuotaExhausted(now) {
				log.Printf("[engine] пропуск %s: дневной лимит пилот-тренд входов исчерпан (%d)", a.Ticker, e.cfg.TrendPilotMaxDay)
				continue
			} // Пилот-боковик: не более SidePilotMaxDay урезанных mean-reversion входов в день
			// ([пилот-боковик]; 23.10.2026).
			if a.SidePilot && e.sidePilotQuotaExhausted(now) {
				log.Printf("[engine] пропуск %s: дневной лимит пилот-боковик входов исчерпан (%d)", a.Ticker, e.cfg.SidePilotMaxDay)
				continue
			} // ИИ-конфирм: не более AIPilotConfirmMaxDay урезанных входов в день
			// ([ИИ-конфирм]; 27.10.2026).
			if a.AIConfirm && e.aiConfirmQuotaExhausted(now) {
				log.Printf("[engine] пропуск %s: дневной лимит ИИ-конфирм входов исчерпан (%d)", a.Ticker, e.cfg.AIPilotConfirmMaxDay)
				continue
			} // Шорт-пилот: не более ShortPilotMaxDay урезанных шортов в день
			// ([шорт-пилот]; 27.10.2026).
			if a.ShortPilot && e.shortPilotQuotaExhausted(now) {
				log.Printf("[engine] пропуск %s: дневной лимит шорт-пилот входов исчерпан (%d)", a.Ticker, e.cfg.ShortPilotMaxDay)
				continue
			}
			// Внутридневной режим: новые входы разрешены только в торговые часы и
			// вне зоны запрета перед закрытием.
			if e.iday != nil {
				if ok, why := e.iday.EntryAllowed(now); !ok {
					log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), why)
					continue
				}
			}
			// Пауза после недавнего убыточного закрытия (стоп-лосс): не входим повторно
			// в только что «слитую» бумагу (защита от «покупки падающего ножа»).
			// Самонастройка может удлинить паузу множителем ячейки контекста.
			cooldown := e.cfg.AfterLossCooldown
			if cooldown > 0 {
				if th := e.tuneThresholds(qByT[a.Ticker], now); th.CooldownMult > 1.001 {
					cooldown = time.Duration(float64(cooldown) * th.CooldownMult)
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
						continue
					}
				} else {
					log.Printf("[engine] пропуск %s %s: недавний стоп-лосс (%v назад) — повторный вход запрещён на %v",
						a.Ticker, arrow(a.IsBuy), ago.Round(time.Second), cooldown)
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
					continue
				}
			}
			// Монте-Карло при входе (B5, живая интеграция — зеркало корзины):
			// P(стоп раньше тейка) выше порога — заявка не ставится; иначе масштаб
			// размера. MCSim=0 (дефолт) — гейт молчит. После Filter, до исполнения.
			if e.cfg.Proactive != nil && a.ProactMul > 0 && e.cfg.ProactiveCfg != nil && e.cfg.ProactiveCfg.MCSim > 0 {
				br := e.cfg.Proactive.BranchByID(a.Ticker, a.ProactBranch)
				stopDist := a.StopDist
				if stopDist <= 0 && e.cfg.MinStopPct > 0 {
					stopDist = e.cfg.MinStopPct
				}
				rej, sc, pStop := proactiveMC(e.cfg.ProactiveCfg, candlesBy[a.Ticker], a.Price, br, stopDist, isLongEntry,
					uint64(now.UnixNano())^uint64(len(a.Ticker))<<32)
				e.cfg.Proactive.NoteMC(pStop, rej)
				if rej {
					log.Printf("[план-дня] %s: MC-гейт отклонил вход (P(стоп)=%.2f > %.2f)", a.Ticker, sc, e.cfg.ProactiveCfg.MCMaxPStop)
					continue
				}
				if sc < 1 {
					debugf("[план-дня] %s: MC-масштаб размера ×%.0f%% (P(стоп)=%.2f)", a.Ticker, sc*100, sc)
					a.ProactMul *= sc
				}
			}
			if isLongEntry {
				*a = applyRiskToBuy(e, *a, quotes, entryFree, entryDeposit)
			} else {
				// Открытие шорта: точный размер по маржевому движку риска.
				*a = applyRiskToShort(e, *a, quotes, entryFree, entryDeposit)
			}
			if a.Shares <= 0 {
				continue
			}
			// Лифтим цену до резерва: live ask может быть выше расчетного BuyLimit.
			// Иначе резерв был по старой цене, а реальная заявка могла превысить его.
			*a = e.livePriceLift(*a)
			capEntryToRisk(e, a, entryDeposit)
			if a.Shares <= 0 {
				continue
			}
			reserve := entryCashReserve(e, a, entryFree)
			if reserve <= 0 {
				continue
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
		if e.isManual() {
			e.propose(*a) // ручной режим: выводим в список на подтверждение — без лимита
		} else {
			// Жёсткий рез к закрытию дня (EODExit) — гарантированный рыночный выход:
			// дедупликацию не применяем. Рабочая лимитка по тикеру вполне могла НЕ
			// исполниться (остаток = вся позиция), а дедупликация посчитала бы «заявка
			// уже покрывает позицию» и проглотила бы рез — позиция ушла бы на ночь,
			// а EOD-цикл после закрытия рынка уже не повторится. Поэтому отменяем
			// конфликтующую заявку и ставим свежую рыночную продажу.
			if !a.EODExit {
				skip, note := e.dedupeWorking(a, pos[a.Ticker])
				if skip {
					entryFree += lastEntryReserve
					log.Printf("[engine] пропуск %s %s: %s", a.Ticker, arrow(a.IsBuy), note)
					continue
				}
				if note != "" {
					log.Printf("[engine] %s", note)
				}
			} else if w := e.workingFor(a.Ticker, a.IsBuy); w != nil {
				debugf("[engine] EOD-рез %s: отменяю неисполнившуюся рабочую заявку %q и выхожу рыночной", a.Ticker, w.Reason)
				e.replaceOrder(w)
			}
			// Глобальный лимит частоты покупок в АВТОТОРГОВЛЕ: не более одной заявки
			// на покупку в секунду. Ручные сделки (по кнопкам в веб-интерфейсе) лимит
			// не касается.
			if a.IsBuy && !e.buyAllowed() {
				entryFree += lastEntryReserve
				log.Printf("[engine] пропуск покупки %s: задержка между заявками ещё не истекла (%v)", a.Ticker, minBuyInterval)
				continue
			}
			// Позиции ИИ-агента движок не закрывает и не ведёт (filterAgentOwned
			// подавляет закрытия/входы на чужих тикерах) — управляет сам агент.
			if !e.filterAgentOwned(*a) {
				continue
			}
			if err := e.place(ctx, *a, nil); err != nil { // создаём заявку на счёте через API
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
					continue
				}
				entryFree += lastEntryReserve
				log.Printf("[engine] %v", err)
			} else if isLongEntry {
				// Заявка нового входа успешно размещена. tuneIdleEntry — счётчик
				// входов дня для контура ослабления простоя (IdleRelax): безусловно,
				// иначе при MaxEntriesDay=0 контур считал бы день «простойным».
				// entryCount — только при включённом дневном лимите.
				e.mu.Lock()
				e.tuneIdleEntry++
				if e.cfg.MaxEntriesDay > 0 {
					e.entryCount++
				}
				if a.Contrarian {
					if e.contrarianDay == nil {
						e.contrarianDay = map[string]string{}
					}
					e.contrarianDay[a.Ticker] = now.In(risk.MSK).Format("2006-01-02")
					log.Printf("[engine] ПРОТИВОФОНОВЫЙ вход %s: сильный сигнал ИИ против техфона, размер урезан ×%.0f%%",
						a.Ticker, e.cfg.AIEarlyRelaxSize*100)
				}
				if a.TrendPilot || a.TrendPilotNano {
					e.pilotCount++
					size := e.cfg.TrendPilotSize
					label := "ПИЛОТ-ТРЕНД"
					if a.TrendPilotNano {
						size = e.cfg.TrendPilotNanoSize
						label = "ПИЛОТ-ТРЕНД (нано)"
					}
					log.Printf("[engine] %s вход %s: режим «тренд» при слабом фоне, размер ×%.0f%% (%d/%d за день)",
						label, a.Ticker, size*100, e.pilotCount, e.cfg.TrendPilotMaxDay)
				}
				if a.CellPilot {
					e.cellPilotCount++
					log.Printf("[engine] КВОТА-ЯЧЕЕК вход %s: пилотная проба запрещённой ячейки, размер ×%.0f%% (%d/%d за день)",
						a.Ticker, e.cfg.TrendPilotSize*100, e.cellPilotCount, e.cfg.CellPilotQuota)
				}
				if a.SidePilot {
					e.sidePilotCount++
					log.Printf("[engine] ПИЛОТ-БОКОВИК вход %s: mean-reversion в боковике, размер ×%.0f%% (%d/%d за день)",
						a.Ticker, e.cfg.SidePilotSize*100, e.sidePilotCount, e.cfg.SidePilotMaxDay)
				}
				if a.AIConfirm {
					e.aiConfirmCount++
					log.Printf("[engine] ИИ-КОНФИРМ вход %s: двойное подтверждение ИИ в боковике/запрёте ячейки, размер ×%.0f%% (%d/%d за день)",
						a.Ticker, e.cfg.AIPilotConfirmSize*100, e.aiConfirmCount, e.cfg.AIPilotConfirmMaxDay)
				}
				if a.ShortPilot {
					e.shortPilotCount++
					log.Printf("[engine] ШОРТ-ПИЛОТ вход %s: сильный SELL ИИ, размер ×%.0f%% (%d/%d за день)",
						a.Ticker, e.cfg.ShortPilotSize*100, e.shortPilotCount, e.cfg.ShortPilotMaxDay)
				}
				e.mu.Unlock()
			}
			// Проактивный контур «план сессии»: учёт разрешённого входа (бюджет дня,
			// статистика ветки) + ветка/множитель ждут исполнения (пришиваются к
			// леджеру на первом филле — proactStampPending).
			if e.cfg.Proactive != nil && a.ProactMul > 0 {
				e.cfg.Proactive.OnEntry(a.Ticker, e.cfg.Proactive.BranchByID(a.Ticker, a.ProactBranch))
				e.mu.Lock()
				if e.proactBranchPending == nil {
					e.proactBranchPending = map[string]string{}
					e.proactMulPending = map[string]float64{}
				}
				e.proactBranchPending[a.Ticker] = a.ProactBranch
				e.proactMulPending[a.Ticker] = a.ProactMul
				if a.ProactBranch != "" && e.cfg.ProactBranches != nil {
					e.cfg.ProactBranches[a.Ticker] = a.ProactBranch
				}
				e.mu.Unlock()
				if a.ProactBranch != "" {
					log.Printf("[план-дня] вход %s через ветку %s (множитель размера ×%.0f%%)", a.Ticker, a.ProactBranch, a.ProactMul*100)
				} else {
					log.Printf("[план-дня] вход %s вне веток плана — мягкий режим, множитель ×%.0f%%", a.Ticker, a.ProactMul*100)
				}
			}
		}
	}
	// Защитные лимитные продажи после покупок: выставляем по открытым длинным позициям,
	// снимаем по закрытым. Выполняется в конце каждого цикла — сразу после исполнения
	// заявок на покупку (см. engine_protect.go).
	e.ensureProtects()
	// Защитные уровни, порученные ИИ-агентом для своих позиций (поручение агента,
	// не движковая стратегия — позиции агента движок иначе не ведёт).
	e.CheckAgentProtects(now)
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
	var conPosTotal float64
	for t, lp := range e.ledger {
		if px := priceBy[t]; px > 0 && lp.qty != 0 {
			conPosTotal += px * float64(lp.qty)
		}
	}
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
	con := ConStats{At: now, Free: free, Total: conPosTotal + free, CycleDur: time.Since(cycleStart),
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
		con.PosPx = append(con.PosPx, priceBy[t])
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
// Счётчик (успешно размещённые заявки входа, engine_cycle.go::place) ведётся на
// торговый день по МСК и сбрасывается на смене даты; выключен при MaxEntriesDay=0.
func (e *Engine) entryQuotaExhausted(now time.Time) bool {
	return e.entryQuotaExhaustedLimit(now, e.cfg.MaxEntriesDay)
}

// entryQuotaExhaustedLimit — то же с перекрытым лимитом самонастройки
// (EntriesDaySub ячейки контекста тикера действия; лимит клампится к ≥1).
func (e *Engine) entryQuotaExhaustedLimit(now time.Time, limit int) bool {
	if e.cfg.MaxEntriesDay <= 0 {
		return false
	}
	if limit < 1 {
		limit = 1
	}
	dn := now.In(risk.MSK).Format("2006-01-02")
	if dn != e.entryCountDay {
		e.entryCountDay = dn
		e.entryCount = 0
	}
	return e.entryCount >= limit
}

// dayLosersExceeded — сработал ли дневной circuit breaker (MaxDailyLosers):
// число закрытых убыточных сделок текущего дня (МСК) достигло порога.
// 0 — выключено. Сброс на смене даты — зеркально entryQuotaExhaustedLimit.
func (e *Engine) dayLosersExceeded(now time.Time) bool {
	if e.cfg.MaxDailyLosers <= 0 {
		return false
	}
	dn := now.In(risk.MSK).Format("2006-01-02")
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.dayLosersDay != dn {
		e.dayLosersDay = dn
		e.dayLosers = 0
	}
	return e.dayLosers >= e.cfg.MaxDailyLosers
}

// pilotQuotaExhausted — дневной лимит пилот-тренд входов ([пилот-тренд];
// 22.10.2026): не более cfg.TrendPilotMaxDay за сутки по МСК (зеркально
// entryQuotaExhaustedLimit; лимит ≤0 — без ограничения).
func (e *Engine) pilotQuotaExhausted(now time.Time) bool {
	dn := now.In(risk.MSK).Format("2006-01-02")
	if dn != e.pilotCountDay {
		e.pilotCountDay = dn
		e.pilotCount = 0
	}
	return e.cfg.TrendPilotMaxDay > 0 && e.pilotCount >= e.cfg.TrendPilotMaxDay
}

// sidePilotQuotaExhausted — дневной лимит пилот-боковик входов ([пилот-боковик];
// 23.10.2026): не более cfg.SidePilotMaxDay за сутки по МСК (зеркально
// pilotQuotaExhausted; лимит ≤0 — без ограничения).
func (e *Engine) sidePilotQuotaExhausted(now time.Time) bool {
	dn := now.In(risk.MSK).Format("2006-01-02")
	if dn != e.sidePilotCountDay {
		e.sidePilotCountDay = dn
		e.sidePilotCount = 0
	}
	return e.cfg.SidePilotMaxDay > 0 && e.sidePilotCount >= e.cfg.SidePilotMaxDay
}

// cellPilotQuotaExhausted — дневная квота пилотных проб запрещённых ячеек
// самонастройки ([квота ячеек]; 27.10.2026): не более cfg.CellPilotQuota за
// сутки по МСК (зеркально pilotQuotaExhausted; лимит ≤0 — без ограничения).
func (e *Engine) cellPilotQuotaExhausted(now time.Time) bool {
	dn := now.In(risk.MSK).Format("2006-01-02")
	if dn != e.cellPilotCountDay {
		e.cellPilotCountDay = dn
		e.cellPilotCount = 0
	}
	return e.cfg.CellPilotQuota > 0 && e.cellPilotCount >= e.cfg.CellPilotQuota
}

// aiConfirmQuotaExhausted — дневной лимит ИИ-конфирм входов ([ИИ-конфирм];
// 27.10.2026): не более cfg.AIPilotConfirmMaxDay за сутки по МСК
// (зеркально пилот-боковику).
func (e *Engine) aiConfirmQuotaExhausted(now time.Time) bool {
	dn := now.In(risk.MSK).Format("2006-01-02")
	if dn != e.aiConfirmCountDay {
		e.aiConfirmCountDay = dn
		e.aiConfirmCount = 0
	}
	return e.cfg.AIPilotConfirmMaxDay > 0 && e.aiConfirmCount >= e.cfg.AIPilotConfirmMaxDay
}

// shortPilotQuotaExhausted — дневной лимит шорт-пилот входов ([шорт-пилот];
// 27.10.2026): не более cfg.ShortPilotMaxDay за сутки по МСК.
func (e *Engine) shortPilotQuotaExhausted(now time.Time) bool {
	dn := now.In(risk.MSK).Format("2006-01-02")
	if dn != e.shortPilotCountDay {
		e.shortPilotCountDay = dn
		e.shortPilotCount = 0
	}
	return e.cfg.ShortPilotMaxDay > 0 && e.shortPilotCount >= e.cfg.ShortPilotMaxDay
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
		if q.Error != "" || q.Price <= 0 {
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

func (e *Engine) eodExit(now time.Time, pos map[string]int, quotes []Quote, acts []Action) []Action {
	if e.iday == nil {
		return acts
	}
	// Жёсткий рез по ExitOverdue (а не ExitZone): закрываем ВСЕ внутридневные позиции
	// не только пока рынок открыт в окне реза, но и после закрытия / после рестарта
	// (ExitOverdue учитывает и MarketOpen). Иначе невыкупленные к 22:45 позиции при
	// выходе из сессии или перезапуске остались бы через ночь.
	hard := e.iday.ExitOverdue(now)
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
	// Цена и средняя цена входа каждой позиции — чтобы отличать прибыль после издержек.
	priceBy := map[string]float64{}
	avgBy := map[string]float64{}
	e.mu.Lock()
	for _, q := range quotes {
		if q.Price > 0 {
			priceBy[q.Ticker] = q.Price
		}
	}
	for t, lp := range e.ledger {
		if lp != nil && lp.qty != 0 && lp.avg > 0 {
			avgBy[t] = lp.avg
		}
	}
	e.mu.Unlock()
	// Порог «прибыли» относительно входа: покрыть комиссии/спред/скольжение на вход и выход.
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
		// Диагностика рассогласования брокер/леджер: жёсткий рез идёт по брокерской стороне
		// (pos), но если леджер движка считает позицию по этому тикеру противоположной или
		// пустой — это признак «фантомной» позиции (напр. остаточный шорт SBER 24.09, который
		// движок за день не открывал, но брокер считал открытым и пришлось закрывать на резе).
		e.mu.Lock()
		edQty := 0
		if lp := e.ledger[t]; lp != nil {
			edQty = lp.qty
		}
		e.mu.Unlock()
		if (qty > 0 && edQty <= 0) || (qty < 0 && edQty >= 0) {
			debugf("[интрадей] %s: брокерская позиция %d противоречит леджеру движка (%d) — жёсткий рез по стороне брокера (возможна фантомная/унаследованная позиция)", t, qty, edQty)
		}
		remaining := absQty - closingShares[t]
		if hard {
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
		price, avg := priceBy[t], avgBy[t]
		if price <= 0 || avg <= 0 {
			continue
		}
		if qty < 0 {
			// Прибыль шорта — при падении цены ниже входа (с учётом издержек).
			if price < avg/hurdle {
				debugf("[интрадей] %s: зона фиксации прибыли — закрываю шорт (цена %.2f < цели %.2f с учётом издержек)", t, price, avg/hurdle)
				acts = append(acts, Action{Ticker: t, IsBuy: true, Cover: true, Short: true,
					Shares: remaining, Price: 0, Reason: "фиксация прибыли шорта к закрытию дня"})
			}
			continue
		}
		if price > avg*hurdle {
			debugf("[интрадей] %s: зона фиксации прибыли — продаю позицию (цена %.2f > цели %.2f с учётом издержек)", t, price, avg*hurdle)
			acts = append(acts, Action{Ticker: t, IsBuy: false, Shares: remaining,
				Price: 0, Reason: "фиксация прибыли к закрытию дня"})
		}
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

// capEntryToRisk повторно применяет жесткий лимит позиции после live-лифтинга цены.
// Риск-движок считал размер до того, как стал известен финальный ask/bid.
func capEntryToRisk(e *Engine, a *Action, deposit float64) {
	if a == nil || a.Shares <= 0 || a.Price <= 0 || deposit <= 0 {
		a.Shares = 0
		return
	}
	rc := e.rk.Config()
	limit := rc.MaxPosShare
	if a.Short {
		limit = rc.MaxShortShare
	}
	// EngineConfig.MaxShare — пользовательский предельный размер ОДНОЙ заявки; он должен
	// работать вместе с риск-движком, а не подменяться более мягким риск-лимитом.
	if e.cfg.MaxShare > 0 && (limit <= 0 || e.cfg.MaxShare < limit) {
		limit = e.cfg.MaxShare
	}
	// Жесткий риск-потолок пересчитываем по финальной live-цене: если ask выше
	// расчетной лимитки, прежнее количество может превысить риск на сделку.
	if rc := e.rk.Config(); a.StopDist > 0 && a.Price > 0 && rc.PerTradeRisk > 0 {
		riskCap := int(rc.PerTradeRisk * deposit / (a.Price * a.StopDist))
		if a.Shares > riskCap {
			a.Shares = riskCap
		}
	}
	if limit > 0 {
		maxVal := deposit * limit
		// Лимит доли — на ИТОГОВУЮ позицию, а не на одну заявку: докупка сверх уже
		// открытой позиции не должна выводить её за лимит (VSEH 01.10: вход №1 2.4% +
		// докупка, откалиброванная на полный лимит, = 7.7% → на следующем цикле
		// собственный же ребаланс срезал избыток — пинг-понг «купил→продал»).
		if held := e.heldShares(a.Ticker); held > 0 && a.IsBuy && !a.Short {
			maxVal -= float64(held) * a.Price
		}
		if maxVal < 0 {
			maxVal = 0
		}
		if maxShares := int(maxVal / a.Price); a.Shares > maxShares {
			a.Shares = maxShares
		}
	}
	// Потолок штук на одну заявку (сверхдешёвые бумаги — см. maxSharesPerOrder).
	if a.Shares > maxSharesPerOrder {
		a.Shares = maxSharesPerOrder
	}
	lot := e.br.Lot(a.Ticker)
	if lot < 1 {
		lot = 1
	}
	a.Shares = (a.Shares / lot) * lot
	if a.Shares <= 0 {
		return
	}
	if e.cfg.MinPositionValue > 0 && float64(a.Shares)*a.Price < e.cfg.MinPositionValue {
		a.Shares = 0
	}
}

// entryCashReserve оценивает и при необходимости ужимает заявку до свободных средств.
// Для лонга резервируем полную стоимость с комиссией/спредом/скольжением, для шорта —
// маржу и полную комиссию входа. Возвращает сумму резерва; 0 означает «заявка не проходит».
func entryCashReserve(e *Engine, a *Action, free float64) float64 {
	if a == nil || a.Shares <= 0 || a.Price <= 0 || free <= 0 {
		a.Shares = 0
		return 0
	}
	comm := e.cost.CommissionPct + e.cost.SpreadPct + e.cost.SlippagePct
	var perShare float64
	if a.Short {
		// Источник истины по плечу — риск-движок: именно он рассчитал ShortSize.
		// Для шорта резерв делаем консервативно: считаем маржу от лимитной цены,
		// хотя sell-fill обычно ниже, а полную комиссию — от той же базы.
		rc := e.rk.Config()
		lev := rc.ShortLeverage
		if lev < 1 {
			lev = 1
		}
		perShare = a.Price/lev + a.Price*comm
	} else {
		// Для лонга используем точную fill-цену: spread/slippage и комиссия
		// усиливают друг друга, а не просто складываются.
		longFill := e.cost.FillPrice(a.Price, true)
		perShare = longFill * (1 + e.cost.CommissionPct)
	}
	lot := e.br.Lot(a.Ticker)
	if lot < 1 {
		lot = 1
	}
	if affordable := int(free / perShare); a.Shares > affordable {
		a.Shares = (affordable / lot) * lot
	}
	if a.Shares <= 0 {
		return 0
	}
	return perShare * float64(a.Shares)
}

// aiAccSizeFactor — множитель размера байпасного входа по исторической точности
// ИИ-модуля по тикеру ([T320] пункт 5): размер ∝ точности. Пол 0.5: точность
// ниже монетки уже отсечена гейтом AIEarlyMinAcc, сюда доходит только ≥0.5.
// Нет данных (acc ≤ 0) — без веса (нейтрально).
func aiAccSizeFactor(acc float64) float64 {
	switch {
	case acc <= 0:
		return 1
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
	for i := range quotes {
		q := &quotes[i]
		if q.Ticker != a.Ticker || q.Price <= 0 {
			continue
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
		if a.Trial && e.cfg.AdvTrialSize > 0 && e.cfg.AdvTrialSize < 1 {
			debugf("[адаптация] %s: пробный вход — размер ×%.0f%%", a.Ticker, e.cfg.AdvTrialSize*100)
			shares = int(float64(shares) * e.cfg.AdvTrialSize)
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
		if (a.AIEarly || a.AIConfirm) && e.ai != nil {
			if acc, n, ok := e.ai.TickerAccuracy(a.Ticker); ok {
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
		if e.ad != nil {
			if sc := e.ad.scale(); sc < 1 {
				debugf("[адаптация] %s: серия убытков активна — размер входа ×%.0f%%", a.Ticker, sc*100)
				shares = int(float64(shares) * sc)
			}
		}
		// Самообучаемая модель уже перевзвешивает вход по историческому эджу сетапа.
		// Это не «угадывание», а контроль размера: сильный позитивный опыт получает
		// больше капитала, сомнительный — меньше.
		if q.ModelFactor > 0 && q.ModelFactor != 1 {
			shares = int(float64(shares) * q.ModelFactor)
		}
		// Kelly-кап (дробный Келли, топ-500 №406): предел размера по фактическому
		// эджу недавних сделок — уменьшает при слабом эдже, никогда не увеличивает.
		if kf := e.kellySizeFactor(); kf < 1 {
			debugf("[kelly] %s: кап размера входа ×%.0f%% (эдж сделок)", a.Ticker, kf*100)
			shares = int(float64(shares) * kf)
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
		// Модель/риск-парити могут лишь уменьшать размер, но не увеличивать риск
		// на сделку. Пересчитываем базовый риск-потолок по финальной цене заявки.
		if rc := e.rk.Config(); entryPrice > 0 && stopDist > 0 {
			riskCap := int(rc.PerTradeRisk * deposit / (entryPrice * stopDist))
			if shares > riskCap {
				shares = riskCap
			}
		}
		a.StopDist = stopDist
		if rc := e.rk.Config(); rc.MaxPosShare > 0 && entryPrice > 0 {
			if maxShares := int(deposit * rc.MaxPosShare / entryPrice); shares > maxShares {
				shares = maxShares
			}
		}
		// Сверхдешёвая бумага не должна уходить в позицию на миллионы штук (см. const
		// maxSharesPerOrder): кап количества держит объём позиции в разумных пределах.
		if shares > maxSharesPerOrder {
			shares = maxSharesPerOrder
		}
		// Количество должно быть кратно лоту — иначе брокер отклонит заявку
		// как «меньше одного лота». Округляем вниз после всех множителей.
		if lot := e.br.Lot(a.Ticker); lot > 1 {
			shares = (shares / lot) * lot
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
		if e.cfg.MinPositionValue > 0 && float64(a.Shares)*a.Price < e.cfg.MinPositionValue {
			debugf("[мин-позиция] вход %s отклонён: стоимость %.0f ₽ < минимальной %.0f ₽", a.Ticker, float64(a.Shares)*a.Price, e.cfg.MinPositionValue)
			a.Shares = 0
		}
		if shares > 0 {
			a.Reason = fmt.Sprintf("сигнал покупки — %s", why)
		}
		break
	}
	return a
}

// applyRiskToShort пересчитывает размер ШОРТА по маржевому движку риска (зеркало
// applyRiskToBuy): риск на сделку + плечо маржи + доля депозита на бумагу MaxShortShare.
// Стоп берётся из ShortStop (при росте цены), поэтому расстояние тоже инвертировано.

func applyRiskToShort(e *Engine, a Action, quotes []Quote, free, deposit float64) Action {
	for i := range quotes {
		q := &quotes[i]
		if q.Ticker != a.Ticker || q.Price <= 0 {
			continue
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
		if a.Trial && e.cfg.AdvTrialSize > 0 && e.cfg.AdvTrialSize < 1 {
			debugf("[адаптация] %s: пробный шорт — размер ×%.0f%%", a.Ticker, e.cfg.AdvTrialSize*100)
			shares = int(float64(shares) * e.cfg.AdvTrialSize)
		}
		// Адаптивная обратная связь: после серии убытков входим мельче (анти-мартингейл).
		if e.ad != nil {
			if sc := e.ad.scale(); sc < 1 {
				debugf("[адаптация] %s: серия убытков активна — размер входа ×%.0f%%", a.Ticker, sc*100)
				shares = int(float64(shares) * sc)
			}
		}
		// Проактивный контур «план сессии» (зеркало лонга): множитель контура.
		if a.ProactMul > 0 && a.ProactMul < 1 {
			shares = int(float64(shares) * a.ProactMul)
		}
		if q.ModelFactor > 0 && q.ModelFactor != 1 {
			shares = int(float64(shares) * q.ModelFactor)
		}
		// Kelly-кап для шорта (зеркало лонга): предел размера по эджу сделок.
		if kf := e.kellySizeFactor(); kf < 1 {
			debugf("[kelly] %s: кап размера шорта ×%.0f%% (эдж сделок)", a.Ticker, kf*100)
			shares = int(float64(shares) * kf)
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
		if rc := e.rk.Config(); entryPrice > 0 && stopDist > 0 {
			riskCap := int(rc.PerTradeRisk * deposit / (entryPrice * stopDist))
			if shares > riskCap {
				shares = riskCap
			}
		}
		a.StopDist = stopDist
		if rc := e.rk.Config(); rc.MaxShortShare > 0 && entryPrice > 0 {
			if maxShares := int(deposit * rc.MaxShortShare / entryPrice); shares > maxShares {
				shares = maxShares
			}
		}
		// Шорт тоже обязан быть кратен лоту после всех множителей размера.
		if lot := e.br.Lot(a.Ticker); lot > 1 {
			shares = (shares / lot) * lot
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
		if e.cfg.MinPositionValue > 0 && float64(a.Shares)*a.Price < e.cfg.MinPositionValue {
			debugf("[мин-позиция] шорт %s отклонён: стоимость %.0f ₽ < минимальной %.0f ₽", a.Ticker, float64(a.Shares)*a.Price, e.cfg.MinPositionValue)
			a.Shares = 0
		}
		if shares > 0 {
			a.Reason = fmt.Sprintf("открытие шорта — %s", why)
		}
		break
	}
	return a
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
	if e.model == nil || !e.model.Enabled() {
		return
	}
	// Снимок контекста защитных отклонений: карту пишет торговый цикл (decide),
	// читать её напрямую из этой горутины нельзя (fatal concurrent map read/write).
	gateSnap := e.snapshotGateCtx()
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		// Для бумаг, где возможен шорт (включён и нет позиции, сырой сигнал — продажа),
		// модель оценивает направление с учётом шорта: у неё отдельные веса на признаке
		// IsShort, чтобы учитывать опыт сделок в обе стороны.
		feats := model.Features{
			Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
			Regime: q.Regime, Weekday: now.Weekday(),
			IsShort: e.ShortEnabled() && q.Raw == strategy.Sell && q.Held == 0,
			// Фильтры входа — те же, что фиксируются в сделке при открытии позиции.
			Rvol: q.RVOL, DropPct: q.DropPct,
			TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
			// Контекст защитных отклонений — тот же, что фиксируется в сделке
			// (с проверкой окна: протухшие счётчики дают 0, как в вето gateHot).
			GatePeak:  gateCtxFloat(gateSnap, q.Ticker, "peak", now, e.gateWindow()),
			GateKnife: gateCtxFloat(gateSnap, q.Ticker, "knife", now, e.gateWindow()),
			GateWall:  gateCtxFloat(gateSnap, q.Ticker, "wall", now, e.gateWindow()),
			// Сила каждой стратегии — сеть учится, какие стратегии прибыльны.
			Strats: q.Strats,
		}
		// b — гибрид для смещения балла и вердикта; edge — «чистая» оценка сети сетапа.
		b := e.model.Bias(feats)
		edge := e.model.NetEdge(feats)
		q.ModelFactor = clampM(1+edge, 0.25, 1.5) // edge ∈ [−1,1] → фактор ~[0.25,1.5]
		q.traceModel = b                          // для трассировки решения (см. traceDesc)
		q.traceEdge = edge                        // «чистая» оценка сети сетапа — для UI/логов
		q.Score += 0.2 * b
		if q.Score > 1 {
			q.Score = 1
		} else if q.Score < -1 {
			q.Score = -1
		}
		if b > 0.45 && q.Score > 0.2 && q.Raw != strategy.Sell {
			debugf("[модель] %s: положительный опыт усиливает до ПОКУПКИ (bias %+.2f, сетап %+.2f)", q.Ticker, b, edge)
			q.Raw = strategy.Buy // модель усиливает рекомендацию до покупки
		} else if b < modelBiasHoldThr && q.Raw == strategy.Buy && !e.aiStrongBuy(q.Ticker) {
			debugf("[модель] %s: негативный опыт придерживает покупку (bias %+.2f, сетап %+.2f)", q.Ticker, b, edge)
			q.Raw = strategy.Hold // негативный опыт — придержать покупку (если нет сильного BUY ИИ)
		} else if e.ShortEnabled() && b < modelBiasHoldThr && q.Raw != strategy.Sell && q.Held == 0 && !e.aiStrongBuy(q.Ticker) {
			debugf("[модель] %s: сильный негативный опыт → рекомендация шорта (bias %+.2f, сетап %+.2f)", q.Ticker, b, edge)
			q.Raw = strategy.Sell // сильный негативный опыт — рекомендация шорта (кроме сильного BUY ИИ)
		}
	}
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

// fetchAllQuotes параллельно грузит свечи по всем бумагам и считает Quote для каждой.
// useMTF — дополнительно догружать три таймфрейма (дневной/15м/5м) для трёхшагового
// «пробой-ретеста» (breakout.EvaluateMTF); в этом случае дневную выборку берём из
// MTF-пути, чтобы не качать 1440 дважды при активном старшем ТФ.
// h1Bars > 0 — дополнительно догружать ЧАСОВЫЕ свечи (MTF-H1, фильтр «чёткого»
// тренда по EMA на часовом ТФ): 30 календарных дней ≈ 300 часовых баров.
func fetchAllQuotes(ctx context.Context, src CandleSource, ind interface{},
	stocks []Stock, interval, daysBack int, buyBuf, sellBuf float64, trendBars, htfBars, h1Bars int, minStopPct float64, useMTF bool, grindMins int, dayCloseEntry bool) ([]Quote, map[string][]moex.Candle) {

	quotes := make([]Quote, len(stocks))
	candlesBy := map[string][]moex.Candle{}
	var cbMu sync.Mutex // защита записи из параллельных горутин (см. инцидент 15.10)
	from := historyFrom(time.Now(), interval, daysBack)
	// «Пробой-ретест» работает только по закрытию вчерашнего дня и нужен лишь в первые
	// 30 минут торговой сессии: вне окна выключаем стратегию и не качаем лишние ТФ.
	inWindow := breakoutWindow(time.Now())
	if set, ok := ind.(*strategy.Set); ok {
		set.SetBreakoutWindow(inWindow)
	}
	useMTF = useMTF && inWindow
	useHTF := htfBars > 0 && interval < 1440
	// MTF-окна: дневные — за ~6 дней (нужен вчерашний завершённый бар), внутридневные
	// 15м/5м — за ~3 дня (закрытие за границей + ретест + разворотная свеча).
	mtfDailyFrom := time.Now().AddDate(0, 0, -6)
	mtfIntraFrom := time.Now().AddDate(0, 0, -3)
	// Дневную выборку конвертируем один раз на бумагу (за пределами MTF-окна она всё
	// равно приходит той же выборкой 1440): когда включён старший ТФ — широкое окно
	// ~400 дней для его длинной SMA (в нём есть и вчерашний завершённый бар для MTF),
	// иначе для MTF хватает короткого окна ~6 дней.
	needDaily := useHTF || useMTF
	dFrom := mtfDailyFrom
	if useHTF {
		dFrom = time.Now().AddDate(0, 0, -400)
	}
	var wg sync.WaitGroup
	for i, s := range stocks {
		wg.Add(1)
		go func(i int, s Stock) {
			defer wg.Done()
			candles, err := src.Candles(ctx, s.Ticker, interval, from, time.Now())
			if err != nil {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Priority: s.Priority, Error: err.Error()}
				return
			}
			// candlesBy заполняется из 112 параллельных горутин — запись только
			// под мьютексом (иначе fatal error: concurrent map writes, инцидент
			// старта 15.10). Чтение в Cycle — после wg.Wait(), безопасно.
			cbMu.Lock()
			candlesBy[s.Ticker] = candles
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
					if h1, herr := src.Candles(ctx, s.Ticker, 60, time.Now().AddDate(0, 0, -30), time.Now()); herr == nil {
						h1Closes = hourlyCloses(h1)
					}
				}
			}
			if needDaily {
				if daily, derr := src.Candles(ctx, s.Ticker, 1440, dFrom, time.Now()); derr == nil {
					if useHTF {
						htfCloses = mtfDailyCloses(daily)
					}
					if useMTF {
						mtf.Daily = completedDaily(daily)
					}
				}
			}
			if useMTF {
				if m15, merr := src.Candles(ctx, s.Ticker, 15, mtfIntraFrom, time.Now()); merr == nil {
					mtf.M15 = toStrategyCandles(m15)
				}
				if m5, merr := src.Candles(ctx, s.Ticker, 5, mtfIntraFrom, time.Now()); merr == nil {
					mtf.M5 = toStrategyCandles(m5)
				}
			}
			quotes[i] = baseQuote(ind, s, candles, buyBuf, sellBuf, trendBars, htfBars, htfCloses, h1Bars, h1Closes, minStopPct, mtf)
			// «Медленное сползание» за GrindMins минут — второй признак завершения хода
			// в контроле прибыли (см. EngineConfig.GrindPct/GrindMins).
			quotes[i].GrindDrop = grindDropOf(candles, grindMins)
		}(i, s)
	}
	wg.Wait()
	return quotes, candlesBy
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
	nightSkipLogged := false
	nightCycles := 0
	for {
		select {
		case <-ctx.Done():
			log.Printf("[engine] остановка")
			return
		default:
		}
		// Ночной пропуск холостых циклов (24.10.2026, разбор «регресса»: 320 МБ
		// лога в сутки, треть из них — ночная оценка 112 бумаг по стоящим
		// котировкам). Биржа закрыта (пн–пт 10:00–22:45 МСК) и торговать нечего
		// (нет позиций и рабочих заявок) — полный Cycle бессмысленен: котировки
		// стоят, входы/выходы невозможны. Сохраняем состояние раз в несколько
		// пропусков и спим как обычно; при появлении позиции/заявки цикл
		// возобновляется немедленно.
		if !risk.MarketOpen(time.Now()) && !e.busyTrading() {
			nightCycles++
			if nightCycles%nightStateSaveCycles == 0 {
				e.saveState() // персистентность состояния (останов/сбои не теряют день)
			}
			if !nightSkipLogged {
				log.Printf("[engine] биржа закрыта и позиций нет — полные циклы оценки приостановлены (автовозобновление в 10:00 МСК или при появлении позиции/заявки)")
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
			e.Cycle(ctx, src, ind, stocks, interval, daysBack, buyBuf, sellBuf)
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
		select {
		case <-ctx.Done():
			log.Printf("[engine] остановка")
			return
		case <-time.After(refresh):
		}
	}
}

// paperBroker — адаптер существующего локального портфеля к интерфейсу Broker.
// Позволяет прогонять автоторговлю на «бумаге» без API.
