// Корзинный бэктест по правилам реального движка (тип Engine): прогоняет стратегию
// по нескольким бумагам одновременно, повторяя логику автоторговли — риск-размер
// позиции, cooldown, маркетибельные лимитные заявки с издержками, скользящий стоп,
// внутридневной выход к закрытию дня. Существующий backtest.Run прогоняет ОДНУ бумагу
// всем капиталом и не отражает корзину/риск/внутридневной выход — этот файл закрывает
// пробел, чтобы было чем честно настраивать робота на прибыль.
package backtest

import (
	"hash/fnv"
	"math"
	"sort"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/regime"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// BasketStock — одна бумага корзины с историей свечей.
type BasketStock struct {
	Ticker     string
	Lot        int
	Candles    []moex.Candle
	WarmupBars int // баров прогрева в начале среза без новых входов; 0 — выкл
	// AI — сигнал нейросети (ИИ-модуль) на каждом баре, выравнен по Candles
	// (реплей обученной в реальном времени модели, internal/aistrat.ReplayDaySignals).
	// >0 — сила лонга, <0 — сила шорта, 0 — нет сигнала. nil — нейросеть не участвует.
	AI []float64
}

// BasketParams — параметры корзинного прогона (зеркало настроек движка).
type BasketParams struct {
	Initial    float64             // стартовый капитал
	Cost       execution.CostModel // комиссии/спред/скольжение
	Risk       risk.Config         // риск-размер позиции (PerTradeRisk, MaxPosShare, MaxShortShare)
	Trailing   bool                // скользящий стоп вверх за ценой
	MinStopPct float64             // нижняя граница стопа (против ложных стопов)
	// MaxHoldBars — горизонт удержания позиции в БАРАХ (фаза 8.4, свинг 1440):
	// позиция, дожившая до него без стопа/цели, закрывается по закрытию бара.
	// 0 — прежнее поведение (без горизонт-выхода). На дневном ТФ 1 бар = 1 торговый
	// день, поэтому в свинг-профиле 20 — «до 20 торговых дней» из ТЗ.
	MaxHoldBars int
	// IntraBarStopTake — внутрибаровая семантика стоп/цели (фаза 8.4, РЕФЕРЕНСНЫЙ
	// режим свинг-профиля 1440м): зеркало симулятора 8.3 — срабатывание по КАСАНИЮ
	// OHLC (лонг: low ≤ стоп / high ≥ цель; шорт зеркально), исполнение по цене
	// уровня, при гэпе мимо — по цене открытия бара, стоп приоритетнее цели в
	// одном баре. false — прежнее поведение корзины (проверка по ЗАКРЫТИЮ бара).
	// Ветки manage-winners/scale-out/трейлинг в этом режиме не участвуют
	// (свинг-профиль их отключает) — он покрывает фиксированные стоп+цель 8.3.
	IntraBarStopTake bool
	// ATR-нормализация выходов (06.10.2026, ТЗ «optimizer layered» п.2): стоп =
	// ATRStopK·ATR(14), цель = ATRTakeK·ATR(14), трейлинг = ATRTrailK·ATR(14);
	// 0 — прежнее поведение (стоп 2×ATR/2×волы, цель 2× стопа, трейл 2× волы).
	// Пол MinStopPct сохраняется во всех случаях.
	ATRStopK  float64
	ATRTakeK  float64
	ATRTrailK float64
	// Проактивный контур (ТЗ Часть B, шаг 4): план сессии + ветки уровней на
	// статических правилах. nil/выключен — прежнее поведение (прогон A в A/B).
	Proactive *proactive.Cfg
	// Гейт режима рынка по бенчмарку (ТЗ п.6): 0 — выкл; 1 — лонги только при
	// восходящем тренде индекса корзины; 2 — лонги запрещены во флэте/волатильном
	// (только выраженный тренд). Индекс = среднее (цена/SMA20) по бумагам корзины.
	MarketRegimeGate int
	// Управление прибылью — зеркало live-движка: каскадный тейк и ведение
	// победителя по пику/дну. Если ManageWinners выключен, первый тейк при
	// ScaleOut фиксирует часть, а без ScaleOut закрывается вся позиция.
	TakeProfit    bool
	ManageWinners bool
	ManageWinPct  float64 // откат от пика/дна; 0 → 2× волатильности
	// GrindPct/GrindMins — «медленное сползание» в контроле прибыли (зеркало
	// движка --grind-pct/--grind-mins): падение ≥ GrindPct за GrindMins минут
	// под контролем прибыли фиксирует остаток, даже если откат от пика в допуске.
	GrindPct      float64
	GrindMins     int
	ScaleOut      bool
	ScaleFirst    float64
	Intraday      bool     // внутридневной выход к закрытию дня
	HoldOvernight []string // тикеры, разрешённые держать через ночь
	BuyBias       float64  // запас выше рынка для покупки (маркетибельная лимитка)
	SellBias      float64  // запас ниже рынка для продажи
	Cooldown      int      // мин. баров между покупками одной бумаги
	// TrendBars — трендовый фильтр на НОВЫЕ входы: если > 0, новая длинная позиция
	// открывается только при цене выше SMA(TrendBars) (не «ловить падающие ножи»).
	// 0 — фильтр выключен (текущее поведение).
	TrendBars int
	// Regime — учитывать режим рынка (internal/regime) при размере позиции, как это
	// делает движок (engine.go: SizeFactor уменьшает размер в «волатильном» режиме).
	// false — выключено (текущее поведение корзинного прогона).
	Regime bool
	// Short — разрешена ли маржинальная торговля/шорты: по сильной рекомендации
	// продажи (Score<0) без позиции открывается короткая позиция (qty<0), покрывается
	// покупкой и закрывается к закрытию дня. P/L шорта — при падении цены.
	Short bool
	// Leverage — плечо при открытии шорта (маржа = notional/Leverage). 0 → 1.
	Leverage float64

	// Фильтры реального движка, перенесённые в корзинный прогон, чтобы честно
	// настраивать на прибыль (все по умолчанию выключены). Кворум/вето композита
	// сюда не выносятся — они приходят вместе со стратегией ind (NewComposite).
	RVOLMin  float64 // RVOL-подтверждение входов: относительный объём (сумма последних 5 баров к предыдущим 5) >= порога; 0 — выкл
	MinScore float64 // мин. балл композита для НОВЫХ входов (лонга и шорта по модулю); 0 — выкл
	// Фильтры качества входа из движка. Значения в долях цены/движения.
	AvoidSideways bool    // запрещать новые входы в режиме «боковик»
	RangeGuard    bool    // мягкий режим-фильтр в боковике: резать размер и повышать порог
	RangeFactor   float64 // множитель размера входа в боковике
	RangeMinScore float64 // повышенный |score| входа в боковике
	// LastEntryMinute — дедлайн новых входов (минуты от 0:00 МСК, 930 = 15:30); после него
	// входы не открываются (живое правило --last-entry). 0 — выключено.
	LastEntryMinute int
	// NoEntryFirstMin — утренний гейт (зеркало live --no-entry-first): не входить первые
	// N минут основной сессии МСК (10:00+N) — входы на открытии систематически убыточны.
	// 0 — выключено.
	NoEntryFirstMin int
	// MinEntryPrice — минимальная цена бумаги (₽) для НОВЫХ входов (зеркало --min-price):
	// у копеечных акций спред/комиссия в процентах цены огромны. 0 — выключено.
	MinEntryPrice float64
	// MinTurnover — пол абсолютной ликвидности ленты (зеркало --min-turnover): медианный
	// оборот бара ₽/мин ниже порога — вход запрещён. RVOL относителен: «+22×» от базы
	// 1-10 акций — фантом объёма на пустой ленте (NKNC 02.10). 0 — выключено.
	MinTurnover float64
	// MaxOrderShare — кап доли дневного оборота бумаги, которую может занять ордер
	// (зеркало live --max-order-share): ордер крупнее доли двигает цену сам. 0 — выкл.
	MaxOrderShare float64
	// PanicStopPct — «панический стоп» (зеркало live --panic-stop, доля цены): как только
	// нереализованный убыток позиции превысил порог — немедленный выход по рынку, не
	// дожидаясь широкого волатильного стопа. Кэпит хвосты убытков. 0 — выключено.
	PanicStopPct float64
	// StopVetoComp / StopVetoDepth — «совет при стопе» (зеркало live
	// --stop-veto-comp): разовая отсрочка стопа при сильно бычьем композите
	// (Score ≥ порога; шорт — зеркально) и мелком выходе за стоп
	// (≤ StopVetoDepth ширины стопа от средней). Один раз на позицию,
	// следующий триггер безусловно. Панический стоп не откладывается. 0 — выкл.
	StopVetoComp  float64
	StopVetoDepth float64
	// RegimeSizeScale — режимозависимый размер в «смене режима» (фаза 4):
	// режим бумаги на баре входа отличается от режима 30 баров назад → размер
	// ×масштаб (0 — выкл; крупнейшая статья убытков атрибуции — «смена режима»).
	RegimeSizeScale float64
	MaxVol          float64 // кап реализованной волатильности новых входов; 0 — выкл
	KnifePct        float64 // запрет входа на свежем резком падении/росте
	PeakPct         float64 // запрет лонга на свежем резком росте; 0 — выкл
	// Полоса выхода по разворотному сигналу, как в live-движке: разворот не режет
	// позицию в шумовой зоне около входа. Убыток сверх EarlyExitLoss закрываем раньше
	// полного стопа. 0 — соответствующий порог выключен.
	MinExitProfit   float64
	EarlyExitLoss   float64
	LossCooldown    int     // баров паузы после убыточного закрытия тикера; 0 — выкл
	MinPositionRub  float64 // минимальная стоимость позиции в рублях; 0 — выкл
	ContradictThr   float64 // конфликт-вето: блок входа при противоположном сработавшем сигнале набора
	CompositeGate   float64 // «композит-гейт»: блок лонга при композите ≤ −порога и шорта при ≥ +порога («вход против технофона»); 0 — выкл
	BounceRelaxGate float64 // условное смягчение композит-гейта для ОТСКОКОВ (зеркало движка): новый лонг по «отскок-уровень»/«ложный-пробой» при RVOL ≥ 1.2 и RSI(2) < 15 допускается при композите до −порога (вместо −CompositeGate); 0 — выкл. HTF-условие в корзине недоступно (нет дневного ТФ) — при HTFBars=0 в движке HTFOK=true, зеркало корректно
	RvolCompGate    bool    // «объёмный всплеск против слабого композита»: блок лонга при RVOL ≥ RvolCompRvol и композите ≤ RvolCompComp (шорт зеркально)
	RvolCompRvol    float64 // порог RVOL для RvolCompGate (0 — гейт не активен)
	RvolCompComp    float64 // порог композита для RvolCompGate (лонг), зеркальный для шорта
	MomentumGate    bool    // «моментум-гейт»: лонги только при бычьей структуре моментума (цена > SMA(30), SMA(30) растёт, EMA(10) > EMA(30))
	BreadthMin      float64 // рыночная широта: доля бумаг корзины выше SMA(20); лонги только при широте ≥ порога (risk-off гасим входы); 0 — выкл
	VWAPFilter      bool    // VWAP-фильтр направления (зеркало движка): лонг только при цене ≥ сессионного VWAP, шорт — при цене ≤ VWAP; 0 — выкл
	// Signals — предвычисленные сигналы набора (PrecomputeSignals, кэш грида):
	// если заданы, RunBasket НЕ пересчитывает стратегии (главный расход CPU),
	// а читает готовые сигналы по индексу бара. nil — обычная оценка.
	Signals *SignalCache
	// EvalWindow — ограничение окна оценки стратегий/индикаторов (последние N баров).
	// Стратегиям набора достаточно ~120-200 баров истории; без ограничения оценка
	// идёт по ВСЕЙ накопленной истории каждого бара (O(n²) на прогон) — грид из
	// сотен комбинаций становится неосуществим. 0 — без ограничения (прежнее
	// поведение CLI-прогонов). Сигналы при N ≥ 400 практически идентичны.
	EvalWindow int
	// Внутридневной режим (зеркало live-настроек intraday; 0 — дефолт):
	// минуты до закрытия сессии для отсечки входов / фиксации прибыли / жёсткого выхода.
	IntradayEntryCutoffMin int
	IntradayProfitExitMin  int
	IntradayExitMin        int
	// Адаптивная обратная связь (зеркало live-блока адаптации, 05.10.2026):
	// AdvStreak/AdvScale — анти-мартингейл (после N убытков подряд размер ×Scale);
	// AdvBlockWR/AdvMinTrades — блокировка устойчиво убыточного тикера (по его
	// симулированным сделкам); AdvTrialScore/AdvTrialSize — пробный вход сильным
	// сетапом при блокировке. 0/1 — выключено (как в live по умолчанию... streak 2).
	AdvStreak     int
	AdvScale      float64
	AdvBlockWR    float64
	AdvMinTrades  int
	AdvTrialScore float64
	AdvTrialSize  float64
	// Нейросеть (ИИ-модуль) в симуляции (зеркало live-фильтров ИИ-входов):
	// AIScoreMin — мин. уверенность модели для входа по её сигналу (0 — ИИ не торгует,
	// только технабор); AIMinComp — техкомпозит входа ИИ должен быть ≥ порога;
	// AIMinRvol — RVOL входа ИИ ≥ порога. Работают только для ИИ-кандидатов.
	AIScoreMin float64
	AIMinComp  float64
	AIMinRvol  float64
	// Зеркало ai-early (05.10.2026): сильный сигнал модели (≥ 0.9) байпасит
	// конфликт-вето и общий RVOL, но требует AIMinRvolEarly и не проходит при
	// «явном консенсусе против» (≥ AIHardConflictN противоположных сработавших
	// стратегий с |баллом| ≥ 0.5; 0 — выключено).
	AIMinRvolEarly  float64
	AIHardConflictN int
	// S2ScalePct — проактивное правило S2 «раздача на пике» (этап 3 ТЗ 13.10.2026,
	// зеркало live-правила): пик ≥ +1%, откат от пика ≥ 0.3%, RVOL ≥ 1.5 против
	// позиции, импульс 10 баров против → частичная фиксация доли. 0 — выкл (дефолт).
	S2ScalePct float64
	// ExitSignalStrong — ранний выход по сильному единичному сигналу против позиции
	// (зеркало live --exit-signal-strong): сработавшая стратегия с баллом ≤ −порога
	// (лонг) при прибыли ≥ MinExitProfit закрывает позицию до агрегата/сползания.
	// 0 — выкл.
	ExitSignalStrong float64
	// ExitSignalProfit — минимальная нереализованная прибыль для такого выхода
	// (зеркало live --exit-signal-profit); 0 — брать MinExitProfit.
	ExitSignalProfit float64
	// AIEarlyRelaxSize — противофоновые входы по ИИ (06.10.2026, OZON 10:25):
	// 0 — выкл; >0 — сильный сигнал ИИ проходит сквозь композит-гейт/конфликт/
	// консенсус/weak/RVOL с размером ×флага, один на тикер в день.
	AIEarlyRelaxSize float64
	MaxPositions     int     // лимит одновременных длинных позиций (топ-N); 0 — без ограничения
	MaxShorts        int     // лимит одновременных шортов; 0 — без ограничения
	Rebalance        bool    // ребаланс-тримм перевесов к целевому весу (частичный выход)
	TrimThresh       float64 // множитель целевого веса позиции, после которого триммим (по умолч. 1.5)
	InverseVol       bool    // риск-парити: размер позиции обратно пропорционален волатильности (Composer)
}

// maxBasketShare — верхний предел доли депозита на одну позицию (для ребаланс-тримма).
const maxBasketShare = 0.05

// CachedBar — предвычисленный сигнал набора стратегий на одном баре тикера.
// Кэш грида самонастройки: сигналы набора НЕ зависят от перебираемых порогов,
// поэтому оцениваются ОДИН раз (PrecomputeSignals), а каждая комбинация гоняет
// только механику исполнения по готовым сигналам — ускорение на порядки
// (иначе 15 стратегий × вся история пересчитывались в каждой комбинации заново).
type CachedBar struct {
	Sig         uint8   // агрегат: 0 hold, 1 buy, 2 sell
	Score       float32 // агрегатный балл
	MinOppSell  float32 // мин. балл СРАБОТАВШИХ продаж (конфликт-вето лонга: ≤ −порога блокирует)
	MaxOppBuy   float32 // макс. балл сработавших покупок (конфликт-вето шорта: ≥ +порога блокирует)
	NStrongSell uint8   // сработавших продаж с баллом ≤ −0.5 («явный консенсус против»)
	NStrongBuy  uint8   // сработавших покупок с баллом ≥ +0.5
	Bounce      bool    // сработали «отскок-уровень»/«ложный-пробой» (смягчение композит-гейта)
}

// SignalCache — сигналы всех бумаг, выровнены по их Candles (индекс бара = индекс свечи).
type SignalCache struct {
	ByTk map[string][]CachedBar
}

// PrecomputeSignals — прогон набора по всем барам всех бумаг ОДИН раз.
// Точная копия того, что RunBasket делает в evalSet для набора (включая окно
// EvalWindow и включение стратегии «пробой-ретест» только в первые 30 минут
// сессии). Для не-набора возвращает nil (RunBasket оценит сам).
func PrecomputeSignals(ind interface{}, stocks []BasketStock, p BasketParams) *SignalCache {
	set, ok := ind.(*strategy.Set)
	if !ok {
		return nil
	}
	cache := &SignalCache{ByTk: map[string][]CachedBar{}}
	for _, s := range stocks {
		arr := make([]CachedBar, len(s.Candles))
		all := make([]strategy.Candle, len(s.Candles))
		for i, c := range s.Candles {
			all[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
		}
		for i := range s.Candles {
			win := all[:i+1]
			if p.EvalWindow > 0 && len(win) > p.EvalWindow {
				win = win[len(win)-p.EvalWindow:]
			}
			set.SetBreakoutWindow(breakoutOpenWindow(s.Candles[i].Begin))
			rs := set.EvaluateAll(win)
			sig, score, _ := set.AggregateFrom(rs)
			cb := CachedBar{Score: float32(score)}
			switch sig {
			case strategy.Buy:
				cb.Sig = 1
			case strategy.Sell:
				cb.Sig = 2
			}
			for _, r := range rs {
				if !r.Fired {
					continue
				}
				if r.Signal == strategy.Sell && r.Score < float64(cb.MinOppSell) {
					cb.MinOppSell = float32(r.Score)
				}
				if r.Signal == strategy.Buy && r.Score > float64(cb.MaxOppBuy) {
					cb.MaxOppBuy = float32(r.Score)
				}
				if r.Signal == strategy.Sell && r.Score <= -0.5 {
					cb.NStrongSell++
				}
				if r.Signal == strategy.Buy && r.Score >= 0.5 {
					cb.NStrongBuy++
				}
				if r.Name == "отскок-уровень" || r.Name == "ложный-пробой" {
					cb.Bounce = true
				}
			}
			arr[i] = cb
		}
		cache.ByTk[s.Ticker] = arr
	}
	return cache
}

// BasketResult — итог корзинного прогона.
type BasketResult struct {
	Full   Report
	Trades []Trade
	Dates  int // сколько шагов/дней просимуллировано
	// Proactive — статистика проактивного контура (nil — контур не работал).
	Proactive *proactive.Stats
}

// debugBasketPlans — отладочный хук: карты планов (тикер|дата → режим) после прогона.
var debugBasketPlans func(map[string]string)

// bpos — состояние одной бумаги внутри корзинной симуляции.
type bpos struct {
	ticker   string            // тикер (для атрибуции сделок в отчёте)
	prices   []float64         // накопленный ряд цен закрытия (для волатильности)
	candles  []strategy.Candle // накопленные свечи для свечной стратегии
	last     float64           // последняя известная цена
	dayTurn  float64           // оборот сегодня, ₽ (для капа доли ордера)
	stepMins float64           // длительность бара, мин (по фактическому шагу)
	lastT    time.Time         // время предыдущего бара (для шага)
	lastDay  time.Time         // календарный день предыдущего бара (сброс dayTurn)
	qty      int
	avg      float64
	stop     float64 // текущий (возможно скользящий) стоп
	take     float64 // целевая цена (для шорта — цена покрытия)
	scaled   bool    // уже выполнен первый каскадный тейк
	s2Scaled bool    // проактивное правило S2 уже сработало для этой жизни позиции
	s2Peak   float64 // пик цены с момента входа для правила S2 (лонг — максимум, шорт — минимум)
	winPeak  float64 // пик лонга/дно шорта при управлении прибылью
	opened   int     // полный размер позиции при входе (для корректного ReturnPct)
	realized float64 // накопленный P/L частичных выходов
	comm     float64 // комиссии по частичным выходам (для аналитики)
	lastBuy  int     // индекс шага последней покупки (для cooldown), -1 = нет
	lastLoss int     // индекс шага последнего убыточного закрытия (для after-loss cooldown), -1 = нет
	openBar  int     // глобальный индекс бара входа (для атрибуции), -1 = нет
	openT    int     // ПЕР-ТИКЕРНЫЙ счётчик баров на входе (len(st.candles)),
	// для MaxHoldBars-горизонта фазы 8.4: глобальный индекс рядов всех бумаг
	// в одном дне даёт 20 тикеров, и «20 баров» были бы ОДНИМ календарным днём.
	// Здесь 20 пер-тикерных баров = 20 торговых дней тикера. 0 = позиции нет.
	stopVeto   bool    // «совет при стопе» уже использован (ратчет: один раз на позицию)
	entryScore float64 // балл входа (для пер-ячеечного контрфакта грида самонастройки)
	entryAI    bool    // вход по сигналу нейросети (ИИ-модуль)
	// Ветка проактивного контура (ТЗ B2): позиция, открытая через ветку,
	// управляется её ExitPlan (стоп/тейк из ветки + флет-выход/всплеск объёма).
	branchID   string
	branch     *proactive.Branch
	planMul    float64 // итоговый множитель размера контура на входе (1 — полный)
	brPeak     float64 // пик цены с входа (для трейла ветки)
	brAtrFrac  float64 // ATR/цена на входе (для расстояний ветки)
	brEntryBar int     // индекс бара входа (для флет-выхода)
	brLong     bool
	// Статистика закрытых сделок тикера — зеркало блока адаптации live-движка:
	// блокировка устойчиво убыточной бумаги по её симулированным сделкам.
	nTr    int     // закрытых сделок
	winsTr int     // прибыльных
	pnlAll float64 // суммарный реализованный P/L
}

// regimeTail — regime.Detect по последним ~400 барам (Detect строит реализованную
// волу по всей истории — O(n·win) и сортировку перцентилей; на каждом баре грида
// это давало миллиарды операций. 400 баров достаточно для SMA10/30 и вол-окна 20).
func regimeTail(prices []float64) regime.Result {
	if len(prices) > 400 {
		prices = prices[len(prices)-400:]
	}
	return regime.Detect(prices)
}

// RunBasket прогоняет стратегию ind по «корзине» stocks и возвращает метрики,
// повторяющие поведение движка: общий капитал, отдельные позиции на бумагу,
// риск-размер, trailing-стоп, cooldown и внутридневной выход к закрытию дня.
func RunBasket(ind interface{}, stocks []BasketStock, p BasketParams) *BasketResult {
	if p.Initial <= 0 {
		p.Initial = 100_000
	}
	hold := map[string]bool{}
	for _, h := range p.HoldOvernight {
		hold[h] = true
	}
	aiByTk := map[string][]float64{}
	for _, st := range stocks {
		if len(st.AI) > 0 {
			aiByTk[st.Ticker] = st.AI
		}
	}
	if p.MinStopPct <= 0 {
		p.MinStopPct = 0.008
	}
	// Порог round-trip издержек, как в живом eodExit: в зоне прибыли закрываем
	// только те позиции, чей gross-профит покрывает вход и выход.
	hurdle := 1 + 2*(p.Cost.CommissionPct+p.Cost.SpreadPct+p.Cost.SlippagePct)
	if hurdle < 1.001 {
		hurdle = 1.001
	}
	// Плечо шорта должно быть одним источником истины для размера и маржи, иначе
	// расчет размера допускает объем, который потом не проходит по обеспечению.
	if p.Leverage > 0 && p.Leverage < 1 {
		p.Leverage = 1
	}
	if p.Leverage > 0 {
		p.Risk.ShortLeverage = p.Leverage
	} else {
		if p.Risk.ShortLeverage > 0 && p.Risk.ShortLeverage < 1 {
			p.Risk.ShortLeverage = 1
		}
		p.Leverage = p.Risk.ShortLeverage
	}
	// Общая шкала времени из всех свечей всех бумаг.
	type bar struct {
		t      time.Time
		k      string
		p      float64 // цена закрытия
		open   float64 // цена открытия (для внутрибаровых стоп/цели фазы 8.4)
		high   float64
		low    float64
		volume float64
	}
	var bars []bar
	for _, s := range stocks {
		for _, c := range s.Candles {
			bars = append(bars, bar{c.Begin, s.Ticker, c.Close, c.Open, c.High, c.Low, float64(c.Volume)})
		}
	}
	if len(bars) == 0 {
		return &BasketResult{Full: Report{Label: "basket", Capital: p.Initial}}
	}
	sort.Slice(bars, func(i, j int) bool {
		if !bars[i].t.Equal(bars[j].t) {
			return bars[i].t.Before(bars[j].t)
		}
		return bars[i].k < bars[j].k
	})

	msk := time.FixedZone("MSK", 3*60*60)
	dayOf := func(t time.Time) string { return t.In(msk).Format("2006-01-02") }

	stOf := map[string]*bpos{}
	lotOf := map[string]int{}
	warmOf := map[string]int{}
	contrarianDay := map[string]string{} // дата последнего противофонового входа по тикеру
	// Гейт режима рынка по бенчмарку (ТЗ п.6): индекс корзины = среднее
	// (цена/SMA20) по всем бумагам на каждый штамп времени; режим — regime.Detect
	// по хвосту индекса. up=1 / flat=2 / down=3 (направление — знак TrendSlope).
	mktRegime := map[int64]uint8{}
	if p.MarketRegimeGate > 0 {
		sum, cnt := map[int64]float64{}, map[int64]int{}
		for _, s := range stocks {
			pr := make([]float64, len(s.Candles))
			for i, c := range s.Candles {
				pr[i] = c.Close
			}
			for i, c := range s.Candles {
				if i < 19 || c.Close <= 0 {
					continue
				}
				if m := strategy.SMA(pr[:i+1], 20); m > 0 {
					sum[c.Begin.Unix()] += c.Close / m
					cnt[c.Begin.Unix()]++
				}
			}
		}
		keys := make([]int64, 0, len(sum))
		for k := range sum {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		idx := make([]float64, 0, len(keys))
		for _, k := range keys {
			idx = append(idx, sum[k]/float64(cnt[k]))
		}
		for i, k := range keys {
			lo := i - 399
			if lo < 0 {
				lo = 0
			}
			rg := regime.Detect(idx[lo : i+1])
			switch {
			case rg.Mode == regime.Trend && rg.TrendSlope > 0:
				mktRegime[k] = 1
			case rg.Mode == regime.Trend && rg.TrendSlope < 0:
				mktRegime[k] = 3
			default:
				mktRegime[k] = 2
			}
		}
	}
	// Запоминаем последний бар каждого тикера в каждом дне. Во внутридневном режиме
	// на этом баре новые входы не открываем: его закрытие в бэктесте известно после
	// конца окна для исполнения, а live-сигнал на таком баре не успевает пройти EOD.
	lastBarOfTickerDay := map[string]time.Time{}
	for _, b := range bars {
		lastBarOfTickerDay[b.k+"|"+dayOf(b.t)] = b.t
	}
	for _, s := range stocks {
		l := s.Lot
		if l < 1 {
			l = 1
		}
		lotOf[s.Ticker] = l
		if s.WarmupBars > warmOf[s.Ticker] {
			warmOf[s.Ticker] = s.WarmupBars
		}
	}
	rk := risk.New(p.Risk)
	// Корзинный бэктест повторяет live-гейт: во внутридневном режиме не открываем
	// новые позиции в 30-минутной зоне перед закрытием, чтобы не платить спред за
	// вход, который сразу закроет EOD.
	idayCfg := intraday.DefaultConfig()
	idayCfg.Enabled = p.Intraday
	idayCfg.HoldOvernight = p.HoldOvernight
	// Внутридневные пороги перебираются гридом (0 — дефолт).
	if p.IntradayEntryCutoffMin > 0 {
		idayCfg.EntryCutoff = time.Duration(p.IntradayEntryCutoffMin) * time.Minute
	}
	if p.IntradayProfitExitMin > 0 {
		idayCfg.ProfitExitBefore = time.Duration(p.IntradayProfitExitMin) * time.Minute
	}
	if p.IntradayExitMin > 0 {
		idayCfg.ExitBefore = time.Duration(p.IntradayExitMin) * time.Minute
	}
	iday := intraday.New(idayCfg)

	// Проактивный контур (ТЗ Часть B, шаг 4): дневной контролёр, планы сессий
	// по предыдущему дню, ветки уровней. filter_by_plan вызывается на каждом
	// кандидате входа; открытая через ветку позиция управляется ExitPlan.
	var pl *proactive.Controller
	dayAggs := map[string]map[string]proactive.DayAgg{}
	mcOn := false
	if p.Proactive != nil && p.Proactive.Enabled {
		pl = proactive.New(*p.Proactive)
		mcOn = p.Proactive.MCSim > 0
		for _, s := range stocks {
			dayAggs[s.Ticker] = proactive.DayAggs(s.Candles)
		}
		pl.SetBudget(p.Risk.MaxDailyLoss, p.Initial)
		_ = pl.LoadRegistry()
		// Приоритеты бумаг (B1): суммарный оборот × стабильность по всем дням.
		prio := map[string]float64{}
		for _, s := range stocks {
			pv := 0.0
			for _, agg := range dayAggs[s.Ticker] {
				pv += proactive.PriorityOf(agg, agg.VWAP*agg.MedianVol*78)
			}
			prio[s.Ticker] = pv
		}
		pl.SetPriorities(prio)
	}
	// Контрфактический трекинг отклонённых кандидатов (ТЗ Часть C): виртуальная
	// сделка по стандартному выходу стратегии до естественного выхода.
	type vpos struct {
		entry float64
		long  bool
		stop  float64
		take  float64
	}
	vmap := map[string]*vpos{}
	// Счётчик серии убытков подряд (анти-мартингейл адаптации).
	lossStreak := 0
	cash := p.Initial
	var trades []Trade
	profit, loss := 0.0, 0.0

	var eqSeries []float64
	peak, maxDD := p.Initial, 0.0
	curDay := ""
	dayStartEquity := p.Initial
	lastDayStart := 0.0
	dayHalted := false

	setOf, _ := ind.(*strategy.Set)
	// conflicted — зеркальная реализация конфликт-вето движка: если противоположную
	// сторону подала другая сработавшая стратегия достаточно сильно, вход пропускаем.
	conflicted := func(st *bpos, sig strategy.Signal) bool {
		if p.ContradictThr <= 0 || setOf == nil {
			return false
		}
		// Кэш грида: крайние баллы сработавших противоположных стратегий уже
		// посчитаны (MinOppSell/MaxOppBuy) — без повторного EvaluateAll.
		if p.Signals != nil {
			if arr, ok := p.Signals.ByTk[st.ticker]; ok && len(st.candles) > 0 && len(st.candles) <= len(arr) {
				cb := arr[len(st.candles)-1]
				if sig == strategy.Buy {
					return float64(cb.MinOppSell) <= -p.ContradictThr
				}
				return float64(cb.MaxOppBuy) >= p.ContradictThr
			}
		}
		for _, r := range setOf.EvaluateAll(st.candles) {
			if !r.Fired {
				continue
			}
			if sig == strategy.Buy && r.Signal == strategy.Sell && -r.Score >= p.ContradictThr {
				return true
			}
			if sig == strategy.Sell && r.Signal == strategy.Buy && r.Score >= p.ContradictThr {
				return true
			}
		}
		return false
	}

	// stopDistOf — расстояние трейлинг-стопа от цены: ATRTrailK·ATR(14) при
	// включённой ATR-нормализации, иначе 2× волатильности; пол MinStopPct.
	stopDistOf := func(st *bpos) float64 {
		d := 0.0
		if p.ATRTrailK > 0 {
			if atr := strategy.ATR(st.candles, 14); !math.IsNaN(atr) && st.last > 0 {
				d = p.ATRTrailK * atr / st.last
			}
		}
		if d <= 0 {
			d = 2 * strategy.RecentVol(st.prices)
		}
		if d < p.MinStopPct {
			d = p.MinStopPct
		}
		return d
	}
	// entryStopDistOf — как live baseQuote: первоначальный стоп от ATR(14)
	// с множителем ATRStopK (0 — прежние 2), с fallback на 2×RecentVol.
	entryStopDistOf := func(st *bpos) float64 {
		d := 0.0
		k := p.ATRStopK
		if k <= 0 {
			k = 2
		}
		if atr := strategy.ATR(st.candles, 14); !math.IsNaN(atr) && st.last > 0 {
			d = k * atr / st.last
		}
		if d <= 0 {
			d = 2 * strategy.RecentVol(st.prices)
		}
		if d < p.MinStopPct {
			d = p.MinStopPct
		}
		return d
	}
	// mcGate — B5 Монте-Карло при входе (после filter_by_plan, до исполнения):
	// bootstrap приращений бумаги → P(стоп сработает раньше тейка). P выше
	// MCMaxPStop — кандидат отклоняется (ветка не торгуется), иначе размер
	// ×(1−P)/0.5 с полом 0.5 (MCScale). Seed фиксирован по (тикер, бар) —
	// один и тот же кандидат даёт одну и ту же оценку (воспроизводимость A/B).
	mcGate := func(st *bpos, br *proactive.Branch, atrFrac, stopDist float64, long bool, barIdx int) (bool, float64) {
		cfg := *p.Proactive
		if cfg.MCSim <= 0 {
			return false, 1
		}
		takeDist := 0.0
		if br != nil && atrFrac > 0 {
			takeDist = br.Exit.TakeATR * atrFrac
		} else if p.ATRTakeK > 0 && atrFrac > 0 {
			takeDist = p.ATRTakeK * atrFrac
		} else {
			takeDist = 2 * stopDist
		}
		prices := st.prices
		if len(prices) > 500 {
			prices = prices[len(prices)-500:]
		}
		incr := make([]float64, 0, len(prices))
		for i := 1; i < len(prices); i++ {
			if prices[i-1] > 0 {
				incr = append(incr, prices[i]/prices[i-1])
			}
		}
		h := fnv.New32a()
		h.Write([]byte(st.ticker))
		seed := uint64(h.Sum32())<<32 | uint64(barIdx)
		res := proactive.RunMC(incr, cfg.MCSim, 78, stopDist, takeDist, long, seed)
		if pl != nil {
			pl.NoteMC(res.PStop, res.PStop > cfg.MCMaxPStop)
		}
		if res.PStop > cfg.MCMaxPStop {
			return true, res.PStop
		}
		if !cfg.MCScale {
			return false, 1
		}
		scale := (1 - res.PStop) / 0.5
		if scale > 1 {
			scale = 1
		}
		if scale < 0.5 {
			scale = 0.5
		}
		return false, scale
	}
	// trail — скользящий стоп: для лонга движется только вверх за ценой, для шорта —
	// вниз (стоп шорта при росте цены). Позиция, открытая через ветку контура,
	// трейлится по плану ветки (TrailATR×ATR входа + безубыток после доли пути к тейку).
	trail := func(st *bpos, price float64) {
		if st.branchID != "" && pl != nil && st.branch != nil {
			cfg := *p.Proactive
			brA := st.brAtrFrac
			if st.qty > 0 {
				if price > st.brPeak {
					st.brPeak = price
				}
				if c := st.brPeak * (1 - cfg.TrailATR*brA); c > st.stop {
					st.stop = c
				}
				if cfg.BreakEvenFrac > 0 && price/st.avg-1 >= cfg.BreakEvenFrac*cfg.TakeATR*brA {
					if be := st.avg * (1 + p.MinStopPct); be > st.stop {
						st.stop = be
					}
				}
			} else if st.qty < 0 {
				if st.brPeak == 0 || price < st.brPeak {
					st.brPeak = price
				}
				if c := st.brPeak * (1 + cfg.TrailATR*brA); st.stop == 0 || c < st.stop {
					st.stop = c
				}
				if cfg.BreakEvenFrac > 0 && st.avg/price-1 >= cfg.BreakEvenFrac*cfg.TakeATR*brA {
					if be := st.avg * (1 - p.MinStopPct); st.stop == 0 || be < st.stop {
						st.stop = be
					}
				}
			}
			return
		}
		if c := price * (1 - stopDistOf(st)); st.qty > 0 && c > st.stop {
			st.stop = c
		} else if st.qty < 0 {
			if c := price * (1 + stopDistOf(st)); st.stop == 0 || c < st.stop {
				st.stop = c
			}
		}
	}
	// close — закрытие позиции по цене fill; фиксирует сделку и прибыль. Позиция
	// знаковая: qty>0 — лонг (продажа), qty<0 — шорт (покрытие, прибыль при падении).
	closePos := func(st *bpos, fill float64, barIdx int) {
		if st.qty == 0 {
			return
		}
		s := float64(st.qty)
		if s < 0 {
			s = -s // размер шорта — положительный
		}
		notional := st.avg * s
		var realized, ret float64
		var isShort bool
		if st.qty > 0 {
			buyComm := notional * p.Cost.CommissionPct
			sellComm := fill * s * p.Cost.CommissionPct
			realized = (fill-st.avg)*s - buyComm - sellComm
			if notional > 0 {
				ret = realized / notional * 100
			}
			// Продажа получает выручку минус комиссию выхода; realized уже содержит
			// обе комиссии, поэтому в cash нельзя добавить полную выручку.
			cash += fill*s - sellComm
		} else {
			isShort = true
			// Шорт: на входе «продали» по avg, на выходе выкупаем по fill.
			inComm := notional * p.Cost.CommissionPct
			outComm := fill * s * p.Cost.CommissionPct
			realized = (st.avg-fill)*s - inComm - outComm
			lev := shortLeverageOf(p)
			if notional > 0 {
				ret = realized / (notional / lev) * 100 // доходность на маржу
			}
			// Возвращаем маржу и реализованный P/L. Комиссию входа добавляем обратно
			// только в денежный поток: она уже уменьшила cash на входе, а realized
			// нужен с ней для корректной метрики сделки. Иначе комиссия считается дважды.
			cash += notional/lev + realized + inComm
		}
		if realized >= 0 {
			profit += realized
		} else {
			loss += -realized
		}
		totalRealized := st.realized + realized
		fullNotional := st.avg * float64(st.opened)
		fullMargin := fullNotional / shortLeverageOf(p)
		if st.opened > 0 && fullNotional > 0 {
			if isShort {
				ret = totalRealized / fullMargin * 100
			} else {
				ret = totalRealized / fullNotional * 100
			}
		}
		trades = append(trades, Trade{
			EntryTime: st.lastBuy, ExitTime: barIdx, ReturnPct: ret, Short: isShort,
			Ticker: st.ticker, Margin: fullMargin,
			Score: st.entryScore, AIStrat: st.entryAI,
		})
		if realized < 0 {
			st.lastLoss = barIdx
		}
		// Проактивный контур: учёт закрытия (дневной P/L, статистика ветки и
		// класса размера, персистентный реестр веток) и сброс привязки к ветке.
		if pl != nil {
			pl.OnClose(st.ticker, st.lastDay.Format("2006-01-02"), realized, st.branch, st.planMul)
		}
		st.branchID, st.branch, st.planMul = "", nil, 1
		st.qty, st.avg, st.stop, st.take, st.scaled, st.winPeak, st.s2Scaled, st.s2Peak = 0, 0, 0, 0, false, 0, false, 0
		st.opened, st.realized, st.comm = 0, 0, 0
	}
	// equityTotal — свободный капитал + стоимость открытых позиций (для шорта —
	// нереализованный P/L: прибыль при падении цены).
	equityTotal := func() float64 {
		total := cash
		for _, st := range stOf {
			if st.qty > 0 {
				total += float64(st.qty) * st.last
			} else if st.qty < 0 {
				// Для шорта cash уже уменьшен на маржу: учитываем её в equity плюс
				// нереализованный P/L (прибыль при падении цены).
				total += float64(-st.qty) * st.avg / shortLeverageOf(p)
				total += (st.avg - st.last) * float64(-st.qty)
			}
		}
		return total
	}
	// buyFill/sellFill — полная цена исполнения: буфер маркетибельной лимитки
	// плюс спред и проскальзывание из модели издержек. Без этого корзинный бэктест
	// занижал реальные издержки, потому что учитывал только комиссию.
	buyFill := func(price float64) float64 {
		return p.Cost.FillPrice(price*(1+p.BuyBias), true)
	}
	sellFill := func(price float64) float64 {
		return p.Cost.FillPrice(price*(1-p.SellBias), false)
	}

	// eod — выход всех внутридневных позиций в конце дня (кроме HoldOvernight).
	// Прибыльные «сметаем», убыточные закрываем, чтобы не тащить через ночь.
	// Шорты закрываются так же (их прибыль — при падении).
	eod := func(barIdx int) {
		if !p.Intraday {
			return
		}
		for k, st := range stOf {
			if st.qty == 0 || hold[k] {
				continue
			}
			// EOD тоже исполняется по худшей стороне цены: лонг продаем ниже,
			// шорт покрываем выше. Иначе издержки принудительного выхода занижены.
			if st.qty > 0 {
				closePos(st, sellFill(st.last), barIdx)
			} else {
				closePos(st, buyFill(st.last), barIdx)
			}
		}
	}
	// counts — число одновременных длинных и коротких позиций.
	counts := func() (int, int) {
		lo, sh := 0, 0
		for _, st := range stOf {
			if st.qty > 0 {
				lo++
			} else if st.qty < 0 {
				sh++
			}
		}
		return lo, sh
	}
	// valueOf — текущая (грубая, по последней цене) стоимость позиции: |qty|·last.
	valueOf := func(st *bpos) float64 {
		if st.qty < 0 {
			return float64(-st.qty) * st.last
		}
		return float64(st.qty) * st.last
	}
	// rvolOf — относительный объём последних 5 баров к предыдущим 5 внутри дня/истории.
	// При недостатке данных возвращает 0 (вход блокируется RVOL-порогом, как в движке).
	rvolOf := func(st *bpos) float64 {
		n := len(st.candles)
		if n < 12 {
			return 0
		}
		recent, earlier := 0.0, 0.0
		for _, c := range st.candles[n-5:] {
			recent += c.Volume
		}
		for _, c := range st.candles[n-10 : n-5] {
			earlier += c.Volume
		}
		if earlier <= 0 {
			return 0
		}
		return recent / earlier
	}
	// rsi2Of — сырой RSI(2) на последнем баре ряда цен (Wilder), NaN при недостатке
	// данных. Глубокая перепроданность RSI(2) < 15 — «дно паники» — вместе с объёмом
	// подтверждает отскок для смягчения композит-гейта (BounceRelaxGate).
	rsi2Of := func(st *bpos) float64 {
		n := len(st.prices)
		if n < 3 {
			return math.NaN()
		}
		arr := strategy.RSIArr(st.prices, 2)
		return arr[n-1]
	}
	// aiOf — сила сигнала нейросети (ИИ-модуль) на текущем баре бумаги: массив AI
	// выравнен по Candles, а st.candles растёт бар-в-бар с той же серией. -1 — данных нет.
	aiOf := func(st *bpos) float64 {
		if len(st.candles) == 0 {
			return -1
		}
		idx := len(st.candles) - 1
		bs, ok := aiByTk[st.ticker]
		if !ok || idx < 0 || idx >= len(bs) {
			return -1
		}
		return bs[idx]
	}
	// cachedBar — предвычисленный сигнал на текущем баре (кэш грида).
	cachedBar := func(st *bpos) (CachedBar, bool) {
		if p.Signals == nil || len(st.candles) == 0 {
			return CachedBar{}, false
		}
		if arr, ok := p.Signals.ByTk[st.ticker]; ok && len(st.candles) <= len(arr) {
			return arr[len(st.candles)-1], true
		}
		return CachedBar{}, false
	}
	// evalSet — единая оценка набора: один проход сводит сигнал, балл и карту
	// сработавших стратегий (fired) без двойного счёта, как в живом движке
	// (baseQuote → set.EvaluateAllForTicker). Для не-набора — обычный Evaluate.
	// Окно оценки ограничено EvalWindow последними барами (0 — вся история).
	// Кэш грида (p.Signals): сигналы читаются готовыми — главный расход CPU
	// (пересчёт 15 стратегий на каждом баре в каждой комбинации) устранён.
	evalSet := func(st *bpos) (strategy.Signal, string, float64, map[string]bool) {
		cs := st.candles
		if p.Signals != nil {
			// Кэш грида: сигналы выровнены по барам бумаги — текущий индекс равен
			// длине накопленных свечей минус один (попадание на КАЖДОМ баре).
			if arr, ok := p.Signals.ByTk[st.ticker]; ok && len(cs) > 0 && len(cs) <= len(arr) {
				cb := arr[len(cs)-1]
				var sig strategy.Signal
				switch cb.Sig {
				case 1:
					sig = strategy.Buy
				case 2:
					sig = strategy.Sell
				}
				fired := map[string]bool{"отскок-уровень": cb.Bounce, "ложный-пробой": cb.Bounce}
				return sig, "", float64(cb.Score), fired
			}
		}
		if p.EvalWindow > 0 && len(cs) > p.EvalWindow {
			cs = cs[len(cs)-p.EvalWindow:]
		}
		if set, ok := ind.(*strategy.Set); ok {
			rs := set.EvaluateAll(cs)
			sig, score, reason := set.AggregateFrom(rs)
			return sig, reason, score, set.FiredMapFrom(rs)
		}
		sig, reason, score := strategy.Evaluate(ind, cs)
		return sig, reason, score, nil
	}
	// bounceRelax — жёсткое подтверждение отскока для смягчения композит-гейта
	// (зеркало движка bounceRelaxOK без HTF, недоступного в корзине): сработала
	// отскоковая стратегия И объём RVOL ≥ 1.2 И дно паники RSI(2) < 15.
	bounceRelax := func(fired map[string]bool, st *bpos) bool {
		if p.BounceRelaxGate <= 0 || p.BounceRelaxGate <= p.CompositeGate {
			return false
		}
		if fired != nil && !(fired["отскок-уровень"] || fired["ложный-пробой"]) {
			return false
		}
		if rvolOf(st) < 1.2 {
			return false
		}
		if r := rsi2Of(st); math.IsNaN(r) || r >= 15 {
			return false
		}
		return true
	}
	// trimPos режет позицию до targetQty (по знаку направления) частичным закрытием
	// избытка по худшей цене исполнения; реализованную прибыль/убыток не считаем
	// отдельной сделкой (чтобы не засорять win rate триммингом), но учитываем в P/L.
	trimPos := func(st *bpos, targetQty, fill float64, barIdx int) {
		// Если ребаланс ужимает позицию до нуля, это фактическое закрытие:
		// фиксируем сделку и сбрасываем состояние, как при обычном выходе.
		if targetQty <= 0 && st.qty != 0 {
			closePos(st, fill, barIdx)
			return
		}
		if st.qty > 0 && targetQty < float64(st.qty) && targetQty >= 0 {
			sell := float64(st.qty) - targetQty
			realized := (fill-st.avg)*sell - st.avg*sell*p.Cost.CommissionPct - fill*sell*p.Cost.CommissionPct
			st.realized += realized
			st.comm += st.avg*sell*p.Cost.CommissionPct + fill*sell*p.Cost.CommissionPct
			cash += fill*sell - fill*sell*p.Cost.CommissionPct
			if realized >= 0 {
				profit += realized
			} else {
				loss += -realized
			}
			st.qty = int(targetQty)
			return
		}
		if st.qty < 0 && targetQty < float64(-st.qty) && targetQty >= 0 {
			cover := float64(-st.qty) - targetQty
			realized := (st.avg-fill)*cover - st.avg*cover*p.Cost.CommissionPct - fill*cover*p.Cost.CommissionPct
			st.realized += realized
			st.comm += st.avg*cover*p.Cost.CommissionPct + fill*cover*p.Cost.CommissionPct
			// Частичное покрытие высвобождает маржу по закрытой части. Входная комиссия
			// этой части уже была списана, поэтому в денежный поток добавляем ее обратно.
			inComm := st.avg * cover * p.Cost.CommissionPct
			cash += st.avg*cover/shortLeverageOf(p) + realized + inComm
			if realized >= 0 {
				profit += realized
			} else {
				loss += -realized
			}
			st.qty = -int(targetQty)
		}
	}
	// trimPortfolio — ребаланс-тримм на границе дня/конца истории: каждая позиция,
	// чья доля депозита превышает maxBasketShare·TrimThresh, режется к целевому весу.
	trimPortfolio := func(barIdx int) {
		if !p.Rebalance || p.TrimThresh <= 0 {
			return
		}
		dep := equityTotal()
		if dep <= 0 {
			return
		}
		// Жесткие пользовательские лимиты позиции и шорта (--max-share и
		// --risk-max-short-share) попадают в Risk.MaxPosShare/MaxShortShare.
		// Для каждой стороны используем более строгий из двух порогов.
		longTargetShare := maxBasketShare
		if p.Risk.MaxPosShare > 0 && p.Risk.MaxPosShare < longTargetShare {
			longTargetShare = p.Risk.MaxPosShare
		}
		shortTargetShare := maxBasketShare
		if p.Risk.MaxShortShare > 0 && p.Risk.MaxShortShare < shortTargetShare {
			shortTargetShare = p.Risk.MaxShortShare
		}
		for k, st := range stOf {
			if st.qty == 0 || st.last <= 0 {
				continue
			}
			targetShare := longTargetShare
			if st.qty < 0 {
				targetShare = shortTargetShare
			}
			targetVal := dep * targetShare * p.TrimThresh
			if v := valueOf(st); v <= targetVal {
				continue
			}
			l := lotOf[k]
			if l < 1 {
				l = 1
			}
			over := int((valueOf(st)-targetVal)/st.last/float64(l)) * l
			if over <= 0 {
				continue
			}
			remaining := float64(st.qty)
			if st.qty < 0 {
				remaining = float64(-st.qty)
			}
			targetQty := remaining - float64(over)
			// Цена исполнения включает буфер лимитки, спред и проскальзывание.
			var fill float64
			if st.qty < 0 {
				fill = buyFill(st.last)
			} else {
				fill = sellFill(st.last)
			}
			trimPos(st, targetQty, fill, barIdx)
		}
	}

	// adaptiveBlocked — зеркало live-блокировки адаптацией: тикер с достаточным
	// числом сливов, отрицательным P/L и WR ниже порога не торгуется; сильный сетап
	// (|балл| ≥ AdvTrialScore) допускается ПРОБНЫМ входом урезанного размера.
	adaptiveBlocked := func(st *bpos, score float64) (blocked, trial bool) {
		if p.AdvBlockWR <= 0 {
			return false, false
		}
		losses := st.nTr - st.winsTr
		if losses < p.AdvMinTrades || st.pnlAll >= 0 || st.nTr == 0 {
			return false, false
		}
		if float64(st.winsTr)/float64(st.nTr) >= p.AdvBlockWR {
			return false, false
		}
		if p.AdvTrialScore > 0 && math.Abs(score) >= p.AdvTrialScore {
			return false, true
		}
		return true, false
	}
	// pendingEntry — кандидат на вход в текущем баре. Он создаётся только после всех
	// фильтров и расчёта размера, но исполняется после топ-N отбора. Это устраняет
	// зависимость от алфавитного порядка бумаг.
	type pendingEntry struct {
		ticker   string
		isShort  bool
		shares   int
		fill     float64
		stopDist float64
		atrFrac  float64 // ATR(14)/цена на баре сигнала (для ATRTakeK)
		score    float64
		barIdx   int
		aiScore  float64           // сила сигнала нейросети на входе (0 — технический вход)
		trial    bool              // пробный вход при блокировке адаптацией (размер урезан)
		branch   *proactive.Branch // ветка контура, разрешившая вход (nil — нет)
		planMul  float64           // итоговый множитель размера контура (1 — полный)
	}
	// takeDistOf — расстояние цели от цены входа: ATRTakeK·ATR(14) при включённой
	// ATR-нормализации, иначе 2× стопа (соглашение «цель/стоп ≥ 2:1»).
	takeDistOf := func(cand pendingEntry) float64 {
		// Ветка контура: тейк по её плану выхода (TakeATR×ATR входа).
		if cand.branch != nil && cand.atrFrac > 0 {
			return cand.branch.Exit.TakeATR * cand.atrFrac
		}
		if p.ATRTakeK > 0 && cand.atrFrac > 0 {
			return p.ATRTakeK * cand.atrFrac
		}
		return 2 * cand.stopDist
	}
	pending := make([]pendingEntry, 0, 8)
	// executeEntries отбирает кандидатов по силе сигнала и исполняет их. Топ-N
	// считается отдельно для лонгов и шортов; при нехватке капитала приоритет
	// получает более сильное направление, а не просто лонг.
	executeEntries := func(cands []pendingEntry) {
		if len(cands) == 0 || dayHalted {
			return
		}
		// Сравниваем силу направления: для шорта более отрицательный балл сильнее.
		// Иначе все лонги всегда стоят перед шортами даже при слабом балле.
		strength := func(c pendingEntry) float64 {
			if c.isShort {
				return -c.score
			}
			return c.score
		}
		sort.SliceStable(cands, func(a, b int) bool { return strength(cands[a]) > strength(cands[b]) })
		// Существующие позиции считаем один раз. Повторный counts() после каждого
		// открытия плюс longUsed дважды учитывал только что открытые позиции и
		// превращал лимит «топ-5» в «один вход за бар».
		existingLong, existingShort := counts()
		longUsed, shortUsed := 0, 0
		for _, cand := range cands {
			st := stOf[cand.ticker]
			if st == nil || st.qty != 0 {
				continue
			}
			if cand.isShort {
				if p.MaxShorts > 0 && existingShort+shortUsed >= p.MaxShorts {
					continue
				}
				lev := shortLeverageOf(p)
				// Ужимаем объем до бюджета с учетом маржи и полной комиссии входа,
				// чтобы заявка не отбрасывалась только из-за стоимости комиссии.
				perShare := cand.fill/lev + cand.fill*p.Cost.CommissionPct
				l := lotOf[cand.ticker]
				if l < 1 {
					l = 1
				}
				if affordable := int(cash / perShare); cand.shares > affordable {
					cand.shares = (affordable / l) * l
				}
				// Риск-сайт считался по цене сигнального бара; перед исполнением лимитка
				// включает смещение/издержки. Пересчитываем риск-потолок по фактической
				// цене заявки, чтобы смещение не увеличивало риск на маржу.
				if p.Risk.PerTradeRisk > 0 && cand.fill > 0 && cand.stopDist > 0 {
					riskCap := int(p.Risk.PerTradeRisk * equityTotal() / (cand.fill * cand.stopDist))
					if cand.shares > riskCap {
						cand.shares = riskCap
					}
				}
				if cand.shares <= 0 {
					continue
				}
				if p.MinPositionRub > 0 && cand.fill*float64(cand.shares) < p.MinPositionRub {
					continue
				}
				notional := cand.fill * float64(cand.shares)
				margin := notional / lev
				entryComm := notional * p.Cost.CommissionPct
				if cash <= 0 || margin+entryComm > cash {
					continue
				}
				// Комиссия входа платится полностью, а не делится на плечо;
				// в реализованном P/L она уже учтена при закрытии.
				cash -= margin + entryComm
				st.qty, st.avg, st.lastBuy = -cand.shares, cand.fill, cand.barIdx
				st.openBar = cand.barIdx
				st.openT = len(st.candles)
				st.opened, st.realized, st.comm = cand.shares, 0, entryComm
				st.stop = cand.fill * (1 + cand.stopDist)
				st.take = cand.fill * (1 - takeDistOf(cand))
				st.scaled, st.winPeak, st.s2Scaled, st.s2Peak = false, 0, false, 0
				st.entryScore, st.entryAI = cand.score, cand.aiScore != 0
				st.planMul = cand.planMul
				if pl != nil {
					pl.OnEntry(cand.ticker, cand.branch)
				}
				if cand.branch != nil {
					st.branchID, st.branch = cand.branch.ID, cand.branch
					st.brPeak, st.brAtrFrac, st.brEntryBar, st.brLong = cand.fill, cand.atrFrac, cand.barIdx, false
				}
				shortUsed++
				continue
			}
			if p.MaxPositions > 0 && existingLong+longUsed >= p.MaxPositions {
				continue
			}
			// Для лонга тоже оставляем место на комиссию: ужимаем объем к бюджету,
			// а не пропускаем целый сигнал из-за небольшой нехватки средств.
			longLot := lotOf[cand.ticker]
			if longLot < 1 {
				longLot = 1
			}
			longPerShare := cand.fill * (1 + p.Cost.CommissionPct)
			if affordable := int(cash / longPerShare); cand.shares > affordable {
				cand.shares = (affordable / longLot) * longLot
			}
			// Риск-сайт считался по цене сигнального бара; заявка исполняется по
			// fill с буфером/издержками. Не позволяем смещению увеличить риск на сделку.
			if p.Risk.PerTradeRisk > 0 && cand.fill > 0 && cand.stopDist > 0 {
				riskCap := int(p.Risk.PerTradeRisk * equityTotal() / (cand.fill * cand.stopDist))
				if cand.shares > riskCap {
					cand.shares = riskCap
				}
			}
			if cand.shares <= 0 {
				continue
			}
			if p.MinPositionRub > 0 && cand.fill*float64(cand.shares) < p.MinPositionRub {
				continue
			}
			if cash <= 0 || cand.fill*float64(cand.shares)*(1+p.Cost.CommissionPct) > cash {
				continue
			}
			cash -= cand.fill * float64(cand.shares) * (1 + p.Cost.CommissionPct)
			st.qty, st.avg, st.lastBuy = cand.shares, cand.fill, cand.barIdx
			st.openBar = cand.barIdx
			st.openT = len(st.candles)
			st.opened, st.realized, st.comm = cand.shares, 0, cand.fill*float64(cand.shares)*p.Cost.CommissionPct
			st.stop = cand.fill * (1 - cand.stopDist)
			st.take = cand.fill * (1 + takeDistOf(cand))
			st.scaled, st.winPeak = false, 0
			st.entryScore, st.entryAI = cand.score, cand.aiScore != 0
			st.planMul = cand.planMul
			if pl != nil {
				pl.OnEntry(cand.ticker, cand.branch)
			}
			if cand.branch != nil {
				st.branchID, st.branch = cand.branch.ID, cand.branch
				st.brPeak, st.brAtrFrac, st.brEntryBar, st.brLong = cand.fill, cand.atrFrac, cand.barIdx, true
			}
			longUsed++
		}
	}

	// updateDayHalted пересчитывает дневной circuit breaker после любого закрытия.
	// Без вызова после стопа убыток одного тикера блокировал входы только со
	// следующего бара, а другие бумаги успевали войти в том же баре.
	updateDayHalted := func() {
		if p.Risk.MaxDailyLoss <= 0 || dayStartEquity <= 0 {
			return
		}
		eqNow := equityTotal()
		lossLimit := dayStartEquity * (1 - p.Risk.MaxDailyLoss)
		if dayHalted && eqNow >= lossLimit {
			dayHalted = false
		} else if !dayHalted && eqNow <= lossLimit {
			dayHalted = true
		}
	}

	// Все заявки одного бара исполняем только после обработки всех бумаг этого бара:
	// иначе порядок тикеров, а не сила сигнала, определял бы, кто попал в топ-N.
	barTime := bars[0].t
	for i, b := range bars {
		if !b.t.Equal(barTime) {
			executeEntries(pending)
			pending = pending[:0]
			barTime = b.t
		}
		st := stOf[b.k]
		if st == nil {
			st = &bpos{lastBuy: -1, lastLoss: -1, openBar: -1, ticker: b.k}
			stOf[b.k] = st
		}
		day := dayOf(b.t)
		if day != curDay {
			// День закончился: внутридневной выход по ценам последнего бара дня, ребаланс-
			// тримм перевесов и точка капитала на конец дня (для кривой equity/Sharpe).
			eod(i)
			trimPortfolio(i)
			dayStartEquity = equityTotal()
			eqSeries = append(eqSeries, dayStartEquity)
			dayHalted = false
			// Стык дня для контура: вчерашний P/L портфеля → фактор суженного режима.
			if pl != nil {
				if lastDayStart > 0 {
					pl.RollDay(dayStartEquity - lastDayStart)
				}
				pl.SetBudget(p.Risk.MaxDailyLoss, dayStartEquity)
			}
			lastDayStart = dayStartEquity
			curDay = day
		}
		// Проактивный контур: скармливаем бар (при смене дня строится план сессии
		// из агрегатов предыдущего дня) и ведём контрфактический трекинг
		// отклонённых кандидатов до естественного выхода.
		if pl != nil {
			pl.Feed(b.k, day, b.t, b.p, b.volume, dayAggs[b.k])
			if vp := vmap[b.k]; vp != nil {
				stopHit := (vp.long && b.low <= vp.stop) || (!vp.long && b.high >= vp.stop)
				takeHit := (vp.long && b.high >= vp.take) || (!vp.long && b.low <= vp.take)
				if stopHit || takeHit || lastBarOfTickerDay[b.k+"|"+day] == b.t {
					px := b.p
					if stopHit {
						px = vp.stop
					} else if takeHit {
						px = vp.take
					}
					ret := px/vp.entry - 1
					if !vp.long {
						ret = -ret
					}
					// Контрфактика в рублях: позиция того же риска, что и реальные
					// входы (PerTradeRisk от капитала, приведённая через стоп).
					stopFrac := math.Abs(vp.stop-vp.entry) / vp.entry
					rub := 0.0
					if stopFrac > 0 {
						rub = ret * (p.Risk.PerTradeRisk * equityTotal() / stopFrac)
					}
					pl.SetRejectPL(b.k, rub)
					delete(vmap, b.k)
				}
			}
		}
		// Оборот дня и шаг бара (поля ликвидности, зеркало q.TurnoverPM/q.DayTurnover):
		// смена календарного дня этой бумаги обнуляет счётчик оборота; шаг —
		// минимальный положительный интервал между барами (гэпы сессии не портят).
		if bday := b.t.Truncate(24 * time.Hour); !bday.Equal(st.lastDay) {
			st.dayTurn = 0
			st.lastDay = bday
		}
		st.dayTurn += b.p * b.volume
		if !st.lastT.IsZero() {
			if m := b.t.Sub(st.lastT).Minutes(); m > 0 && (st.stepMins == 0 || m < st.stepMins) {
				st.stepMins = m
			}
		}
		st.lastT = b.t

		st.prices = append(st.prices, b.p)
		st.candles = append(st.candles, strategy.Candle{High: b.high, Low: b.low, Close: b.p, Volume: b.volume})
		st.last = b.p
		// Пик цены для правила S2 (этап 3 ТЗ): лонг — максимум close с входа,
		// шорт — минимум (у шорта «пик прибыли» = дно цены).
		if st.qty > 0 && (st.s2Peak == 0 || b.p > st.s2Peak) {
			st.s2Peak = b.p
		}
		if st.qty < 0 && (st.s2Peak == 0 || b.p < st.s2Peak) {
			st.s2Peak = b.p
		}
		// Просадку отслеживаем на КАЖДОМ баре, а не только на границах дней — иначе
		// внутридневные пики/впадины капитала мимо (max drawdown занижается).
		if e := equityTotal(); e > peak {
			peak = e
		} else if peak > 0 {
			if dd := (peak - e) / peak; dd > maxDD {
				maxDD = dd
			}
		}

		// Зоны внутридневного выхода повторяют живой движок: сначала сметаем
		// прибыльные позиции после издержек, затем делаем жесткий рез всех.
		if p.Intraday && st.qty != 0 && !hold[b.k] {
			if iday.ExitZone(b.t) {
				if st.qty > 0 {
					closePos(st, sellFill(b.p), i)
				} else {
					closePos(st, buyFill(b.p), i)
				}
				continue
			}
			if iday.ProfitExitZone(b.t) {
				profitAfterCosts := (st.qty > 0 && b.p > st.avg*hurdle) ||
					(st.qty < 0 && b.p < st.avg/hurdle)
				if profitAfterCosts {
					if st.qty > 0 {
						closePos(st, sellFill(b.p), i)
					} else {
						closePos(st, buyFill(b.p), i)
					}
					continue
				}
			}
		}
		if p.Trailing && st.qty != 0 {
			trail(st, b.p)
		}
		// Внутрибаровая семантика стоп/цели (фаза 8.4, свинг-референс): зеркало
		// simulateExitAt 8.3 — касание уровня исполняется по цене уровня (лонг:
		// low ≤ стоп → по стопу, если открытие не ниже; high ≥ цель → по цели,
		// если открытие не выше — гэп исполняется по open), стоп раньше цели
		// в одном баре (худший исход). Прежнее (close-основанное) поведение
		// корзины остаётся при выключенном флаге.
		if p.IntraBarStopTake && st.qty != 0 && st.stop > 0 {
			if st.qty > 0 {
				if b.low <= st.stop {
					px := b.open
					if px > st.stop {
						px = st.stop
					}
					closePos(st, sellFill(px), i)
					updateDayHalted()
					continue
				}
				if st.take > 0 && b.high >= st.take {
					px := b.open
					if px < st.take {
						px = st.take
					}
					closePos(st, sellFill(px), i)
					updateDayHalted()
					continue
				}
			} else {
				if b.high >= st.stop {
					px := b.open
					if px < st.stop {
						px = st.stop
					}
					closePos(st, buyFill(px), i)
					updateDayHalted()
					continue
				}
				if st.take > 0 && b.low <= st.take {
					px := b.open
					if px > st.take {
						px = st.take
					}
					closePos(st, buyFill(px), i)
					updateDayHalted()
					continue
				}
			}
		}
		// Стоп-лосс: для лонга при пробитии вниз, для шорта (инвертирован) при росте.
		// «Совет при стопе» (зеркало live --stop-veto-comp): разовая отсрочка при
		// сильно бычьем (для шорта — медвежьем) композите и мелком выходе за стоп.
		if st.qty > 0 && st.stop > 0 && b.p <= st.stop {
			if p.StopVetoComp > 0 && !st.stopVeto && st.avg > st.stop {
				if _, _, sc, _ := evalSet(st); sc >= p.StopVetoComp &&
					st.stop-b.p <= p.StopVetoDepth*(st.avg-st.stop) {
					st.stopVeto = true
					continue
				}
			}
			closePos(st, sellFill(b.p), i)
			updateDayHalted()
			continue
		}
		if st.qty < 0 && st.stop > 0 && b.p >= st.stop {
			if p.StopVetoComp > 0 && !st.stopVeto && st.avg < st.stop && st.avg > 0 {
				if _, _, sc, _ := evalSet(st); sc <= -p.StopVetoComp &&
					b.p-st.stop <= p.StopVetoDepth*(st.stop-st.avg) {
					st.stopVeto = true
					continue
				}
			}
			closePos(st, buyFill(b.p), i)
			updateDayHalted()
			continue
		}
		// «Панический стоп» (зеркало live-движка): жёсткий кэп убытка — как только
		// нереализованный убыток превысил PanicStopPct от средней входа, выходим по
		// рынку немедленно, не дожидаясь широкого волатильного стопа.
		if p.PanicStopPct > 0 && st.avg > 0 {
			if st.qty > 0 && b.p <= st.avg*(1-p.PanicStopPct) {
				closePos(st, sellFill(b.p), i)
				updateDayHalted()
				continue
			}
			if st.qty < 0 && b.p >= st.avg*(1+p.PanicStopPct) {
				closePos(st, buyFill(b.p), i)
				updateDayHalted()
				continue
			}
		}
		// Каскадный тейк и ведение победителя повторяют live-движок: первый тейк
		// фиксирует часть, остаток ведется по пику (дну для шорта) до отката.
		if p.TakeProfit && st.qty > 0 && st.take > 0 {
			l := lotOf[b.k]
			if l < 1 {
				l = 1
			}
			if p.ManageWinners && st.winPeak > 0 {
				if b.p > st.winPeak {
					st.winPeak = b.p
				}
				// «Медленное сползание» (зеркало движка): падение ≥ GrindPct за период
				// при ещё прибыльной позиции — фиксируем остаток.
				if p.GrindPct > 0 && p.GrindMins > 0 && st.stepMins > 0 {
					k := int(math.Ceil(float64(p.GrindMins) / st.stepMins))
					if k >= 1 && len(st.prices) > k && st.prices[len(st.prices)-1-k] > 0 && b.p > st.avg {
						if d := b.p/st.prices[len(st.prices)-1-k] - 1; d <= -p.GrindPct {
							closePos(st, sellFill(b.p), i)
							updateDayHalted()
							continue
						}
					}
				}
				trail := p.ManageWinPct
				if trail <= 0 {
					trail = 2 * strategy.RecentVol(st.prices)
					if trail < 0.005 {
						trail = 0.005
					}
				}
				// Зеркало capTrailByProfit движка: не отдавать назад больше половины
				// пика над входом (но не меньше 0.2% — анти-churn на микропиках),
				// иначе мелкие пики не фиксируются никогда (SVCB 01.10).
				if st.avg > 0 {
					if gain := st.winPeak/st.avg - 1; gain > 0 {
						if cap := gain / 2; cap > 0.002 && cap < trail {
							trail = cap
						}
					}
				}
				if b.p < st.winPeak*(1-trail) {
					closePos(st, sellFill(b.p), i)
					updateDayHalted()
					continue
				}
			} else if b.p >= st.take {
				if p.ScaleOut && !st.scaled {
					sellQty := int(float64(st.qty) * p.ScaleFirst)
					if sellQty < l {
						sellQty = 0
					}
					sellQty -= sellQty % l
					if sellQty >= st.qty {
						closePos(st, sellFill(b.p), i)
						updateDayHalted()
						continue
					}
					if sellQty >= l {
						trimPos(st, float64(st.qty-sellQty), sellFill(b.p), i)
						st.scaled = true
						if p.ManageWinners {
							st.winPeak = b.p
						}
						continue
					}
				}
				if p.ManageWinners {
					st.winPeak = b.p
					continue
				}
				closePos(st, sellFill(b.p), i)
				updateDayHalted()
				continue
			}
		}
		if p.TakeProfit && st.qty < 0 {
		}
		if p.TakeProfit && st.qty < 0 && st.take > 0 {
			l := lotOf[b.k]
			if l < 1 {
				l = 1
			}
			if p.ManageWinners && st.winPeak > 0 {
				if b.p < st.winPeak {
					st.winPeak = b.p
				}
				// Зеркало лонга: устойчивый медленный рост против шорта за период.
				if p.GrindPct > 0 && p.GrindMins > 0 && st.stepMins > 0 {
					k := int(math.Ceil(float64(p.GrindMins) / st.stepMins))
					if k >= 1 && len(st.prices) > k && st.prices[len(st.prices)-1-k] > 0 && b.p < st.avg {
						if d := b.p/st.prices[len(st.prices)-1-k] - 1; d >= p.GrindPct {
							closePos(st, buyFill(b.p), i)
							updateDayHalted()
							continue
						}
					}
				}
				trail := p.ManageWinPct
				if trail <= 0 {
					trail = 2 * strategy.RecentVol(st.prices)
					if trail < 0.005 {
						trail = 0.005
					}
				}
				// Зеркало движка для шорта: отскок от дна не съедает больше половины
				// накопленного плюса (но не меньше 0.2% — анти-churn на микропиках).
				if st.avg > 0 {
					if gain := 1 - st.winPeak/st.avg; gain > 0 {
						if cap := gain / 2; cap > 0.002 && cap < trail {
							trail = cap
						}
					}
				}
				if b.p > st.winPeak*(1+trail) {
					closePos(st, buyFill(b.p), i)
					updateDayHalted()
					continue
				}
			} else if b.p <= st.take {
				if p.ScaleOut && !st.scaled {
					size := -st.qty
					coverQty := int(float64(size) * p.ScaleFirst)
					if coverQty < l {
						coverQty = 0
					}
					coverQty -= coverQty % l
					if coverQty >= size {
						closePos(st, buyFill(b.p), i)
						updateDayHalted()
						continue
					}
					if coverQty >= l {
						// targetQty для trimPos — положительный абсолютный остаток;
						// знак направления trimPos определяет сам по st.qty.
						trimPos(st, float64(size-coverQty), buyFill(b.p), i)
						st.scaled = true
						if p.ManageWinners {
							st.winPeak = b.p
						}
						continue
					}
				}
				if p.ManageWinners {
					st.winPeak = b.p
					continue
				}
				closePos(st, buyFill(b.p), i)
				updateDayHalted()
				continue
			}
		}
		// Горизонт удержания (фаза 8.4, свинг 1440): позиция, дожившая до
		// MaxHoldBars ПЕР-ТИКЕРНЫХ баров без стопа/цели, закрывается по закрытию
		// последнего бара — зеркало 8.3 «удержание до 20 торговых дней» (на 1440
		// 1 бар = 1 торговый день тикера; ГЛОБАЛЬНЫЙ индекс рядов НЕ годится: 20
		// глобальных баров = один календарный день на 20 бумагах). Стоит ПОСЛЕ
		// стопа и тейка: на финальном баре приоритет у худшего исхода, как в
		// SimulateExit («касание и стопа, и цели в одном баре → стоп»), а тейк
		// успевает сработать по своей цене раньше, чем закрытие по горизонту.
		if p.MaxHoldBars > 0 && st.qty != 0 && st.openT > 0 && len(st.candles)-st.openT >= p.MaxHoldBars {
			if st.qty > 0 {
				closePos(st, sellFill(b.p), i)
			} else {
				closePos(st, buyFill(b.p), i)
			}
			updateDayHalted()
			continue
		}
		// Пробой-ретест в движке включен только в первые 30 минут сессии. Без
		// этого фильтра корзинный бэктест превращал одноразовую стратегию
		// открытия в постоянные сигналы и завышал частоту сделок.
		if setOf != nil {
			setOf.SetBreakoutWindow(breakoutOpenWindow(b.t))
		}
		sig, _, sc, fired := evalSet(st)
		// Дневной circuit breaker, как в живом движке: при превышении дневного
		// лимита просадки запрещаем только новые входы; стопы и выходы работают.
		updateDayHalted()
		// Правила веток выхода (ТЗ B2): флет-выход («время без прогресса») и
		// всплеск объёма против позиции — для позиций, открытых через ветку.
		if st.branchID != "" && pl != nil && st.branch != nil {
			if ok, _ := pl.ExitCheck(st.branch, b.p, st.avg, st.qty > 0, i-st.brEntryBar, int(st.stepMins), b.volume); ok {
				if st.qty > 0 {
					closePos(st, sellFill(b.p), i)
				} else {
					closePos(st, buyFill(b.p), i)
				}
				updateDayHalted()
				continue
			}
		}
		// Ранний выход по сильному единичному сигналу против позиции (зеркало
		// live --exit-signal-strong): MinOppSell кэша = мин. балл СРАБОТАВШИХ продаж.
		// Проактивное правило S2_scale_out (этап 3 ТЗ): раздача на пике.
		if st.qty > 0 && p.S2ScalePct > 0 && st.s2Peak > 0 && st.avg > 0 && !st.s2Scaled {
			peakFrac := st.s2Peak/st.avg - 1
			drawdown := (st.s2Peak - b.p) / st.s2Peak
			drop10 := 0.0
			if n := len(st.prices); n > 10 {
				drop10 = (b.p - st.prices[len(st.prices)-10]) / st.prices[len(st.prices)-10]
			}
			if peakFrac >= 0.01 && drawdown >= 0.003 && rvolOf(st) >= 1.5 && drop10 < 0 {
				l := lotOf[st.ticker]
				if l < 1 {
					l = 1
				}
				sh := int(float64(st.qty) * p.S2ScalePct)
				sh -= sh % l
				if sh > 0 && sh < st.qty {
					st.s2Scaled = true
					trimPos(st, float64(st.qty-sh), sellFill(b.p), i)
					updateDayHalted()
					continue
				}
			}
		}
		if st.qty > 0 && p.ExitSignalStrong > 0 && st.avg > 0 {
			thr := p.ExitSignalProfit
			if thr == 0 {
				thr = p.MinExitProfit
			}
			if cb, ok := cachedBar(st); ok && float64(cb.MinOppSell) <= -p.ExitSignalStrong {
				if ret := b.p/st.avg - 1; ret >= thr {
					closePos(st, sellFill(b.p), i)
					updateDayHalted()
					continue
				}
			}
		}
		if st.qty > 0 && sig == strategy.Sell {
			if st.avg > 0 && b.p > 0 {
				ret := b.p/st.avg - 1
				if p.MinExitProfit > 0 && ret < p.MinExitProfit &&
					!(p.EarlyExitLoss > 0 && ret <= -p.EarlyExitLoss) {
					// Победитель еще не созрел, а крупного убытка нет — ждем стоп/тейк.
					goto entries
				}
			}
			closePos(st, sellFill(b.p), i)
			updateDayHalted()
			continue
		}
		if st.qty < 0 && sig == strategy.Buy {
			if st.avg > 0 && b.p > 0 {
				ret := st.avg/b.p - 1
				if p.MinExitProfit > 0 && ret < p.MinExitProfit &&
					!(p.EarlyExitLoss > 0 && ret <= -p.EarlyExitLoss) {
					goto entries
				}
			}
			closePos(st, buyFill(b.p), i) // покрытие шорта по сигналу покупки
			updateDayHalted()
			continue
		}
	entries:
		// Сигнал нейросети (ИИ-модуль): реплей обученной в реальном времени модели.
		// ИИ-кандидат добавляется к техническому (набор может молчать, а модель видеть
		// ход — как в live, где «ИИ-модуль» — полноправный член набора).
		aiSig := aiOf(st)
		aiLong := p.AIScoreMin > 0 && aiSig >= p.AIScoreMin
		aiShort := p.AIScoreMin > 0 && p.Short && aiSig <= -p.AIScoreMin
		if st.qty == 0 && ((sig == strategy.Buy && sc > 0) || aiLong) {
			// Балл входа: для ИИ-кандидата — уверенность модели (она сильнее или набор молчит).
			es := sc
			aiDriven := false
			aiEarly := false // ранний вход: сильный сигнал модели (≥ 0.9) байпасит часть гейтов
			trial := false   // пробный вход при блокировке адаптацией
			// Противофоновый вход (06.10.2026, OZON 10:25): сильный сигнал ИИ проходит
			// сквозь гейты фона с урезанным размером (×AIEarlyRelaxSize), 1/день на тикер.
			contrarianOK := p.AIEarlyRelaxSize > 0 && aiLong && aiSig >= 0.9
			contrarian := false
			if aiLong && (sig != strategy.Buy || aiSig > sc) {
				es, aiDriven = aiSig, true
				aiEarly = aiSig >= 0.9
			}
			if dayHalted {
				continue
			}
			if ok, _ := iday.EntryAllowed(b.t); !ok {
				continue
			}
			if p.Intraday && !hold[b.k] && lastBarOfTickerDay[b.k+"|"+day] == b.t {
				continue // последний бар дня: сигнал не успевает исполниться до EOD
			}
			if w := warmOf[b.k]; w > 0 && len(st.prices) < w {
				continue
			}
			// Мин. балл входа (как MinEntryScore движка): отсекаем слабые. Для
			// ИИ-кандидата сравнивается уверенность модели.
			if p.MinScore > 0 && es < p.MinScore {
				continue
			}
			// filter_by_plan (ТЗ B0/B4): стратегия сгенерировала сигнал, контур
			// разрешает/запрещает. Отклонённый кандидат уходит в контрфактический
			// трекинг (виртуальная сделка по стандартному выходу).
			var planBranch *proactive.Branch
			planMul := 1.0
			if pl != nil {
				ok, reason, br, mul := pl.Filter(b.k, day, b.t, b.p, 1, aiSig)
				if !ok {
					if vmap[b.k] == nil {
						sd := entryStopDistOf(st)
						vmap[b.k] = &vpos{entry: buyFill(b.p), long: true, stop: buyFill(b.p) * (1 - sd), take: buyFill(b.p) * (1 + 2*sd)}
						_ = reason
					}
					continue
				}
				planBranch, planMul = br, mul
			}
			// ИИ-фильтры входа (зеркало live --ai-min-composite/--ai-min-rvol): сигнал
			// нейросети не ведёт в позицию против нейтрального/медвежьего технофона
			// и без подтверждения объёма. Для ai-early — собственный минимум
			// AIMinRvolEarly (общий RVOLMin байпасится).
			if aiDriven {
				if p.AIMinComp > 0 && sc < p.AIMinComp {
					continue
				}
				if aiEarly {
					if p.AIMinRvolEarly > 0 && rvolOf(st) < p.AIMinRvolEarly {
						if contrarianOK {
							contrarian = true
						} else {
							continue
						}
					}
				} else if p.AIMinRvol > 0 && rvolOf(st) < p.AIMinRvol {
					if contrarianOK {
						contrarian = true
					} else {
						continue
					}
				}
			}
			// «Композит-гейт» (как в live-движке): не входить в лонг против технофона,
			// когда композит заметно медвежий (напр. лонг по сильному ИИ при sc = −0.17).
			// Подтверждённый отскок (BounceRelaxGate) смягчает гейт — зеркало движка.
			gate := p.CompositeGate
			if bounceRelax(fired, st) {
				gate = p.BounceRelaxGate
			}
			if p.CompositeGate > 0 && sc <= -gate {
				if contrarianOK {
					contrarian = true // противофоновый: платим размером
				} else {
					continue
				}
			}
			// «Объёмный всплеск против слабого композита» (зеркало live-движка): не покупать
			// объёмный разгон при НЕположительном композите (AFLT 28.09: RVOL 3.35, sc −0.10).
			if p.RvolCompGate && p.RvolCompRvol > 0 && rvolOf(st) >= p.RvolCompRvol && sc <= p.RvolCompComp {
				continue
			}
			// Конфликт-вето: ai-early (сильный ИИ ≥ 0.9) байпасит, КРОМЕ «явного
			// консенсуса против» (зеркало live --ai-early-conflict-hard, GAZP 06.10:
			// ≥ N противоположных стратегий с |баллом| ≥ 0.5 → блок и для раннего).
			cb, cbHas := cachedBar(st)
			if aiEarly {
				if p.AIHardConflictN > 0 && cbHas && int(cb.NStrongSell) >= p.AIHardConflictN {
					if contrarianOK {
						contrarian = true
					} else {
						continue
					}
				}
			} else if conflicted(st, strategy.Buy) {
				if contrarianOK {
					contrarian = true
				} else {
					continue
				}
			}
			// Режим «боковик»: как в движке — либо запрет, либо повышенный порог
			// и сокращение размера (см. RangeFactor ниже).
			if len(st.prices) >= 30 {
				if rg := regimeTail(st.prices); rg.Mode == regime.Range {
					if p.AvoidSideways {
						continue
					}
					if p.RangeGuard && p.RangeMinScore > 0 && sc < p.RangeMinScore {
						continue
					}
				}
			}
			// Дедлайн новых входов (как --last-entry): после него не входим, чтобы
			// не закрываться принудительно к закрытию дня («жёсткий рез»). На ДНЕВНОМ
			// ТФ (фаза 8.4, свинг 1440) бар начинается в 00:00 МСК — внутридневные
			// временные гейты тут бессмысленны и заблокировали бы ВСЕ входы; они
			// применяются только к внутридневным шагам (stepMins < 1440).
			if p.LastEntryMinute > 0 && st.stepMins < 1440 {
				tt := b.t.In(time.FixedZone("MSK", 3*60*60))
				if tt.Hour()*60+tt.Minute() >= p.LastEntryMinute {
					continue
				}
			}
			// Утренний гейт (зеркало --no-entry-first): не входить в первые N минут сессии.
			// На дневном ТФ не применяется (тот же бар покрывает всю сессию; см. выше).
			if p.NoEntryFirstMin > 0 && st.stepMins < 1440 {
				tt := b.t.In(time.FixedZone("MSK", 3*60*60))
				if tt.Hour()*60+tt.Minute() < 600+p.NoEntryFirstMin {
					continue
				}
			}
			// Копеечные бумаги (зеркало --min-price): спред/комиссия съедают ход.
			if p.MinEntryPrice > 0 && b.p < p.MinEntryPrice {
				continue
			}
			// Пол оборота ленты (зеркало --min-turnover): RVOL относителен, «+22×»
			// от базы 1-10 акций — фантом объёма на пустой ленте (NKNC 02.10).
			if p.MinTurnover > 0 && st.stepMins > 0 {
				if pm := medianTurnoverPm(st.candles, st.stepMins); pm < p.MinTurnover {
					continue
				}
			}
			// Кап волатильности для нового входа.
			if p.MaxVol > 0 && strategy.RecentVol(st.prices) > p.MaxVol {
				continue
			}
			// Стражи ножа/пика (движение за 10 баров).
			drop := 0.0
			if n := len(st.prices); n > 10 && st.prices[n-11] > 0 {
				drop = st.prices[n-1]/st.prices[n-11] - 1
			}
			if p.KnifePct > 0 && drop <= -p.KnifePct {
				continue
			}
			if p.PeakPct > 0 && drop >= p.PeakPct {
				continue
			}
			// Пауза после последнего убыточного закрытия.
			if p.LossCooldown > 0 && st.lastLoss >= 0 && i-st.lastLoss < p.LossCooldown {
				continue
			}
			if p.Cooldown > 0 && st.lastBuy >= 0 && i-st.lastBuy <= p.Cooldown {
				continue
			}
			// Трендовый фильтр: не покупаем, пока цена ниже долгой SMA — отсекаем входы
			// «в падающий нож». При недостатке данных фильтр не применяем.
			if p.TrendBars > 0 && len(st.prices) >= p.TrendBars {
				if sma := strategy.SMA(st.prices, p.TrendBars); !math.IsNaN(sma) && b.p < sma {
					continue
				}
			}
			// «Моментум-гейт»: лонг только при бычьей структуре моментума (цена > SMA(30),
			// SMA(30) растёт, EMA(10) > EMA(30)). Сама стратегия «моментум» по построению
			// даёт Buy только внутри такой структуры, поэтому гейт применяется безусловно
			// (эквивалентно освобождению «моментума» в движке).
			if p.MomentumGate && len(st.prices) >= 34 && !momUp(st.prices) {
				continue
			}
			// VWAP-направление (анкер исполнения, зеркало движка): лонг только при цене
			// НЕ ниже сессионного VWAP — не покупаем против слабости ниже средневзвешенной
			// цены дня. Нет данных/объёма (Vwap==0) — фильтр не применяем.
			if p.VWAPFilter {
				if vw := vwapOf(st.candles); vw > 0 && b.p < vw {
					continue
				}
			}
			// Рыночная широта (risk-off): лонг только если достаточно много бумаг корзины
			// выше своего тренда (SMA20). В массовом падении индивидуальный отскок — «нож».
			if p.BreadthMin > 0 && !breadthOK(stOf, p.BreadthMin) {
				continue
			}
			// Гейт режима рынка по бенчмарку (ТЗ п.6): режим 1 — только тренд вверх;
			// режим 2 — любой выраженный тренд (флэт/волатильность запрещают).
			if p.MarketRegimeGate > 0 {
				if m, ok := mktRegime[b.t.Unix()]; ok {
					if p.MarketRegimeGate == 1 && m != 1 || p.MarketRegimeGate == 2 && m != 1 && m != 3 {
						continue
					}
				}
			}
			// RVOL-подтверждение (Scanz/TrendSpider): вход только при повышенном объёме.
			// ai-early его байпасит (свой минимум выше в ИИ-фильтрах); противофоновый — платит размером.
			if p.RVOLMin > 0 && !aiEarly && rvolOf(st) < p.RVOLMin {
				if contrarianOK {
					contrarian = true
				} else {
					continue
				}
			}
			// Блокировка адаптацией (зеркало live): пробный вход — сильным сетапом.
			if bl, tr := adaptiveBlocked(st, es); bl {
				continue
			} else {
				trial = tr
			}
			if cash <= 0 {
				continue
			}
			stopDist := entryStopDistOf(st)
			atrFrac := 0.0
			if atr := strategy.ATR(st.candles, 14); !math.IsNaN(atr) && st.last > 0 {
				atrFrac = atr / st.last
			}
			// Ветка контура: стоп по её плану выхода (StopATR×ATR входа).
			if planBranch != nil && atrFrac > 0 {
				if sd := planBranch.Exit.StopATR * atrFrac; sd > p.MinStopPct {
					stopDist = sd
				}
			}
			riskShares, _ := rk.PositionSize(b.p, stopDist, cash, equityTotal())
			shares := riskShares
			// Режим рынка режет размер в «волатильном» состоянии — как в движке
			// (engine.go: SizeFactor). Повтор памятки: до округления до лота.
			if p.Regime && len(st.prices) >= 30 {
				if rg := regimeTail(st.prices); rg.SizeFactor > 0 {
					shares = int(float64(shares) * rg.SizeFactor)
				}
			}
			// Фаза 4: «смена режима» — режим бумаги теперь ≠ режим 30 баров назад →
			// размер ×RegimeSizeScale (минимальный размер вместо порогов входа).
			if p.RegimeSizeScale > 0 && p.RegimeSizeScale < 1 && len(st.prices) >= 60 {
				if regimeTail(st.prices).Mode != regimeTail(st.prices[:len(st.prices)-30]).Mode {
					shares = int(float64(shares) * p.RegimeSizeScale)
				}
			}
			// Инверсия по волатильности (Composer): размер обратно пропорционален
			// волатильности (после риск-размера, до округления до лота).
			if p.InverseVol && len(st.prices) >= 20 {
				if vp := strategy.RecentVol(st.prices) * 100; vp > 0 {
					f := 3.5 / (0.5 + vp)
					if f > 2 {
						f = 2
					} else if f < 0.5 {
						f = 0.5
					}
					shares = int(float64(shares) * f)
				}
			}
			// Инверсия может отдать больше тихой бумаге, но не должна увеличивать
			// риск на сделку относительно базового риск-сайзинга.
			if shares > riskShares {
				shares = riskShares
			}
			if l := lotOf[b.k]; l > 1 {
				shares = (shares / l) * l
			}
			if shares <= 0 {
				continue
			}
			// Кап доли дневного оборота (зеркало live --max-order-share, NKNC 02.10):
			// ордер крупнее доли дневного оборота двигает цену сам — вход отменяем.
			if p.MaxOrderShare > 0 && st.dayTurn > 0 && float64(shares)*b.p > p.MaxOrderShare*st.dayTurn {
				continue
			}
			if p.MinPositionRub > 0 && float64(shares)*b.p < p.MinPositionRub {
				continue
			}
			// Адаптация: серия убытков мельчит вход, пробный вход — урезанный размер.
			if p.AdvStreak > 0 && lossStreak >= p.AdvStreak && p.AdvScale > 0 && p.AdvScale < 1 {
				shares = int(float64(shares) * p.AdvScale)
			}
			if trial && p.AdvTrialSize > 0 && p.AdvTrialSize < 1 {
				shares = int(float64(shares) * p.AdvTrialSize)
			}
			// Суженный режим дня (B1): урезанный размер по плану сессии.
			if planMul != 1 && planMul > 0 && planMul < 1 {
				shares = int(float64(shares) * planMul)
			}
			// B5 Монте-Карло при входе: P(стоп раньше тейка) по bootstrap;
			// высокий P — кандидат не торгуется (контрфактика ведётся), иначе
			// риск-ориентированный размер.
			if mcOn {
				if rej, scale := mcGate(st, planBranch, atrFrac, stopDist, true, i); rej {
					if vmap[b.k] == nil {
						vmap[b.k] = &vpos{entry: buyFill(b.p), long: true, stop: buyFill(b.p) * (1 - stopDist), take: buyFill(b.p) * (1 + 2*stopDist)}
					}
					continue
				} else if scale > 0 && scale < 1 {
					shares = int(float64(shares) * scale)
				}
			}
			// Противофоновый вход: платим размером (×AIEarlyRelaxSize), лимит 1/день на тикер.
			if contrarian {
				dayKey := b.t.Format("2006-01-02")
				if contrarianDay[b.k] == dayKey {
					continue
				}
				if p.AIEarlyRelaxSize > 0 && p.AIEarlyRelaxSize < 1 {
					shares = int(float64(shares) * p.AIEarlyRelaxSize)
				}
				contrarianDay[b.k] = dayKey
			}
			pending = append(pending, pendingEntry{
				ticker: b.k, shares: shares, fill: buyFill(b.p),
				stopDist: stopDist, atrFrac: atrFrac, score: es, barIdx: i,
				aiScore: map[bool]float64{true: aiSig, false: 0}[aiDriven],
				trial:   trial, branch: planBranch, planMul: planMul,
			})
		}
		// Открытие шорта: сильная рекомендация продажи (Score<0) без позиции.
		if st.qty == 0 && ((sig == strategy.Sell && sc < 0) || aiShort) && p.Short {
			es := sc
			aiDriven := false
			trial := false // пробный вход при блокировке адаптацией (зеркало лонга)
			if aiShort && (sig != strategy.Sell || aiSig < sc) {
				es, aiDriven = aiSig, true // уверенность модели, отрицательная (шорт)
			}
			if dayHalted {
				continue
			}
			if ok, _ := iday.EntryAllowed(b.t); !ok {
				continue
			}
			if p.Intraday && !hold[b.k] && lastBarOfTickerDay[b.k+"|"+day] == b.t {
				continue // последний бар дня: сигнал не успевает исполниться до EOD
			}
			if w := warmOf[b.k]; w > 0 && len(st.prices) < w {
				continue
			}
			// Мин. балл входа для шорта (по модулю) — отсекаем слабые рекомендации.
			if p.MinScore > 0 && es > -p.MinScore {
				continue
			}
			// filter_by_plan для шорта (ТЗ B0/B4): ветка breakoutLow уровня prevLow.
			var planBranch *proactive.Branch
			planMul := 1.0
			if pl != nil {
				ok, reason, br, mul := pl.Filter(b.k, day, b.t, b.p, -1, aiSig)
				if !ok {
					if vmap[b.k] == nil {
						sd := entryStopDistOf(st)
						vmap[b.k] = &vpos{entry: sellFill(b.p), long: false, stop: sellFill(b.p) * (1 + sd), take: sellFill(b.p) * (1 - 2*sd)}
						_ = reason
					}
					continue
				}
				planBranch, planMul = br, mul
			}
			// ИИ-фильтры шорта (зеркало лонга).
			if aiDriven {
				if p.AIMinComp > 0 && sc > -p.AIMinComp {
					continue
				}
				if p.AIMinRvol > 0 && rvolOf(st) < p.AIMinRvol {
					continue
				}
			}
			// «Композит-гейт» для шорта (зеркало): не шортиро против бычьего технофона.
			if p.CompositeGate > 0 && sc >= p.CompositeGate {
				continue
			}
			// «Объёмный всплеск против слабого композита» для шорта (зеркало).
			if p.RvolCompGate && p.RvolCompRvol > 0 && rvolOf(st) >= p.RvolCompRvol && sc >= p.RvolCompComp {
				continue
			}
			if conflicted(st, strategy.Sell) {
				continue
			}
			// Режим «боковик» для шорта.
			if len(st.prices) >= 30 {
				if rg := regimeTail(st.prices); rg.Mode == regime.Range {
					if p.AvoidSideways {
						continue
					}
					if p.RangeGuard && p.RangeMinScore > 0 && -sc < p.RangeMinScore {
						continue
					}
				}
			}
			// Дедлайн новых входов (как --last-entry): после него не входим, чтобы
			// не закрываться принудительно к закрытию дня («жёсткий рез»). На ДНЕВНОМ
			// ТФ (фаза 8.4, свинг 1440) бар начинается в 00:00 МСК — внутридневные
			// временные гейты тут бессмысленны и заблокировали бы ВСЕ входы; они
			// применяются только к внутридневным шагам (stepMins < 1440).
			if p.LastEntryMinute > 0 && st.stepMins < 1440 {
				tt := b.t.In(time.FixedZone("MSK", 3*60*60))
				if tt.Hour()*60+tt.Minute() >= p.LastEntryMinute {
					continue
				}
			}
			// Утренний гейт (зеркало --no-entry-first): не входить в первые N минут сессии.
			// На дневном ТФ не применяется (тот же бар покрывает всю сессию; см. выше).
			if p.NoEntryFirstMin > 0 && st.stepMins < 1440 {
				tt := b.t.In(time.FixedZone("MSK", 3*60*60))
				if tt.Hour()*60+tt.Minute() < 600+p.NoEntryFirstMin {
					continue
				}
			}
			// Копеечные бумаги (зеркало --min-price): спред/комиссия съедают ход.
			if p.MinEntryPrice > 0 && b.p < p.MinEntryPrice {
				continue
			}
			// Пол оборота ленты для шорта (зеркало --min-turnover).
			if p.MinTurnover > 0 && st.stepMins > 0 {
				if pm := medianTurnoverPm(st.candles, st.stepMins); pm < p.MinTurnover {
					continue
				}
			}
			// Кап волатильности для нового шорта.
			if p.MaxVol > 0 && strategy.RecentVol(st.prices) > p.MaxVol {
				continue
			}
			// Шорт запрещён на свежем резком росте.
			drop := 0.0
			if n := len(st.prices); n > 10 && st.prices[n-11] > 0 {
				drop = st.prices[n-1]/st.prices[n-11] - 1
			}
			if p.KnifePct > 0 && drop >= p.KnifePct {
				continue
			}
			if p.LossCooldown > 0 && st.lastLoss >= 0 && i-st.lastLoss < p.LossCooldown {
				continue
			}
			if p.Cooldown > 0 && st.lastBuy >= 0 && i-st.lastBuy <= p.Cooldown {
				continue
			}
			// Трендовый фильтр шорта: открываем только при нисходящем тренде.
			if p.TrendBars > 0 && len(st.prices) >= p.TrendBars {
				if sma := strategy.SMA(st.prices, p.TrendBars); !math.IsNaN(sma) && b.p > sma {
					continue
				}
			}
			// VWAP-направление шорта (зеркало движка): короткая позиция — только при цене
			// НЕ выше сессионного VWAP (не шортировать против силы выше VWAP).
			if p.VWAPFilter {
				if vw := vwapOf(st.candles); vw > 0 && b.p > vw {
					continue
				}
			}
			// RVOL-подтверждение (Scanz/TrendSpider): вход только при повышенном объёме.
			if p.RVOLMin > 0 && rvolOf(st) < p.RVOLMin {
				continue
			}
			// Блокировка адаптацией (зеркало live): пробный вход — сильным сетапом.
			if bl, tr := adaptiveBlocked(st, es); bl {
				continue
			} else {
				trial = tr
			}
			if cash <= 0 {
				continue
			}
			stopDist := entryStopDistOf(st)
			atrFrac := 0.0
			if atr := strategy.ATR(st.candles, 14); !math.IsNaN(atr) && st.last > 0 {
				atrFrac = atr / st.last
			}
			// Ветка контура: стоп по её плану выхода (StopATR×ATR входа).
			if planBranch != nil && atrFrac > 0 {
				if sd := planBranch.Exit.StopATR * atrFrac; sd > p.MinStopPct {
					stopDist = sd
				}
			}
			riskShares, _ := rk.ShortSize(b.p, stopDist, cash, equityTotal())
			shares := riskShares
			if p.Regime && len(st.prices) >= 30 {
				if rg := regimeTail(st.prices); rg.SizeFactor > 0 {
					shares = int(float64(shares) * rg.SizeFactor)
				}
			}
			// Мягкий боковик-фильтр шорта.
			if p.RangeGuard && p.RangeFactor >= 0 && p.RangeFactor < 1 && len(st.prices) >= 30 {
				if rg := regimeTail(st.prices); rg.Mode == regime.Range {
					shares = int(float64(shares) * p.RangeFactor)
				}
			}
			// Фаза 4 (шорт): «смена режима» — зеркало лонга.
			if p.RegimeSizeScale > 0 && p.RegimeSizeScale < 1 && len(st.prices) >= 60 {
				if regimeTail(st.prices).Mode != regimeTail(st.prices[:len(st.prices)-30]).Mode {
					shares = int(float64(shares) * p.RegimeSizeScale)
				}
			}
			// Инверсия по волатильности (Composer) для шортов — зеркально.
			if p.InverseVol && len(st.prices) >= 20 {
				if vp := strategy.RecentVol(st.prices) * 100; vp > 0 {
					f := 3.5 / (0.5 + vp)
					if f > 2 {
						f = 2
					} else if f < 0.5 {
						f = 0.5
					}
					shares = int(float64(shares) * f)
				}
			}
			// Инверсия/режим — только фильтры размера, они не должны повышать
			// исходный риск на сделку.
			if shares > riskShares {
				shares = riskShares
			}
			if l := lotOf[b.k]; l > 1 {
				shares = (shares / l) * l
			}
			if shares <= 0 {
				continue
			}
			if p.MinPositionRub > 0 && float64(shares)*b.p < p.MinPositionRub {
				continue
			}
			// Кап доли дневного оборота для шорта (зеркало лонга, NKNC 02.10).
			if p.MaxOrderShare > 0 && st.dayTurn > 0 && float64(shares)*b.p > p.MaxOrderShare*st.dayTurn {
				continue
			}
			if p.AdvStreak > 0 && lossStreak >= p.AdvStreak && p.AdvScale > 0 && p.AdvScale < 1 {
				shares = int(float64(shares) * p.AdvScale)
			}
			if trial && p.AdvTrialSize > 0 && p.AdvTrialSize < 1 {
				shares = int(float64(shares) * p.AdvTrialSize)
			}
			// Суженный режим дня (B1): урезанный размер по плану сессии.
			if planMul != 1 && planMul > 0 && planMul < 1 {
				shares = int(float64(shares) * planMul)
			}
			// B5 Монте-Карло при входе (зеркало лонга).
			if mcOn {
				if rej, scale := mcGate(st, planBranch, atrFrac, stopDist, false, i); rej {
					if vmap[b.k] == nil {
						vmap[b.k] = &vpos{entry: sellFill(b.p), long: false, stop: sellFill(b.p) * (1 + stopDist), take: sellFill(b.p) * (1 - 2*stopDist)}
					}
					continue
				} else if scale > 0 && scale < 1 {
					shares = int(float64(shares) * scale)
				}
			}
			pending = append(pending, pendingEntry{
				ticker: b.k, isShort: true, shares: shares, fill: sellFill(b.p),
				stopDist: stopDist, atrFrac: atrFrac, score: es, barIdx: i,
				aiScore: map[bool]float64{true: aiSig, false: 0}[aiDriven],
				trial:   trial, branch: planBranch, planMul: planMul,
			})
		}
	}
	// Кандидаты последнего бара не исполняем: их сигнал рассчитан по уже
	// известному close, а исполнение в этот же close было бы скрытым lookahead.
	// В live такая рекомендация ушла бы на следующий бар/сессию.
	pending = pending[:0]

	eod(len(bars) - 1)
	trimPortfolio(len(bars) - 1)
	eq := equityTotal()
	eqSeries = append(eqSeries, eq)

	// Equal-weight Buy&Hold — независимая база сравнения для корзины: каждая бумага
	// покупается по первому доступному закрытию и держится до конца своей истории.
	var bhSum float64
	bhCount := 0
	for _, s := range stocks {
		if len(s.Candles) > 1 && s.Candles[0].Close > 0 && s.Candles[len(s.Candles)-1].Close > 0 {
			bhSum += (s.Candles[len(s.Candles)-1].Close/s.Candles[0].Close - 1) * 100
			bhCount++
		}
	}

	rep := Report{Label: "basket", Capital: eq, TotalRetPct: (eq - p.Initial) / p.Initial * 100}
	if bhCount > 0 {
		rep.BuyHoldPct = bhSum / float64(bhCount)
	}
	rep.Trades = len(trades)
	for _, t := range trades {
		if t.ReturnPct > 0 {
			rep.Wins++
		}
	}
	if rep.Trades > 0 {
		rep.WinRate = float64(rep.Wins) / float64(rep.Trades) * 100
	}
	rep.MaxDrawdown = maxDD
	rep.Sharpe = sharpe(logRetsOf(eqSeries))
	rep.ProfitFactor = ratio(profit, loss)
	// Годы считаем по числу дней в кривой капитала (len(eqSeries)), а не по слитому
	// числу баров всех бумаг — иначе многобумажный корзинный прогон раздувает «годы»
	// и Calmar схлопывается в ноль.
	rep.Calmar = calmar(p.Initial, eq, len(eqSeries)-1, maxDD)
	res := &BasketResult{Full: rep, Trades: trades, Dates: len(bars)}
	if pl != nil {
		st := pl.Stats()
		res.Proactive = &st
	}
	if debugBasketPlans != nil {
		debugBasketPlans(pl.DebugPlans())
	}
	return res
}

// shortLeverageOf возвращает эффективное плечо шорта (0 или отрицательное = 1).
func shortLeverageOf(p BasketParams) float64 {
	if p.Leverage < 1 {
		return 1
	}
	return p.Leverage
}

// breadthOK — рыночная широта корзины: доля бумаг (с данными) выше своего тренда
// SMA(20) ≥ порога. true при недостатке данных (гейт не блокирует).
func breadthOK(stOf map[string]*bpos, min float64) bool {
	var tot, up int
	for _, st := range stOf {
		if len(st.prices) < 21 {
			continue
		}
		tot++
		p := st.prices
		if sma := strategy.SMA(p, 20); !math.IsNaN(sma) && p[len(p)-1] > sma {
			up++
		}
	}
	if tot == 0 {
		return true
	}
	return float64(up)/float64(tot) >= min
}

// momUp — бычья структура по стратегии «моментум» (как in analyze.go/Quote.MomUp):
// цена закрытия выше SMA(30), SMA(30) растёт, EMA(10) > EMA(30). При недостатке
// данных возвращает true (гейт не блокирует).
func momUp(p []float64) bool {
	if len(p) < 34 {
		return true
	}
	sma := strategy.SMA(p, 30)
	smaPrev := strategy.SMA(p[:len(p)-3], 30)
	emaF := strategy.EMA(p, 10)
	emaS := strategy.EMA(p, 30)
	last := p[len(p)-1]
	if math.IsNaN(sma) || math.IsNaN(smaPrev) || len(emaF) == 0 || len(emaS) == 0 {
		return true
	}
	return last > sma && sma > smaPrev && emaF[len(emaF)-1] > emaS[len(emaS)-1]
}

// vwapOf считает сессионный VWAP по накопленным свечам (сумма типичной цены,
// взвешенной объёмом, делённая на суммарный объём) — зеркало sessionVwap движка.
// Возвращает 0 при отсутствии данных или объёма.
func vwapOf(cs []strategy.Candle) float64 {
	var sumPV, sumV float64
	for _, c := range cs {
		if c.Volume <= 0 {
			continue
		}
		sumPV += (c.High + c.Low + c.Close) / 3 * c.Volume
		sumV += c.Volume
	}
	if sumV <= 0 {
		return 0
	}
	return sumPV / sumV
}

// medianTurnoverPm — медианный оборот бара в деньгах за минуту (₽/мин) по
// последним 12 свечам (зеркало analyze.liquidityMetrics): абсолютная метрика
// ликвидности ленты для пол-гейта MinTurnover.
func medianTurnoverPm(cs []strategy.Candle, stepMins float64) float64 {
	if stepMins <= 0 || len(cs) == 0 {
		return 0
	}
	lo := len(cs) - 12
	if lo < 0 {
		lo = 0
	}
	turns := make([]float64, 0, len(cs)-lo)
	for _, c := range cs[lo:] {
		turns = append(turns, c.Close*c.Volume/stepMins)
	}
	sort.Float64s(turns)
	if len(turns) == 0 {
		return 0
	}
	if len(turns)%2 == 1 {
		return turns[len(turns)/2]
	}
	return (turns[len(turns)/2-1] + turns[len(turns)/2]) / 2
}

// logRetsOf считает лог-доходности ряда (для годовой Sharpe).
func logRetsOf(series []float64) []float64 {
	if len(series) < 2 {
		return nil
	}
	out := make([]float64, 0, len(series)-1)
	for i := 1; i < len(series); i++ {
		if series[i-1] > 0 && series[i] > 0 {
			out = append(out, math.Log(series[i]/series[i-1]))
		}
	}
	return out
}

// breakoutOpenWindow возвращает true, если бар входит в первые 30 минут торговой
// сессии МСК — окно действия стратегии «пробой-ретест».
func breakoutOpenWindow(t time.Time) bool {
	msk := time.FixedZone("MSK", 3*60*60)
	x := t.In(msk)
	open := time.Date(x.Year(), x.Month(), x.Day(), 10, 0, 0, 0, msk)
	return !x.Before(open) && x.Before(open.Add(30*time.Minute))
}
