package main

import (
	"math"
	"sort"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/regime"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// maxBasketShare — верхний предел доли депозита на одну бумагу (не класть все
// яйца в одну корзину): даже при высоком сигнале покупки берём не более 5% —
// согласовано с лимитом суммы сделки по акции в блоке рисков (MaxPosShare).
const maxBasketShare = 0.05

// rsi2Min — минимальное число цен для расчёта RSI(2) (период + 1).
const rsi2Min = 3

// Quote — результат анализа одной бумаги (с учётом наличия в портфеле).
type Quote struct {
	ai2Observation        string // original owned research receipt; not UI or execution input
	ai2ObservationID      string // digest retained by the decision witness
	aiObservation         string
	aiObservationID       string
	aiClassifierModel     string
	forecastObservation   string
	forecastObservationID string
	forecastParameters    string
	PriceDataIssue        string                   `json:"priceDataIssue,omitempty"`
	DerivedDataIssue      string                   `json:"derivedDataIssue,omitempty"`
	StopInputsIssue       string                   `json:"stopInputsIssue,omitempty"`
	VolumeDataIssue       string                   `json:"volumeDataIssue,omitempty"`
	PositionRiskPrice     float64                  `json:"positionRiskPrice,omitempty"`
	PositionPriceSource   string                   `json:"positionPriceSource,omitempty"`
	PositionPriceTime     string                   `json:"positionPriceTime,omitempty"`
	PositionPriceIssue    string                   `json:"positionPriceIssue,omitempty"`
	EntryMarket           *trades.EntryMarketData  `json:"entryMarket,omitempty"`
	EntryDataIssue        string                   `json:"entryDataIssue,omitempty"`
	Ticker                string                   `json:"ticker"`
	Name                  string                   `json:"name"`
	Sector                string                   `json:"sector"`
	Priority              bool                     `json:"priority,omitempty"` // «голубая фишка»: приоритет при создании заявок
	Price                 float64                  `json:"price"`
	Score                 float64                  `json:"score"`  // композитный балл силы [-1,1]
	Signal                strategy.Signal          `json:"signal"` // итоговый сигнал (с учётом портфеля)
	Raw                   strategy.Signal          `json:"raw"`    // сырой сигнал стратегии
	Reason                string                   `json:"reason"`
	ProviderIssues        []strategy.ProviderIssue `json:"providerIssues,omitempty"`
	// BuyLimit / SellLimit — рекомендуемые цены лимитной заявки.
	BuyLimit  float64 `json:"buyLimit"`
	SellLimit float64 `json:"sellLimit"`

	Held     int     `json:"held"`     // акций в портфеле
	AvgPrice float64 `json:"avgPrice"` // средняя цена покупки
	Value    float64 `json:"value"`    // стоимость позиции по текущей цене
	PnL      float64 `json:"pnl"`      // нереализованная прибыль
	PnlPct   float64 `json:"pnlPct"`

	// ChgPct — изменение цены за загруженный период, % (для «карты рынка»:
	// последняя свеча к первой за окно). Окрашивает плитку карты в градиент.
	ChgPct          float64 `json:"chgPct,omitempty"`
	ChangeAvailable bool    `json:"changeAvailable,omitempty"`

	BuyBudget float64 `json:"buyBudget"` // рекомендуемая сумма покупки (руб.)

	// Ориентиры управления риском (на основе волатильности): защитный стоп и
	// целевая прибыль для лимитной/условной заявки.
	StopLoss   float64 `json:"stopLoss"`
	TakeProfit float64 `json:"takeProfit"`
	// ShortStop / ShortCover — стоп и цель для КОРОТКОЙ позиции (инвертированы
	// относительно лонга): стоп при росте цены наверх, цель — при падении вниз.
	ShortStop  float64 `json:"shortStop"`
	ShortCover float64 `json:"shortCover"`
	// AIDriven / AITarget — покупка по рекомендации ИИ-модуля и её уровень тейк-профита.
	// Проставляются в Cycle из живой рекомендации ИИ, используются decide() для пометки
	// входа и trailStops для переопределения цели. Не сериализуются в JSON карты.
	AIDriven bool    `json:"-"`
	AITarget float64 `json:"-"`
	// AIStrongBuy — сильная рекомендация ИИ-модуля на покупку (BUY с уверенностью
	// ≥ aiStrongBuyConf). Проставляется в Cycle (e.aiStrongBuy) и читается decide(), где
	// из-за отсутствия Engine не вызывается метод напрямую: по выбору пользователя такой
	// сигнал перебивает композит-гейт (негативный технофон), чтобы брать выгодные входы.
	AIStrongBuy bool `json:"-"`
	// AIAcc / AIAccN — историческая точность ИИ-модуля по тикеру ([T320] пункт 5)
	// и объём выборки. Проставляются в Cycle из e.ai (в decide() Engine недоступен,
	// как и для AIStrongBuy): точность < AIEarlyMinAcc запрещает байпасы сильного
	// ИИ, иначе размер байпаса умножается на точность. Не сериализуются.
	AIAcc  float64 `json:"-"`
	AIAccN int     `json:"-"`
	// SanityBad — котировка «фантомная» (гэп больше QuoteJumpPct от последней валидной
	// цены: glitch источника/сплит). Price подменён последней валидной ценой, новые
	// входы по тикеру блокируются до адаптации (см. sanityQuotes). Не сериализуется.
	SanityBad bool `json:"-"`

	TrendDown   bool    `json:"-"`           // цена ниже долгой SMA: разрешён ли новый шорт
	ShortBudget float64 `json:"shortBudget"` // рекомендуемая сумма для шорта (руб.)

	// Режим рынка (адаптация) и коэффициент размера позиции из него.
	Regime     string  `json:"regime,omitempty"`
	SizeFactor float64 `json:"sizeFactor,omitempty"`
	// RegimeIssue blocks new risk on invalid history, independently of the
	// optional regime sizing overlay. It does not invalidate a verified last price.
	RegimeIssue string `json:"regimeIssue,omitempty"`

	// Volatility — реализованная волатильность, % (среднедневное движение цены).
	Volatility float64 `json:"volatility,omitempty"`

	// RVOL — относительный объём: сумма объёма последних пяти свечей к предыдущим пяти.
	// >1 — повышенная активность/подтверждение пробоя (Scanz, TrendSpider).
	RVOL      float64 `json:"rvol,omitempty"`
	RVOLIssue string  `json:"rvolIssue,omitempty"`
	// BarVolume — объём последнего бара рабочего ТФ (шт). Не рисуется в UI;
	// используется exit-правилом проактивного контура «всплеск объёма против
	// позиции» (сравнение с медианным объёмом бара предыдущего дня).
	BarVolume float64 `json:"-"`
	// HighPeak — максимум close за последние 30 минут (внутридневной ТФ; на
	// часовом/дневном — 0, гейт молчит). Гейт «не покупать верх имнульса»:
	// цена в ≤ NearPeakPct от HighPeak при разгоне вверх и композите против —
	// покупка вершины разогретого хода (GEMC 14.10: вход −0.11% от 30-мин хая
	// после разгона +0.4% при композите −0.12 → −1.2% за 25 минут).
	HighPeak float64 `json:"-"`
	// LowPeak — минимум close за последние 30 минут (зеркало HighPeak для
	// гейта «не шортить дно имнульса»).
	LowPeak float64 `json:"-"`

	// TurnoverPM — абсолютная ликвидность ленты: медианный оборот бара в деньгах
	// за минуту (₽/мин) по последним 12 свечам рабочего ТФ. RVOL — ОТНОСИТЕЛЬНАЯ
	// метрика и на пустой ленте даёт фантомы: «+22×» от базы 1-10 акций (NKNC
	// 02.10: 72 акции за полдня при норме 163 тыс.) — не объёмный сигнал, а
	// признак отсутствия рынка. Гейт MinTurnover отсекает такие входы вовсе.
	TurnoverPM float64 `json:"turnoverPm,omitempty"`
	// DayTurnover — оборот СЕГОДНЯ по загруженным свечам, ₽. Кап MaxOrderShare
	// не даёт нашему ордеру стать крупнее доли дневного оборота бумаги
	// (NKNC 02.10: ордер 73 тыс. ₽ = 22× дневного оборота на момент входа —
	// цену после входа диктовал наш же выход).
	DayTurnover float64 `json:"dayTurnover,omitempty"`

	// RSI2 — сырое значение RSI(2) на текущем баре. В отличие от композит-компонента
	// «RSI2» (положителен только при цене НАД EMA(200), т.е. не фиксирует дно паники),
	// здесь хранится чистый Wilder RSI(2) Ларри Вильямса: глубокая перепроданность
	// (RSI2 < 15) на отскоке — подтверждение «дна паники». Используется условным
	// смягчением композит-гейта для отскоковых стратегий (EngineConfig.BounceRelaxGate).
	RSI2 float64 `json:"-"`

	// Vwap — HLC3/volume proxy of the declared program window, not a trade-tape
	// VWAP or an attestation of the exchange session. Zero means unavailable.
	Vwap            float64                   `json:"vwap,omitempty"`
	VwapObservation *intraday.VWAPObservation `json:"vwapObservation,omitempty"`
	// VwapPct — отклонение текущей цены от VWAP, % (положительное — цена выше VWAP).
	VwapPct float64 `json:"vwapPct,omitempty"`

	// DropPct — краткосрочный имнульс цены: изменение за последние 10 свечей, %.
	// Отрицательное — резкое падение («падающий нож»); используется фильтром KnifePct,
	// чтобы не входить в свежий быстрый обвал. 0 — мало данных.
	DropPct float64 `json:"dropPct,omitempty"`

	// GrindDrop — «медленное сползание»: изменение цены за последние GrindMins
	// минут (см. EngineConfig.GrindMins), доля. Второй признак завершения хода в
	// контроле прибыли: не только откат от ВЕРШИны, но и устойчивое сползание
	// мелкими шажками, не пробивающее допуск от пика. Заполняется в Cycle
	// (grindDropOf). 0 — мало данных / параметр выключен.
	GrindDrop float64 `json:"grindDrop,omitempty"`

	// PosSince — время последнего открытия/докупки позиции (ledgerPos.lastAdd,
	// фолбэк — entryTime). Заполняется в Cycle для тикеров с открытой позицией.
	// Используется гейтом «медленного сползания»: окно GrindMins может захватить
	// падение, случившееся ДО покупки — для свежей позиции триггер молчит
	// (WUSH/BANEP 12–13.10: вход после 30-минутного снижения → выход через минуту).
	// Нулевое — позиция неизвестна/нет позиции: гейт работает по-прежнему.
	PosSince time.Time `json:"-"`

	// ReentryAbove — цена прибыльного выхода из позиции по этому тикеру СЕГОДНЯ
	// (контроль прибыли/тейк), если цена с тех пор вернулась выше: повторный вход
	// разрешён несмотря на режим «боковик» и cooldown по тикеру — выход был
	// преждевременным, ход продолжился (UWGN 13.10: grind-выход в ноль, затем +3.6%).
	// 0 — нет действующей метки.
	ReentryAbove float64 `json:"reentryAbove,omitempty"`

	// Indicators — значения всех 14 индикаторов-компонентов композита на текущем
	// баре (порядок см. strategy.compositeNames). Фиксируются при входе в сделку
	// и служат признаками для самообучаемой модели.
	Indicators []float64 `json:"indicators,omitempty"`

	// Strats — сила каждой стратегии набора на текущем баре (порядок
	// strategy.defaultOrder), для самообучаемой модели и UI.
	Strats []float64 `json:"strats,omitempty"`
	// Strategy — имя сильнейшей сработавшей стратегии (для аналитики/логов).
	Strategy string `json:"strategy,omitempty"`
	// StratsMap — сила стратегий как карта «имя → балл» (UI-чипы, debug-лог).
	StratsMap map[string]float64 `json:"stratsMap,omitempty"`
	// StratsFired — стратегии, действительно подавшие сигнал (Hold может иметь
	// ненулевой балл и не должен попадать в конфликт-вето как «сигнал»).
	StratsFired map[string]bool `json:"-"`
	// ModelFactor — множитель размера входа из самообучаемой модели (уверенный сетап
	// → больше капитала, сомнительный → меньше); проставляется в Cycle, по умолчанию 1.
	ModelFactor float64 `json:"modelFactor,omitempty"`
	// Identity of the frozen experience model that transformed this decision.
	// A content hash does not grant deployment authority.
	ExperienceModelID string `json:"experienceModelId,omitempty"`
	BehaviorStateID   string `json:"behaviorStateId,omitempty"`

	// TrendOK — цена выше долгой SMA(trendBars): разрешён ли НОВЫЙ длинный вход
	// по трендовому фильтру (не «ловить падающие ножи»). true при trendBars==0
	// (фильтр выключен) или недостатке данных.
	TrendOK bool `json:"-"`

	// MomUp — бычья структура по стратегии «моментум»: цена закрытия выше SMA(30),
	// SMA(30) растёт и EMA(10) > EMA(30). true при недостатке данных (гейт не блокирует).
	MomUp bool `json:"-"`

	// Url — страница бумаги для покупки в Т-Инвестициях (открывается по клику).
	Url   string `json:"url"`
	Error string `json:"error,omitempty"`

	// Старший таймфрейм (MTF, TrendSpider): фильтр направления НОВЫХ входов по
	// дневному тренду (SMA(htfBars) по дневным закрытиям). HTFOK — дневной тренд
	// восходящий (разрешён новый лонг), HTFDown — нисходящий (шорт). Старшая выборка
	// свечей приходит отдельной параллельной выборкой из fetchAllQuotes/refreshOnce.
	HTFOK    bool    `json:"-"`                  // дневной тренд восходящий
	HTFDown  bool    `json:"-"`                  // дневной тренд нисходящий
	HTFScore float64 `json:"htfScore,omitempty"` // отклонение дневного закрытия от SMA, %
	HTFTrend string  `json:"htfTrend,omitempty"` // восходящий | нисходящий | нет (для UI)

	// Часовой таймфрейм (MTF-H1): тот же принцип, но часовые закрытия против
	// EMA(h1Bars) с наклоном. H1Down — «чёткий нисходящий» часовой тренд (цена ниже
	// EMA И EMA клонится вниз): против него новые лонги не открываем, даже если
	// минутные индикаторы кричат «покупай». H1OK — «чёткий восходящий» (зеркально
	// для шортов). Нейтральный/недостаток данных — фильтр не активен.
	H1OK    bool    `json:"-"`
	H1Down  bool    `json:"-"`
	H1Score float64 `json:"h1Score,omitempty"` // отклонение цены от EMA часового ТФ, %
	H1Trend string  `json:"h1Trend,omitempty"` // восходящий | нисходящий | нейтральный (для UI)

	// Трассировка решения для подробного debug-лога рекомендации (--debug): вклад
	// каждого этапа цепочки «индикаторы → нейросеть сделок → адаптация» в итоговое
	// решение. Заполняются в Cycle перед решительным вызовом decide() и не влияют
	// на логику (только на лог).
	traceSignal  strategy.Signal `json:"-"` // сигнал индикаторов (до смещений)
	traceScore   float64         `json:"-"` // балл индикаторов (до смещений)
	traceModel   float64         `json:"-"` // смещение нейросети сделок (гибрид: опыт+сеть)
	traceEdge    float64         `json:"-"` // «чистая» оценка сети именно этого сетапа [-1,1]
	traceBlocked bool            `json:"-"` // адаптация заблокировала тикер
}

// baseQuote считает цену, балл и сырой сигнал стратегии (без учёта портфеля).
// ind — любая стратегия (legacy ряд цен закрытия или свечная OHLC+объём);
// единообразно вызывается через strategy.Evaluate со свечами.
// trendBars > 0 — включает трендовый фильтр новых входов: q.TrendOK = цена выше SMA(trendBars).
// htfBars > 0 — включает старший таймфрейм (MTF): направление по дневным закрытиям htfCloses.
// Дневные свечи строим по закрытиям (SMA), т.к. moex.Candles не отдаёт High/Low.
// h1Bars > 0 — часовой ТФ (MTF-H1): «чёткий» тренд по EMA(h1Bars) на часовых закрытиях
// h1Closes (положение цены относительно EMA + наклон EMA).
// mtf — мультитаймфреймовые данные для MTF-стратегий (трёхшаговый «пробой-ретест»): при
// наличии Daily/M15/M5 сигнал набора считается через EvaluateMTFResult, иначе — как раньше.
func baseQuote(ind interface{}, s Stock, candles []moex.Candle, buyBuf, sellBuf float64, trendBars, htfBars int, htfCloses []float64, h1Bars int, h1Closes []float64, minStopPct float64, mtf strategy.MTFCandles, vwapContexts ...intraday.VWAPContext) Quote {
	return baseQuoteWithMarket(ind, s, candles, buyBuf, sellBuf, trendBars, htfBars, htfCloses, h1Bars, h1Closes, minStopPct, mtf, nil, vwapContexts...)
}

func baseQuoteWithMarket(ind interface{}, s Stock, candles []moex.Candle, buyBuf, sellBuf float64, trendBars, htfBars int, htfCloses []float64, h1Bars int, h1Closes []float64, minStopPct float64, mtf strategy.MTFCandles, market *trades.EntryMarketData, vwapContexts ...intraday.VWAPContext) Quote {
	q := Quote{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector, Priority: s.Priority}
	if len(candles) == 0 {
		q.Error = "нет данных"
		return q
	}
	prices := make([]float64, len(candles))
	cs := make([]strategy.Candle, len(candles))
	for i, c := range candles {
		prices[i] = c.Close
		cs[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	last := prices[len(prices)-1]
	q.Price = last
	rg := regime.Detect(prices)
	if rg.DataIssue != "" {
		// Do not publish a provider BUY or NaN-derived features from a corrupt
		// history. Preserve a usable terminal price for ledger-based protection;
		// never substitute an earlier price when the terminal one is invalid.
		q.Raw, q.Signal = strategy.Hold, strategy.Hold
		q.RegimeIssue, q.Reason = rg.DataIssue, rg.DataIssue
		q.DerivedDataIssue, q.StopInputsIssue = rg.DataIssue, rg.DataIssue
		if last <= 0 || math.IsNaN(last) || math.IsInf(last, 0) {
			q.Price = 0
		}
		return q
	}
	if issue := moex.ShareVolumeIssue(candles); issue != "" {
		// A usable terminal price remains available for existing protection.
		// No provider, stop recalculation or training consumes the ambiguous tape.
		q.VolumeDataIssue, q.EntryDataIssue, q.DerivedDataIssue, q.StopInputsIssue = issue, issue, issue, issue
		q.Raw, q.Signal, q.Reason = strategy.Hold, strategy.Hold, issue
		return q
	}
	// BarVolume — объём последнего бара ТФ (для exit-правил проактивного контура:
	// всплеск объёма против позиции — ExitCheck, зеркало корзинного бэктеста).
	q.BarVolume = float64(candles[len(candles)-1].Volume)
	// HighPeak/LowPeak — максимум/минимум close за последние 30 минут: окно
	// отсчитывается по времени баров, поэтому корректно на любом внутридневном
	// ТФ. На ТФ ≥ 60м (часовик/день) гейты «у пика/у дна» молчат — 0.
	if lb := candles[len(candles)-1].Begin; !lb.IsZero() {
		if spacing := medianBarSpacing(candles); spacing > 0 && spacing < 60*time.Minute {
			lim := lb.Add(-30 * time.Minute)
			hp, lpk := 0.0, 0.0
			for _, c := range candles {
				if c.Begin.Before(lim) {
					continue
				}
				if c.Close > hp {
					hp = c.Close
				}
				if lpk == 0 || c.Close < lpk {
					lpk = c.Close
				}
			}
			q.HighPeak, q.LowPeak = hp, lpk
		}
	}
	// Сырой RSI(2) на последней свече (Wilder): 0 при недостатке данных. Используется
	// условным смягчением композит-гейта (BounceRelaxGate) — «дно паники» RSI2<15.
	if len(prices) >= rsi2Min {
		arr := strategy.RSIArr(prices, 2)
		if r := arr[len(arr)-1]; !math.IsNaN(r) {
			q.RSI2 = r
		}
	}
	// A missing explicit clock remains unavailable; never infer an interval
	// from gaps or pool prior days into the current declared window.
	var vwapContext intraday.VWAPContext
	if len(vwapContexts) == 1 {
		vwapContext = vwapContexts[0]
	}
	vwapContext.Ticker = s.Ticker
	observation := intraday.ProgramVWAP(candles, vwapContext)
	q.VwapObservation = &observation
	if observation.Available() && observation.ReferencePrice == last {
		q.Vwap = observation.Value
		q.VwapPct = (last/q.Vwap - 1) * 100
	}
	// Изменение цены за период: последняя свеча к первой в загруженном окне.
	if len(prices) >= 2 && prices[0] > 0 {
		q.ChgPct = (last/prices[0] - 1) * 100
		q.ChangeAvailable = finiteReplay(q.ChgPct)
	}
	// Вектор значений всех индикаторов-компонентов композита и сила каждой стратегии
	// набора (признаки для модели, UI и аналитики).
	var selection strategy.Selection
	if set, ok := ind.(*strategy.Set); ok {
		// Один проход по набору достаточно для сигнала и всех признаков. Повторные
		// Scores/Winning/ScoreMap/FiredMap умножали нагрузку в несколько раз —
		// это особенно заметно в корзинном бэктесте и rolling-свипе.
		// Оценка набора по тикеру: сигнал ИИ-модуля подставляется именно для этой бумаги
		// (безтикерный EvaluateAll не знает тикера и вернул бы для ИИ всегда Hold).
		var rs []strategy.Result
		orb, timed := set.EvaluateOpeningRange(candles, market)
		if timed {
			rs = []strategy.Result{orb}
		} else if len(mtf.Daily)+len(mtf.M15)+len(mtf.M5) > 0 {
			rs = set.EvaluateAllMTFForTicker(cs, mtf, s.Ticker)
		} else {
			rs = set.EvaluateAllForTicker(cs, s.Ticker)
		}
		selection = set.SelectFrom(rs)
		q.Raw, q.Score, q.Reason, q.Strategy = selection.Signal, selection.Score, selection.Reason, selection.Winner
		if timed && q.Raw == strategy.Hold {
			q.Reason = orb.Name + " · " + orb.Detail
		}
		q.Indicators = set.ComponentsFrom(rs, cs)
		q.Strats = set.ScoresFrom(rs)
		q.StratsMap = set.ScoreMapFrom(rs)
		q.StratsFired = set.FiredMapFrom(rs)
		q.ProviderIssues = set.ProviderIssuesFrom(rs)
		q.ai2Observation = set.AI2ObservationFrom(rs)
		if q.ai2Observation != "" {
			q.ai2ObservationID = ai2ObservationHash(q.ai2Observation)
		}
		q.aiObservation, q.aiClassifierModel = set.AIRecommendationObservationFrom(rs)
		if q.aiObservation != "" {
			q.aiObservationID = ai2ObservationHash(q.aiObservation)
		}
		q.forecastObservation, q.forecastParameters = set.ForecastObservationFrom(rs)
		if q.forecastObservation != "" {
			q.forecastObservationID = ai2ObservationHash(q.forecastObservation)
		}
	} else if com, ok := ind.(*strategy.Composite); ok {
		q.Raw, q.Reason, q.Score = strategy.Evaluate(ind, cs)
		q.Indicators = com.ComponentsCandles(cs)
	} else {
		// Остальные legacy/свечные стратегии продолжают идти через общую точку.
		q.Raw, q.Reason, q.Score = strategy.Evaluate(ind, cs)
	}
	// Маркетибельные лимитные заявки: чтобы реально исполниться на бирже, покупку
	// ставим чуть ВЫШЕ рынка (пересекает спред → гарантированный вход), а продажу —
	// чуть НИЖЕ рынка (гарантированный выход). Буфер играет роль «запаса на
	// проскальзывание», плохого исполнения он всё равно не даст (лимит не хуже буфера).
	q.BuyLimit = roundPrice(last * (1 + buyBuf))
	q.SellLimit = roundPrice(last * (1 - sellBuf))
	// Ориентиры риска: стоп и цель. Ширину стопа берём из ATR (устойчивый размах),
	// но не уже гарантированного пола minStopPct — иначе на интрадей-шуме стоп выбивает
	// мелкими долями (whipsaw). Тейк — 1.5× стопа (как было 2v/3v).
	if last > 0 {
		v := strategy.RecentVol(prices)
		q.Volatility = v * 100 // %
		stopPct := 0.0
		if atr := strategy.ATR(cs, 14); !math.IsNaN(atr) {
			stopPct = 2 * atr / last
		}
		if stopPct <= 0 {
			stopPct = 2 * v // запас при короткой истории (нет ATR)
		}
		if minStopPct > 0 && stopPct < minStopPct {
			stopPct = minStopPct
		}
		// Цель — 2× ширины стопа (баланс риск/прибыль ≥ 2:1): редкая крупная победа
		// перекрывает частые мелкие убытки. Раньше было 1.5× — при широком стопе цель
		// уходила слишком далеко, победителей не доезжали и резали на микро-прибыли.
		takePct := 2 * stopPct
		if takePct < 0.02 {
			takePct = 0.02
		}
		q.StopLoss = roundLongStop(last * (1 - stopPct))
		q.TakeProfit = roundPrice(last * (1 + takePct))
		// Для шорта — инвертированные ориентиры: стоп при росте (вверх), цель при
		// падении (вниз).
		q.ShortStop = roundPrice(last * (1 + stopPct))
		q.ShortCover = roundPrice(last * (1 - takePct))
	}
	// Стратегия «канал» (боковик) задаёт свои ориентиры на границах канала: тейк-профит
	// у одной границы, защитный стоп у противоположной. Благодаря этому защитный тейк
	// при покупке по стратегии боковика формируется исходя из максимума/минимума торгов
	// в канале, а не из общего 1.5×волатильности. Уровни возвращает сильнейшая сработавшая
	// стратегия; если она их не задала (TP/SL == 0) — остаётся общий расчёт выше.
	if setTP, setSL := selection.TP, selection.SL; setTP > 0 || setSL > 0 {
		switch q.Raw {
		case strategy.Buy:
			if setTP > 0 {
				q.TakeProfit = roundPrice(setTP)
			}
			if setSL > 0 {
				// Пол стопа — не ближе minStopPct от входа, иначе в канале у нижней
				// границы стоп впритирку выбивало бы внутридневным шумом.
				if minStopPct > 0 && last > 0 && setSL > last*(1-minStopPct) {
					setSL = last * (1 - minStopPct)
				}
				q.StopLoss = roundLongStop(setSL)
			}
		case strategy.Sell:
			if setTP > 0 {
				q.ShortCover = roundPrice(setTP)
			}
			if setSL > 0 {
				// Для шорта стоп находится выше цены. Пол — не ближе minStopPct,
				// поэтому слишком низкий стратегический стоп поднимаем до пола.
				if minStopPct > 0 && last > 0 && setSL < last*(1+minStopPct) {
					setSL = last * (1 + minStopPct)
				}
				q.ShortStop = roundPrice(setSL)
			}
		}
	}
	q.RVOL, q.RVOLIssue = intraday.RelativeVolume(candles, vwapContext.IntervalMinutes)
	// Ликвидность в деньгах: медианный оборот ₽/мин последних 12 баров + оборот
	// сегодня. RVOL относителен и на пустой ленте даёт фантомы «+22×» — гейты
	// входа (MinTurnover/MaxOrderShare) читают абсолютные метрики.
	q.TurnoverPM, q.DayTurnover = liquidityMetrics(candles)
	// Краткосрочный имнульс за последние 10 свечей — для стража «падающего ножа»:
	// не входить в лонг на свежем резком падении, в шорт — на резком росте.
	const knifeLookback = 10
	if len(prices) > knifeLookback {
		if b := prices[len(prices)-1-knifeLookback]; b > 0 {
			q.DropPct = (last/b - 1) * 100
		}
	}
	// Трендовый фильтр новых входов (не «ловить падающие ножи»): цена выше SMA(trendBars).
	// При trendBars<2 (SMA(1) = сама цена — фильтр всегда ложен и отключил бы все входы),
	// trendBars==0 или недостатке данных фильтр считается разрешённым (вход не блокируем).
	q.TrendOK = true
	q.TrendDown = false
	if trendBars > 1 && len(prices) >= trendBars {
		if sma := strategy.SMA(prices, trendBars); !math.IsNaN(sma) {
			q.TrendOK = last > sma
			q.TrendDown = last < sma
		}
	}
	// «Моментум-гейт»: бычья структура по стратегии «моментум» (цена > SMA(30),
	// SMA(30) растёт и EMA(10) > EMA(30)). При недостатке данных — true (не блокируем).
	const momSlow, momFast = 30, 10
	q.MomUp = true
	if len(prices) >= momSlow+4 {
		sma := strategy.SMA(prices, momSlow)
		smaPrev := strategy.SMA(prices[:len(prices)-3], momSlow)
		emaArrF := strategy.EMA(prices, momFast)
		emaArrS := strategy.EMA(prices, momSlow)
		lastP := prices[len(prices)-1]
		if !math.IsNaN(sma) && !math.IsNaN(smaPrev) && len(emaArrF) > 0 && len(emaArrS) > 0 {
			q.MomUp = lastP > sma && sma > smaPrev && emaArrF[len(emaArrF)-1] > emaArrS[len(emaArrS)-1]
		}
	}
	// Старший таймфрейм (MTF): направление новых входов по дневному тренду. Значения
	// по умолчанию разрешают вход (фильтр выключен при недостатке данных, htfBars==0
	// или htfBars==1 — как и для TrendOK, SMA(1) вырождается в саму цену и всегда ложен).
	q.HTFOK = true
	q.HTFDown = false
	if htfBars > 1 && len(htfCloses) >= htfBars {
		if sma := strategy.SMA(htfCloses, htfBars); !math.IsNaN(sma) {
			lastH := htfCloses[len(htfCloses)-1]
			q.HTFScore = (lastH/sma - 1) * 100
			q.HTFOK = lastH > sma
			q.HTFDown = lastH < sma
			switch {
			case q.HTFOK:
				q.HTFTrend = "восходящий"
			case q.HTFDown:
				q.HTFTrend = "нисходящий"
			default:
				q.HTFTrend = "нейтральный"
			}
		}
	}
	// Часовой таймфрейм (MTF-H1): «чёткий» тренд по EMA(h1Bars) с наклоном. Одного
	// положения цены мало — на боковике цена пилит вокруг EMA; требуем совпадения
	// положения И наклона (EMA 5 баров назад против текущей), иначе фильтр активен
	// лишь на выраженном тренде. Недостаток данных/выключенный фильтр — оба флага
	// false (гейт не активен).
	if h1Bars > 1 && len(h1Closes) >= h1Bars {
		if emaArr := strategy.EMA(h1Closes, h1Bars); len(emaArr) > 0 && !math.IsNaN(emaArr[len(emaArr)-1]) && emaArr[len(emaArr)-1] > 0 {
			lastH := h1Closes[len(h1Closes)-1]
			ema := emaArr[len(emaArr)-1]
			q.H1Score = (lastH/ema - 1) * 100
			slopeDown := len(emaArr) >= 6 && emaArr[len(emaArr)-6] > ema
			slopeUp := len(emaArr) >= 6 && emaArr[len(emaArr)-6] < ema
			switch {
			case lastH < ema && slopeDown:
				q.H1Down = true
				q.H1Trend = "нисходящий"
			case lastH > ema && slopeUp:
				q.H1OK = true
				q.H1Trend = "восходящий"
			default:
				q.H1Trend = "нейтральный"
			}
		}
	}
	q.Url = "https://www.tinkoff.ru/invest/stocks/" + s.TinkoffTicker() + "/"
	// Режим рынка для адаптации (тренд/боковик/волатильность) и множитель размера.
	if rg.Mode != regime.Unknown {
		q.Regime = rg.Mode.String()
		q.SizeFactor = rg.SizeFactor
	}
	return q
}

// finalize накладывает портфель на сырые анализы: подставляет наличие, показывает
// сигнал ПРОДАВАТЬ только по бумагам в наличии (а при включённых шортах — и по
// бумагам без позиции как рекомендацию шорта) и распределяет сумму на покупки и шорты.
// marketOpen — идут ли сейчас торговые часы МСК. Вне торговых часов НОВЫЕ входы
// (покупка лонг и шорт-продажа) не предлагаются: их сигнал гасится в «держать» —
// по рекомендации не формируется заявка на вход, пока биржа закрыта.
// Выходы (продажа имеющегося, покрытие шорта) остаются доступными.
// inverseVol — распределять капитал обратно пропорционально волатильности (риск-парити).
func finalize(quotes []Quote, pf *Portfolio, shortEnabled, marketOpen, inverseVol bool, leverage, maxShare float64) ([]Quote, float64) {
	if leverage < 1 {
		leverage = 1
	}
	if maxShare <= 0 {
		maxShare = maxBasketShare
	}
	if maxShare > 1 {
		maxShare = 1
	}
	positions := pf.Snapshot()
	deposit := pf.GetDeposit()

	holdingsValue := 0.0
	for i := range quotes {
		q := &quotes[i]
		q.Held = pf.Held(q.Ticker)
		if q.Error != "" {
			continue
		}
		if q.Held > 0 {
			q.AvgPrice = avgFor(positions, q.Ticker)
			q.Value = float64(q.Held) * q.Price
			q.PnL = q.Value - float64(q.Held)*q.AvgPrice
			q.PnlPct = (q.Price/q.AvgPrice - 1) * 100
			holdingsValue += q.Value
		} else if q.Held < 0 {
			// Короткая позиция: стоимость займа и П/L наоборот (прибыль при падении).
			q.AvgPrice = avgFor(positions, q.Ticker)
			q.Value = float64(-q.Held) * q.Price
			q.PnL = (q.AvgPrice - q.Price) * float64(-q.Held)
			q.PnlPct = (q.AvgPrice/q.Price - 1) * 100
			// В Portfolio.Deposit лежит equity; при открытии шорта proceeds не добавляются.
			// Поэтому для свободного капитала учитываем занятую маржу, а не вычитаем
			// рыночную стоимость обязательства второй раз.
			holdingsValue += q.Value / leverage
		}
		// Продажа — по бумагам в наличии; при включённых шортах без позиции оставляем
		// как рекомендацию шорта.
		switch {
		case q.Raw == strategy.Sell && q.Held == 0:
			if shortEnabled && marketOpen {
				q.Signal = strategy.Sell // рекомендация шорта (в торговые часы)
				q.Reason += " (шорт)"
			} else if shortEnabled {
				q.Signal = strategy.Hold // вход шорта вне торговых часов не предлагаем
				q.Reason += " (вне торговых часов)"
			} else {
				q.Signal = strategy.Hold
				q.Reason += " (нет в портфеле)"
			}
		case q.Raw == strategy.Buy && q.Held == 0 && !marketOpen:
			// Покупка лонг по рекомендации вне торговых часов не предлагается.
			q.Signal = strategy.Hold
			q.Reason += " (вне торговых часов)"
		default:
			q.Signal = q.Raw
		}
	}

	freeCapital := deposit - holdingsValue
	if freeCapital < 0 {
		freeCapital = 0
	}
	return allocateBuys(quotes, deposit, freeCapital, inverseVol, maxShare), freeCapital
}

// medianBarSpacing — медианный шаг баров рабочего ТФ (0 — меньше трёх баров).
// Гейты с временным окном (HighPeak: 30 минут) используют шаг, чтобы отсечь
// часовик/дневку, где окно внутридневного масштаба теряет смысл.
func medianBarSpacing(candles []moex.Candle) time.Duration {
	if len(candles) < 3 {
		return 0
	}
	gaps := make([]time.Duration, 0, len(candles)-1)
	for i := 1; i < len(candles); i++ {
		d := candles[i].Begin.Sub(candles[i-1].Begin)
		if d > 0 {
			gaps = append(gaps, d)
		}
	}
	if len(gaps) == 0 {
		return 0
	}
	sort.Slice(gaps, func(i, j int) bool { return gaps[i] < gaps[j] })
	return gaps[len(gaps)/2]
}

// grindDropOf — изменение цены за последние mins минут по свечному ряду
// (базой — закрытие первого бара внутри окна). Недостаток данных — 0.
func grindDropOf(candles []moex.Candle, mins int) float64 {
	if mins <= 0 || len(candles) < 2 {
		return 0
	}
	end := candles[len(candles)-1].Begin
	cut := end.Add(-time.Duration(mins) * time.Minute)
	base := 0.0
	for _, c := range candles {
		if !c.Begin.Before(cut) && c.Close > 0 {
			base = c.Close
			break
		}
	}
	last := candles[len(candles)-1].Close
	if base <= 0 || last <= 0 {
		return 0
	}
	return last/base - 1
}

// liquidityMetrics — оборот в деньгах по свечному ряду: (1) медианный оборот
// бара за минуту (₽/мин) по последним 12 барам — абсолютная метрика ликвидности
// (RVOL относителен и на пустой ленте даёт фантомы «+22×» от базы 1-10 акций);
// (2) суммарный оборот последнего календарного дня ряда, ₽. Длительность бара —
// минимальный положительный шаг Begin (гэпы сессии/неликвида больше шага и
// не искажают нормировку на минуту).
func liquidityMetrics(candles []moex.Candle) (pm, day float64) {
	n := len(candles)
	if n == 0 || moex.ShareVolumeIssue(candles) != "" {
		return 0, 0
	}
	for _, c := range candles {
		if c.Close <= 0 || math.IsNaN(c.Close) || math.IsInf(c.Close, 0) || math.IsInf(c.Close*float64(c.Volume), 0) {
			return 0, 0
		}
	}
	step := time.Duration(0)
	for i := 1; i < n; i++ {
		if d := candles[i].Begin.Sub(candles[i-1].Begin); d > 0 && (step == 0 || d < step) {
			step = d
		}
	}
	if step <= 0 {
		step = time.Minute
	}
	turns := make([]float64, 0, 12)
	for i := n - 12; i < n; i++ {
		if i < 0 {
			continue
		}
		turns = append(turns, candles[i].Close*float64(candles[i].Volume)/step.Minutes())
	}
	sort.Float64s(turns)
	if len(turns) > 0 {
		pm = turns[len(turns)/2]
		if len(turns)%2 == 0 {
			pm = turns[len(turns)/2-1]/2 + turns[len(turns)/2]/2
		}
	}
	moscow := time.FixedZone("MSK", 3*60*60)
	last := candles[n-1].Begin.In(moscow).Format("2006-01-02")
	for _, c := range candles {
		local := c.Begin.In(moscow)
		if local.Format("2006-01-02") == last && local.Hour() >= 6 { // declared program window, not exchange-calendar certification
			day += c.Close * float64(c.Volume)
			if math.IsInf(day, 0) {
				return 0, 0
			}
		}
	}
	return pm, day
}

// clampM ограничивает v диапазоном [lo, hi].
func clampM(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func avgFor(positions []Position, ticker string) float64 {
	for _, p := range positions {
		if p.Ticker == ticker {
			return p.AvgPrice
		}
	}
	return 0
}

// allocateBuys распределяет свободный капитал между бумагами с сигналом ПОКУПАТЬ.
// Вес бумаги равен её композитному баллу (сильный сигнал → больше денег), но не
// более maxBasketShare от депозита на одну бумагу — диверсификация.
// При inverseVol вес делится на (0.5 + волатильность%): риск-парити отдаёт больше
// низковолатильным бумагам при сопоставимой силе сигнала (Composer).
func allocateBuys(quotes []Quote, deposit, freeCapital float64, inverseVol bool, maxShare float64) []Quote {
	if maxShare <= 0 {
		maxShare = maxBasketShare
	}
	if maxShare > 1 {
		maxShare = 1
	}
	weight := func(q *Quote) float64 {
		var w float64
		if inverseVol && q.Volatility > 0 {
			// Используем ту же ограниченную функцию, что и risk-size движка,
			// иначе дашборд может раздувать бюджет тихих бумаг сильнее live.
			w = q.Score * inverseVolFactor(q.Volatility)
		} else {
			w = q.Score
		}
		// Самообучаемая модель корректирует размер: уверенный сетап → больше капитала
		// (максимум прибыли), сомнительный/рисковый → меньше (минимум убытков).
		// Фактор ~[0..2] от ModelFactor; если модель не выдала мнение (0), не меняем.
		if q.ModelFactor > 0 {
			w *= clampM(q.ModelFactor, 0.25, 1.5)
		}
		return w
	}
	type cand struct {
		idx int
		w   float64
	}
	var cands []cand
	for i := range quotes {
		q := &quotes[i]
		// Уже открытую позицию не усиливаем покупкой: движок открывает лонг только
		// с нулевой позиции, и дашборд не должен показывать бюджет добора.
		if q.Error != "" || q.Held != 0 || q.Signal != strategy.Buy || q.Score <= 0 {
			continue
		}
		cands = append(cands, cand{idx: i, w: weight(q)})
	}
	if len(cands) == 0 || freeCapital <= 0 {
		return quotes
	}
	sumW := 0.0
	for _, c := range cands {
		sumW += c.w
	}
	maxPer := deposit * maxShare
	for _, c := range cands {
		b := freeCapital * (c.w / sumW)
		if b > maxPer {
			b = maxPer
		}
		quotes[c.idx].BuyBudget = math.Round(b)
	}
	return quotes
}

// allocateShorts распределяет маржевый капитал между кандидатами на шорт (бумаги
// без позиции с сильной рекомендацией продажи, Score<0). Зеркало allocateBuys:
// вес равен модулю балла, а лимит на одну бумагу — maxBasketShare от депозита,
// умноженный на плечо (маржа = notional/плечо). Заполняет ShortBudget (руб.).
func allocateShorts(quotes []Quote, deposit, marginAvailable, leverage, maxShare float64, inverseVol bool) []Quote {
	if leverage <= 0 {
		leverage = 1
	}
	if maxShare <= 0 {
		maxShare = maxBasketShare
	}
	if maxShare > 1 {
		maxShare = 1
	}
	weight := func(q *Quote) float64 {
		w := -q.Score
		if inverseVol && q.Volatility > 0 {
			w = -q.Score * inverseVolFactor(q.Volatility)
		}
		return w
	}
	type cand struct {
		idx int
		w   float64
	}
	var cands []cand
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Signal != strategy.Sell || q.Held != 0 || q.Score >= 0 {
			continue
		}
		cands = append(cands, cand{idx: i, w: weight(q)})
	}
	if len(cands) == 0 || marginAvailable <= 0 {
		return quotes
	}
	sumW := 0.0
	for _, c := range cands {
		sumW += c.w
	}
	if sumW <= 0 {
		return quotes
	}
	// Кандидатам доступен свободный маржевый ресурс с учетом плеча. Индивидуальный
	// потолок — пользовательский лимит позиции, но сумма не превышает ресурс.
	notionalAvailable := marginAvailable * leverage
	maxPer := math.Min(deposit*maxShare, notionalAvailable)
	for _, c := range cands {
		b := maxPer * (c.w / sumW)
		quotes[c.idx].ShortBudget = math.Round(b)
	}
	return quotes
}

// roundPrice округляет цену с точностью, зависящей от её величины.
func roundPrice(v float64) float64 {
	switch {
	case v >= 10:
		return math.Round(v*100) / 100
	case v >= 1:
		return math.Round(v*1000) / 1000
	default:
		return math.Round(v*10000) / 10000
	}
}

// Stop levels are calculation thresholds, not exchange tick-size declarations.
// Rounding a long stop upwards could violate its minimum distance from entry.
func roundLongStop(v float64) float64 {
	scale := 10000.0
	if v >= 10 {
		scale = 100
	} else if v >= 1 {
		scale = 1000
	}
	return math.Floor(v*scale) / scale
}
