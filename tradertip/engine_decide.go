package main

// Файл engine_decide.go — чистое решение движка: функция decide() превращает
// котировки, позиции и свободные средства в список действий Action с учётом всех фильтров.

import (
	"fmt"
	"math"
	"sort"
	"time"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

// gateCtxWindow — окно контекста защитных отклонений (gateCounts) ПО УМОЛЧАНИЮ:
// плотность отклонений за последние 10 минут характеризует «горячесть» сетапа.
// Переопределяется флагом --ai-gate-veto-window (EngineConfig.GateVetoWindow).
const gateCtxWindow = 10 * time.Minute

// gateCounts — счётчики защитных отклонений входов по тикеру за окно: контекст
// сетапа прямо перед рекомендацией. peak — страж «пика» (покупка вершины), knife —
// стражи «ножа» (падение/разогретый ход), wall — прочие защитные гейты (боковик,
// широта, композит, RVOL/сухой вход, моментум, кап-vol, конфликт, тренд/HTF).
// Счётчики сбрасываются, когда последнее отклонение вышло за окно.
type gateCounts struct {
	peak, knife, wall int
	last              time.Time
}

// gateRec — отметить отклонение гейта kind ("peak"|"knife"|wall) по тикеру.
// win — окно контекста: предыдущее отклонение старше окна делает счётчики протухшими.
func gateRec(ctx map[string]*gateCounts, ticker, kind string, now time.Time, win time.Duration) {
	if ctx == nil || ticker == "" {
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
	if b, why := morningEntryBlocked(cfg, now); b {
		return b, why
	}
	if cfg.MinEntryPrice > 0 && q.Price > 0 && q.Price < cfg.MinEntryPrice {
		return true, fmt.Sprintf("цена %.2f₽ ниже порога %.2f₽ (спред/комиссия съедают ход)", q.Price, cfg.MinEntryPrice)
	}
	if q.SanityBad {
		return true, "фантомная котировка (гэп от последней валидной цены)"
	}
	return false, ""
}

// morningEntryBlocked — утренний гейт НОВЫХ входов (NoEntryFirstMin): не входить первые
// N минут сессии (10:00 МСК+N) — входы на открытии систематически убыточны. Вынесен
// отдельно, чтобы «ранний вход по ИИ» (AIEarlyEntry) мог снять ТОЛЬКО временнýю часть
// гейта, сохранив проверки качества бумаги (копеечные/фантомные) в entrySessionBlocked.
func morningEntryBlocked(cfg EngineConfig, now time.Time) (bool, string) {
	if cfg.NoEntryFirstMin > 0 {
		msk := now.In(time.FixedZone("MSK", 3*60*60))
		if m := msk.Hour()*60 + msk.Minute(); m < 600+cfg.NoEntryFirstMin {
			return true, fmt.Sprintf("утренний гейт: входы открываются в %02d:%02d МСК",
				(600+cfg.NoEntryFirstMin)/60, (600+cfg.NoEntryFirstMin)%60)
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
	best := 0.0
	for name, s := range q.StratsMap {
		if name == q.Strategy || (q.StratsFired != nil && !q.StratsFired[name]) {
			continue
		}
		if wantBuy && s < 0 && -s > best {
			best = -s
		} else if !wantBuy && s > 0 && s > best {
			best = s
		}
	}
	return best
}

// masterOpposing — сила сигнала самой стратегии-победителя (q.Strategy), если он
// ПРОТИВОПОЛОЖЕН планируемому входу. strongestOpposite намеренно исключает q.Strategy,
// но когда движок собирается открыть ЛОНГ, а «мастер» набора — уверенный SELL (напр.
// ИИ-модуль −1.0), это «покупка против мастера» и должно быть вето, а не промах.
// Для лонга (wantBuy=true) возвращает |балл|, если мастер медвежий; для шорта — балл,
// если мастер бычий; иначе 0.
func masterOpposing(q *Quote, wantBuy bool) float64 {
	s, ok := q.StratsMap[q.Strategy]
	if !ok {
		return 0
	}
	if wantBuy && s < 0 {
		return -s
	}
	if !wantBuy && s > 0 {
		return s
	}
	return 0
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
	// tuneP — провайдер обучаемых порогов (контур самонастройки, этап 4;
	// nil при --auto-tune=off). tuneAdj возвращает активные пороги ячейки
	// контекста входа (час МСК|режим|ликв|волат): базовые флаги + добавки
	// бандита, и флаг запрета входа в ячейке. Замкнуто локально — decide не
	// знает про Engine.
	var tp tune.ParamProvider
	if len(tuneP) > 0 {
		tp = tuneP[0]
	}
	tuneAdj := func(q *Quote) (minScore, rvolMin, turnMin float64, forbidden bool) {
		minScore, rvolMin, turnMin = cfg.MinEntryScore, cfg.RVOLMin, cfg.MinTurnover
		if tp == nil {
			return minScore, rvolMin, turnMin, false
		}
		th := tp.Active(tune.EntryCtx{
			Hour:     now.In(time.FixedZone("MSK", 3*60*60)).Hour(),
			Regime:   q.Regime,
			Turnover: q.TurnoverPM,
			Vol:      q.Volatility,
		})
		return cfg.MinEntryScore + th.MinScoreAdd, cfg.RVOLMin + th.RVOLAdd, cfg.MinTurnover * th.TurnMult, th.Forbidden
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
	// торгующихся выше своего тренда (q.TrendOK). Считаем один раз за цикл. Если порог
	// включён и большинство рынка падает — risk-off: новые лонги гасятся в buy-ветке.
	marketUp := true
	var upCnt, totCnt int
	if cfg.BreadthMin > 0 {
		for i := range quotes {
			q := &quotes[i]
			if len(q.Indicators) == 0 {
				continue // нет данных по бумаге — не считаем в широту
			}
			totCnt++
			if q.TrendOK && !q.TrendDown {
				upCnt++
			}
		}
		if totCnt > 0 {
			marketUp = float64(upCnt)/float64(totCnt) >= cfg.BreadthMin
		}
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
			if h := pos[q.Ticker]; h != 0 && q.Price > 0 && q.Error == "" {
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
			if h == 0 || q.Price <= 0 || q.Error != "" {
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
			extra := int((val-target)/q.Price/float64(lot(q.Ticker))) * lot(q.Ticker)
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
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		held := pos[q.Ticker]
		l := lot(q.Ticker)
		if l < 1 {
			l = 1
		}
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

		// Защитный стоп: падение ниже StopLoss → немедленная продажа всего.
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
			// Пока позиция в прибыли — фиксируем остаток.
			if cfg.GrindPct > 0 && cfg.GrindMins > 0 && q.GrindDrop <= -cfg.GrindPct &&
				avgp[q.Ticker] > 0 && q.Price > avgp[q.Ticker] {
				peak := wp[q.Ticker]
				delete(wp, q.Ticker) // контроль закончен — позиция закрывается
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: false, Shares: held,
					Price: q.SellLimit, Reason: fmt.Sprintf("контроль прибыли: медленное падение %.2f%% за %d мин — фиксируем остаток (пик %.2f)", -q.GrindDrop*100, cfg.GrindMins, peak)})
				continue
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
			if q.Price >= wp[q.Ticker]*(1-trail) {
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
					sell := int(float64(held)*cfg.ScaleFirst/float64(l)) * l
					if sell >= l {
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
				sell := int(float64(held)*cfg.ScaleFirst/float64(l)) * l
				if sell >= l {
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
				// покрываем остаток, не дожидаясь пробоя допуска от дна.
				if cfg.GrindPct > 0 && cfg.GrindMins > 0 && q.GrindDrop >= cfg.GrindPct &&
					avgp[q.Ticker] > 0 && q.Price < avgp[q.Ticker] {
					trough := wp[q.Ticker]
					delete(wp, q.Ticker)
					acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
						Price: q.BuyLimit, Reason: fmt.Sprintf("контроль прибыли шорта: медленный рост %.2f%% за %d мин — фиксируем остаток (дно %.2f)", q.GrindDrop*100, cfg.GrindMins, trough)})
					continue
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
				if q.Price <= wp[q.Ticker]*(1+trail) {
					continue // держим: падение или отскок в допустимых пределах
				}
				// Падение завершилось: отскок от дна превысил допустимые колебания — покрываем.
				trough := wp[q.Ticker]
				delete(wp, q.Ticker)
				acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Cover: true, Shares: -held,
					Price: q.BuyLimit, Reason: fmt.Sprintf("контроль прибыли шорта: падение завершено (отскок от дна %.2f, колебания %.1f%%)", trough, trail*100)})
				continue
			}
			if cfg.TakeProfit && q.ShortCover > 0 && q.Price <= q.ShortCover {
				// При «контроле прибыли» цель шорта — не повод закрывать: берём на контроль
				// по «дну» (при ScaleOut фиксируем первую долю, остаток едет).
				if cfg.ManageWinners {
					if cfg.ScaleOut && !scaled[q.Ticker] {
						cover := int(float64(-held)*cfg.ScaleFirst/float64(l)) * l
						if cover >= l {
							scaled[q.Ticker] = true
							wp[q.Ticker] = q.Price // остаток — на контроль
							acts = append(acts, Action{Ticker: q.Ticker, IsBuy: true, Shares: cover,
								Price: 0, Reason: "тейк-профит шорта (частичное покрытие, остаток на контроле)"})
							continue
						}
					}
					wp[q.Ticker] = q.Price // берём шорт на контроль (весь объём) и держим
					continue
				}
				// Каскадная фиксация шорта: первая часть покрывается раньше, остаток едет дальше.
				if cfg.ScaleOut && !scaled[q.Ticker] {
					cover := int(float64(-held)*cfg.ScaleFirst/float64(l)) * l
					if cover >= l {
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

		// Сигнал покупки — новый лонг (held==0) или ДОКУПКА существующей позиции (held>0)
		// с учётом cooldown. При held<0 (открыт шорт) докупать в лонг нельзя — это реверс,
		// а не наращивание. Капитал на бумагу ограничен долей депозита ниже (см. бюджет).
		if held >= 0 && sig == strategy.Buy && q.Score > 0 {
			// «Ранний вход» по сильному сигналу ИИ-модуля (AIEarlyEntry): победитель набора
			// — «ИИ-модуль» с обученной моделью и BUY уверенности ≥0.9 (q.AIStrongBuy).
			// Снимает гейты «нет подтверждённого направления» (боковик, конфликт, тренд/HTF,
			// моментум, RVOL/слабый вход, утренний гейт) — рост часто начинается до их
			// подтверждения (SBER 01.10: ИИ BUY 100% в 10:57 в боковике → +1.1% к 11:59).
			// Плата — урезанный размер (Action.AIEarly → applyRiskToBuy). Жёсткие защиты
			// (композит-гейт, нож/пик, кап-vol, широта, сессия-качество, cooldown) остаются.
			aiEarly := cfg.AIEarlyEntry > 0 && q.Strategy == strategy.AIStrategyName && q.AIStrongBuy
			// Вето «горячего защитного контекста» для входов по ИИ-модулю: если прямо
			// перед сигналом защитные гейты отклоняли вход ≥ --ai-gate-veto раз за окно
			// (пик/нож/сухой вход/боковик/широта), сетап слабый — ИИ-сигналу не верим
			// (IRKT 01.10: 3 цикла [фильтр-пик] подряд перед покупкой → стоп −1.3%
			// за 11 минут; VSEH 01.10: 5 отклонений «широта/боковик» перед ai-early).
			if q.Strategy == strategy.AIStrategyName && cfg.AIGateVeto > 0 {
				if n, hot := gateHot(gctx, q.Ticker, now, cfg.AIGateVeto, vetoWin); hot {
					debugf("[ai-гейт] вход %s отклонён: защитный контекст горячий (%d отклонений за %v) — сигнал ИИ-модуля игнорируется", q.Ticker, n, vetoWin)
					continue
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
			// Вето «не покупать против разворота ИИ-прогноза» (ALRS 01.10): ai-early
			// обходит конфликт-вето всех стратегий, но собственный shape-прогноз дня,
			// уже сигналящий «откат от пика после роста» (ИИ-прогноз ≤ −порога),
			// перебивает ранний вход — докупки 14:14/14:24 шли именно при таком
			// реверсе (−0.36). Обычные входы вето не трогает (у них конфликт-вето).
			if aiEarly && cfg.AIEarlyRevVeto > 0 {
				if rev, ok := q.StratsMap[strategy.AIProgName]; ok && rev <= -cfg.AIEarlyRevVeto {
					debugf("[ai-early] лонг %s отклонён: ИИ-прогноз сигнализирует разворот (%.2f ≤ −%.2f) — не покупаем против прогноза", q.Ticker, rev, cfg.AIEarlyRevVeto)
					continue
				}
			}
			// Режим «боковик»: направленности нет, входы сливаются шумом и спредом —
			// новые лонги не открываем. Защитные выходы и стопы не затрагиваются.
			// Исключение — ранний вход по ИИ: входим с урезанным размером.
			if cfg.AvoidSideways && q.Regime == "боковик" {
				if aiEarly {
					debugf("[ai-early] лонг %s: боковик пропущен — сильный BUY ИИ-модуля, размер ×%.0f%%", q.Ticker, cfg.AIEarlyEntry*100)
				} else {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[режим] вход %s отклонён: рынок в боковике — направленности нет", q.Ticker)
					continue
				}
			}
			// Мягкий режим-фильтр «боковика»: если входы в боковике разрешены, требуем
			// повышенный балл (по живым данным в боковике входы убыточны).
			// Для раннего входа по ИИ порог не повышаем — снимаем вместе с боковик-запретом.
			if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && q.Score < cfg.RangeMinScore && !aiEarly {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[режим] лонг %s отклонён: боковик — score=%.2f ниже повышенного порога %.2f", q.Ticker, q.Score, cfg.RangeMinScore)
				continue
			}
			// В режиме «боковик» трендовые стратегии дают ложные пробои — их входы гасим,
			// оставляя контртрендовые (отскок-уровень, ложный-пробой, канал, паттерны),
			// которые живут диапазоном и дают прибыль (15.09: канал +188 ₽, паттерны win 3/8).
			if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[боковик-тренд] лонг %s отклонён: трендовая стратегия «%s» во флэте", q.Ticker, q.Strategy)
				continue
			}
			// Дедлайн новых входов: после cfg.LastEntryMinute (МСК) новые входы не
			// открываем — иначе вечером уходим «жёстким резом» в минусе.
			if !allowEntries {
				debugf("[дедлайн] лонг %s отклонён: входы закрыты после %.2d:%.2d МСК", q.Ticker, cfg.LastEntryMinute/60, cfg.LastEntryMinute%60)
				continue
			}
			// Сессионный гейт входов: утренние минуты, копеечные бумаги, фантомные котировки.
			// Реверс-входы тоже гейтятся (утро — самый убыточный час сентября 2026).
			// Ранний вход по ИИ снимает ТОЛЬКО утренние минуты (рост часто начинается
			// до 11:00 — SBER 01.10 10:57), качество бумаги проверяется как обычно.
			if aiEarly {
				sessCfg := cfg
				sessCfg.NoEntryFirstMin = 0
				if blocked, why := entrySessionBlocked(sessCfg, q, now); blocked {
					debugf("[гейт] лонг %s отклонён: %s", q.Ticker, why)
					continue
				}
			} else if blocked, why := entrySessionBlocked(cfg, q, now); blocked {
				debugf("[гейт] лонг %s отклонён: %s", q.Ticker, why)
				continue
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
			// Контур самонастройки (этап 4): активные пороги обучаемых параметров
			// для ячейки контекста входа (час|режим|ликв|волат) + запрет ячейки.
			// --auto-tune=off → провайдер nil, значения равны флаговым дефолтам.
			adjScore, adjRvol, adjTurn, cellForb := tuneAdj(q)
			if cellForb {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[auto-tune] лонг %s отклонён: ячейка контекста запрещена самонастройкой (час %02d МСК, режим %s)", q.Ticker, now.In(time.FixedZone("MSK", 3*60*60)).Hour(), q.Regime)
				continue
			}
			// Порог силы сигнала: слабые входы не открываем (экономим комиссии и
			// отсекаем мелкие стопы — см. MinEntryScore). Для реверса порог заменяет
			// собственный MinReturnPct фильтра + стоп под экстремумом.
			if cfg.MinEntryScore > 0 && q.Score < adjScore && !revL {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[min-score] лонг %s отклонён: score=%.2f < порога %.2f", q.Ticker, q.Score, adjScore)
				continue
			}
			// «Конфликт-вето»: не входим, если хоть одна стратегия набора (ВКЛЮЧАЯ саму
			// стратегию-победителя) даёт противоположный сигнал заметной силы. Композит может
			// быть слабым усреднением конфликта, а «мастер» (напр. ИИ-модуль) — уверенным SELL
			// при попытке открыть лонг: это «покупка падающего ножа» / «против мастера».
			// Ранний вход по ИИ конфликт-вето снимает: контр-стратегии во флэте (медвежий
			// паттерн/фибоначчи-откат) — норма перед ростом (SBER 01.10 10:57: ИИ +1.00 против
			// паттернов −0.75), в позицию ведёт именно мастер ИИ, а размер урезан.
			if cfg.ContradictThr > 0 && !revL && !aiEarly {
				opp := strongestOpposite(q, true)
				if m := masterOpposing(q, true); m > opp {
					opp = m
				}
				if opp >= cfg.ContradictThr {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[конфликт] лонг %s отклонён: стратегии набора дают противоположный сигнал (|балл| %.2f ≥ %.2f)", q.Ticker, opp, cfg.ContradictThr)
					continue
				}
			}
			// Адаптивная обратная связь: не входим в устойчиво убыточные бумаги.
			if cfg.BlockedTickers[q.Ticker] {
				debugf("[адаптация] вход %s отклонён: тикер заблокирован как устойчиво убыточный", q.Ticker)
				continue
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
				gate := cfg.CompositeGate
				relax := bounceRelaxOK(q, cfg)
				if relax {
					gate = cfg.BounceRelaxGate // смягчили гейт для подтверждённого отскока
				}
				if cs := compositeScore(q); cs <= -gate {
					if relax {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[композит-гейт] лонг %s отклонён: техкомпозит %+.2f ≤ −%.2f — даже подтверждённый отскок против уж очень сильного технофона", q.Ticker, cs, gate)
					} else {
						rec(q.Ticker, "wall") // контекст: wall
						debugf("[композит-гейт] лонг %s отклонён: техкомпозит %+.2f ≤ −%.2f — покупка против технофона (в т.ч. сильный BUY ИИ)", q.Ticker, cs, gate)
					}
					continue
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
				if cfg.AIMinComposite > 0 && compositeScore(q) < cfg.AIMinComposite {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-min-композит] лонг %s отклонён: ИИ-вход при техкомпозите %+.3f < %.2f — слабый фон", q.Ticker, compositeScore(q), cfg.AIMinComposite)
					continue
				}
				if cfg.AIMinRvol > 0 && q.RVOL < cfg.AIMinRvol {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-min-rvol] лонг %s отклонён: ИИ-вход при RVOL=%.2f < %.2f — без подтверждения объёмом", q.Ticker, q.RVOL, cfg.AIMinRvol)
					continue
				}
				if cfg.AIMaxVol > 0 && q.Volatility > cfg.AIMaxVol*100 {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-max-vol] лонг %s отклонён: ИИ-вход при волатильности %.1f%% > %.0f%% — «взвинченный» тикер", q.Ticker, q.Volatility, cfg.AIMaxVol*100)
					continue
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
				debugf("[rvol-композит] лонг %s отклонён: объёмный всплеск RVOL=%.1f при композите %+.2f — покупка разгона против технофона", q.Ticker, q.RVOL, compositeScore(q))
				continue
			}
			// Пол абсолютной ликвидности ленты (NKNC 02.10): RVOL — ОТНОСИТЕЛЬНАЯ
			// метрика, «+22×» от базы 1-10 акций на пустой ленте — фантом, а не
			// объёмный сигнал («объёмы» BUY 1.0 при 72 акциях за полдня при норме
			// 163 тыс.). В бумагу с медианным оборотом ниже порога не входим вовсе:
			// движение там диктует спред, наш ордер двигает цену. Гейт безусловный —
			// реверсы/ai-early не байпасят (это вопрос ИСПОЛНЕНИЯ, не фона).
			if cfg.MinTurnover > 0 && q.TurnoverPM < adjTurn {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[обороты] лонг %s отклонён: медианный оборот %.0f ₽/мин < %.0f ₽/мин — пустая лента (RVOL %.1f — фантом от нулевой базы)", q.Ticker, q.TurnoverPM, adjTurn, q.RVOL)
				continue
			}
			// Трендовый фильтр новых входов: не покупаем, пока цена ниже долгой SMA
			// (избегаем «падения ножей»), если он включён. Реверс-вход — намеренный
			// отскок от дна, для него фильтр снимается. Ранний вход по ИИ тоже снимает:
			// в боковике у нижней границы цена закономерно ниже SMA — это точка входа
			// перед ростом, а не нож (резкий имнульс отдельно гасит страж ножа).
			if cfg.TrendBars > 0 && !q.TrendOK && !revL && !aiEarly {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[фильтр-тренд] вход %s отклонён: цена ниже SMA(%d) — «падающий нож»", q.Ticker, cfg.TrendBars)
				continue
			}
			// Старший таймфрейм (MTF): новый лонг только при восходящем дневном тренде.
			// Для раннего входа по ИИ снимается — рост начинается до подтверждения ТФ.
			if cfg.HTFBars > 0 && !q.HTFOK && !aiEarly {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[HTF-фильтр] вход %s отклонён: старший таймфрейм не восходящий", q.Ticker)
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
						continue
					}
					h1Soft = true
					debugf("[h1-фильтр] вход %s: против нисходящего H1, но есть объёмное подтверждение (RVOL %.2f) — пониженный приоритет", q.Ticker, q.RVOL)
				} else {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[h1-фильтр] вход %s отклонён: часовой ТФ нисходящий (EMA(%d)) — не покупаем против тренда", q.Ticker, cfg.H1Bars)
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
				continue
			}
			// Рыночная широта (risk-off): если большинство бумаг ниже своих трендов, новый
			// лонг в «массовое падение» — почти всегда «покупка ножа», гасим все входы.
			if cfg.BreadthMin > 0 && !marketUp {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[широта] лонг %s отклонён: рыночная широта %.1f%% < %.0f%% (risk-off)", q.Ticker, safePct(upCnt, totCnt), cfg.BreadthMin*100)
				continue
			}
			// RVOL (Scanz/TrendSpider): вход только при повышенном относительном объёме.
			// Для реверса объём не обязателен — ловим сам отскок от свежего дна.
			// Ранний вход по ИИ снимает полное требование объёма (RVOLMin: объём приходит
			// следом за ростом), но НЕ «сухой» вход вовсе: ниже AIEarlyMinRvol ранний
			// вход не открывается — вход без объёма в затухающий ход — сигнал слабости
			// (VSEH 01.10: докупка через ai-early при RVOL 0.73 → через 5 минут −0.6%).
			if cfg.RVOLMin > 0 && q.RVOL < adjRvol && !revL {
				if aiEarly && cfg.AIEarlyMinRvol > 0 && q.RVOL < cfg.AIEarlyMinRvol {
					debugf("[ai-early] лонг %s отклонён: RVOL=%.2f ниже минимального %.2f для раннего входа — нет объёма", q.Ticker, q.RVOL, cfg.AIEarlyMinRvol)
					continue
				}
				if !aiEarly {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[RVOL] вход %s отклонён: RVOL=%.2f ниже порога %.2f", q.Ticker, q.RVOL, adjRvol)
					continue
				}
			}
			// Реверс-вход ловит отскок от дна — объём не обязателен по построению
			// фильтра, но совсем «сухое дно» при падающем ходе — не отскок, а перекат
			// ножа (IRKT 01.10: реверс-вход при RVOL 0.17 → стоп −1.3% за 11 минут).
			if revL && cfg.RevMinRvol > 0 && q.RVOL < cfg.RevMinRvol {
				debugf("[rev-rvol] реверс-вход %s отклонён: RVOL=%.2f ниже минимального %.2f — дно без объёма", q.Ticker, q.RVOL, cfg.RevMinRvol)
				continue
			}
			// Комбинированный гейт «слабый объём И противный технофон»: НЕ открываем новый лонг,
			// когда ОДНОВРЕМЕННО нет подтверждения объёмом (RVOL < WeakRvol) и техкомпозит
			// отрицательный (< WeakComposite). Такой вход — «сухой» сигнал против фона, часто
			// по сильной единичной стратегии/ИИ (30.09: ALRS — RVOL 0.37 при композите −0.43,
			// покупка по ИИ → убыток −1.77%). Отдельно RVOLMin (по объёму) или CompositeGate
			// (по композиту) жёстче; здесь нужен именно класс «нет ни объёма, ни фона».
			// Ранний вход по ИИ снимает (его случай — ровно «флэт без объёма и фона»).
			if cfg.WeakRvol > 0 && q.RVOL < cfg.WeakRvol && compositeScore(q) < cfg.WeakComposite && !aiEarly {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[слабый-вход] лонг %s отклонён: RVOL=%.2f < %.2f при композите %+.2f — нет ни объёма, ни фона", q.Ticker, q.RVOL, cfg.WeakRvol, compositeScore(q))
				continue
			}
			// Страж «падающего ножа»: не входим в лонг на свежем резком падении. Реверс
			// — это именно покупка после падения (отскок от дна), для него страж снимается.
			if cfg.KnifePct > 0 && q.DropPct <= -cfg.KnifePct && !revL {
				rec(q.Ticker, "knife") // контекст: knife
				debugf("[фильтр-нож] лонг %s отклонён: имнульс %.1f%% за 10 свечей — падающий нож", q.Ticker, q.DropPct)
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
				continue
			}
			// Страж «пика» (зеркало ножа): не входим в лонг на свежем резком РОСТЕ — не
			// покупаем вершину разогретого имнульса (далее вероятен откат).
			if cfg.PeakPct > 0 && q.DropPct >= cfg.PeakPct {
				rec(q.Ticker, "peak") // контекст: peak
				debugf("[фильтр-пик] лонг %s отклонён: имнульс %.1f%% за 10 свечей — покупка вершины", q.Ticker, q.DropPct)
				continue
			}
			// Кап волатильности: не входим в аномально «взвинченный» тикер — риск
			// разрыва стопа (стоим далеко от рынка и на следующем опросе уже под стопом).
			// Волатильность q.Volatility уже в процентах (>0), порог cfg.MaxVol — доля;
			// сравниваем в одних единицах (процентах).
			if cfg.MaxVol > 0 && q.Volatility > cfg.MaxVol*100 {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[кап-vol] лонг %s отклонён: волатильность %.1f%% выше порога %.0f%%", q.Ticker, q.Volatility, cfg.MaxVol*100)
				continue
			}
			// VWAP-направление (анкер исполнения): в лонг входим только когда цена НЕ ниже
			// сессионного VWAP — не покупаем против слабости ниже средневзвешенной цены дня
			// (топ-500: №001). Нет данных/объёма (Vwap==0) — фильтр пропускает. Для реверса
			// от дна фильтр снимается (это вход в ослабление по определению).
			if cfg.VWAPFilter && q.Vwap > 0 && q.Price < q.Vwap && !revL {
				debugf("[VWAP] лонг %s отклонён: цена %.2f ниже VWAP %.2f (−%.2f%%)", q.Ticker, q.Price, q.Vwap, q.VwapPct)
				continue
			}
			if lt, ok := lastTrade[q.Ticker]; ok && cfg.Cooldown > 0 && now.Sub(lt) < cfg.Cooldown {
				debugf("[cooldown] вход %s отклонён: с прошлой покупки прошло %v < %v", q.Ticker, now.Sub(lt), cfg.Cooldown)
				continue // ещё не прошёл интервал между покупками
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
					AIEarly: aiEarly},
			})
			continue
		}

		// ОТКРЫТИЕ ШОРТА: по сильной рекомендации «продавать» без бумаги в портфеле
		// (при включённой марже) открываем короткую позицию. Только до входа (held==0),
		// по отрицательному баллу и нисходящему тренду. Точный размер пересчитает
		// applyRiskToShort в Cycle с учётом маржевых лимитов.
		if held == 0 && cfg.Short && sig == strategy.Sell && q.Score < 0 {
			// Режим «боковик»: направленности нет — новые шорты не открываем.
			if cfg.AvoidSideways && q.Regime == "боковик" {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[режим] шорт %s отклонён: рынок в боковике — направленности нет", q.Ticker)
				continue
			}
			// Мягкий режим-фильтр «боковика» для шорта: повышенный порог балла (по модулю).
			if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && -q.Score < cfg.RangeMinScore {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[режим] шорт %s отклонён: боковик — score=%.2f слабее повышенного порога %.2f", q.Ticker, q.Score, cfg.RangeMinScore)
				continue
			}
			// В боковике трендовые стратегии (шорт по нисходящему пробою) дают ложные сигналы.
			if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[боковик-тренд] шорт %s отклонён: трендовая стратегия «%s» во флэте", q.Ticker, q.Strategy)
				continue
			}
			if !allowEntries {
				debugf("[дедлайн] шорт %s отклонён: входы закрыты после %.2d:%.2d МСК", q.Ticker, cfg.LastEntryMinute/60, cfg.LastEntryMinute%60)
				continue
			}
			// Сессионный гейт входов для шорта (зеркало лонга).
			if blocked, why := entrySessionBlocked(cfg, q, now); blocked {
				debugf("[гейт] шорт %s отклонён: %s", q.Ticker, why)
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
			adjScoreS, adjRvolS, adjTurnS, cellForbS := tuneAdj(q)
			if cellForbS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[auto-tune] шорт %s отклонён: ячейка контекста запрещена самонастройкой (час %02d МСК, режим %s)", q.Ticker, now.In(time.FixedZone("MSK", 3*60*60)).Hour(), q.Regime)
				continue
			}
			// Порог силы сигнала для шорта: балл отрицательный — сила = |Score|.
			// Для реверса порог заменяет собственный MinReturnPct фильтра + стоп над пиком.
			if cfg.MinEntryScore > 0 && -q.Score < adjScoreS && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[min-score] шорт %s отклонён: score=%.2f слабее порога %.2f", q.Ticker, q.Score, adjScoreS)
				continue
			}
			// «Конфликт-вето» для шорта (зеркало лонга): не шортиро, если хоть одна
			// стратегия набора (включая саму стратегию-победителя) даёт противоположный
			// (бычий) сигнал заметной силы.
			if cfg.ContradictThr > 0 && !revS {
				opp := strongestOpposite(q, false)
				if m := masterOpposing(q, false); m > opp {
					opp = m
				}
				if opp >= cfg.ContradictThr {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[конфликт] шорт %s отклонён: стратегии набора дают противоположный сигнал (|балл| %.2f ≥ %.2f)", q.Ticker, opp, cfg.ContradictThr)
					continue
				}
			}
			// Адаптивная обратная связь: не открываем шорт по устойчиво убыточным бумагам.
			if cfg.BlockedTickers[q.Ticker] {
				debugf("[адаптация] шорт %s отклонён: тикер заблокирован как устойчиво убыточный", q.Ticker)
				continue
			}
			// «Композит-гейт» для шорта (зеркало): не шортиро против технического фона,
			// когда базовые технические индикаторы заметно бычьи. Применяется и к реверсам.
			if cfg.CompositeGate > 0 {
				if cs := compositeScore(q); cs >= cfg.CompositeGate {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[композит-гейт] шорт %s отклонён: техкомпозит %+.2f ≥ +%.2f — шорт против технофона", q.Ticker, cs, cfg.CompositeGate)
					continue
				}
			}
			// Усиленные фильтры входов по стратегии «ИИ-модуль» для шорта (зеркало лонга):
			// не шортировать по ИИ при нейтральном/бычьем фоне, на сухом объёме и в «взвинченных»
			// тикерах. 0 — на ИИ-вход действует только общий фильтр (или ничего).
			if q.Strategy == strategy.AIStrategyName && !revS {
				if cfg.AIMinComposite > 0 && compositeScore(q) > -cfg.AIMinComposite {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-min-композит] шорт %s отклонён: ИИ-вход при техкомпозите %+.3f (слабый фон для шорта)", q.Ticker, compositeScore(q))
					continue
				}
				if cfg.AIMinRvol > 0 && q.RVOL < cfg.AIMinRvol {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-min-rvol] шорт %s отклонён: ИИ-вход при RVOL=%.2f < %.2f — без подтверждения объёмом", q.Ticker, q.RVOL, cfg.AIMinRvol)
					continue
				}
				if cfg.AIMaxVol > 0 && q.Volatility > cfg.AIMaxVol*100 {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[ai-max-vol] шорт %s отклонён: ИИ-вход при волатильности %.1f%% > %.0f%% — «взвинченный» тикер", q.Ticker, q.Volatility, cfg.AIMaxVol*100)
					continue
				}
			}
			// «Объёмный всплеск против слабого композита» для шорта (зеркало): не шортировать
			// объёмный разгон (RVOL ≥ порога) при НЕотрицательном композите (≥ порога композита).
			if cfg.RvolCompGate && cfg.RvolCompRvol > 0 && q.RVOL >= cfg.RvolCompRvol &&
				compositeScore(q) >= cfg.RvolCompComp && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[rvol-композит] шорт %s отклонён: объёмный всплеск RVOL=%.1f при композите %+.2f — шорт разгона против технофона", q.Ticker, q.RVOL, compositeScore(q))
				continue
			}
			// Пол абсолютной ликвидности ленты для шорта (зеркало лонга, NKNC 02.10):
			// фантомный RVOL от нулевой базы и ордер, двигающий цену, — тот же риск.
			if cfg.MinTurnover > 0 && q.TurnoverPM < adjTurnS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[обороты] шорт %s отклонён: медианный оборот %.0f ₽/мин < %.0f ₽/мин — пустая лента (RVOL %.1f — фантом от нулевой базы)", q.Ticker, q.TurnoverPM, adjTurnS, q.RVOL)
				continue
			}
			// Трендовый фильтр для шорта. Реверс-шорт — намеренный откат от пика,
			// для него фильтр снимается.
			if cfg.TrendBars > 0 && !q.TrendDown && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[фильтр-тренд] шорт %s отклонён: тренд не нисходящий (цена выше SMA(%d))", q.Ticker, cfg.TrendBars)
				continue // шорт допустим только при нисходящем тренде
			}
			// Старший таймфрейм (MTF): шорт только при нисходящем дневном тренде.
			if cfg.HTFBars > 0 && !q.HTFDown {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[HTF-фильтр] шорт %s отклонён: старший таймфрейм не нисходящий", q.Ticker)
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
						continue
					}
					h1SoftShort = true
					debugf("[h1-фильтр] шорт %s: против восходящего H1, но есть объёмное подтверждение (RVOL %.2f) — пониженный приоритет", q.Ticker, q.RVOL)
				} else {
					rec(q.Ticker, "wall") // контекст: wall
					debugf("[h1-фильтр] шорт %s отклонён: часовой ТФ восходящий (EMA(%d)) — не шортим против тренда", q.Ticker, cfg.H1Bars)
					continue
				}
			}
			// RVOL (Scanz/TrendSpider): вход только при повышенном относительном объёме.
			if cfg.RVOLMin > 0 && q.RVOL < adjRvolS && !revS {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[RVOL] шорт %s отклонён: RVOL=%.2f ниже порога %.2f", q.Ticker, q.RVOL, adjRvolS)
				continue
			}
			// Реверс-шорт (откат от пика) без объёма — «пик без покупателя»: отскока
			// не будет (зеркало реверс-лонга, IRKT 01.10).
			if revS && cfg.RevMinRvol > 0 && q.RVOL < cfg.RevMinRvol {
				debugf("[rev-rvol] реверс-шорт %s отклонён: RVOL=%.2f ниже минимального %.2f — пик без объёма", q.Ticker, q.RVOL, cfg.RevMinRvol)
				continue
			}
			// Страж шорта: не шортиро на резкий рост («восходящий нож»). Реверс-шорт —
			// намеренный откат от пика, для него страж снимается.
			if cfg.KnifePct > 0 && q.DropPct >= cfg.KnifePct && !revS {
				rec(q.Ticker, "knife") // контекст: knife
				debugf("[фильтр-нож] шорт %s отклонён: имнульс %+.1f%% за 10 свечей — резкий рост", q.Ticker, q.DropPct)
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
				continue
			}
			// Кап волатильности для шорта (зеркало лонга).
			if cfg.MaxVol > 0 && q.Volatility/100 > cfg.MaxVol {
				rec(q.Ticker, "wall") // контекст: wall
				debugf("[кап-vol] шорт %s отклонён: волатильность %.1f%% выше порога %.0f%%", q.Ticker, q.Volatility, cfg.MaxVol*100)
				continue
			}
			// VWAP-направление для шорта (зеркало лонга): короткая позиция — только когда
			// цена НЕ выше сессионного VWAP (не шортировать против силы выше VWAP).
			if cfg.VWAPFilter && q.Vwap > 0 && q.Price > q.Vwap && !revS {
				debugf("[VWAP] шорт %s отклонён: цена %.2f выше VWAP %.2f (+%.2f%%)", q.Ticker, q.Price, q.Vwap, q.VwapPct)
				continue
			}
			if lt, ok := lastTrade[q.Ticker]; ok && cfg.Cooldown > 0 && now.Sub(lt) < cfg.Cooldown {
				debugf("[cooldown] шорт %s отклонён: с прошлой сделки прошло %v < %v", q.Ticker, now.Sub(lt), cfg.Cooldown)
				continue // ещё не прошёл интервал между сделками
			}
			if free <= 0 {
				debugf("[лимит] шорт %s отклонён: свободный капитал = %.2f", q.Ticker, free)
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
					Strategy: q.Strategy, Strats: q.Strats, Rev: revS},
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
