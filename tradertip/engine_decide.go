package main

// Файл engine_decide.go — чистое решение движка: функция decide() превращает
// котировки, позиции и свободные средства в список действий Action с учётом всех фильтров.

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// gateCtxWindow — окно контекста защитных отклонений (gateCounts) ПО УМОЛЧАНИЮ:
// плотность отклонений за последние 10 минут характеризует «горячесть» сетапа.
// Переопределяется флагом --ai-gate-veto-window (EngineConfig.GateVetoWindow).
const gateCtxWindow = 10 * time.Minute

// DropPct is expressed in percent, while the configured and tuned guards use fractions.
func impulseGuardBlocks(movePct, limit, tightening float64) bool {
	return limit > 0 && movePct > 0 && movePct/100 >= limit-tightening
}

// proactStructuralRejection — структурный отказ проактивного контура «план
// сессии»: запрещённые окна, дневной лимит сделок, риск-бюджет дня. Эти отказы
// соблюдаются ВСЕМИ входами, включая пилот-тренд (каскад 24.10.2026); план-левел
// отказы («бумага вне плана дня», «ветка: ничего не делать») пилот проходит мимо,
// платя размером — см. блок Proactive.Filter в decide().
func proactStructuralRejection(why string) bool {
	return proactive.StructuralRejection(why)
}

// gateCounts — счётчики защитных отклонений входов по тикеру за окно: контекст// сетапа прямо перед рекомендацией. peak — страж «пика» (покупка вершины), knife —
// стражи «ножа» (падение/разогретый ход), wall — прочие защитные гейты (боковик,
// широта, композит, RVOL/сухой вход, моментум, кап-vol, конфликт, тренд/HTF).
// Счётчики сбрасываются, когда последнее отклонение вышло за окно.
type gateCounts struct {
	peak, knife, wall int
	last              time.Time
	stopVeto          bool // legacy witness field; never authorizes a stop delay
}

// stopHitForRebalance — пробил ли тикер защитный стоп/панический стоп в ТОМ ЖЕ цикле
// (лонг или шорт). Такая позиция приоритетнее ребаланс-трима: ребаланс продаёт избыток
// лимиткой, но НЕ должен откладывать рыночный защитный выход — иначе стоп замещается
// лимитным тримом и убыток не кэпится (см. вызов в блоке ребаланса). Условия — зеркало
// блоков стоп/паника основного цикла decide (D:595, D:619, D:774, D:794).
func stopHitForRebalance(cfg EngineConfig, q *Quote, held int, avgp map[string]float64) bool {
	switch {
	case held > 0:
		if q.StopLoss > 0 && q.Price <= q.StopLoss {
			return true
		}
		return cfg.PanicStopPct > 0 && avgp[q.Ticker] > 0 &&
			q.Price <= avgp[q.Ticker]*(1-cfg.PanicStopPct)
	case held < 0:
		if q.ShortStop > 0 && q.Price >= q.ShortStop {
			return true
		}
		return cfg.PanicStopPct > 0 && avgp[q.Ticker] > 0 &&
			q.Price >= avgp[q.Ticker]*(1+cfg.PanicStopPct)
	}
	return false
}

// gateRec — отметить отклонение гейта kind ("peak"|"knife"|wall) по тикеру.
// win — окно контекста: предыдущее отклонение старше окна делает счётчики протухшими.
func gateRec(ctx map[string]*gateCounts, ticker, kind string, now time.Time, win time.Duration) {
	if ctx == nil || ticker == "" {
		return
	}
	// T212, 23.10.2026: wall-гейты больше не питают «горячий контекст». Это
	// самоусиливающийся фильтр: отклонение фона (RVOL/композит/конфликт/…) в
	// неудачный режим повторяется каждый цикл, накачивает счётчик до капа и
	// вето-запретом гасит даже сильные сигналы (23.10: ~23k отклонений
	// «защитный контекст горячий» — при 0 сделок за день). Контекст считают
	// только жёсткие структурные стражи peak/knife (IRKT-кейс 01.10). Тот же
	// принцип, что 19.10 (T020) для макро-режима.
	if kind == "wall" {
		return
	}
	c := ctx[ticker]
	if c == nil {
		c = &gateCounts{}
		ctx[ticker] = c
	}
	// Скользящее окно: предыдущее отклонение устарело — счётчики начинаем заново.
	if !c.last.IsZero() && now.Sub(c.last) > win {
		*c = gateCounts{}
	}
	// Кап (T020, 20.10): счётчик не растёт бесконечно — иначе гейт питает сам
	// себя (3 отклонения утром → блок ИИ-сигналов до вечера). После капа окно
	// просто «переваривается» временем (сброс по win в gateHot).
	const gateHotCap = 12
	if c.peak+c.knife+c.wall >= gateHotCap {
		c.last = now
		return
	}
	switch kind {
	case "peak":
		c.peak++
	case "knife":
		c.knife++
	default:
		c.wall++
	}
	c.last = now
}

// gateHot — контекст «горячий»: суммарно ≥ min отклонений в окне win. Возвращает сумму.
func gateHot(ctx map[string]*gateCounts, ticker string, now time.Time, min int, win time.Duration) (int, bool) {
	if ctx == nil || min <= 0 || ticker == "" {
		return 0, false
	}
	c := ctx[ticker]
	if c == nil || c.last.IsZero() || now.Sub(c.last) > win {
		return 0, false
	}
	n := c.peak + c.knife + c.wall
	return n, n >= min
}

// entryCandidate — кандидат на новый вход внутри одного цикла decide(). Кандидаты
// сначала собираются отдельно, затем при включённом топ-N сортируются по силе.
// Так лимит позиций выбирает лучшие сетапы, а не первые по порядку тикеров.
type entryCandidate struct {
	quoteIdx int
	long     bool
	existing bool // докупка существующей позиции (held>0): не создаёт новую позицию в портфеле
	act      Action
	score    float64
	h1Soft   bool // вход против «чёткого» часового тренда, пропущенный с подтверждением: пониженный приоритет
}

// h1SoftPenalty — штраф к силе кандидата в ротации за вход против часового тренда,
// пропущенный в мягком режиме h1-фильтра (пониженный приоритет, не блокировка).
const h1SoftPenalty = 0.1

// reversalLong / reversalShort — активен ли в этот бар реверс-фильтр стратегии
// «ИИ-прогноз» (aistrat/reversal.go): он подаёт BUY (StratsMap > 0) или SELL (< 0).
// Реверс-фильтр по построению — ОСОЗНАННЫЙ контртрендовый вход от свежего дна/пика
// (падение/рост ≥ decline_pct, экстремум свежий и позади, отскок/откат в полосе,
// цель — недавний экстремум). Поэтому для него часть защитных «против-ножа» фильтров
// снимается (трендовый фильтр, страж ножа, min-score, конфликт-вето, моментум-гейт,
// RVOL) — иначе они гасили бы ровно тот класс входов, для которого фильтр построен
// (см. SBER 18:05 / MGNT 14:40 / LKOH 10:31). НО «композит-гейт» применяется и к
// реверсам: разворотный лонг при заметно отрицательном технофоне — это скорее «ловля
// падающего ножа», чем осознанный отскок от дна (SBER 28.09: реверс-лонг по ИИ BUY
// 100% при композите −0.27…−0.41 → −1.1%). Жёсткими остаются: боковик-запрет, дедлайн
// входа, HTF, широта рынка, композит-гейт, страж пика, кап-волатильности, адаптивная
// блокировка и лимиты капитала.
func reversalLong(q *Quote) bool  { return q.StratsMap[strategy.AIProgName] > 0 }
func reversalShort(q *Quote) bool { return q.StratsMap[strategy.AIProgName] < 0 }

// entrySessionBlocked — общий гейт НОВЫХ входов (лонг/шорт) по сессии и качеству бумаги:
//   - утренний гейт (NoEntryFirstMin): не входить первые N минут сессии (10:00 МСК+N) —
//     по сделкам сентября 2026 входы 10:00–10:30 дали −47k₽ на 197 сделках (win 36%);
//   - копеечные бумаги (MinEntryPrice): спред/комиссия в процентах цены огромны;
//   - фантомная котировка (SanityBad) — цена источника не валидна (см. sanityQuotes).
//
// Выходы, стопы и защитные продажи не затрагивает. Возвращает true с причиной.
func entrySessionBlocked(cfg EngineConfig, q *Quote, now time.Time) (bool, string) {
	if issue := quoteLiquidityIssue(cfg, q); issue != "" {
		return true, issue
	}
	if q.EntryDataIssue != "" {
		return true, q.EntryDataIssue
	}
	if q.RegimeIssue != "" {
		return true, q.RegimeIssue
	}
	if cfg.VWAPFilter {
		if issue := quoteVWAPEntryIssue(q); issue != "" {
			return true, issue
		}
	}
	if q.EntryMarket != nil {
		if err := q.EntryMarket.ValidateFreshness(now); err != nil {
			return true, err.Error()
		}
	}
	if b, why := morningEntryBlocked(cfg, now); b {
		return b, why
	}
	if cfg.MinEntryPrice > 0 && q.Price > 0 && q.Price < cfg.MinEntryPrice {
		price := strconv.FormatFloat(q.Price, 'f', -1, 64)
		threshold := strconv.FormatFloat(cfg.MinEntryPrice, 'f', -1, 64)
		return true, fmt.Sprintf("цена %s ₽ ниже порога %s ₽", price, threshold)
	}
	if q.SanityBad {
		return true, "фантомная котировка (гэп от последней валидной цены)"
	}
	return false, ""
}

// morningEntryBlocked — утренний гейт НОВЫХ входов (NoEntryFirstMin): не входить первые
// N минут сессии (10:00 МСК+N) — входы на открытии систематически убыточны. Гейт
// безусловный с 07.10.2026: ai-early и прочие байпасы «мягких» гейтов фона его не
// обходят (RAGR 07.10 10:03:20, ИИ BUY 1.0 при RVOL 0.66 → −192 ₽ в первые минуты).
func morningEntryBlocked(cfg EngineConfig, now time.Time) (bool, string) {
	return morningEntryBlockedAt(cfg, now, nil)
}

func morningEntryBlockedAt(cfg EngineConfig, now time.Time, reviewed *time.Time) (bool, string) {
	if cfg.NoEntryFirstMin > 0 {
		msk := now.In(risk.MSK)
		opening := time.Date(msk.Year(), msk.Month(), msk.Day(), 10, 0, 0, 0, risk.MSK)
		if reviewed != nil {
			opening = reviewed.In(risk.MSK)
		}
		if now.Sub(opening).Minutes() < float64(cfg.NoEntryFirstMin) {
			return true, fmt.Sprintf("утренний гейт: первые %d минут после %s МСК", cfg.NoEntryFirstMin, opening.Format("15:04"))
		}
	}
	return false, ""
}

// Пороги жёсткого подтверждения отскока для смягчения композит-гейта (BounceRelaxGate):
// те же, что и в усиленных отскоковых стратегиях internal/strategy (bounce.go, falsebreak.go):
// объёмный возврат rvolLast(5) ≥ 1.2 и «дно паники» RSI(2) < 15 + старший ТФ восходящий.
const (
	bounceRelaxRvol = 1.2
	bounceRelaxRSI2 = 15.0
)

// bounceRelaxOK — «подтверждённый отскок»: сработала отскоковая стратегия
// («отскок-уровень»/«ложный-пробой») И объём подтверждает возврат (RVOL ≥ 1.2) И глубоко
// перепроданный короткий RSI(2) < 15 (дно паники) И старший ТФ не против (HTFOK).
// Только при таком усиленном подтверждении разрешаем смягчить композит-гейт: это уже
// не «ловля падающего ножа», а покупка разворота от дна с объёмом и без медвежьего MTF.
// NaN RSI2 (нет данных) или BounceRelaxGate ≤ CompositeGate (не смягчает) — false.
func bounceRelaxOK(q *Quote, cfg EngineConfig) bool {
	if cfg.BounceRelaxGate <= 0 || cfg.BounceRelaxGate <= cfg.CompositeGate {
		return false
	}
	if math.IsNaN(q.RSI2) || q.RSI2 >= bounceRelaxRSI2 {
		return false // нет подтверждения «дна паники»
	}
	if q.RVOL < bounceRelaxRvol {
		return false // нет объёмного подтверждения отскока
	}
	if !q.HTFOK {
		return false // старший ТФ против — отскок не трогаем
	}
	// Сработала именно отскоковая стратегия (или она в числе поданных сигналов).
	if fired := q.StratsFired; fired != nil {
		return fired["отскок-уровень"] || fired["ложный-пробой"]
	}
	return q.StratsMap["отскок-уровень"] > 0 || q.StratsMap["ложный-пробой"] > 0
}

// signalLabel — человекочитаемая метка сигнала для лога рекомендации.
func signalLabel(s strategy.Signal) string {
	switch s {
	case strategy.Buy:
		return "ПОКУПАТЬ"
	case strategy.Sell:
		return "ПРОДАВАТЬ"
	case strategy.Hold:
		return "ДЕРЖАТЬ"
	}
	return string(s)
}

// orEmpty возвращает s, либо запасной вариант, если s пуст.
func orEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// stratsLine — сила стратегий как отсортированная строка «имя ±балл» (для --debug).
func stratsLine(m map[string]float64) string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	var s string
	for i, n := range names {
		if i > 0 {
			s += " "
		}
		s += fmt.Sprintf("%s %+.2f", n, m[n])
	}
	return s
}

// clampScore — ограничение балла в [-1, 1] (как в Cycle при смещениях моделью/новостями).
func clampScore(v float64) float64 {
	if v > 1 {
		return 1
	}
	if v < -1 {
		return -1
	}
	return v
}

// strongestOpposite — сила самого сильного ПРОТИВОПОЛОЖНОГО сигнала среди стратегий
// набора (q.StratsMap: «имя → балл», положительный — бычий, отрицательный — медвежий).
// Для лонга (wantBuy=true) ищет самые медвежьи стратегии (score<0) и возвращает |score|;
// для шорта (wantBuy=false) — самые бычьи (score>0) и возвращает сам score. Стратегия,
// выбранная как рекомендация (q.Strategy), исключается. Возвращает 0, если противоположных
// сигналов нет. Поиск силы сопротивления композиту: композит может быть слабым усреднением
// конфликтующих стратегий, и вход против заметного противоположного сигнала — рискованный.
func strongestOpposite(q *Quote, wantBuy bool) float64 {
	_, best := strongestOpposition(q, wantBuy, false)
	return best
}

// Entry decisions include the selected strategy even if its original signal did
// not fire. Other strategies count only when they actually fired.
func strongestOpposition(q *Quote, wantBuy, includeSelected bool) (name string, best float64) {
	for strategyName, score := range q.StratsMap {
		if strategyName == q.Strategy && !includeSelected ||
			strategyName != q.Strategy && q.StratsFired != nil && !q.StratsFired[strategyName] {
			continue
		}
		if wantBuy {
			score = -score
		}
		if score > best || score > 0 && score == best && strategyName < name {
			name, best = strategyName, score
		}
	}
	return name, best
}

// strongestOppositeNamed — как strongestOpposite, но возвращает имя стратегии
// (для причины раннего выхода «сильный сигнал против: канал (−1.00)»).
func strongestOppositeNamed(q *Quote, wantBuy bool, thr float64) (string, float64) {
	best, bestName := 0.0, ""
	for name, s := range q.StratsMap {
		if q.StratsFired != nil && !q.StratsFired[name] {
			continue
		}
		if wantBuy && s < 0 && -s >= thr && -s > best {
			best, bestName = -s, name
		} else if !wantBuy && s >= thr && s > best {
			best, bestName = s, name
		}
	}
	return bestName, best
}

// compositeScore возвращает балл технического композита (стратегия «композит»
// набора — среднее 14 индикаторов) либо 0, если недоступен. Композит — первая
// стратегия набора (defaultOrder[0]), но его балл также есть в q.StratsMap.
func compositeScore(q *Quote) float64 {
	if q.StratsMap != nil {
		if v, ok := q.StratsMap["композит"]; ok {
			return v
		}
	}
	if len(q.Strats) > 0 {
		return q.Strats[0]
	}
	return 0
}

// traceDesc строит расшифровку решения по этапам (для --debug): показывает цепочку
// «индикаторы → нейросеть сделок → адаптация → итог» и вклад каждого этапа в итоговый
// балл/сигнал. Возвращает "" — если трассировка не заполнена (например, при вызове
// decide() из тестов или бэктеста без Cycle).
func (q Quote) traceDesc(final strategy.Signal) string {
	if q.traceSignal == "" {
		return ""
	}
	s0 := clampScore(q.traceScore)
	s1 := clampScore(s0 + 0.2*q.traceModel)
	blocked := "не блокирован"
	if q.traceBlocked {
		blocked = "тикер БЛОКИРОВАН (устойчиво убыточный)"
	}
	return fmt.Sprintf("этапы: 1)стратегии(сработала: %s): %s балл=%.3f → "+
		"2)нейросеть сделок: bias=%+.3f (балл→%.3f) → "+
		"3)адаптация: %s → итог: %s балл=%.3f",
		orEmpty(q.Strategy, "нет"), signalLabel(q.traceSignal), s0,
		q.traceModel, s1,
		blocked,
		signalLabel(final), q.Score)
}

// trendingStrategies — трендовые стратегии набора (по направленному движению). В режиме
// «боковик» они дают ложные пробои и сливаются (живые данные 15.09: моментум 0/3, объёмы
// 0/3, фибоначчи 0/2), тогда как контртрендовые/диапазонные (отскок-уровень, ложный-пробой,
// канал, паттерны) живут во флэте. SidewaysTrendVeto гасит входы именно этих стратегий.
var trendingStrategies = map[string]bool{
	"пробой-ретест": true,
	"объёмы":        true,
	"фибоначчи":     true,
	"пивот":         true,
	"отскок-тренд":  true,
	"моментум":      true,
}

// capTrailByProfit — динамический допуск контроля прибыли: отдавать назад не больше
// ПОЛОВИНЫ накопленной от пика прибыли (доля), но не меньше 0.2% — защита от
// однотикового churn на микропиках. Раньше при пике меньше manage-win-pct над входом
// триггер отката всегда лежал ниже средней входа, и контроль не мог зафиксировать
// плюс ни при каком откате (SVCB 01.10: пик +0.42%, откат −0.74% < допуска 0.8% —
// позиция держалась до жёсткого реза в ноль). Пик +0.42% → допуск 0.21% → продажа
// на ~+0.2% вместо перекладывания в ноль.
func capTrailByProfit(trail, gain float64) float64 {
	if gain > 0 {
		if cap := gain / 2; cap > 0.002 && cap < trail {
			return cap
		}
	}
	return trail
}

// decide превращает котировки, позиции и свободные средства в список действий.
// free — средства, реально доступные для новых заявок (спендебл); deposit — полный
// депозит (свободные + стоимость позиций + зарезервированные заявками), от которого
// считаем предельный размер одной заявки (MaxShare).
func decide(cfg EngineConfig, quotes []Quote, pos map[string]int, free, deposit float64,
	lot func(string) int, lastTrade map[string]time.Time, now time.Time,
	avgp map[string]float64, scaled map[string]bool, hurdle float64, winPeak map[string]float64,
	gateCtx map[string]*gateCounts, tuneP ...tune.ParamProvider) []Action {
	return decideWithDependencies(cfg, quotes, pos, free, deposit, lot, lastTrade, now,
		avgp, scaled, hurdle, winPeak, gateCtx, productionDecisionDependencies(cfg), tuneP...)
}

func decideWithDependencies(cfg EngineConfig, quotes []Quote, pos map[string]int, free, deposit float64,
	lot func(string) int, lastTrade map[string]time.Time, now time.Time,
	avgp map[string]float64, scaled map[string]bool, hurdle float64, winPeak map[string]float64,
	gateCtx map[string]*gateCounts, dependencies decisionDependencies, tuneP ...tune.ParamProvider) []Action {
	lot = decisionLots(lot)
	debugf := dependencies.Debug
	if debugf == nil {
		debugf = func(string, ...any) {}
	}
	candJournalWrite := dependencies.Candidate
	if candJournalWrite == nil {
		candJournalWrite = func(*Quote, string, string, time.Time) {}
	}
	proactJournalWrite := dependencies.ScaleEvent
	if proactJournalWrite == nil {
		proactJournalWrite = func(proactive.S2Event) {}
	}
	notePlan := func(ticker string, direction int, allowed bool, branch *proactive.Branch, multiplier float64, reason string) {
		if dependencies.PlanCheck == nil {
			return
		}
		check := cyclePlanCheck{Ticker: ticker, Direction: direction, Allowed: allowed, Reason: reason}
		if allowed && fillNumber(multiplier) && multiplier > 0 {
			check.Multiplier = multiplier
		}
		if branch != nil {
			check.Branch, check.BranchKind = branch.ID, branch.Kind
		}
		dependencies.PlanCheck(check)
	}
	// costPct — полные издержки круглой сделки (комиссия+спред+слиппедж ×2):
	// hurdle = 1 + costPct (считается в Cycle от модели издержек). Используется
	// «фиксацией остатка» (контроль прибыли/сползание): прибыль мельче издержек —
	// это убыток, фиксировать её нельзя (WUSH 13.10: «+0.03%» продано по 36.79 при
	// средней 36.82 → −134₽ + комиссии).
	costPct := hurdle - 1
	if costPct < 0 || costPct > 0.05 {
		costPct = 0.003 // разумный дефолт, если hurdle не передан/аномален
	}
	// tuneP — провайдер обучаемых порогов (контур самонастройки, этап 4;
	// nil при --auto-tune=off). tuneAdj возвращает активные пороги ячейки
	// контекста входа (час МСК|режим|ликв|волат): базовые флаги + добавки
	// бандита (включая расширенную лестницу гейтов, internal/tune/gates.go),
	// и флаг запрета входа в ячейке. Замкнуто локально — decide не знает про Engine.
	var tp tune.ParamProvider
	if len(tuneP) > 0 {
		tp = tuneP[0]
	}
	cfg, tp, _, _ = prepareDecisionProfile(cfg, tp)
	// gateTuned — активные пороги входа для одного тикера: базовые три + добавки
	// расширенной лестницы (th). Значения гейтов считаются на месте из флага и
	// добавки; выключенный флаг (0) тюнингом не включается.
	type gateTuned struct {
		minScore, rvolMin, turnMin float64
		forbidden                  bool
		th                         tune.Thresholds
	}
	tuneAdj := func(q *Quote) gateTuned {
		gt := gateTuned{minScore: cfg.MinEntryScore, rvolMin: cfg.RVOLMin, turnMin: cfg.MinTurnover}
		// Поведенческий слой: ужесточение min-score измеренным поведением бумаги
		// (только добавка ≥ 0 — ослабление порогов поведенческим слоем запрещено).
		if bp, ok := cfg.BehaviorPriors[q.Ticker]; ok && bp.MinScoreAdd > 0 {
			gt.minScore += bp.MinScoreAdd
		}
		if tp == nil {
			return gt
		}
		th := tp.Active(decisionTuneContext(q, now))
		if err := tune.ValidateThresholds(th); err != nil {
			gt.forbidden = true
			return gt
		}
		gt.minScore += th.MinScoreAdd
		gt.rvolMin += th.RVOLAdd
		if th.TurnMult > 1 {
			gt.turnMin *= th.TurnMult
		}
		gt.forbidden = th.Forbidden
		gt.th = th
		return gt
	}

	// Контекст защитных отклонений (необязательный, см. gateCounts): движок передаёт
	// свою карту — отклонения гейтов копятся в decide() и (а) ветируют входы по
	// ИИ-модулю при «горячем» контексте, (б) фиксируются в признаки входа сделки
	// для самообучения модели. В тестах не передаётся — вето/запись неактивны.
	gctx := gateCtx
	// Окно контекста защитных отклонений (--ai-gate-veto-window; 0/не задано — дефолт 10м).
	vetoWin := cfg.GateVetoWindow
	if vetoWin <= 0 {
		vetoWin = gateCtxWindow
	}
	rec := func(ticker, kind string) { gateRec(gctx, ticker, kind, now, vetoWin) }

	var acts []Action
	var entryCands []entryCandidate
	wp := winPeak
	if wp == nil { // на запись нужна не-nil карта (обычные вызовы движка передают её)
		wp = map[string]float64{}
	}
	// Признак «голубая фишка» по тикеру — проставляется каждому решению после цикла
	// (чтобы не дублировать поле в каждом месте создания Action).
	prio := make(map[string]bool, len(quotes))
	for _, q := range quotes {
		prio[q.Ticker] = q.Priority
	}
	// Дедлайн новых входов (--last-entry, минуты от 0:00 МСК): после него новые лонг/шорт
	// не открываем — иначе вход во второй половине дня приходится принудительно закрывать
	// к закрытию «жёстким резом» в минусе. Выходы, стопы и защитные продажи не затрагиваются.
	allowEntries := true
	if cfg.LastEntryMinute > 0 {
		msk := now.In(time.FixedZone("MSK", 3*60*60))
		if msk.Hour()*60+msk.Minute() >= cfg.LastEntryMinute {
			allowEntries = false
		}
	}
	// Рыночная широта (режим риск-он/риск-офф) для НОВЫХ лонгов: доля бумаг списка,
	// торгующихся выше своего тренда (q.TrendOK). Считаем один раз за цикл (счётчики:
	// порог применяется в buy-ветке с учётом ужесточения самонастройки). Если порог
	// включён и большинство рынка падает — risk-off: новые лонги гасятся в buy-ветке.
	var breadth trendBreadth
	if cfg.BreadthMin > 0 {
		breadth = measureTrendBreadth(quotes)
	}
	defer func() {
		for i := range acts {
			acts[i].Priority = prio[acts[i].Ticker]
		}
	}()

	// Число одновременных позиций по направлениям — для топ-N лимита (Trade Ideas).
	longCount, shortCount := cfg.ActiveLongOrders, cfg.ActiveShortOrders
	for _, h := range pos {
		if h > 0 {
			longCount++
		} else if h < 0 {
			shortCount++
		}
	}

	// Ребаланс-тримм (Composer): если доля позиции в депозите превышает целевой вес
	// (maxBasketShare × TrimThresh), частично выходим на избыток. Тример — первый
	// проход; такие бумаги в этом цикле больше не трогаем.
	rebalanced := map[string]bool{}
	if cfg.Rebalance && cfg.TrimThresh > 0 {
		lev := cfg.Leverage
		if lev < 1 {
			lev = 1
		}
		dep := free
		for _, q := range quotes {
			if h := pos[q.Ticker]; h != 0 && sourceQuotePriceIssue(q, now, false) == "" {
				if h > 0 {
					dep += float64(h) * q.Price
				} else {
					// В депозите шорт занимает маржу, а не полный номинал займа.
					dep += float64(-h) * q.Price / lev
				}
			}
		}
		if dep <= 0 {
			dep = free
		}
		// Пользовательский --max-share может быть жестче базового диверсификационного
		// лимита. Ребаланс не должен ждать, пока позиция вырастет выше 5%, если
		// трейдер разрешил только 3%.
		targetShare := maxBasketShare
		if cfg.MaxShare > 0 && cfg.MaxShare < targetShare {
			targetShare = cfg.MaxShare
		}
		target := dep * targetShare * cfg.TrimThresh
		for i := range quotes {
			q := &quotes[i]
			h := pos[q.Ticker]
			if h == 0 || sourceQuotePriceIssue(*q, now, false) != "" {
				continue
			}
			// Защитный стоп/панический стоп в этом же цикле приоритетнее трима
			// (см. stopHitForRebalance): не помечаем тикер rebalanced, стоп
			// обработает основной цикл ниже.
			if stopHitForRebalance(cfg, q, h, avgp) {
				debugf("[ребаланс] %s: стоп/паника активнее трима — уступаем защитному выходу", q.Ticker)
				continue
			}
			absH := h
			if absH < 0 {
				absH = -absH
			}
			val := float64(absH) * q.Price
			if val <= target {
				continue
			}
			l := lot(q.Ticker)
			if l <= 0 {
				continue // no lot-dependent trim from unknown metadata
			}
			extra := roundToLot(l, int((val-target)/q.Price))
			if extra <= 0 {
				continue
			}
			if h > 0 {
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: extra,
					Price: q.SellLimit, Reason: "ребаланс (перевес позиции)"})
			} else {
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: extra,
					Price: q.BuyLimit, Reason: "ребаланс (перевес шорта)"})
			}
			rebalanced[q.Ticker] = true
		}
	}

	for i := range quotes {
		q := &quotes[i]
		if sourceQuotePriceIssue(*q, now, false) != "" {
			continue
		}
		if q.EntryDataIssue != "" {
			copy := *q
			stripUnusableSignal(&copy)
			q = &copy
		}
		held := pos[q.Ticker]
		l := lot(q.Ticker)
		if rebalanced[q.Ticker] {
			continue
		}

		// Движок получает котировки от fetchAllQuotes (baseQuote), где заполняется только
		// Raw (сырой сигнал стратегии); Signal выставляется в finalize только для веб-панели.
		// Для решения движка нужен сырой сигнал: если Signal пуст — берём Raw, иначе
		// автоторговля никогда не увидит рекомендацию «ПОКУПАТЬ» (ту же, что зелёная на карте).
		sig := q.Signal
		if sig == "" {
			sig = q.Raw
		}

		// A triggered stop is binding regardless of model score or legacy knobs.
		if held > 0 && q.StopLoss > 0 && q.Price <= q.StopLoss {
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: fmt.Sprintf("стоп-лосс (цена %.2f ≤ %.2f)", q.Price, q.StopLoss)})
			continue
		}

		// «Панический стоп» — жёсткий кэп убытка лонга. Обычный стоп может стоять широко
		// (волатильный стоп) или не успеть исполниться на гэпе между циклами; как только
		// нереализованный убыток превысил PanicStopPct от средней цены входа — рыночная
		// продажа немедленно, без ожидания сигнала/стопа (сентябрь 2026: 39 сделок
		// ушли глубже −2% на −47k₽, ранние выходы доходили до −3.2%). 0 — выключено.
		if held > 0 && cfg.PanicStopPct > 0 && avgp[q.Ticker] > 0 &&
			q.Price <= avgp[q.Ticker]*(1-cfg.PanicStopPct) {
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: fmt.Sprintf("панический стоп (убыток %.1f%% ≥ порога %.1f%%)",
					(q.Price/avgp[q.Ticker]-1)*100, cfg.PanicStopPct*100)})
			continue
		}

		// «Прибыль-фиксатор» (с открытия торгов, час ProfitLockAfterHour МСК): позиция
		// ещё не на контроле (wp пуст), но уже в прибыли — берём её на контроль по
		// скользящему пику ДАЖЕ без достигнутого тейк-профита: пока растёт — держим,
		// откат от пика сверх колебаний — продаём (ALRS 01.10: пик +0.5% не дотянул
		// до тейка 18.55 и растаял; фиксатор берёт позицию под контроль с первого
		// плюса). Выкл. при 0.
		if wp[q.Ticker] <= 0 && cfg.ProfitLockAfterHour > 0 && avgp[q.Ticker] > 0 &&
			q.Price > avgp[q.Ticker] {
			mskLock := now.In(time.FixedZone("MSK", 3*60*60))
			if 60*mskLock.Hour()+mskLock.Minute() >= cfg.ProfitLockAfterHour*60 {
				wp[q.Ticker] = q.Price
			}
		}
		// «Контроль прибыли» (управление победителем): позиция уже взята на контроль
		// после тейка — ведём её по скользящему пику. Пока бумага растёт (или откат не
		// превысил допустимые колебания) держим, даже если пришёл сигнал продажи — не
		// делаем поспешной рекомендации; фиксируем прибыль, когда рост завершился.
		if cfg.TakeProfit && cfg.ManageWinners && held > 0 && wp[q.Ticker] > 0 {
			if q.Price > wp[q.Ticker] {
				wp[q.Ticker] = q.Price // рост продолжается — поднимаем пик
			}
			// «Медленное сползание» (--grind-pct/--grind-mins): ВТОРОЙ признак
			// завершения роста наряду с откатом от вершины. Позиция капает минус
			// мелкими шажками за период — допуск от пика при этом может быть не
			// пробит (пик далеко/большой), а навар систематически съедается.
			// Пока позиция в прибыли — фиксируем остаток. Два ограничения против
			// churn'а «купил и тут же вырезал»: (1) позиция младше окна GrindMins —
			// триггер молчит, окно измеряет падение ДО покупки (WUSH/BANEP 12–13.10:
			// вход после 30-минутного снижения → «фиксация остатка» через минуту);
			// (2) прибыль после издержек — фиксация «остатка» мельче круговой
			// комиссии/спреда/слиппеджа — это убыток, а не фиксация.
			grindAgeOK := q.PosSince.IsZero() || now.Sub(q.PosSince) >= time.Duration(cfg.GrindMins)*time.Minute
			if cfg.GrindPct > 0 && cfg.GrindMins > 0 && q.GrindDrop <= -cfg.GrindPct && avgp[q.Ticker] > 0 {
				if !grindAgeOK {
					debugf("[grind] лонг %s: сползание %.2f%% игнорировано — позиция младше окна %d мин (падение могло начаться до входа)", q.Ticker, -q.GrindDrop*100, cfg.GrindMins)
				} else if q.Price > avgp[q.Ticker]*(1+costPct) {
					peak := wp[q.Ticker]
					delete(wp, q.Ticker) // контроль закончен — позиция закрывается
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
						Price: q.SellLimit, Reason: fmt.Sprintf("контроль прибыли: медленное падение %.2f%% за %d мин — фиксируем остаток (пик %.2f)", -q.GrindDrop*100, cfg.GrindMins, peak)})
					continue
				}
			}
			trail := cfg.ManageWinPct
			if trail <= 0 { // допустимые колебания по умолчанию = 2×волатильности
				trail = 2 * (q.Volatility / 100)
				if trail < 0.005 {
					trail = 0.005
				}
			}
			// Не отдавать назад больше половины пика над входом (см. capTrailByProfit):
			// мелкие пики (+0.3…0.8%) иначе не фиксируются никогда.
			if base := avgp[q.Ticker]; base > 0 {
				trail = capTrailByProfit(trail, wp[q.Ticker]/base-1)
			}
			if q.Price > avgp[q.Ticker] && q.Price >= wp[q.Ticker]*(1-trail) {
				continue // держим: рост продолжается или колебания в допустимых пределах
			}
			// Рост завершён: откат от пика превысил допустимые колебания — фиксируем прибыль.
			// НО только пока мы всё ещё В ПРИБЫЛИ (цена выше средней входа). Если откат уже
			// свалил цену НИЖЕ входа — это не «завершение роста», а провал: контроль снимаем
			// и передаём позицию обычной механике (стоп/ранний выход/сигнал) — трейлинг по
			// пику не должен закрывать позицию в убыток. Было: при малом подъёме над входом
			// (пик < допустимый откат) продажа происходила ниже цены покупки (30.09: SMLT,
			// пик +0.33% при откате 0.9% → контроль продал по 231.4 при входе 233.02).
			if q.Price <= avgp[q.Ticker] {
				delete(wp, q.Ticker) // контроль закончен — позиция далее по обычным правилам
				// НЕ continue: ниже отработают стоп / ранний выход по сигналу / вечерний рез.
			} else {
				peak := wp[q.Ticker]
				delete(wp, q.Ticker) // контроль закончен — позиция закрывается
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
					Price: q.SellLimit, Reason: fmt.Sprintf("контроль прибыли: рост завершён (откат от пика %.2f, колебания %.1f%%)", peak, trail*100)})
				continue
			}
		}

		// Тейк-профит (по желанию): каскадная фиксация — при первом тейке продаём
		// ScaleFirst-долю позиции (выход частями), остаток оставляем «ехать» по
		// скользящему стопу/развороту сигнала (StockHero Trailing Take Profit).
		if held > 0 && cfg.TakeProfit && q.TakeProfit > 0 && q.Price >= q.TakeProfit {
			// При «контроле прибыли» цель — не повод резать позицию: берём её на контроль
			// по скользящему пику (при ScaleOut фиксируем первую долю, остаток едет).
			if cfg.ManageWinners {
				if cfg.ScaleOut && !scaled[q.Ticker] {
					sell := roundToLot(l, int(float64(held)*cfg.ScaleFirst))
					if sell > 0 {
						scaled[q.Ticker] = true
						wp[q.Ticker] = q.Price // остаток — на контроль
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: sell,
							Price: 0, Reason: fmt.Sprintf("тейк-профит (фиксация %.0f%%, остаток на контроле)", cfg.ScaleFirst*100)})
						continue
					}
				}
				wp[q.Ticker] = q.Price // берём позицию на контроль (весь объём) и держим
				continue
			}
			if cfg.ScaleOut && !scaled[q.Ticker] {
				sell := roundToLot(l, int(float64(held)*cfg.ScaleFirst))
				if sell > 0 {
					scaled[q.Ticker] = true
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: sell,
						Price: 0, Reason: fmt.Sprintf("тейк-профит (фиксация %.0f%% позиции)", cfg.ScaleFirst*100)})
					continue
				}
			}
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: 0, Reason: fmt.Sprintf("тейк-профит (цена %.2f ≥ %.2f)", q.Price, q.TakeProfit)})
			continue
		}

		// Проактивное правило S2_scale_out («раздача на пике», этап 3 ТЗ 13.10.2026):
		// пик ≥ +1%, откат от пика ≥ 0.3%, RVOL ≥ 1.5 против позиции, импульс против
		// (DropPct < 0 — оффлайн-эквивалент «бара против направления») → частичная
		// фиксация scale_pct позиции. Замер на live 30 дн: edge +72 ₽/сделку
		// (полный выход +144, доля 0.5), 3/3 walk-forward окон, p=0.033 (до поправки
		// на множественный отбор; финальный критерий — A/B на корзине). Правило
		// не трогает стоп/тейк/circuit breaker — только ДОБАВЛЯЕТ выход; одноразовость
		// на жизнь позиции — ProactiveScaled (переживает рестарт), снимается при
		// закрытии. Совместимость: не трогает protectScaled, reentry, grind-гейты.
		if held > 0 && avgp[q.Ticker] > 0 && dependencies.Rules != nil &&
			dependencies.Rules.Enabled("S2_scale_out") && cfg.ProactiveScaled != nil &&
			cfg.ProactivePeak != nil && !cfg.ProactiveScaled[q.Ticker] {
			// Пик С МОМЕНТА ВХОДА (лонг — максимум close): семантика майнера и
			// корзины (bpos.s2Peak); НЕ winPeak — тот живёт только под контролем
			// прибыли, правило срабатывало бы позже замеренного.
			if wp := cfg.ProactivePeak[q.Ticker]; wp == 0 || q.Price > wp {
				cfg.ProactivePeak[q.Ticker] = q.Price
			}
			if wp := cfg.ProactivePeak[q.Ticker]; wp > 0 {
				peakFrac := wp/avgp[q.Ticker] - 1
				drawdown := (wp - q.Price) / wp
				if peakFrac >= 0.01 && drawdown >= 0.003 && q.RVOL >= 1.5 && q.DropPct < 0 {
					scale := dependencies.Rules.ScalePct("S2_scale_out")
					if scale <= 0 || scale >= 1 {
						scale = 0.5
					}
					shares := roundToLot(l, int(float64(held)*scale))
					if shares > 0 && shares < held {
						cfg.ProactiveScaled[q.Ticker] = true
						reason := fmt.Sprintf("проактив S2: раздача на пике (откат %.2f%% от пика, RVOL %.2f) — фиксация %.0f%% позиции", drawdown*100, q.RVOL, scale*100)
						proactJournalWrite(proactive.S2Event{T: now, Ticker: q.Ticker, Dir: "long",
							Price: q.SellLimit, RequestedShares: shares, RemainingShares: held - shares,
							Avg: avgp[q.Ticker], Peak: wp, PeakFrac: peakFrac, Drawdown: drawdown,
							RVOL: q.RVOL, DropPct: q.DropPct, Regime: q.Regime, ScalePct: scale, Reason: reason})
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: shares,
							Price: q.SellLimit, Reason: reason})
						continue
					}
				}
			}
		}

		// Ранний выход по сильному единичному сигналу ПРОТИВ позиции (--exit-signal-strong,
		// 06.10.2026, SMLT 11:30–11:35: канал −1.00 на пике 233 при прибыли +1.65% —
		// агрегат был Buy, и позицию дотащили до 11:56 со сползанием). Не ждём агрегата:
		// одна стратегия с |баллом| ≥ порога при прибыли ≥ ExitSignalProfit — закрываем.
		if held > 0 && cfg.ExitSignalStrong > 0 && avgp[q.Ticker] > 0 {
			if ret := q.Price/avgp[q.Ticker] - 1; ret >= cfg.ExitSignalProfit {
				if name, sc := strongestOppositeNamed(q, true, cfg.ExitSignalStrong); name != "" {
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
						Price: q.SellLimit, Reason: fmt.Sprintf("сильный сигнал против: %s (%.2f) при прибыли %+.1f%%", name, sc, ret*100)})
					continue
				}
			}
		}

		// Exit-правила ветки проактивного контура (B2, живая интеграция 14.10.2026):
		// позиция, открытая через ветку плана, ведётся планом выхода, прописанным ДО
		// входа, — флет-выход («время без прогресса») и всплеск объёма против позиции.
		// Защитные механики движка (стоп/тейк/контроль прибыли/S2/вечерний рез) НЕ
		// заменяются и остаются выше по коду.
		if held > 0 && dependencies.Proactive != nil {
			if br := originalProactiveExit(cfg, q.Ticker, true, now); br != nil {
				step := cfg.ProactExits[q.Ticker].StepMinutes
				barsHeld := 0
				if !q.PosSince.IsZero() {
					barsHeld = int(now.Sub(q.PosSince).Minutes() / float64(step))
				}
				if bad, why := dependencies.Proactive.ExitCheck(br, q.Price, avgp[q.Ticker], true, barsHeld, step, q.BarVolume); bad {
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
						Price: q.SellLimit, Reason: why})
					continue
				}
			}
		}

		// Сигнал продажи — только по бумагам в наличии.
		if held > 0 && sig == strategy.Sell {
			// Политика выхода по разворотному сигналу — «полоса» вокруг точки входа, чтобы
			// не резать победителей на шуме и не тащить убыток до широкого стопа:
			//   - прибыль ещё не созрела (ниже MinExitProfit) → сигнал игнорируем, даём
			//     победителю доехать до тейка/контроля прибыли (вчерашние +0.2–0.6% — не то,
			//     что нужно фиксировать);
			//   - убыток превысил EarlyExitLoss → выходим РАНО, не дожидаясь полного стопа.
			if avgp[q.Ticker] > 0 {
				ret := q.Price/avgp[q.Ticker] - 1 // нереализованная доходность позиции
				// Ранний выход из явного убытка (до того, как он доедет до широкого стопа).
				if cfg.EarlyExitLoss > 0 && ret <= -cfg.EarlyExitLoss {
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
						Price: q.SellLimit, Reason: fmt.Sprintf("ранний выход по сигналу (убыток %.1f%%)", ret*100)})
					continue
				}
				// Победа ещё не созрела — не режем на шуме.
				if cfg.MinExitProfit > 0 && ret < cfg.MinExitProfit {
					continue
				}
				// Здесь ret >= MinExitProfit (при MinExitProfit>0): фиксируем созревшую победу.
			}
			acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
				Price: q.SellLimit, Reason: "сигнал продажи"})
			continue
		}

		// ЗАЩИТА ШОРТА (короткая позиция, held<0): стоп — при росте цены, тейк — при
		// падении; стоп/тейк шорта инвертированы относительно лонга. Флаг Short
		// запрещает только НОВЫЕ шорты: уже открытую позицию нельзя оставлять без стопа.
		if held < 0 {
			if q.ShortStop > 0 && q.Price >= q.ShortStop {
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
					Price: 0, Reason: fmt.Sprintf("стоп-лосс шорта (цена %.2f ≥ %.2f)", q.Price, q.ShortStop)})
				continue
			}
			// «Панический стоп» шорта (зеркало лонга): убыток превысил PanicStopPct от
			// средней цены входа (цена ушла ВВЕРХ) — немедленный рыночный выкуп шорта.
			if cfg.PanicStopPct > 0 && avgp[q.Ticker] > 0 &&
				q.Price >= avgp[q.Ticker]*(1+cfg.PanicStopPct) {
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
					Price: 0, Reason: fmt.Sprintf("панический стоп шорта (убыток %.1f%% ≥ порога %.1f%%)",
						(1-q.Price/avgp[q.Ticker])*100, cfg.PanicStopPct*100)})
				continue
			}
			// «Прибыль-фиксатор» для шорта (зеркало лонга): прибыльный
			// шорт в финале сессии берётся на контроль по «дну» (минимуму) — отскок от
			// вечернего минимума фиксируется, а не уходит к закрытию. Выкл. при 0.
			if wp[q.Ticker] <= 0 && cfg.ProfitLockAfterHour > 0 && avgp[q.Ticker] > 0 &&
				q.Price < avgp[q.Ticker] {
				mskLock := now.In(time.FixedZone("MSK", 3*60*60))
				if 60*mskLock.Hour()+mskLock.Minute() >= cfg.ProfitLockAfterHour*60 {
					wp[q.Ticker] = q.Price
				}
			}
			// «Контроль прибыли» шорта: позиция на контроле — ведём по минимуму («дну»).
			// Пока падение продолжается (или отскок не превысил допустимые колебания)
			// держим, даже при сигнале покупки; покрываем, когда падение завершилось.
			if cfg.TakeProfit && cfg.ManageWinners && held < 0 && wp[q.Ticker] > 0 {
				if q.Price < wp[q.Ticker] {
					wp[q.Ticker] = q.Price // падение продолжается — опускаем «дно»
				}
				// Зеркало лонга: устойчивый МЕДЛЕННЫЙ рост против шорта за период —
				// покрываем остаток, не дожидаясь пробоя допуска от дна. Те же два
				// ограничения, что у лонга: возраст позиции и прибыль после издержек.
				grindAgeOKS := q.PosSince.IsZero() || now.Sub(q.PosSince) >= time.Duration(cfg.GrindMins)*time.Minute
				if cfg.GrindPct > 0 && cfg.GrindMins > 0 && q.GrindDrop >= cfg.GrindPct && avgp[q.Ticker] > 0 {
					if !grindAgeOKS {
						debugf("[grind] шорт %s: рост %.2f%% игнорирован — позиция младше окна %d мин (рост мог начаться до входа)", q.Ticker, q.GrindDrop*100, cfg.GrindMins)
					} else if q.Price < avgp[q.Ticker]*(1-costPct) {
						trough := wp[q.Ticker]
						delete(wp, q.Ticker)
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
							Price: q.BuyLimit, Reason: fmt.Sprintf("контроль прибыли шорта: медленный рост %.2f%% за %d мин — фиксируем остаток (дно %.2f)", q.GrindDrop*100, cfg.GrindMins, trough)})
						continue
					}
				}
				trail := cfg.ManageWinPct
				if trail <= 0 { // допустимые колебания по умолчанию = 2×волатильности
					trail = 2 * (q.Volatility / 100)
					if trail < 0.005 {
						trail = 0.005
					}
				}
				// Зеркало лонга: отскок от дна не должен съедать больше половины
				// накопленной прибыли шорта (см. capTrailByProfit).
				if base := avgp[q.Ticker]; base > 0 {
					trail = capTrailByProfit(trail, 1-wp[q.Ticker]/base)
				}
				average := avgp[q.Ticker]
				if average > 0 && q.Price >= average {
					delete(wp, q.Ticker)
				} else if q.Price <= wp[q.Ticker]*(1+trail) {
					continue // держим: падение или отскок в допустимых пределах
				} else {
					// Падение завершилось: отскок от дна превысил допустимые колебания — покрываем.
					trough := wp[q.Ticker]
					delete(wp, q.Ticker)
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
						Price: q.BuyLimit, Reason: fmt.Sprintf("контроль прибыли шорта: падение завершено (отскок от дна %.2f, колебания %.1f%%)", trough, trail*100)})
					continue
				}
			}
			if cfg.TakeProfit && q.ShortCover > 0 && q.Price <= q.ShortCover {
				// При «контроле прибыли» цель шорта — не повод закрывать: берём на контроль
				// по «дну» (при ScaleOut фиксируем первую долю, остаток едет).
				if cfg.ManageWinners {
					if cfg.ScaleOut && !scaled[q.Ticker] {
						cover := roundToLot(l, int(float64(-held)*cfg.ScaleFirst))
						if cover > 0 {
							scaled[q.Ticker] = true
							wp[q.Ticker] = q.Price // остаток — на контроль
							acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: cover,
								Price: 0, Reason: "тейк-профит шорта (частичное покрытие, остаток на контроле)"})
							continue
						}
					}
					wp[q.Ticker] = q.Price // берём шорт на контроль (весь объём) и держим
					continue
				}
				// Каскадная фиксация шорта: первая часть покрывается раньше, остаток едет дальше.
				if cfg.ScaleOut && !scaled[q.Ticker] {
					cover := roundToLot(l, int(float64(-held)*cfg.ScaleFirst))
					if cover > 0 {
						scaled[q.Ticker] = true
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: cover,
							Price: 0, Reason: "тейк-профит шорта (частичное покрытие)"})
						continue
					}
				}
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
					Price: 0, Reason: fmt.Sprintf("тейк-профит шорта (цена %.2f ≤ %.2f)", q.Price, q.ShortCover)})
				continue
			}
			// Проактивное правило S2_scale_out для шорта (зеркало лонга): пик прибыли
			// ≥ +1% (дно ниже средней), откат от дна ≥ 0.3% вверх, RVOL ≥ 1.5 против
			// шорта, импульс вверх (DropPct > 0) → частичное покрытие scale_pct.
			if held < 0 && avgp[q.Ticker] > 0 && dependencies.Rules != nil &&
				dependencies.Rules.Enabled("S2_scale_out") && cfg.ProactiveScaled != nil &&
				cfg.ProactivePeak != nil && !cfg.ProactiveScaled[q.Ticker] {
				// Шорт: «пик прибыли» = дно (минимум close с момента входа).
				if wp := cfg.ProactivePeak[q.Ticker]; wp == 0 || q.Price < wp {
					cfg.ProactivePeak[q.Ticker] = q.Price
				}
				if wp := cfg.ProactivePeak[q.Ticker]; wp > 0 {
					peakFrac := 1 - wp/avgp[q.Ticker]
					drawdown := (q.Price - wp) / wp
					if peakFrac >= 0.01 && drawdown >= 0.003 && q.RVOL >= 1.5 && q.DropPct > 0 {
						scale := dependencies.Rules.ScalePct("S2_scale_out")
						if scale <= 0 || scale >= 1 {
							scale = 0.5
						}
						cover := roundToLot(l, int(float64(-held)*scale))
						if cover > 0 && cover < -held {
							cfg.ProactiveScaled[q.Ticker] = true
							reason := fmt.Sprintf("проактив S2: раздача на развороте шорта (откат %.2f%% от дна, RVOL %.2f) — покрытие %.0f%% позиции", drawdown*100, q.RVOL, scale*100)
							proactJournalWrite(proactive.S2Event{T: now, Ticker: q.Ticker, Dir: "short",
								Price: q.BuyLimit, RequestedShares: cover, RemainingShares: held + cover,
								Avg: avgp[q.Ticker], Peak: wp, PeakFrac: peakFrac, Drawdown: drawdown,
								RVOL: q.RVOL, DropPct: q.DropPct, Regime: q.Regime, ScalePct: scale, Reason: reason})
							acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: cover,
								Price: q.BuyLimit, Reason: reason})
							continue
						}
					}
				}
			}
			// Раннее покрытие шорта по сильному единичному сигналу покупки
			// (зеркало лонга, --exit-signal-strong).
			if cfg.ExitSignalStrong > 0 && avgp[q.Ticker] > 0 {
				if ret := avgp[q.Ticker]/q.Price - 1; ret >= cfg.ExitSignalProfit {
					if name, sc := strongestOppositeNamed(q, false, cfg.ExitSignalStrong); name != "" {
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
							Price: q.BuyLimit, Reason: fmt.Sprintf("сильный сигнал против шорта: %s (%.2f) при прибыли %+.1f%%", name, sc, ret*100)})
						continue
					}
				}
			}
			// Exit-правила ветки для шорта (зеркало лонга, B2).
			if dependencies.Proactive != nil {
				if br := originalProactiveExit(cfg, q.Ticker, false, now); br != nil {
					step := cfg.ProactExits[q.Ticker].StepMinutes
					barsHeld := 0
					if !q.PosSince.IsZero() {
						barsHeld = int(now.Sub(q.PosSince).Minutes() / float64(step))
					}
					if bad, why := dependencies.Proactive.ExitCheck(br, q.Price, avgp[q.Ticker], false, barsHeld, step, q.BarVolume); bad {
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
							Price: q.BuyLimit, Reason: why})
						continue
					}
				}
			}
			// Сигнал покупки при шорте = закрытие шорта (выкупаем заёмные бумаги).
			if sig == strategy.Buy {
				// Та же «полоса» выхода, зеркально для шорта: не покрывать на шуме, пока
				// прибыль не созрела (MinExitProfit), а при убытке сверх EarlyExitLoss —
				// покрывать рано вместо полного стопа шорта.
				if avgp[q.Ticker] > 0 {
					ret := avgp[q.Ticker]/q.Price - 1 // нереализованная доходность шорта (прибыль при падении цены)
					if cfg.EarlyExitLoss > 0 && ret <= -cfg.EarlyExitLoss {
						acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
							Price: q.BuyLimit, Reason: fmt.Sprintf("раннее покрытие шорта (убыток %.1f%%)", ret*100)})
						continue
					}
					if cfg.MinExitProfit > 0 && ret < cfg.MinExitProfit {
						continue
					}
				}
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
					Price: q.BuyLimit, Reason: "закрытие шорта по сигналу покупки"})
				continue
			}
		}

		// Full mandatory reductions above retain their intent; an unknown lot
		// cannot authorize new exposure, additions, or a guessed unit quantity.
		if l <= 0 {
			debugf("[метаданные] %s: неизвестен лот — новые входы и наращивание запрещены", q.Ticker)
			switch {
			case held >= 0 && sig == strategy.Buy && q.Score > 0:
				noteRej(cfg, q.Ticker, "лонг", "Размер биржевого лота не подтверждён")
				candJournalWrite(q, "long", "лот", now)
			case held == 0 && cfg.Short && sig == strategy.Sell && q.Score < 0:
				noteRej(cfg, q.Ticker, "шорт", "Размер биржевого лота не подтверждён")
				candJournalWrite(q, "short", "лот", now)
			}
			continue
		}
		// Сигнал покупки — новый лонг (held==0) или ДОКУПКА существующей позиции (held>0)
		// с учётом cooldown. При held<0 (открыт шорт) докупать в лонг нельзя — это реверс,
		// а не наращивание. Капитал на бумагу ограничен долей депозита ниже (см. бюджет).
		if held >= 0 && sig == strategy.Buy && q.Score > 0 {
			// «Ранний вход» по сильному сигналу ИИ-модуля (AIEarlyEntry): победитель набора
			// — «ИИ-модуль» с обученной моделью и BUY уверенности ≥0.9 (q.AIStrongBuy).
			// Снимает гейты «нет подтверждённого направления» (боковик, конфликт, тренд/HTF,
			// моментум, RVOL/слабый вход) — рост часто начинается до их подтверждения
			// (SBER 01.10: ИИ BUY 100% в 10:57 в боковике → +1.1% к 11:59). Плата —
			// урезанный размер (Action.AIEarly → applyRiskToBuy). Утренний гейт
			// ai-early НЕ обходит с 07.10.2026 (первые N минут не входит ничто);
			// жёсткие защиты (композит-гейт, нож/пик, кап-vol, широта, сессия-качество,
			// cooldown) остаются.
			aiEarly := cfg.AIEarlyEntry > 0 && q.Strategy == strategy.AIStrategyName && q.AIStrongBuy
			// Пилот «двойного подтверждения» ([ИИ-конфирм]; 27.10.2026, T287):
			// лонг по «ИИ-прогноз» (≥ AIPilotConfirmMinProg), когда «ИИ-модуль»
			// тоже сильный (≥ AIPilotConfirmMinAI). Месячная проверка T287
			// (1022 сильных отклонённых сигнала за 27.09–27.10): такой поднабор —
			// единственный с неотрицательным EV (+2.6% за октябрь, вход с
			// менеджментом движка, кап 2/день); «голый» ИИ-прогноз без модуля —
			// −121.7% (R1), двойное подтверждение против медвежьего фона — −61.4%.
			// Поэтому байпасим ТОЛЬКО боковик-вето и запрет ячейки самонастройки;
			// композит-гейт, ai-гейт, нож/пик, сессия, план-дня, дедлайн остаются.
			aiConfirm := false
			if cfg.AIPilotConfirmSize > 0 && q.Strategy == strategy.AIProgName {
				// Пороги силы по умолчанию (частичный EngineConfig/конфиг-файл
				// без этих полей): модуль 0.9, прогноз 0.85.
				minAI := cfg.AIPilotConfirmMinAI
				if minAI <= 0 {
					minAI = 0.9
				}
				minProg := cfg.AIPilotConfirmMinProg
				if minProg <= 0 {
					minProg = 0.85
				}
				aiConfirm = q.StratsMap[strategy.AIStrategyName] >= minAI &&
					q.StratsMap[strategy.AIProgName] >= minProg
			}
			trial := false // пробный вход при блокировке адаптацией (см. BlockedTickers ниже)
			// «Противофоновый» вход по ИИ (06.10.2026, OZON 10:25: ИИ BUY 1.0 при
			// композите −0.75 и RVOL 0.68 → день закрылся +1.5%): сильному сигналу ИИ
			// разрешаем пройти через мягкие гейты фона (композит-гейт, конфликт,
			// консенсус, weak, RVOL) с урезанным размером — не более одного на тикер
			// в день (лимит через lastTrade/cooldown движка не нужен: счётчик
			// contrarianToday в Engine.cycle). Жёсткие стражи остаются.
			contrarian := false  // вход прошёл сквозь гейты фона на сильном сигнале ИИ
			pilotBypass := false // пилот-тренд: байпас порога фона активирован
			pilotNano := false   // пилот-тренд: микро-пилот каскада (совсем слабый балл)
			// Минимальный фон для противофонового входа (--contrarian-min-comp):
			// байпас гейтов фона разрешён, только когда техкомпозит не ниже порога.
			// Статистика 190 «сухих» (RVOL<1) ИИ-входов до 13.10.2026: композит < 0 —
			// win 26–33%, P/L −32.9k₽; композит ≥ 0.15 — win 71%, +9.6k₽. Сильный ИИ
			// против ЯВНО медвежьего технофона — не вход, а убыток с урезанным размером
			// (12.10.2026: SMLT/BANEP/CHMF ×50% → все стопы). 0 — прежнее поведение.
			contrarianOK := cfg.AIEarlyRelaxSize > 0 &&
				(cfg.ContrarianMinComp <= 0 || compositeScore(q) >= cfg.ContrarianMinComp) &&
				((q.Strategy == strategy.AIStrategyName && q.AIStrongBuy) ||
					q.Strategy == strategy.AIProgName ||
					q.Strategy == strategy.AI2ProgName ||
					q.Strategy == strategy.AI2StrategyName ||
					// «Вход против мастера» (06.10.2026, VKCO 13:05 / SVCB 12:27):
					// сильный технаборный сигнал против уверенного SELL ИИ-модуля
					// (SVCB: BUY 1.0 при ИИ −1.0 → конфликт-вето; дальше +3.5%).
					q.StratsMap[strategy.AIStrategyName] <= -0.9)
			// Пилот-тренд ([пилот-тренд]; решение владельца 22.10.2026): режим
			// «тренд» давал 0.3% кандидатов 19–22.10, и ВСЕ они резались порогами
			// фона (min-score/ai-min-композит). Для них байпасим только эти два
			// порога — вход урезанным размером (Action.TrendPilot → ×TrendPilotSize),
			// дневной лимит TrendPilotMaxDay в Cycle. Жёсткие стражи (композит-гейт
			// противофон, конфликт-hard, нож/пик, поведение, сессия, дедлайн,
			// план-дня) не смягчаются.
			pilotTrend := cfg.TrendPilotSize > 0 && q.Regime == "тренд"
			// Пилот-боковик ([пилот-боковик]; 23.10.2026): в боковые дни (23.10:
			// 52k отклонений «боковик», 0 сделок) счёт всегда 0/0 и статистика для
			// самообучения не копится. Контртрендовым стратегиям разрешаем
			// mean-reversion вход урезанным размером и дневным лимитом (Cycle).
			// Трендовые стратегии в боковике по-прежнему гасит SidewaysTrendVeto;
			// нож/пик/вола/широта/сессия/дедлайн/план-дня не смягчаются.
			pilotSide := cfg.SidePilotSize > 0 &&
				(q.Regime == "боковик" || q.Regime == "волатильность") &&
				!trendingStrategies[q.Strategy]
			// Вето «горячего защитного контекста» для входов по ИИ-модулю: если прямо
			// перед сигналом защитные гейты отклоняли вход ≥ --ai-gate-veto раз за окно
			// (пик/нож/сухой вход/боковик/широта), сетап слабый — ИИ-сигналу не верим
			// (IRKT 01.10: 3 цикла [фильтр-пик] подряд перед покупкой → стоп −1.3%
			// за 11 минут; VSEH 01.10: 5 отклонений «широта/боковик» перед ai-early).
			// Активные пороги самонастройки для этой ветки (в т.ч. ai-gate-veto ниже).
			tu := tuneAdj(q)
			if q.Strategy == strategy.AIStrategyName && cfg.AIGateVeto > 0 {
				vetoN := cfg.AIGateVeto - tu.th.AIGateVetoSub // ужесточение = сработать раньше
				if vetoN < 1 {
					vetoN = 1
				}
				if n, hot := gateHot(gctx, q.Ticker, now, vetoN, vetoWin); hot {
					debugf("[ai-гейт] вход %s отклонён: защитный контекст горячий (%d отклонений за %v, порог %d) — сигнал ИИ-модуля игнорируется", q.Ticker, n, vetoWin, vetoN)
					candJournalWrite(q, "long", "ai-гейт", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// «Явный консенсус против» — НЕ байпасится даже ai-early (05.10.2026, GAZP).
			// Противофоновый вход (06.10.2026) платит за проход урезанным размером.
			if aiEarly && cfg.AIEarlyConflictHard > 0 {
				if n := strongOppositionCount(q, true, cfg.AIEarlyConflictHard); n >= cfg.AIEarlyConflictN {
					if contrarianOK {
						contrarian = true
						debugf("[ai-early] лонг %s ПРОТИВОФОНОВЫЙ: консенсус против %d стратегий (≥ %.2f) — вход с размером ×%.0f%%", q.Ticker, n, cfg.AIEarlyConflictHard, cfg.AIEarlyRelaxSize*100)
					} else if cfg.AICascade {
						contrarian = true
						debugf("[ai-early] лонг %s КАСКАД: консенсус против (%d стратегий ≥ %.2f), но сильный сигнал ИИ — вход урезанным размером ×%.0f%% вместо вето", q.Ticker, n, cfg.AIEarlyConflictHard, cfg.AIEarlyEntry*100)
					} else {
						rec(q.Ticker, "wall") // контекст: wall
						noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("ai-early: явный консенсус против (%d стратегий с баллом ≥ %.2f)", n, cfg.AIEarlyConflictHard))
						debugf("[ai-early] лонг %s отклонён: явный консенсус против (%d стратегий ≥ %.2f) — ранний вход не покупает против технабора", q.Ticker, n, cfg.AIEarlyConflictHard)
						candJournalWrite(q, "long", "ai-early", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
				}
			}
			// Докупки через ai-early запрещены: усреднение в существующую позицию по
			// байпасу гейтов — чистый churn (VSEH 01.10: докупка 1043 шт через ai-early
			// в боковике при RVOL 0.73 через 10 минут после входа №1, за минуту срезана
			// ребалансом, через 5 минут −0.6%). Байпас — только для НОВОГО входа
			// (held == 0); докупки идут по обычным гейтам (в боковике они заблокированы).
			if aiEarly && held > 0 {
				debugf("[ai-early] лонг %s: докупка в позицию (%d шт) не байпасит гейты — усреднение по ai-early запрещено", q.Ticker, held)
				aiEarly = false
			}
			// Пер-тикерная историческая точность ИИ ([T320] пункт 5, уточнение
			// «Сделать»): уверенность «100%» ничего не стоит, если по ЭТОМУ тикеру
			// модель исторически ошибается. Точность копится на отложенной выборке
			// после каждого обучения (models/ticker_accuracy.json, с затуханием) и
			// штампуется в котировку в Cycle (q.AIAcc/q.AIAccN — Engine в decide()
			// недоступен). Тикеры без достаточной выборки — нейтральные (байпасы
			// как раньше): штрафуем только доказанно плохие, а не «пока неизученные».
			if cfg.AIEarlyMinAcc > 0 && (aiEarly || aiConfirm) {
				minN := cfg.AIAccMinSamples
				if minN <= 0 {
					minN = 10
				}
				if q.AIAccN >= minN && q.AIAcc < cfg.AIEarlyMinAcc {
					debugf("[ai-точность] лонг %s отклонён: историческая точность ИИ по тикеру %.0f%% (%d прогнозов) < порога %.0f%% — сильный сигнал ИИ не байпасит гейты на бумаге, где модель ошибается", q.Ticker, q.AIAcc*100, q.AIAccN, cfg.AIEarlyMinAcc*100)
					noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("точность ИИ по тикеру %.0f%% < %.0f%%", q.AIAcc*100, cfg.AIEarlyMinAcc*100))
					candJournalWrite(q, "long", "ai-точность", now)
					continue
				}
			}
			// Вето «не покупать против разворота ИИ-прогноза» (ALRS 01.10): ai-early
			// обходит конфликт-вето всех стратегий, но собственный shape-прогноз дня,
			// уже сигналящий «откат от пика после роста» (ИИ-прогноз ≤ −порога),
			// перебивает ранний вход — докупки 14:14/14:24 шли именно при таком
			// реверсе (−0.36). Обычные входы вето не трогает (у них конфликт-вето).
			if aiEarly && cfg.AIEarlyRevVeto > 0 {
				if rev, ok := q.StratsMap[strategy.AIProgName]; ok && rev <= -cfg.AIEarlyRevVeto {
					debugf("[ai-early] лонг %s отклонён: ИИ-прогноз сигнализирует разворот (%.2f ≤ −%.2f) — не покупаем против прогноза", q.Ticker, rev, cfg.AIEarlyRevVeto)
					candJournalWrite(q, "long", "ai-early", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Режим «боковик»: направленности нет, входы сливаются шумом и спредом —
			// новые лонги не открываем. Защитные выходы и стопы не затрагиваются.
			// Исключение — ранний вход по ИИ: входим с урезанным размером. Ещё одно —
			// повторный вход после прибыльного выхода, когда цена вернулась выше цены
			// выхода (q.ReentryAbove): выход был преждевременным, ход продолжился
			// (UWGN 13.10: grind-выход в ноль при пике +0.86%, затем +3.6% к вечеру).
			if cfg.AvoidSideways && q.Regime == "боковик" && !dependencies.replayRejection.skips(q.Ticker, "hard-sideways") {
				if aiEarly {
					debugf("[ai-early] лонг %s: боковик пропущен — сильный BUY ИИ-модуля, размер ×%.0f%%", q.Ticker, cfg.AIEarlyEntry*100)
				} else if aiConfirm {
					// [ИИ-конфирм]: двойное подтверждение (модуль + прогноз) — вход
					// платит размером (×AIPilotConfirmSize) и дневным лимитом (Cycle).
					debugf("[ИИ-конфирм] лонг %s: боковик пропущен — ИИ-модуль %.2f + ИИ-прогноз %.2f, размер ×%.0f%%", q.Ticker, q.StratsMap[strategy.AIStrategyName], q.StratsMap[strategy.AIProgName], cfg.AIPilotConfirmSize*100)
				} else if q.ReentryAbove > 0 && q.Price >= q.ReentryAbove {
					debugf("[re-entry] лонг %s: боковик пропущен — цена %.2f вернулась выше прибыльного выхода %.2f", q.Ticker, q.Price, q.ReentryAbove)
				} else if pilotSide {
					// [пилот-боковик]: контртрендовый mean-reversion — вход платит
					// размером (×SidePilotSize) и дневным лимитом (Cycle). Без
					// rec("wall") — макро-режим не питает «горячий контекст» (T020).
					debugf("[пилот-боковик] лонг %s: боковик пропущен — контртрендовая «%s», размер ×%.0f%%", q.Ticker, q.Strategy, cfg.SidePilotSize*100)
				} else {
					// Без rec("wall") (T020, 20.10): макро-режим — не показатель
					// качества сетапа; во флэте он отклонял сотни сигналов подряд
					// и накачивал «горячий контекст», который затем вето-запретом
					// гасил САМИ ai-early входы (20.10: ~3 700 отклонений
					// «защитный контекст горячий» поверх 20k боковика).
					debugf("[режим] вход %s отклонён: рынок в боковике — направленности нет", q.Ticker)
					noteRej(cfg, q.Ticker, "лонг", "Фильтр боковика закрыл вход")
					candJournalWrite(q, "long", "режим", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Мягкий режим-фильтр «боковика»: если входы в боковике разрешены, требуем
			// повышенный балл (по живым данным в боковике входы убыточны).
			// Для раннего входа по ИИ порог не повышаем — снимаем вместе с боковик-запретом.
			// Re-entry выше цены прибыльного выхода тоже снимает (см. AvoidSideways выше).
			if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && q.Score < cfg.RangeMinScore && !aiEarly &&
				!(q.ReentryAbove > 0 && q.Price >= q.ReentryAbove) && !pilotSide &&
				!dependencies.replayRejection.skips(q.Ticker, "range-score") {
				// Без rec("wall") — макро-режим не питает «горячий контекст» (T020).
				debugf("[режим] лонг %s отклонён: боковик — score=%.2f ниже повышенного порога %.2f", q.Ticker, q.Score, cfg.RangeMinScore)
				noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("Боковик. Сила сигнала %.2f при повышенном пороге %.2f", q.Score, cfg.RangeMinScore))
				candJournalWrite(q, "long", "режим", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// В режиме «боковик» трендовые стратегии дают ложные пробои — их входы гасим,
			// оставляя контртрендовые (отскок-уровень, ложный-пробой, канал, паттерны),
			// которые живут диапазоном и дают прибыль (15.09: канал +188 ₽, паттерны win 3/8).
			if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
				// Без rec("wall") — макро-режим не питает «горячий контекст» (T020).
				debugf("[боковик-тренд] лонг %s отклонён: трендовая стратегия «%s» во флэте", q.Ticker, q.Strategy)
				candJournalWrite(q, "long", "боковик-тренд", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Дедлайн новых входов: после cfg.LastEntryMinute (МСК) новые входы не
			// открываем — иначе вечером уходим «жёстким резом» в минусе.
			if !allowEntries {
				debugf("[дедлайн] лонг %s отклонён: входы закрыты после %.2d:%.2d МСК", q.Ticker, cfg.LastEntryMinute/60, cfg.LastEntryMinute%60)
				candJournalWrite(q, "long", "дедлайн", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Сессионный гейт входов: утренние минуты, копеечные бумаги, фантомные котировки.
			// Реверс-входы тоже гейтятся (утро — самый убыточный час сентября 2026).
			// Ранний вход по ИИ утренний гейт ТОЖЕ соблюдает (07.10.2026, решение
			// пользователя: RAGR 10:03:20 — ai-early «сухим» контрагентом в первые
			// минуты, −192 ₽; сентябрь: 10:00–10:30 = −47k₽ win 36%): до 10:00+N
			// не входит ничто; после окна ai-early работает как раньше. Качество
			// бумаги (копеечные/фантомные) проверяется как обычно.
			{
				sessCfg := cfg
				if tu.th.NoEntryAdd > 0 && sessCfg.NoEntryFirstMin > 0 {
					maxMinutes := int(^uint(0) >> 1)
					if sessCfg.NoEntryFirstMin > maxMinutes-tu.th.NoEntryAdd {
						sessCfg.NoEntryFirstMin = maxMinutes
					} else {
						sessCfg.NoEntryFirstMin += tu.th.NoEntryAdd
					}
				}
				if tu.th.MinPriceMult > 1 && sessCfg.MinEntryPrice > 0 {
					sessCfg.MinEntryPrice *= tu.th.MinPriceMult // ужесточение мин-цены
				}
				if blocked, why := entrySessionBlocked(sessCfg, q, now); blocked {
					debugf("[гейт] лонг %s отклонён: %s", q.Ticker, why)
					noteRej(cfg, q.Ticker, "лонг", why)
					candJournalWrite(q, "long", "гейт", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Реверс-фильтр «ИИ-прогноз»: для него снимаются защитные «против-ножа» фильтры
			// ниже (композит-гейт, тренд, нож, min-score, конфликт, моментум, RVOL).
			// Байпас НЕ действует на входы по «ИИ-модулю»: у ИИ-входов собственные усиленные
			// фильтры (ai-min-composite/ai-min-rvol, line ниже) и собственный ранний режим
			// (ai-early с полом RVOL) — реверс-метка от shape-прогноза не должна их
			// перепрыгивать. Раньше revL включал ЛЮБОЙ положительный балл «ИИ-прогноза»
			// (прогноз видит рост — обычное состояние) и снимал гейты у ИИ-входов (MDMG
			// 02.10: ai-early при RVOL 0.72 прошёл мимо ai-early-min-rvol 0.8, ai-min-
			// composite −0.09 < 0.1 — revL +0.29 снял RVOL-блок и ai-min-фильтры).
			revL := reversalLong(q) && q.Strategy != strategy.AIStrategyName
			// Вход против «чёткого нисходящего» часового ТФ в мягком режиме h1-фильтра
			// (пропущен с объёмным подтверждением): пониженный приоритет в ротации.
			h1Soft := false
			// Поведенческий слой (15.10.2026): вето лонга по измеренному за 10 лет
			// поведению бумаги (гэп/серия/просадка). Вето стоит ДО реверс-байпаса:
			// это риск-гейт, а не фоновый фильтр.
			if bp, ok := cfg.BehaviorPriors[q.Ticker]; ok && bp.VetoLong {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[behavior] лонг %s отклонён: %s", q.Ticker, bp.Why)
				noteRej(cfg, q.Ticker, "лонг", bp.Why)
				candJournalWrite(q, "long", "поведение", now)
				continue
			}
			// Контур самонастройки (этап 4): активные пороги обучаемых параметров
			// для ячейки контекста входа (час|режим|ликв|волат) + запрет ячейки
			// (tu вычислен в начале ветки лонга вместе с ai-gate-veto).
			cellPilot := false // Compatibility field; probes cannot override a saved ban.
			if tu.forbidden {
				noteRej(cfg, q.Ticker, "лонг", "сохранённый запрет торговой политики")
				candJournalWrite(q, "long", "auto-tune", now)
				continue
			}
			// Порог силы сигнала: слабые входы не открываем (экономим комиссии и
			// отсекаем мелкие стопы — см. MinEntryScore). Для реверса порог заменяет
			// собственный MinReturnPct фильтра + стоп под экстремумом.
			if cfg.MinEntryScore > 0 && q.Score < tu.minScore && !revL &&
				(pilotTrend || !dependencies.replayRejection.skips(q.Ticker, "min-score")) {
				if pilotTrend {
					// Каскад размеров (24.10.2026): балл решает размер пилота.
					// score ≥ softFloor → обычный пилот ×TrendPilotSize;
					// score ∈ [nanoFloor, softFloor) → микро-пилот ×TrendPilotNanoSize
					// (в «серые» дни движок собирает статистику вместо простоя,
					// 23.10: 84 сетапа с score 0.21–0.46 при пороге 0.80);
					// score < nanoFloor — шум, не входит вовсе.
					if cfg.TrendPilotNanoSize > 0 && q.Score < cfg.TrendPilotSoftFloor {
						if q.Score < cfg.TrendPilotNanoFloor && !dependencies.replayRejection.skips(q.Ticker, "pilot-score") {
							rec(q.Ticker, "wall") // контекст: wall
							debugf("[пилот-тренд] лонг %s отклонён: score=%.2f ниже нано-порога %.2f — шум не торгуем", q.Ticker, q.Score, cfg.TrendPilotNanoFloor)
							noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("Сила сигнала %.3f при минимуме для пилотного входа %.3f", q.Score, cfg.TrendPilotNanoFloor))
							candJournalWrite(q, "long", "min-score", now)
							continue
						}
						pilotNano = true
						debugf("[пилот-тренд] лонг %s: каскад — слабый балл (score=%.2f < %.2f) — вход микро-размером ×%.0f%%", q.Ticker, q.Score, cfg.TrendPilotSoftFloor, cfg.TrendPilotNanoSize*100)
					} else {
						pilotBypass = true
						debugf("[пилот-тренд] лонг %s: порог min-score %.2f пропущен (score=%.2f) — вход урезанным размером ×%.0f%%", q.Ticker, tu.minScore, q.Score, cfg.TrendPilotSize*100)
					}
				} else {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[min-score] лонг %s отклонён: score=%.2f < порога %.2f", q.Ticker, q.Score, tu.minScore)
					noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("Сила сигнала %.3f при минимуме %.3f", q.Score, tu.minScore))
					candJournalWrite(q, "long", "min-score", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Проактивный контур «план сессии» (B0/B4, живая интеграция 14.10.2026):
			// стратегия сгенерировала сигнал — контур проверяет план дня (уровни
			// предыдущего дня: экстремумы/VWAP/узлы объёма), запрещённые окна,
			// риск-бюджет дня и возвращает разрешение с множителем размера (ветка/
			// мягкий режим/суженный день). Контур НЕ генерирует сделок. Отказ —
			// с причиной; кандидат уходит в журнал (троттлинг 10 мин).
			var proactBranch string
			var proactExit *proactive.EntryExit
			proactMul := 0.0 // 0 = контур не участвовал (множитель 1)
			if dependencies.Proactive != nil {
				day := now.In(risk.MSK).Format("2006-01-02")
				ok, why, br, mul := dependencies.Proactive.Filter(q.Ticker, day, now, q.Price, 1, q.StratsMap[strategy.AIStrategyName])
				if !ok && !pilotTrend && !proactStructuralRejection(why) && cfg.ProactivePlanSoftMul > 0 {
					// Мягкий проход план-уровня (поручение владельца 26.10.2026):
					// сигнал вне ветки/плана — не отказ, а урезанный размер (как
					// для пилот-тренда, каскад 24.10): A/B-замеры показали, что
					// фильтр уровней НЕ отбирает (отклонённые не хуже одобренных;
					// 23.10: CBOM прошёл min-score каскадом и умер на «бумага вне
					// плана дня»). Пилот-тренд уже платит размером своим каскадом —
					// двойной скидки ему не даём. Структурные отказы (запрещённые
					// окна, лимит сделок/бюджет дня) остаются жёсткими для всех.
					debugf("[план-дня] лонг %s: мягкий проход мимо план-отказа (%s) — размер ×%.0f%%", q.Ticker, why, cfg.ProactivePlanSoftMul*100)
					ok, mul = true, cfg.ProactivePlanSoftMul
				}
				if !ok {
					// Пилот-тренд без мягкого прохода: структурные отказы контура.
					notePlan(q.Ticker, 1, false, br, 0, why)
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[план-дня] лонг %s отклонён: %s", q.Ticker, why)
					noteRej(cfg, q.Ticker, "лонг", why)
					candJournalWrite(q, "long", "план-дня", now)
					continue
				}
				proactBranch, proactMul = "", 1
				if br != nil {
					proactBranch = br.ID
					var err error
					proactExit, err = proactive.SealEntryExit(br, now, cfg.StepMins)
					if err != nil {
						const reason = "исходный план выхода не подтверждён"
						notePlan(q.Ticker, 1, false, br, 0, reason)
						noteRej(cfg, q.Ticker, "лонг", reason)
						continue
					}
				}
				proactMul = mul
				notePlan(q.Ticker, 1, true, br, mul, why)
			}
			// «Конфликт-вето»: не входим, если хоть одна стратегия набора (ВКЛЮЧАЯ саму
			// стратегию-победителя) даёт противоположный сигнал заметной силы. Композит может
			// быть слабым усреднением конфликта, а «мастер» (напр. ИИ-модуль) — уверенным SELL
			// при попытке открыть лонг: это «покупка падающего ножа» / «против мастера».
			// Ранний вход по ИИ конфликт-вето снимает: контр-стратегии во флэте (медвежий
			// паттерн/фибоначчи-откат) — норма перед ростом (SBER 01.10 10:57: ИИ +1.00 против
			// паттернов −0.75), в позицию ведёт именно мастер ИИ, а размер урезан.
			if cfg.ContradictThr > 0 && !revL && !aiEarly {
				oppThr := cfg.ContradictThr - tu.th.ConflictSub // ужесточение = нижe порог
				if oppThr < 0.05 {
					oppThr = 0.05
				}
				opposing, opp := strongestOpposition(q, true, true)
				if opp >= oppThr {
					if contrarianOK {
						contrarian = true
						debugf("[конфликт] лонг %s ПРОТИВОФОНОВЫЙ: противоположный балл %.2f ≥ %.2f, но сильный сигнал ИИ — вход с размером ×%.0f%%", q.Ticker, opp, oppThr, cfg.AIEarlyRelaxSize*100)
					} else if !dependencies.replayRejection.skips(q.Ticker, "конфликт") {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[конфликт] лонг %s отклонён: стратегии набора дают противоположный сигнал (|балл| %.2f ≥ %.2f)", q.Ticker, opp, oppThr)
						noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("«%s» даёт сигнал на продажу. Сила %.2f при пороге %.2f", opposing, opp, oppThr))
						candJournalWrite(q, "long", "конфликт", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
				}
			}
			// Адаптивная обратная связь: не входим в устойчиво убыточные бумаги.
			// ПРОБНЫЙ ВХОД (05.10.2026, ALRS): сильный сетап (балл ≥ AdvTrialScore)
			// допускается урезанным размером (×AdvTrialSize, applyRiskToBuy) — контур
			// адаптации получает доказательства и по сильным сигналам, а не молчит днями.
			if cfg.BlockedTickers[q.Ticker] {
				if cfg.AdvTrialScore > 0 && q.Score >= cfg.AdvTrialScore {
					trial = true
					debugf("[адаптация] ПРОБНЫЙ вход %s: тикер заблокирован, но сильный сетап (балл %.2f ≥ %.2f) — размер ×%.0f%%",
						q.Ticker, q.Score, cfg.AdvTrialScore, cfg.AdvTrialSize*100)
				} else {
					reason := fmt.Sprintf("адаптация: тикер заблокирован как устойчиво убыточный (балл %.2f < %.2f)", q.Score, cfg.AdvTrialScore)
					noteRej(cfg, q.Ticker, "лонг", reason)
					debugf("[адаптация] вход %s отклонён: тикер заблокирован как устойчиво убыточный", q.Ticker)
					candJournalWrite(q, "long", "адаптация", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// «Композит-гейт»: не входить в лонг против технического фона — когда базовые
			// технические индикаторы заметно медвежьи, а вход предлагает сильная, но
			// нестабильная рекомендация ИИ-модуля / иной мастер (напр. MOEX 23.09, SMLT
			// 29.09: сильный BUY ИИ при композите −0.42 → −3.7%, доведён до жёсткого реза).
			// Применяется и к реверс-входам: разворотный лонг при заметно отрицательном
			// технофоне — это «ловля падающего ножа», а не осознанный отскок от дна
			// (SBER 28.09: реверс-лонг по ИИ BUY 100% при композите −0.27…−0.41 → −1.1%).
			// Ранее сильная рекомендация ИИ-модуля (BUY, уверенность ≥ aiStrongBuyConf) обходила
			// этот гейт «по выбору пользователя» — инциденты SBER/SMLT показали, что вход
			// «сильного ИИ» против явно медвежьего технофона систематически убыточен; теперь
			// композит-гейт действует и на него (только кусок rvol-композит ниже остаётся
			// за weak-AI; сам сильный BUY ИИ по-прежнему учитывает широту/нож/конфликт).
			if cfg.CompositeGate > 0 {
				gate := cfg.CompositeGate - tu.th.CompositeGateSub // ужесточение: меньше порога
				if gate < 0.05 {
					gate = 0.05
				}
				relax := bounceRelaxOK(q, cfg)
				if relax {
					gate = cfg.BounceRelaxGate // смягчили гейт для подтверждённого отскока
				}
				// [breadth-ослаб] (27.10.2026): в дни с широкой «зелёной» лентой контртрендовые
				// стратегии систематически «медвежат» на старте роста — единый порог режет входы
				// (27.10: breadth 0.81, SBER −0.31 → вето при +1.2% хода). Ослабляем порог, только
				// если это ДЕЙСТВИТЕЛЬНО ослабление (CompositeGateBreadth больше текущего gate).
				if !relax && cfg.CompositeBreadthMin > 0 && cfg.CompositeGateBreadth > gate &&
					safePct(breadth.LongOK, breadth.Total) >= cfg.CompositeBreadthMin*100 {
					gate = cfg.CompositeGateBreadth
					debugf("[композит-гейт] %s: breadth %.1f%% ≥ %.0f%% — порог ослаблен до %.2f", q.Ticker, safePct(breadth.LongOK, breadth.Total), cfg.CompositeBreadthMin*100, gate)
				}
				if cs := compositeScore(q); cs <= -gate {
					if contrarianOK && !relax {
						// Противофоновый вход: разрешаем, платим урезанным размером.
						contrarian = true
						debugf("[композит-гейт] лонг %s ПРОТИВОФОНОВЫЙ: техкомпозит %+.2f ≤ −%.2f, но сильный сигнал ИИ — вход с размером ×%.0f%%", q.Ticker, cs, gate, cfg.AIEarlyRelaxSize*100)
					} else if aiEarly && cfg.AICascade && !relax {
						contrarian = true
						debugf("[композит-гейт] лонг %s КАСКАД: техкомпозит %+.2f ≤ −%.2f, но сильный сигнал ИИ (≥0.9) — вход урезанным размером ×%.0f%% вместо вето", q.Ticker, cs, gate, cfg.AIEarlyEntry*100)
					} else {
						if relax {
							rec(q.Ticker, "wall") // контекст: wall
							debugf("[композит-гейт] лонг %s отклонён: техкомпозит %+.2f ≤ −%.2f — даже подтверждённый отскок против уж очень сильного технофона", q.Ticker, cs, gate)
						} else {
							rec(q.Ticker, "wall") // контекст: wall
							debugf("[композит-гейт] лонг %s отклонён: техкомпозит %+.2f ≤ −%.2f — покупка против технофона (в т.ч. сильный BUY ИИ)", q.Ticker, cs, gate)
						}
						noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("Технический балл %+.2f при пороге для покупки %+.2f", cs, -gate))
						candJournalWrite(q, "long", "композит-гейт", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
				}
			}
			// Усиленные фильтры входов по стратегии «ИИ-модуль» (q.Strategy): «слабый
			// технофон + сильный ИИ» систематически убыточен (SMLT 30.09: вход по ИИ BUY
			// при техкомпозите +0.064, RVOL 0.39, волатильности ~23% → полный стоп −1.93%).
			// В отличие от общих порогов ниже, эти действуют ТОЛЬКО на ИИ-входы и не режут
			// остальные стратегии. 0 — на ИИ-вход действует только общий фильтр (или ничего).
			// Ранний вход по ИИ их снимает: их смысл «дождись фона/объёма» противоположен
			// самой идее входа до подтверждения (композит-гейт выше остаётся).
			if q.Strategy == strategy.AIStrategyName && !revL && !aiEarly {
				if contrarianOK {
					contrarian = true // противофоновый: ИИ-фильтры фона платятся размером
				} else if pilotTrend {
					// Пилот-тренд: слабый фон допустим урезанным размером; RVOL- и
					// вола-стражи ИИ-входа НЕ байпасятся («сухой»/«взвинченный» вход
					// и в тренде — не вход).
					pilotBypass = true
					debugf("[пилот-тренд] лонг %s: порог ai-min-композит %.2f пропущен (фон %+.3f) — вход урезанным размером ×%.0f%%", q.Ticker, cfg.AIMinComposite+tu.th.AIMinCompAdd, compositeScore(q), cfg.TrendPilotSize*100)
				} else {
					aiComp := cfg.AIMinComposite + tu.th.AIMinCompAdd
					aiRvol := cfg.AIMinRvol + tu.th.AIMinRvolAdd
					aiVol := cfg.AIMaxVol - tu.th.AIMaxVolSub // ужесточение = ниже потолок
					if aiVol < 0.01 {
						aiVol = 0.01
					}
					if cfg.AIMinComposite > 0 && compositeScore(q) < aiComp {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[ai-min-композит] лонг %s отклонён: ИИ-вход при техкомпозите %+.3f < %.2f — слабый фон", q.Ticker, compositeScore(q), aiComp)
						candJournalWrite(q, "long", "ai-min-композит", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
					if cfg.AIMinRvol > 0 && q.RVOL < aiRvol {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[ai-min-rvol] лонг %s отклонён: %s", q.Ticker, relativeVolumeRefusal(q, aiRvol))
						noteLowRelativeVolume(cfg, q, "лонг", aiRvol)
						candJournalWrite(q, "long", "ai-min-rvol", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
					if cfg.AIMaxVol > 0 && q.Volatility > aiVol*100 {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[ai-max-vol] лонг %s отклонён: ИИ-вход при волатильности %.1f%% > %.0f%% — «взвинченный» тикер", q.Ticker, q.Volatility, aiVol*100)
						candJournalWrite(q, "long", "ai-max-vol", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
				}
			}
			// «Объёмный всплеск против слабого композита» (AFLT 28.09): НЕ покупаем объёмный
			// разгон (RVOL ≥ RvolCompRvol) при НЕположительном техническом композите (≤
			// RvolCompComp). Композит слабоотрицательный, а вход даёт сильный единичный сигнал
			// «объёмы»/ИИ — классический «погоня за всплеском объёма» в нейтрально-медвежий
			// технофон, который затем откатывает. Выключен при RvolCompRvol ≤ 0.
			if cfg.RvolCompGate && cfg.RvolCompRvol > 0 && q.RVOL >= cfg.RvolCompRvol &&
				compositeScore(q) <= cfg.RvolCompComp && !revL {
				rec(q.Ticker, "wall") // контекст: wall
				technical := compositeScore(q)
				debugf("[rvol-композит] лонг %s отклонён: объёмный всплеск RVOL=%.1f при композите %+.2f — покупка разгона против технофона", q.Ticker, q.RVOL, technical)
				noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("Относительный объём %.2f× при пороге %.2f×. Технический балл %+.2f при пороге %+.2f", q.RVOL, cfg.RvolCompRvol, technical, cfg.RvolCompComp))
				candJournalWrite(q, "long", "rvol-композит", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Пол абсолютной ликвидности ленты (NKNC 02.10): RVOL — ОТНОСИТЕЛЬНАЯ
			// метрика, «+22×» от базы 1-10 акций на пустой ленте — фантом, а не
			// объёмный сигнал («объёмы» BUY 1.0 при 72 акциях за полдня при норме
			// 163 тыс.). В бумагу с медианным оборотом ниже порога не входим вовсе:
			// движение там диктует спред, наш ордер двигает цену. Гейт безусловный —
			// реверсы/ai-early не байпасят (это вопрос ИСПОЛНЕНИЯ, не фона).
			if cfg.MinTurnover > 0 && q.TurnoverPM < tu.turnMin && !dependencies.replayRejection.skips(q.Ticker, "обороты") {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[обороты] лонг %s отклонён: медианный оборот %.0f ₽/мин < %.0f ₽/мин — пустая лента (RVOL %.1f — фантом от нулевой базы)", q.Ticker, q.TurnoverPM, tu.turnMin, q.RVOL)
				noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("Медианный оборот %.0f ₽/мин при минимуме %.0f ₽/мин", q.TurnoverPM, tu.turnMin))
				candJournalWrite(q, "long", "обороты", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Трендовый фильтр новых входов: не покупаем, пока цена ниже долгой SMA
			// (избегаем «падения ножей»), если он включён. Реверс-вход — намеренный
			// отскок от дна, для него фильтр снимается. Ранний вход по ИИ тоже снимает:
			// в боковике у нижней границы цена закономерно ниже SMA — это точка входа
			// перед ростом, а не нож (резкий имнульс отдельно гасит страж ножа).
			if cfg.TrendBars > 0 && !q.TrendOK && !revL && !aiEarly && !dependencies.replayRejection.skips(q.Ticker, "фильтр-тренд") {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[фильтр-тренд] вход %s отклонён: цена ниже SMA(%d) — «падающий нож»", q.Ticker, cfg.TrendBars)
				noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("Цена ниже или равна средней за %d свечей", cfg.TrendBars))
				candJournalWrite(q, "long", "фильтр-тренд", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Старший таймфрейм (MTF): новый лонг только при восходящем дневном тренде.
			// Для раннего входа по ИИ снимается — рост начинается до подтверждения ТФ.
			if cfg.HTFBars > 0 && !q.HTFOK && !aiEarly {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[HTF-фильтр] вход %s отклонён: старший таймфрейм не восходящий", q.Ticker)
				candJournalWrite(q, "long", "HTF-фильтр", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Часовой таймфрейм (MTF-H1): против «чёткого нисходящего» часового тренда
			// (цена ниже EMA(H1Bars), EMA клонится вниз) новые лонги не открываем, даже
			// если минутные индикаторы кричат «покупай» — включая ai-early и реверсы
			// «ИИ-прогноз» (покупка против часового тренда и есть ловля ножа, IRKT 01.10).
			// Мягкий режим («подтверждение») пропускает вход с объёмным подтверждением,
			// но с пониженным приоритетом в ротации (см. entryCandidate.h1Soft).
			if cfg.H1Bars > 0 && q.H1Down {
				if cfg.H1Mode == "подтверждение" {
					if q.RVOL < cfg.H1ConfirmRvol {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[h1-фильтр] вход %s отклонён: часовой ТФ нисходящий, объёмного подтверждения нет (RVOL %.2f < %.2f)", q.Ticker, q.RVOL, cfg.H1ConfirmRvol)
						noteRej(cfg, q.Ticker, "лонг", "Часовой тренд снижается. "+relativeVolumeRefusal(q, cfg.H1ConfirmRvol))
						candJournalWrite(q, "long", "h1-фильтр", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
					h1Soft = true
					debugf("[h1-фильтр] вход %s: против нисходящего H1, но есть объёмное подтверждение (RVOL %.2f) — пониженный приоритет", q.Ticker, q.RVOL)
				} else {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[h1-фильтр] вход %s отклонён: часовой ТФ нисходящий (EMA(%d)) — не покупаем против тренда", q.Ticker, cfg.H1Bars)
					candJournalWrite(q, "long", "h1-фильтр", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// «Моментум-гейт»: префильтр новых лонгов. Лонг по ЛЮБОЙ стратегии, кроме
			// самой «моментум», гасится, пока бычья структура моментума не подтверждена
			// (q.MomUp: цена > SMA(30), SMA(30) растёт, EMA(10) > EMA(30)). Сама «моментум»
			// по построению входит только в подтверждённый восходящий тренд.
			if cfg.MomentumGate && !q.MomUp && q.Strategy != "моментум" && !revL && !aiEarly {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[моментум-гейт] лонг %s отклонён: тренд не подтверждён моментумом (бычая структура отсутствует)", q.Ticker)
				candJournalWrite(q, "long", "моментум-гейт", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Рыночная широта (risk-off): если большинство бумаг ниже своих трендов, новый
			// лонг в «массовое падение» — почти всегда «покупка ножа», гасим все входы.
			// Порог — флаг + ужесточение самонастройки (сравнение по посчитанным счётчикам).
			if reason := breadth.longRefusal(cfg.BreadthMin, tu.th.BreadthAdd); reason != "" &&
				!dependencies.replayRejection.skipsBreadth(q.Ticker, breadth) {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[широта] лонг %s отклонён: %s", q.Ticker, reason)
				noteRej(cfg, q.Ticker, "лонг", reason)
				candJournalWrite(q, "long", rejectedBreadthRule, now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// RVOL (Scanz/TrendSpider): вход только при повышенном относительном объёме.
			// Для реверса объём не обязателен — ловим сам отскок от свежего дна.
			// Ранний вход по ИИ снимает полное требование объёма (RVOLMin: объём приходит
			// следом за ростом), но НЕ «сухой» вход вовсе: ниже AIEarlyMinRvol ранний
			// вход не открывается — вход без объёма в затухающий ход — сигнал слабости
			// (VSEH 01.10: докупка через ai-early при RVOL 0.73 → через 5 минут −0.6%).
			if cfg.RVOLMin > 0 && q.RVOL < tu.rvolMin && !revL {
				if aiEarly && cfg.AIEarlyMinRvol > 0 && q.RVOL < cfg.AIEarlyMinRvol {
					if contrarianOK {
						contrarian = true
						debugf("[ai-early] лонг %s ПРОТИВОФОНОВЫЙ: RVOL=%.2f ниже %.2f, но сигнал ИИ сильный — вход с размером ×%.0f%%", q.Ticker, q.RVOL, cfg.AIEarlyMinRvol, cfg.AIEarlyRelaxSize*100)
					} else {
						debugf("[ai-early] лонг %s отклонён: %s", q.Ticker, relativeVolumeRefusal(q, cfg.AIEarlyMinRvol))
						noteLowRelativeVolume(cfg, q, "лонг", cfg.AIEarlyMinRvol)
						candJournalWrite(q, "long", "ai-early", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
				} else if !aiEarly {
					if contrarianOK {
						contrarian = true
						debugf("[RVOL] вход %s ПРОТИВОФОНОВЫЙ: RVOL=%.2f ниже %.2f, но сильный сигнал ИИ — вход с размером ×%.0f%%", q.Ticker, q.RVOL, tu.rvolMin, cfg.AIEarlyRelaxSize*100)
					} else if !dependencies.replayRejection.skips(q.Ticker, "RVOL") {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[RVOL] вход %s отклонён: %s", q.Ticker, relativeVolumeRefusal(q, tu.rvolMin))
						noteLowRelativeVolume(cfg, q, "лонг", tu.rvolMin)
						candJournalWrite(q, "long", "RVOL", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
				}
			}
			// Реверс-вход ловит отскок от дна — объём не обязателен по построению
			// фильтра, но совсем «сухое дно» при падающем ходе — не отскок, а перекат
			// ножа (IRKT 01.10: реверс-вход при RVOL 0.17 → стоп −1.3% за 11 минут).
			if revL && cfg.RevMinRvol > 0 && q.RVOL < cfg.RevMinRvol {
				debugf("[rev-rvol] реверс-вход %s отклонён: %s", q.Ticker, relativeVolumeRefusal(q, cfg.RevMinRvol))
				noteLowRelativeVolume(cfg, q, "лонг", cfg.RevMinRvol)
				continue
			}
			// Фон-гейт реверс-входа: реверс снимает конфликт-вето и снижает RVOL-гейт,
			// а композит-гейт (0.25) молчит на «умеренно медвежьем» фоне. TRMK/BELU
			// 14.10: куплены по «ИИ-прогнозу» при композите −0.17…−0.19 и «падающей
			// звезде» −0.75 — обе в минусе за час. Реверсу разрешаем фон не глубже
			// −RevMinComp: глубже это «ловля ножа», а не осознанный отскок (0 — выкл).
			// Отсечения идут в журнал кандидатов («rev-фон») — аудитор фильтров
			// посчитает контрфактику класса и подскажет, оставить ли порог.
			if cs := compositeScore(q); revL && cfg.RevMinComp > 0 && cs < -cfg.RevMinComp {
				debugf("[rev-фон] реверс-вход %s отклонён: техкомпозит %+.2f ниже −%.2f — покупка против медвежьего технофона", q.Ticker, cs, cfg.RevMinComp)
				candJournalWrite(q, "long", "rev-фон", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// [rev-фон+] — ТРЕБОВАНИЕ ПОДДЕРЖИВАЮЩЕГО фона для реверс-входов (15.10.2026,
			// PHOR/VSEH/RNFT 14.10): недостаточно «не явно медвежьего» — реверс «ИИ-прогноз»
			// разрешён только при техкомпозите ≥ +RevMinCompPos. Замер класса (190 сделок,
			// 13.10): композит ≥ +0.15 — win 71% (+9.6k₽), < 0 — win 26–33% (−32.9k₽);
			// нейтральный фон (+0.06…+0.18) у реверсов давал серии стопов (VSEH −665,
			// RNFT −922). PHOR-кейс: композит к филлу −0.28 при «ИИ-прогноз +0.90» → стоп.
			if cs := compositeScore(q); revL && cfg.RevMinCompPos > 0 && cs < cfg.RevMinCompPos {
				debugf("[rev-фон+] реверс-вход %s отклонён: техкомпозит %+.2f < +%0.2f — реверс требует поддерживающего фона", q.Ticker, cs, cfg.RevMinCompPos)
				noteRej(cfg, q.Ticker, "лонг", "rev-фон+: композит ниже поддерживающего порога")
				candJournalWrite(q, "long", "rev-фон+", now)
				continue
			}
			// [rev-bias] — вето самообучаемой модели против реверс-входа (15.10.2026,
			// тот же разбор): все три убыточных входа 14.10 (VSEH/PHOR/RNFT) шли при
			// негативном bias нейросети сделок −0.36…−0.47 («модель против»), который
			// лишь снижал балл, но не блокировал. Реверс при bias ≤ RevMinBias — не
			// «ранний вход перед ростом», а ставка против опыта модели. Активен только
			// при RevMinBias < 0 (0 и выше — выкл); модель не обучена (bias 0) — молчит.
			// Отсечения — журнал («rev-bias»).
			if revL && cfg.RevMinBias < 0 && q.traceModel <= cfg.RevMinBias {
				debugf("[rev-bias] реверс-вход %s отклонён: bias нейросети %+.2f ≤ %0.2f — модель против", q.Ticker, q.traceModel, cfg.RevMinBias)
				noteRej(cfg, q.Ticker, "лонг", "rev-bias")
				candJournalWrite(q, "long", "rev-bias", now)
				continue
			}
			// Комбинированный гейт «слабый объём И противный технофон»: НЕ открываем новый лонг,
			// когда ОДНОВРЕМЕННО нет подтверждения объёмом (RVOL < WeakRvol) и техкомпозит
			// отрицательный (< WeakComposite). Такой вход — «сухой» сигнал против фона, часто
			// по сильной единичной стратегии/ИИ (30.09: ALRS — RVOL 0.37 при композите −0.43,
			// покупка по ИИ → убыток −1.77%). Отдельно RVOLMin (по объёму) или CompositeGate
			// (по композиту) жёстче; здесь нужен именно класс «нет ни объёма, ни фона».
			// Ранний вход по ИИ снимает (его случай — ровно «флэт без объёма и фона»).
			if cfg.WeakRvol > 0 && q.RVOL < cfg.WeakRvol+tu.th.WeakRvolAdd &&
				compositeScore(q) < cfg.WeakComposite+tu.th.WeakCompAdd && !aiEarly {
				if contrarianOK {
					contrarian = true
					debugf("[слабый-вход] лонг %s ПРОТИВОФОНОВЫЙ: RVOL=%.2f при композите %+.2f, но сильный сигнал ИИ — вход с размером ×%.0f%%", q.Ticker, q.RVOL, compositeScore(q), cfg.AIEarlyRelaxSize*100)
				} else {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[слабый-вход] лонг %s отклонён: RVOL=%.2f < %.2f при композите %+.2f — нет ни объёма, ни фона", q.Ticker, q.RVOL, cfg.WeakRvol, compositeScore(q))
					candJournalWrite(q, "long", "слабый-вход", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Страж «падающего ножа»: не входим в лонг на свежем резком падении. Реверс
			// — это именно покупка после падения (отскок от дна), для него страж снимается.
			if !revL && impulseGuardBlocks(-q.DropPct, cfg.KnifePct, tu.th.KnifeSub) {
				rec(q.Ticker, "knife") // контекст: knife
				debugf("[фильтр-нож] лонг %s отклонён: имнульс %.1f%% за 10 свечей — падающий нож", q.Ticker, q.DropPct)
				candJournalWrite(q, "long", "фильтр-нож", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// «Разогретый нож»: не входим в лонг в разогретой волатильной бумаге с огромным
			// относительным объёмом сразу после свежего имнульса вниз. Это «покупка вершины
			// разгона»: пример ROSN 22.09 — RVOL 5.7, vol 17%, −1.1% до входа → затем ещё −1.7%.
			// Ранний защитный гейт поверх общего «ножа»: заточен под высокий RVOL в режиме
			// волатильности. Выключен при HotKnifeRvol ≤ 0.
			if cfg.HotKnifeRvol > 0 && q.RVOL >= cfg.HotKnifeRvol &&
				q.Regime == "волатильность" && q.Volatility >= cfg.HotKnifeVolPct &&
				q.DropPct <= -cfg.HotKnifeDropPct && !revL {
				rec(q.Ticker, "knife") // контекст: knife
				debugf("[разогретый-нож] лонг %s отклонён: RVOL=%.1f vol=%.1f%% имнульс %.1f%% — покупка вершины разгона", q.Ticker, q.RVOL, q.Volatility, q.DropPct)
				candJournalWrite(q, "long", "разогретый-нож", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Страж «пика» (зеркало ножа): не входим в лонг на свежем резком РОСТЕ — не
			// покупаем вершину разогретого имнульса (далее вероятен откат).
			if impulseGuardBlocks(q.DropPct, cfg.PeakPct, tu.th.PeakSub) {
				rec(q.Ticker, "peak") // контекст: peak
				debugf("[фильтр-пик] лонг %s отклонён: имнульс %.1f%% за 10 свечей — покупка вершины", q.Ticker, q.DropPct)
				candJournalWrite(q, "long", "фильтр-пик", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			if cfg.NearPeakPct > 0 && q.HighPeak > 0 &&
				q.Price >= q.HighPeak*(1-cfg.NearPeakPct/100) &&
				q.DropPct >= cfg.NearPeakRun &&
				compositeScore(q) <= cfg.NearPeakComp {
				rec(q.Ticker, "peak") // контекст: peak
				debugf("[у-верха] лонг %s отклонён: цена %.2f в %.2f%% от 30-мин верха %.2f, разгон %+.2f%% при композите %+.2f — не покупаем верх разогретого хода против фона (GEMC 14.10)", q.Ticker, q.Price, (1-q.Price/q.HighPeak)*100, q.HighPeak, q.DropPct, compositeScore(q))
				noteRej(cfg, q.Ticker, "лонг", "у верха 30-мин диапазона при разгоне против технофона")
				candJournalWrite(q, "long", "у-верха", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Кап волатильности: не входим в аномально «взвинченный» тикер — риск
			// разрыва стопа (стоим далеко от рынка и на следующем опросе уже под стопом).
			// Волатильность q.Volatility уже в процентах (>0), порог cfg.MaxVol — доля;
			// сравниваем в одних единицах (процентах).
			if cfg.MaxVol > 0 && q.Volatility > (cfg.MaxVol-tu.th.MaxVolSub)*100 {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[кап-vol] лонг %s отклонён: волатильность %.1f%% выше порога %.0f%%", q.Ticker, q.Volatility, cfg.MaxVol*100)
				candJournalWrite(q, "long", "кап-vol", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// VWAP-направление (анкер исполнения): в лонг входим только когда цена НЕ ниже
			// сессионного VWAP — не покупаем против слабости ниже средневзвешенной цены дня
			// (топ-500: №001). Нет данных/объёма (Vwap==0) — фильтр пропускает. Для реверса
			// от дна фильтр снимается (это вход в ослабление по определению).
			if cfg.VWAPFilter && q.Vwap > 0 && q.Price < q.Vwap && !revL {
				debugf("[VWAP] лонг %s отклонён: цена %.2f ниже VWAP %.2f (−%.2f%%)", q.Ticker, q.Price, q.Vwap, q.VwapPct)
				candJournalWrite(q, "long", "VWAP", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			lt, knownTrade := lastTrade[q.Ticker]
			if reason := configuredEntryCooldownReason(cfg.Cooldown, lt, knownTrade, now); reason != "" {
				debugf("[cooldown] вход %s отклонён: %s", q.Ticker, reason)
				candJournalWrite(q, "long", "cooldown", now)
				continue
			}
			// Гейты обходных входов (T320, 29.10.2026, разбор SBERP −307₽: вход
			// ai-early ×50% + пилот-боковик ×25% + «вне плана» ×75% при композите
			// −0.03 и R:R 0.43 у сопротивления 298.65). Действуют только на НОВЫЕ
			// лонги (held == 0), прошедшие хотя бы один обход гейтов; обычные
			// входы, докупки и все выходы не затрагиваются. Порядок: стек →
			// композит → R:R → дистанция до сопротивления.
			if held == 0 {
				// Считаем «стек» обходных механизмов этого входа (какие байпасы
				// его оплатили). Ранний ИИ-вход и противофоновый/каскад — одна
				// размерность (один и тот же сильный сигнал ИИ, платящий размером
				// за фон); пилотные пробы (тренд/боковик/ячейка) — вторая;
				// пробный вход заблокированного тикера — третья; мягкий проход
				// «вне плана дня» (урезание без ветки) — четвёртая.
				bypassDims := 0
				if aiEarly || aiConfirm || contrarian {
					bypassDims++
				}
				if pilotSide || pilotBypass || pilotNano || cellPilot {
					bypassDims++
				}
				if trial {
					bypassDims++
				}
				proactSoft := proactBranch == "" && proactMul > 0 && proactMul < 1
				if proactSoft {
					bypassDims++
				}
				// Фикс 4: запрет «стека» обходов — «не уверен — не торгуй».
				if cfg.BypassStackMax > 0 && bypassDims >= cfg.BypassStackMax {
					debugf("[стек-обходов] лонг %s отклонён: %d обходных механизма на одном входе (лимит %d) — вход запрещён, а не урезан в очередной раз (SBERP 29.10: ai-early ×50%% + пилот ×25%% + вне плана ×75%% → стоп −307₽)", q.Ticker, bypassDims, cfg.BypassStackMax)
					noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("стек обходов: %d байпаса на одном входе", bypassDims))
					candJournalWrite(q, "long", "стек-обходов", now)
					continue
				}
				if bypassDims > 0 {
					// Фикс 2: ранний ИИ-вход в боковике — только при согласном фоне.
					if cfg.AIEarlyMinComp > 0 && (aiEarly || aiConfirm) && q.Regime == "боковик" {
						if cs := compositeScore(q); cs < cfg.AIEarlyMinComp {
							debugf("[ai-early-композит] лонг %s отклонён: ранний ИИ-вход в боковике при техкомпозите %+.2f < %.2f — байпас без согласия технабора запрещён (SBERP 29.10: −0.03 → стоп −307₽)", q.Ticker, cs, cfg.AIEarlyMinComp)
							noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("ai-early в боковике при композите %+.2f < %.2f", cs, cfg.AIEarlyMinComp))
							candJournalWrite(q, "long", "ai-early-композит", now)
							continue
						}
					}
					// Фикс 1: R:R-гейт — цель ИИ должна перекрывать стоп движка.
					if cfg.BypassMinRR > 0 && q.AITarget > q.Price && q.StopLoss > 0 && q.StopLoss < q.Price {
						stop := q.StopLoss
						if cfg.MinStopPct > 0 && stop > q.Price*(1-cfg.MinStopPct) {
							stop = q.Price * (1 - cfg.MinStopPct) // фактический пол стопа движка
						}
						if stop < q.Price {
							rr := (q.AITarget - q.Price) / (q.Price - stop)
							if rr < cfg.BypassMinRR {
								debugf("[R:R-гейт] лонг %s отклонён: обходной вход с R:R %.2f < %.2f (цель %.2f = %+.2f%%, стоп %.2f = −%.2f%%) — риск больше цели, в боковике математически проигрышно (SBERP 29.10: R:R 0.48)", q.Ticker, rr, cfg.BypassMinRR, q.AITarget, (q.AITarget/q.Price-1)*100, stop, (1-stop/q.Price)*100)
								noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("обходной вход с R:R %.2f < %.2f", rr, cfg.BypassMinRR))
								candJournalWrite(q, "long", "R:R-гейт", now)
								continue
							}
						}
					}
					// Фикс 3: дистанция до сопротивления — не покупать у верхней
					// границы диапазона (уровни плана сессии видны до входа).
					if cfg.BypassResistATR > 0 && q.Regime == "боковик" && dependencies.Proactive != nil {
						atr := dependencies.Proactive.PlanATR(q.Ticker)
						if atr <= 0 && q.Volatility > 0 {
							atr = q.Volatility / 100 * q.Price // фолбэк: среднедневной ход ≈ ATR
						}
						if atr > 0 {
							if res := dependencies.Proactive.ResistAbove(q.Ticker, q.Price); res > 0 && res-q.Price < cfg.BypassResistATR*atr {
								debugf("[дистанция-сопротивления] лонг %s отклонён: обходной вход в %.2f%% от сопротивления %.2f (< %.1f×ATR=%.2f) — не покупаем у верхней границы боковика (SBERP 29.10: вход под 298.65)", q.Ticker, (res/q.Price-1)*100, res, cfg.BypassResistATR, cfg.BypassResistATR*atr)
								noteRej(cfg, q.Ticker, "лонг", fmt.Sprintf("сопротивление %.2f в %.2f%% (< %.1f×ATR)", res, (res/q.Price-1)*100, cfg.BypassResistATR))
								candJournalWrite(q, "long", "дистанция-сопротивления", now)
								continue
							}
						}
					}
				}
			}
			// Лимит размера ОДНОЙ ЗАЯВКИ (а не итоговой позиции по бумаге): каждая заявка —
			// и новый вход, и докупка — берёт долю от ВСЕГО депозита (свободные + позиции +
			// зарезервированные заявками), но не больше реально доступных свободных средств.
			// Бывшее поведение «лимит на бумагу» (бюджет − стоимость позиции, чтобы итоговая
			// доля по тикеру не превышала MaxShare) убрано: теперь позицию можно наращивать
			// серией докупок, каждая из которых не больше MaxShare депозита.
			budget := deposit * cfg.MaxShare
			if budget <= 0 || free <= 0 {
				debugf("[лимит] вход %s отклонён: свободный капитал = %.2f (позиция уже у лимита?)", q.Ticker, free)
				candJournalWrite(q, "long", "лимит", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			if budget > free {
				budget = free
			}
			shares := int(budget/q.Price/float64(l)) * l
			if shares <= 0 {
				debugf("[лимит] покупка %s: бюджета недостаточно (free=%.2f, price=%.2f, lot=%d) — пропуск", q.Ticker, free, q.Price, l)
				continue
			}
			debugf("[рекомендация] ПОКУПАТЬ %s: score=%.2f, цена=%.2f, лот=%d, бюджет=%.2f → %d шт", q.Ticker, q.Score, q.Price, l, budget, shares)
			if td := q.traceDesc(sig); td != "" {
				debugf("[рекомендация] %s (детально): %s", q.Ticker, td)
			}
			entryCands = append(entryCands, entryCandidate{
				quoteIdx: i, long: true, existing: held > 0, score: q.Score, h1Soft: h1Soft,
				act: Action{Ticker: q.Ticker, IsBuy: true, Shares: shares,
					Price: q.BuyLimit, Reason: "сигнал покупки",
					Strategy: q.Strategy, Strats: q.Strats, AIDriven: q.AIDriven, AITarget: q.AITarget,
					AIStop: q.StopLoss, Rev: revL,
					AIEarly: aiEarly, Trial: trial, Contrarian: contrarian,
					TrendPilot: pilotBypass, TrendPilotNano: pilotNano,
					CellPilot: cellPilot,
					SidePilot: pilotSide, AIConfirm: aiConfirm,
					ProactMul: proactMul, ProactBranch: proactBranch, ProactExit: proactive.CopyEntryExit(proactExit)},
			})
			continue
		}

		// ОТКРЫТИЕ ШОРТА: по сильной рекомендации «продавать» без бумаги в портфеле
		// (при включённой марже) открываем короткую позицию. Только до входа (held==0),
		// по отрицательному баллу и нисходящему тренду. Точный размер пересчитает
		// applyRiskToShort в Cycle с учётом маржевых лимитов.
		if held == 0 && cfg.Short && sig == strategy.Sell && q.Score < 0 {
			trial := false // пробный вход при блокировке адаптацией (зеркало лонга)
			// Пилотный шорт по сильному SELL ИИ ([шорт-пилот]; 27.10.2026, T287 —
			// SBER 13:50: ИИ-модуль SELL 100% + ИИ2-модуль SELL 85% на пике 299.2,
			// к вечеру −0.93% — движок пропустил: композит-гейта не было, мешали
			// боковик-вето и запрет ячейки самонастройки). Условия: cfg.Short уже
			// проверен условием ветки выше; сильный медвежий сигнал ИИ (ИИ-модуль ≤ −0.9
			// или ИИ2-модуль ≤ −0.85), технофон НЕ явно бычий (композит ≥
			// ShortPilotMinComp), объём есть (RVOL ≥ ai-early-min-rvol). Проход
			// платится размером (×ShortPilotSize) и дневным лимитом (ShortPilotMaxDay,
			// счётчик в Cycle). Нож/пик/вола/широта/обороты/сессия/дедлайн/план-дня
			// не смягчаются. Пока шорты выключены — ветка недостижима.
			shortPilot := cfg.ShortPilotSize > 0 &&
				(q.StratsMap[strategy.AIStrategyName] <= -0.9 ||
					q.StratsMap[strategy.AI2StrategyName] <= -0.85) &&
				(cfg.ShortPilotMinComp <= 0 || compositeScore(q) >= cfg.ShortPilotMinComp) &&
				(cfg.AIEarlyMinRvol <= 0 || q.RVOL >= cfg.AIEarlyMinRvol)
			// Режим «боковик»: направленности нет — новые шорты не открываем.
			// Исключение — [шорт-пилот]: сильный медвежий сигнал ИИ при не-медвежьем
			// технофоне входит урезанным размером (SBER 27.10 13:50).
			if cfg.AvoidSideways && q.Regime == "боковик" {
				if shortPilot {
					debugf("[шорт-пилот] шорт %s: боковик пропущен — сильный SELL ИИ при композите %+.2f, размер ×%.0f%%", q.Ticker, compositeScore(q), cfg.ShortPilotSize*100)
				} else {
					// Без rec("wall") — зеркало лонга: макро-режим не питает
					// «горячий контекст» (T020).
					debugf("[режим] шорт %s отклонён: рынок в боковике — направленности нет", q.Ticker)
					noteRej(cfg, q.Ticker, "шорт", "Фильтр боковика закрыл вход")
					candJournalWrite(q, "short", "режим", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Мягкий режим-фильтр «боковика» для шорта: повышенный порог балла (по модулю).
			// [шорт-пилот] проходит: сильный SELL ИИ (|score| ≥ 0.85) и так выше порога,
			// а платит своим размером ×ShortPilotSize.
			if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && -q.Score < cfg.RangeMinScore && !shortPilot {
				// Без rec("wall") — зеркало лонга (T020).
				debugf("[режим] шорт %s отклонён: боковик — score=%.2f слабее повышенного порога %.2f", q.Ticker, q.Score, cfg.RangeMinScore)
				noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("Боковик. Сила сигнала %.2f при повышенном пороге %.2f", -q.Score, cfg.RangeMinScore))
				candJournalWrite(q, "short", "режим", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// В боковике трендовые стратегии (шорт по нисходящему пробою) дают ложные сигналы.
			if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
				// Без rec("wall") — зеркало лонга (T020).
				debugf("[боковик-тренд] шорт %s отклонён: трендовая стратегия «%s» во флэте", q.Ticker, q.Strategy)
				candJournalWrite(q, "short", "боковик-тренд", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			if !allowEntries {
				debugf("[дедлайн] шорт %s отклонён: входы закрыты после %.2d:%.2d МСК", q.Ticker, cfg.LastEntryMinute/60, cfg.LastEntryMinute%60)
				candJournalWrite(q, "short", "дедлайн", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Сессионный гейт входов для шорта (зеркало лонга).
			if blocked, why := entrySessionBlocked(cfg, q, now); blocked {
				debugf("[гейт] шорт %s отклонён: %s", q.Ticker, why)
				noteRej(cfg, q.Ticker, "шорт", why)
				candJournalWrite(q, "short", "гейт", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Реверс-фильтр «ИИ-прогноз» в продажу: для него снимаются защитные
			// «против-ножа» фильтры ниже (композит-гейт, тренд, нож, min-score, конфликт, RVOL).
			// Зеркало лонга: байпас не действует на «ИИ-модуль» (см. коммент выше).
			revS := reversalShort(q) && q.Strategy != strategy.AIStrategyName
			// Вход против «чёткого восходящего» часового ТФ в мягком режиме h1-фильтра:
			// пониженный приоритет в ротации (зеркало лонга).
			h1SoftShort := false
			// Контур самонастройки для шорта (зеркало лонга, этап 4).
			tu := tuneAdj(q)
			if tu.forbidden {
				noteRej(cfg, q.Ticker, "шорт", "сохранённый запрет торговой политики")
				candJournalWrite(q, "short", "auto-tune", now)
				continue
			}
			// Поведенческий слой: вето шорта (зеркало лонга).
			if bp, ok := cfg.BehaviorPriors[q.Ticker]; ok && bp.VetoShort {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[behavior] шорт %s отклонён: %s", q.Ticker, bp.Why)
				noteRej(cfg, q.Ticker, "шорт", bp.Why)
				candJournalWrite(q, "short", "поведение", now)
				continue
			}
			// Порог силы сигнала для шорта: балл отрицательный — сила = |Score|.
			// Для реверса порог заменяет собственный MinReturnPct фильтра + стоп над пиком.
			if cfg.MinEntryScore > 0 && -q.Score < tu.minScore && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[min-score] шорт %s отклонён: score=%.2f слабее порога %.2f", q.Ticker, q.Score, tu.minScore)
				noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("Сила сигнала %.3f при минимуме %.3f", -q.Score, tu.minScore))
				candJournalWrite(q, "short", "min-score", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Проактивный контур «план сессии» для шорта (зеркало лонга): ветки
			// сопротивления (prevHigh/узел выше), запрещённые окна, бюджет дня.
			var proactBranch string
			var proactExit *proactive.EntryExit
			proactMul := 0.0
			if dependencies.Proactive != nil {
				day := now.In(risk.MSK).Format("2006-01-02")
				ok, why, br, mul := dependencies.Proactive.Filter(q.Ticker, day, now, q.Price, -1, q.StratsMap[strategy.AIStrategyName])
				if !ok && !proactStructuralRejection(why) && cfg.ProactivePlanSoftMul > 0 {
					// Мягкий проход план-уровня для шорта (зеркало лонга,
					// поручение владельца 26.10.2026): структурные отказы остаются.
					debugf("[план-дня] шорт %s: мягкий проход мимо план-отказа (%s) — размер ×%.0f%%", q.Ticker, why, cfg.ProactivePlanSoftMul*100)
					ok, mul = true, cfg.ProactivePlanSoftMul
				}
				if !ok {
					notePlan(q.Ticker, -1, false, br, 0, why)
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[план-дня] шорт %s отклонён: %s", q.Ticker, why)
					noteRej(cfg, q.Ticker, "шорт", why)
					candJournalWrite(q, "short", "план-дня", now)
					continue
				}
				proactBranch, proactMul = "", 1
				if br != nil {
					proactBranch = br.ID
					var err error
					proactExit, err = proactive.SealEntryExit(br, now, cfg.StepMins)
					if err != nil {
						const reason = "исходный план выхода не подтверждён"
						notePlan(q.Ticker, -1, false, br, 0, reason)
						noteRej(cfg, q.Ticker, "шорт", reason)
						continue
					}
				}
				proactMul = mul
				notePlan(q.Ticker, -1, true, br, mul, why)
			}
			// «Конфликт-вето» для шорта (зеркало лонга): не шортиро, если хоть одна
			// стратегия набора (включая саму стратегию-победителя) даёт противоположный
			// (бычий) сигнал заметной силы.
			// Конфликт-вето для шорта. [шорт-пилот] проходит: оба «мастера»
			// (ИИ-модуль/ИИ2-модуль) сами дают сильный SELL — типичный источник
			// «противоположного сигнала» здесь ИИ-прогноз (SBER 27.10 13:50:
			// прогноз +0.90 против SELL 100%/85% — цена к вечеру −0.93%, мастера
			// были правы). Платой остаётся урезанный размер и дневной лимит.
			if cfg.ContradictThr > 0 && !revS && !shortPilot {
				oppThr := cfg.ContradictThr - tu.th.ConflictSub
				if oppThr < 0.05 {
					oppThr = 0.05
				}
				opposing, opp := strongestOpposition(q, false, true)
				if opp >= oppThr {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[конфликт] шорт %s отклонён: стратегии набора дают противоположный сигнал (|балл| %.2f ≥ %.2f)", q.Ticker, opp, oppThr)
					noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("«%s» даёт сигнал на покупку. Сила %.2f при пороге %.2f", opposing, opp, oppThr))
					candJournalWrite(q, "short", "конфликт", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Адаптивная обратная связь: не входим в устойчиво убыточные бумаги (шорт).
			// Пробный вход — зеркало лонга (05.10.2026).
			if cfg.BlockedTickers[q.Ticker] {
				if cfg.AdvTrialScore > 0 && q.Score <= -cfg.AdvTrialScore {
					trial = true
					debugf("[адаптация] ПРОБНЫЙ шорт %s: тикер заблокирован, но сильный сетап (балл %.2f ≤ −%.2f) — размер ×%.0f%%",
						q.Ticker, q.Score, cfg.AdvTrialScore, cfg.AdvTrialSize*100)
				} else {
					noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("адаптация: тикер заблокирован как устойчиво убыточный (балл %.2f)", q.Score))
					debugf("[адаптация] шорт %s отклонён: тикер заблокирован как устойчиво убыточный", q.Ticker)
					candJournalWrite(q, "short", "адаптация", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// «Композит-гейт» для шорта (зеркало): не шортиро против технического фона,
			// когда базовые технические индикаторы заметно бычьи. Применяется и к реверсам.
			if cfg.CompositeGate > 0 {
				gate := cfg.CompositeGate - tu.th.CompositeGateSub // ужесточение: меньше порога
				if gate < 0.05 {
					gate = 0.05
				}
				if cs := compositeScore(q); cs >= gate {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[композит-гейт] шорт %s отклонён: техкомпозит %+.2f ≥ +%.2f — шорт против технофона", q.Ticker, cs, gate)
					noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("Технический балл %+.2f при пороге для шорта %+.2f", cs, gate))
					candJournalWrite(q, "short", "композит-гейт", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// Усиленные фильтры входов по стратегии «ИИ-модуль» для шорта (зеркало лонга):
			// не шортировать по ИИ при нейтральном/бычьем фоне, на сухом объёме и в «взвинченных»
			// тикерах. 0 — на ИИ-вход действует только общий фильтр (или ничего).
			if q.Strategy == strategy.AIStrategyName && !revS {
				aiComp := cfg.AIMinComposite + tu.th.AIMinCompAdd
				aiRvol := cfg.AIMinRvol + tu.th.AIMinRvolAdd
				aiVol := cfg.AIMaxVol - tu.th.AIMaxVolSub // ужесточение = ниже потолок
				if aiVol < 0.01 {
					aiVol = 0.01
				}
				if cfg.AIMinComposite > 0 && compositeScore(q) > -aiComp {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-min-композит] шорт %s отклонён: ИИ-вход при техкомпозите %+.3f (слабый фон для шорта)", q.Ticker, compositeScore(q))
					candJournalWrite(q, "short", "ai-min-композит", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
				if cfg.AIMinRvol > 0 && q.RVOL < aiRvol {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-min-rvol] шорт %s отклонён: %s", q.Ticker, relativeVolumeRefusal(q, aiRvol))
					noteLowRelativeVolume(cfg, q, "шорт", aiRvol)
					candJournalWrite(q, "short", "ai-min-rvol", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
				if cfg.AIMaxVol > 0 && q.Volatility > aiVol*100 {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-max-vol] шорт %s отклонён: ИИ-вход при волатильности %.1f%% > %.0f%% — «взвинченный» тикер", q.Ticker, q.Volatility, aiVol*100)
					candJournalWrite(q, "short", "ai-max-vol", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// «Объёмный всплеск против слабого композита» для шорта (зеркало): не шортировать
			// объёмный разгон (RVOL ≥ порога) при НЕотрицательном композите (≥ порога композита).
			if cfg.RvolCompGate && cfg.RvolCompRvol > 0 && q.RVOL >= cfg.RvolCompRvol &&
				compositeScore(q) >= cfg.RvolCompComp && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				technical := compositeScore(q)
				debugf("[rvol-композит] шорт %s отклонён: объёмный всплеск RVOL=%.1f при композите %+.2f — шорт разгона против технофона", q.Ticker, q.RVOL, technical)
				noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("Относительный объём %.2f× при пороге %.2f×. Технический балл %+.2f при пороге %+.2f", q.RVOL, cfg.RvolCompRvol, technical, cfg.RvolCompComp))
				candJournalWrite(q, "short", "rvol-композит", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Пол абсолютной ликвидности ленты для шорта (зеркало лонга, NKNC 02.10):
			// фантомный RVOL от нулевой базы и ордер, двигающий цену, — тот же риск.
			if cfg.MinTurnover > 0 && q.TurnoverPM < tu.turnMin {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[обороты] шорт %s отклонён: медианный оборот %.0f ₽/мин < %.0f ₽/мин — пустая лента (RVOL %.1f — фантом от нулевой базы)", q.Ticker, q.TurnoverPM, tu.turnMin, q.RVOL)
				noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("Медианный оборот %.0f ₽/мин при минимуме %.0f ₽/мин", q.TurnoverPM, tu.turnMin))
				candJournalWrite(q, "short", "обороты", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Трендовый фильтр для шорта. Реверс-шорт — намеренный откат от пика,
			// для него фильтр снимается.
			if cfg.TrendBars > 0 && !q.TrendDown && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[фильтр-тренд] шорт %s отклонён: тренд не нисходящий (цена выше SMA(%d))", q.Ticker, cfg.TrendBars)
				noteRej(cfg, q.Ticker, "шорт", fmt.Sprintf("Цена выше или равна средней за %d свечей", cfg.TrendBars))
				candJournalWrite(q, "short", "фильтр-тренд", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue                                          // шорт допустим только при нисходящем тренде
			}
			// Старший таймфрейм (MTF): шорт только при нисходящем дневном тренде.
			if cfg.HTFBars > 0 && !q.HTFDown {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[HTF-фильтр] шорт %s отклонён: старший таймфрейм не нисходящий", q.Ticker)
				candJournalWrite(q, "short", "HTF-фильтр", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Часовой таймфрейм (MTF-H1), зеркало лонга: против «чёткого восходящего»
			// часового тренда (цена выше EMA(H1Bars), EMA растёт) шорты не открываем —
			// шортить сильный рост и есть «восходящий нож». Мягкий режим — как у лонга.
			if cfg.H1Bars > 0 && q.H1OK {
				if cfg.H1Mode == "подтверждение" {
					if q.RVOL < cfg.H1ConfirmRvol {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[h1-фильтр] шорт %s отклонён: часовой ТФ восходящий, объёмного подтверждения нет (RVOL %.2f < %.2f)", q.Ticker, q.RVOL, cfg.H1ConfirmRvol)
						noteRej(cfg, q.Ticker, "шорт", "Часовой тренд растёт. "+relativeVolumeRefusal(q, cfg.H1ConfirmRvol))
						candJournalWrite(q, "short", "h1-фильтр", now) // журнал кандидатов (этап 0 проактивного модуля)
						continue
					}
					h1SoftShort = true
					debugf("[h1-фильтр] шорт %s: против восходящего H1, но есть объёмное подтверждение (RVOL %.2f) — пониженный приоритет", q.Ticker, q.RVOL)
				} else {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[h1-фильтр] шорт %s отклонён: часовой ТФ восходящий (EMA(%d)) — не шортим против тренда", q.Ticker, cfg.H1Bars)
					candJournalWrite(q, "short", "h1-фильтр", now) // журнал кандидатов (этап 0 проактивного модуля)
					continue
				}
			}
			// RVOL (Scanz/TrendSpider): вход только при повышенном относительном объёме.
			if cfg.RVOLMin > 0 && q.RVOL < tu.rvolMin && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[RVOL] шорт %s отклонён: %s", q.Ticker, relativeVolumeRefusal(q, tu.rvolMin))
				noteLowRelativeVolume(cfg, q, "шорт", tu.rvolMin)
				candJournalWrite(q, "short", "RVOL", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Реверс-шорт (откат от пика) без объёма — «пик без покупателя»: отскока
			// не будет (зеркало реверс-лонга, IRKT 01.10).
			if revS && cfg.RevMinRvol > 0 && q.RVOL < cfg.RevMinRvol {
				debugf("[rev-rvol] реверс-шорт %s отклонён: %s", q.Ticker, relativeVolumeRefusal(q, cfg.RevMinRvol))
				noteLowRelativeVolume(cfg, q, "шорт", cfg.RevMinRvol)
				continue
			}
			// Фон-гейт реверс-шорта (зеркало лонга): продажа против бычьего технофона
			// глубже +RevMinComp — перекат ножа вверх (TRMK/BELU 14.10 зеркально).
			// [rev-фон+] — требование поддерживающего фона и [rev-bias] — вето модели
			// для реверс-шорта (зеркала лонга; 15.10.2026, PHOR/VSEH/RNFT 14.10).
			if cs := compositeScore(q); revS && cfg.RevMinCompPos > 0 && cs > cfg.RevMinCompPos {
				debugf("[rev-фон+] шорт %s отклонён: техкомпозит %+.2f выше +%0.2f — реверс требует поддерживающего фона", q.Ticker, cs, cfg.RevMinCompPos)
				noteRej(cfg, q.Ticker, "шорт", "rev-фон+")
				candJournalWrite(q, "short", "rev-фон+", now)
				continue
			}
			if revS && cfg.RevMinBias < 0 && q.traceModel >= -cfg.RevMinBias {
				debugf("[rev-bias] шорт %s отклонён: bias нейросети %+.2f ≥ %0.2f — модель против", q.Ticker, q.traceModel, -cfg.RevMinBias)
				noteRej(cfg, q.Ticker, "шорт", "rev-bias")
				candJournalWrite(q, "short", "rev-bias", now)
				continue
			}
			if cs := compositeScore(q); revS && cfg.RevMinComp > 0 && cs > cfg.RevMinComp {
				debugf("[rev-фон] реверс-шорт %s отклонён: техкомпозит %+.2f выше +%.2f — продажа против бычьего технофона", q.Ticker, cs, cfg.RevMinComp)
				candJournalWrite(q, "short", "rev-фон", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Страж шорта: не шортиро на резкий рост («восходящий нож»). Реверс-шорт —
			// намеренный откат от пика, для него страж снимается.
			// Гейт «не шортить дно имнульса» (зеркало [у-верха], 14.10.2026): цена у
			// нижней границы 30-мин диапазона, разгон вниз, композит бычий.
			if cfg.NearPeakPct > 0 && q.LowPeak > 0 &&
				q.Price <= q.LowPeak*(1+cfg.NearPeakPct/100) &&
				q.DropPct <= -cfg.NearPeakRun &&
				compositeScore(q) >= -cfg.NearPeakComp {
				rec(q.Ticker, "knife") // контекст: knife
				debugf("[у-дна] шорт %s отклонён: цена %.2f в %.2f%% от 30-мин низа %.2f, разгон %+.2f%% при композите %+.2f — не шортим дно разогнутого хода против фона", q.Ticker, q.Price, (q.Price/q.LowPeak-1)*100, q.LowPeak, q.DropPct, compositeScore(q))
				noteRej(cfg, q.Ticker, "шорт", "у дна 30-мин диапазона при разгоне против технофона")
				candJournalWrite(q, "short", "у-дна", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			if !revS && impulseGuardBlocks(q.DropPct, cfg.KnifePct, tu.th.KnifeSub) {
				rec(q.Ticker, "knife") // контекст: knife
				debugf("[фильтр-нож] шорт %s отклонён: имнульс %+.1f%% за 10 свечей — резкий рост", q.Ticker, q.DropPct)
				candJournalWrite(q, "short", "фильтр-нож", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// «Разогретый нож» для шорта (зеркало): не шортиро в разогретой волатильной
			// бумаге с огромным RVOL сразу после свежего РОСТА («покупка/продажа вершины
			// разгона» наоборот). Выключен при HotKnifeRvol ≤ 0.
			if cfg.HotKnifeRvol > 0 && q.RVOL >= cfg.HotKnifeRvol &&
				q.Regime == "волатильность" && q.Volatility >= cfg.HotKnifeVolPct &&
				q.DropPct >= cfg.HotKnifeDropPct && !revS {
				rec(q.Ticker, "knife") // контекст: knife
				debugf("[разогретый-нож] шорт %s отклонён: RVOL=%.1f vol=%.1f%% имнульс %+.1f%% — продажа вершины разгона", q.Ticker, q.RVOL, q.Volatility, q.DropPct)
				candJournalWrite(q, "short", "разогретый-нож", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// Кап волатильности для шорта (зеркало лонга; перекрытие самонастройки).
			if cfg.MaxVol > 0 && q.Volatility/100 > cfg.MaxVol-tu.th.MaxVolSub {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[кап-vol] шорт %s отклонён: волатильность %.1f%% выше порога %.0f%%", q.Ticker, q.Volatility, cfg.MaxVol*100)
				candJournalWrite(q, "short", "кап-vol", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			// VWAP-направление для шорта (зеркало лонга): короткая позиция — только когда
			// цена НЕ выше сессионного VWAP (не шортировать против силы выше VWAP).
			if cfg.VWAPFilter && q.Vwap > 0 && q.Price > q.Vwap && !revS {
				debugf("[VWAP] шорт %s отклонён: цена %.2f выше VWAP %.2f (+%.2f%%)", q.Ticker, q.Price, q.Vwap, q.VwapPct)
				candJournalWrite(q, "short", "VWAP", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			lt, knownTrade := lastTrade[q.Ticker]
			if reason := configuredEntryCooldownReason(cfg.Cooldown, lt, knownTrade, now); reason != "" {
				debugf("[cooldown] шорт %s отклонён: %s", q.Ticker, reason)
				candJournalWrite(q, "short", "cooldown", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue                                      // ещё не прошёл интервал между сделками
			}
			if free <= 0 {
				debugf("[лимит] шорт %s отклонён: свободный капитал = %.2f", q.Ticker, free)
				candJournalWrite(q, "short", "лимит", now) // журнал кандидатов (этап 0 проактивного модуля)
				continue
			}
			lev := cfg.Leverage
			if lev < 1 {
				lev = 1
			}
			budget := free * lev
			shares := int(budget/q.Price/float64(l)) * l
			if shares <= 0 {
				debugf("[лимит] открытие шорта %s: бюджета недостаточно (free=%.2f, price=%.2f, lot=%d) — пропуск", q.Ticker, free, q.Price, l)
				continue
			}
			debugf("[рекомендация] ШОРТ %s: score=%.2f, цена=%.2f, лот=%d, бюджет=%.2f → %d шт", q.Ticker, q.Score, q.Price, l, budget, shares)
			if td := q.traceDesc(sig); td != "" {
				debugf("[рекомендация] %s (детально): %s", q.Ticker, td)
			}
			entryCands = append(entryCands, entryCandidate{
				quoteIdx: i, long: false, score: q.Score, h1Soft: h1SoftShort,
				act: Action{Ticker: q.Ticker, IsBuy: false, Short: true, Shares: shares,
					Price: q.SellLimit, Reason: "открытие шорта по сигналу продажи",
					Strategy: q.Strategy, Strats: q.Strats, Rev: revS, Trial: trial,
					ShortPilot: shortPilot,
					ProactMul:  proactMul, ProactBranch: proactBranch, ProactExit: proactive.CopyEntryExit(proactExit)},
			})
		}
	}
	// Топ-N ротация: сортируем кандидатов по силе своего направления. При равных
	// баллах сохраняем исходный порядок. Лимиты лонгов и шортов считаются отдельно,
	// но единая функция силы делает бэктест и движок согласанными.
	if len(entryCands) > 0 {
		strength := func(c entryCandidate) float64 {
			s := c.score
			if c.h1Soft {
				// Мягкий режим h1-фильтра: вход против часового тренда допустим, но
				// получает пониженный приоритет — при выборе между кандидатами
				// предпочтение отдаётся сделкам по тренду.
				s -= h1SoftPenalty
			}
			if c.long {
				return s
			}
			return -s
		}
		sort.SliceStable(entryCands, func(a, b int) bool {
			return strength(entryCands[a]) > strength(entryCands[b])
		})
		longUsed, shortUsed := 0, 0
		selected := make([]entryCandidate, 0, len(entryCands))
		for _, cand := range entryCands {
			// Докупка существующей позиции (cand.existing) не создаёт новую позицию в
			// портфеле — она лишь наращивает уже занятый слот, поэтому не тратит
			// `longUsed`. Но вход в целом блокируется, когда портфель длинных заполнен
			// полностью (longCount уже достиг MaxPositions). Новые лонги/шорты
			// подчиняются лимиту по числу новых позиций.
			if cand.long && cfg.MaxPositions > 0 {
				if cand.existing {
					if longCount >= cfg.MaxPositions {
						continue
					}
				} else if longCount+longUsed >= cfg.MaxPositions {
					continue
				}
			}
			if !cand.long && cfg.MaxShorts > 0 && shortCount+shortUsed >= cfg.MaxShorts {
				continue
			}
			selected = append(selected, cand)
			if cand.long {
				if !cand.existing {
					longUsed++
				}
			} else {
				shortUsed++
			}
		}
		sort.SliceStable(selected, func(a, b int) bool {
			return selected[a].quoteIdx < selected[b].quoteIdx
		})
		for _, cand := range selected {
			acts = append(acts, cand.act)
		}
	}
	return acts
}

// Cycle — один цикл движка: получить котировки по всем бумагам, позиции и
// остаток, принять решения и исполнить их.

// safePct — доля a/b в процентах; 0 при нулевом знаменателе (для debug-логов).
func safePct(a, b int) float64 {
	if b <= 0 {
		return 0
	}
	return float64(a) / float64(b) * 100
}

type trendBreadth struct {
	LongOK int `json:"longOK"`
	Total  int `json:"total"`
}

const trendBreadthRefusalPrefix = "Условие тренда для покупки прошли "

func measureTrendBreadth(quotes []Quote) trendBreadth {
	var breadth trendBreadth
	for i := range quotes {
		q := &quotes[i]
		if len(q.Indicators) == 0 {
			continue
		}
		breadth.Total++
		if q.TrendOK && !q.TrendDown {
			breadth.LongOK++
		}
	}
	return breadth
}

func (b trendBreadth) longRefusal(base, add float64) string {
	if !(base > 0) {
		return ""
	}
	minimum := math.Min(1, base+add) * 100
	pct := safePct(b.LongOK, b.Total)
	if !(pct < minimum) {
		return ""
	}
	if b.Total == 0 {
		return "Для расчёта широты рынка нет бумаг с индикаторами"
	}
	return fmt.Sprintf(trendBreadthRefusalPrefix+"%d из %d бумаг (%.1f%%) при минимуме %.1f%%", b.LongOK, b.Total, pct, minimum)
}

// strongOppositionCount — число противоположных стратегий с баллом ≥ порога
// (для лонга — score ≤ −thr, для шорта — ≥ +thr) по StratsMap. «Явный консенсус
// против» не байпасится даже ai-early (GAZP 06.10: паттерны −0.75, отскок −0.59,
// канал −0.51 → ранний вход → стоп −1.08%).
func strongOppositionCount(q *Quote, long bool, thr float64) int {
	if q == nil || thr <= 0 || q.StratsMap == nil {
		return 0
	}
	n := 0
	for _, v := range q.StratsMap {
		if long && v <= -thr {
			n++
		}
		if !long && v >= thr {
			n++
		}
	}
	return n
}

// noteRej — журнал отклонений входов для UI (причины гейтов, /api/adaptive).
// Колбэк ставится циклом (EngineConfig.NoteReject); nil — не вести.
func noteRej(cfg EngineConfig, ticker, dir, reason string) {
	if cfg.NoteReject != nil {
		cfg.NoteReject(ticker, dir, reason)
	}
}

func noteLowRelativeVolume(cfg EngineConfig, q *Quote, dir string, minimum float64) {
	if cfg.NoteReject != nil {
		noteRej(cfg, q.Ticker, dir, relativeVolumeRefusal(q, minimum))
	}
}

func relativeVolumeRefusal(q *Quote, minimum float64) string {
	switch q.RVOLIssue {
	case intraday.RVOLHistoryMissing:
		return fmt.Sprintf("Относительный объём недоступен. Для расчёта нужно не менее %d свечей", intraday.RVOLWarmupBars)
	case intraday.RVOLWindowIncomplete:
		return "Относительный объём недоступен. Есть разрыв в последовательности из 10 свечей"
	case intraday.RVOLReferenceZero:
		return "Относительный объём недоступен. Объём предыдущих пяти свечей равен нулю"
	default:
		return fmt.Sprintf("Относительный объём %.3f× при минимуме %.3f×", q.RVOL, minimum)
	}
}
