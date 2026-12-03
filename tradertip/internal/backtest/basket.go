// Legacy multi-instrument diagnostic with risk sizing and strategy filters.
// Entries and close-observed reductions wait for the next own observed open.
// Calendar, latency, liquidity, metadata and all other enabled dependencies
// still require independent verification before economic strategy admission.
package backtest

import (
	"math"
	"sort"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/marketmeta"
	"tradertip/internal/marketstrategy"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/regime"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
	tradehistory "tradertip/internal/trades"
)

// BasketStock — одна бумага корзины с историей свечей.
type BasketStock struct {
	Ticker  string
	Lot     int
	Candles []moex.Candle
	// Optional physical tape, explicitly declared by Liquidity's clock. Signal
	// indicators, cache indices, warmup and bar-based pauses retain Candles.
	ExecutionCandles []moex.Candle `json:",omitempty"`
	WarmupBars       int           // баров прогрева в начале среза без новых входов; 0 — выкл
	// IntervalMinutes, when known, prevents an overlapping source bar from
	// executing a signal before its contributing candle has closed. Zero is
	// legacy unknown metadata, which remains explicitly diagnostic.
	IntervalMinutes int
	// Metadata is detached research evidence. Current observations have no
	// historical period; declared periods do not attest source authenticity.
	Metadata []*marketmeta.Snapshot
	// AI — сигнал нейросети (ИИ-модуль) на каждом баре, выравнен по Candles
	// (реплей обученной в реальном времени модели, internal/aistrat.ReplayDaySignals).
	// >0 — сила лонга, <0 — сила шорта, 0 — нет сигнала. nil — нейросеть не участвует.
	AI []float64
	// NetForecasts holds modeled after-cost returns on the signal clock.
	NetForecasts []BasketNetForecast `json:",omitempty"`
}

type BasketNetForecast struct {
	Return    float64
	Available bool
}

// BasketParams — параметры корзинного прогона (зеркало настроек движка).
type BasketParams struct {
	EvaluationWindow         *BasketEvaluationWindow   `json:",omitempty"`
	PositionDeadlines        []BasketPositionDeadline  `json:",omitempty"`
	RecordSessionEquity      bool                      `json:",omitempty"`
	SessionCalendar          *sessioncalendar.Calendar `json:",omitempty"`
	RequireSessionCalendar   bool                      `json:",omitempty"`
	Initial                  float64                   // стартовый капитал
	Cost                     execution.CostModel       // комиссии/спред/скольжение
	Risk                     risk.Config               // риск-размер позиции (PerTradeRisk, MaxPosShare, MaxShortShare)
	MaxLongOrderCapitalShare float64                   `json:",omitempty"` // optional separate capital cap on each buy request
	MaxAcceptedEntriesDay    int                       `json:",omitempty"` // counts admitted requests, including cancelled remainders
	MaxDailyLosingCloses     int                       `json:",omitempty"` // cap on new entries after net losing position closures
	Trailing                 bool                      // скользящий стоп вверх за ценой
	MinStopPct               float64                   // нижняя граница стопа (против ложных стопов)
	EntryJournal             bool                      // retain entry and exit decisions for offline diagnostics
	// Additional BACKTEST restriction; never relaxes other risk checks. False
	// preserves legacy experiments. True blocks submissions/remainders while a
	// known reduction is unresolved. It is not full broker reconciliation.
	BlockEntriesOnPendingExit bool `json:",omitempty"`
	// Opt-in, cash-long BACKTEST research only. Empty retains legacy exits.
	// Protective reductions bypass the research modes.
	ReversalExitMode BasketReversalExitMode `json:",omitempty"`
	EntryPolicy      *BasketEntryPolicy     `json:",omitempty"` // immutable BACKTEST-only restrictions
	EntryQuality     *BasketQualityConfig   `json:",omitempty"` // optional research-only entry restriction
	// Liquidity opts into explicit closed-window execution. Nil retains a
	// labelled unbounded legacy diagnostic; neither mode gives trading admission.
	Liquidity              *BasketLiquidity
	RequireResearchProfile bool                   `json:"-"`
	ResearchProfile        *BasketResearchProfile `json:"-"`
	// This gate requires unambiguous declared coverage; economic execution and
	// independent source attestation remain separate, unfulfilled requirements.
	RequireMetadataCoverage bool
	CorporateActions        *BasketCorporateActions `json:",omitempty"`
	// Opt in to source cash turnover for MinTurnover and MaxOrderShare (RUB).
	// Empty retains the close times volume proxy for legacy diagnostics.
	ObservedTurnoverCurrency string `json:",omitempty"`
	// MaxHoldBars — горизонт удержания позиции в БАРАХ (фаза 8.4, свинг 1440):
	// наблюдение полного горизонта ставит выход на следующий собственный Open.
	// 0 — прежнее поведение (без горизонт-выхода). На дневном ТФ 1 бар = 1 торговый
	// день, поэтому в свинг-профиле 20 — «до 20 торговых дней» из ТЗ.
	MaxHoldBars int
	// IntraBarStopTake models standing price levels: a stop touch triggers,
	// an exact target touch does not guarantee a fill, and stop wins when both
	// levels are crossed. Stops gap at Open; the target proxy uses its level.
	// Trailing from this close becomes effective for the next bar only.
	// When false, observed-close exit decisions execute at a subsequent Open.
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
	GrindPct          float64
	GrindMins         int
	ScaleOut          bool
	ScaleFirst        float64
	Intraday          bool          // внутридневной выход к закрытию дня
	HoldOvernight     []string      // тикеры, разрешённые держать через ночь
	BuyBias           float64       // запас выше рынка для покупки (маркетибельная лимитка)
	SellBias          float64       // запас ниже рынка для продажи
	Cooldown          int           // minimum own-instrument bar indices between actual entry fills
	EntryCooldownTime time.Duration `json:",omitempty"` // wall time from the last observed fill
	LossCooldownTime  time.Duration `json:",omitempty"` // wall time from the last observed losing close
	LossRecoverPct    float64       `json:",omitempty"` // with a timed loss pause, negative disables the price condition
	// Actual new position fills per ticker/MSK date; 0 retains the legacy API.
	// Failed/zero IOC fills do not consume this research limit; exits bypass it.
	MaxEntriesPerTickerDay int `json:",omitempty"`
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
	// Optional research gate for new technical longs. Each fired BUY at
	// score >= 0.5 contributes a vote on the same completed source bar.
	MinTechnicalBuyVotes int `json:",omitempty"`
	// Фильтры качества входа из движка. Значения в долях цены/движения.
	AvoidSideways bool    // запрещать новые входы в режиме «боковик»
	RangeGuard    bool    // мягкий режим-фильтр в боковике: резать размер и повышать порог
	RangeFactor   float64 // множитель размера входа в боковике
	RangeMinScore float64 // повышенный |score| входа в боковике
	// LastEntryMinute — дедлайн новых входов (минуты от 0:00 МСК, 930 = 15:30); после него
	// входы не открываются (живое правило --last-entry). 0 — выключено.
	LastEntryMinute int
	// NoEntryFirstMin delays entries after the confirmed extended-hours opening
	// or the regular 10:00 MSK opening when no reviewed phase applies.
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
	// Deprecated compatibility fields; triggered stops cannot be deferred.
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
	LossCooldown    int     // minimum own-bar distance from a losing close to an entry fill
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
	// Apply the configured margins to the end of continuous trading as well.
	IntradayCalendarMargins bool `json:",omitempty"`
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
	// FixedEntryScale is the research control for AdvStreak. It scales new
	// positions while keeping the entire account in the risk and return basis.
	// Zero leaves sizing unchanged. A fixed scale and a streak cannot coexist.
	FixedEntryScale float64 `json:",omitempty"`
	// Нейросеть (ИИ-модуль) в симуляции (зеркало live-фильтров ИИ-входов):
	// AIScoreMin — мин. уверенность модели для входа по её сигналу (0 — ИИ не торгует,
	// только технабор); AIMinComp — техкомпозит входа ИИ должен быть ≥ порога;
	// AIMinRvol — RVOL входа ИИ ≥ порога. Работают только для ИИ-кандидатов.
	AIScoreMin float64
	AIMinComp  float64
	AIMinRvol  float64
	// AIConfirmationMin only screens existing technical longs in research.
	// It leaves technical ranking, sizing and exits in place.
	AIConfirmationMin float64 `json:",omitempty"`
	// MinForecastNetReturn, when set, screens and ranks existing long
	// candidates by their forecast return under the reference cost model.
	MinForecastNetReturn *float64 `json:",omitempty"`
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
	Score       float64 // агрегатный балл
	MinOppSell  float64 // мин. балл СРАБОТАВШИХ продаж (конфликт-вето лонга: ≤ −порога блокирует)
	MaxOppBuy   float64 // макс. балл сработавших покупок (конфликт-вето шорта: ≥ +порога блокирует)
	NStrongSell uint8   // сработавших продаж с баллом ≤ −0.5 («явный консенсус против»)
	NStrongBuy  uint8   // сработавших покупок с баллом ≥ +0.5
	Bounce      bool    // сработали «отскок-уровень»/«ложный-пробой» (смягчение композит-гейта)
}

// SignalCache — сигналы всех бумаг, выровнены по их Candles (индекс бара = индекс свечи).
type SignalCache struct {
	Decisions  map[string][]sessionstrategy.Decision `json:",omitempty"`
	Attempt    *BasketAttempt                        `json:",omitempty"`
	ByTk       map[string][]CachedBar
	InputError string
	Binding    *SignalCacheBinding
}

// PrecomputeSignals — прогон набора по всем барам всех бумаг ОДИН раз.
// Точная копия того, что RunBasket делает в evalSet для набора (включая окно
// EvalWindow и включение стратегии «пробой-ретест» только в первые 30 минут
// сессии). Для не-набора возвращает nil (RunBasket оценит сам).
func PrecomputeSignals(ind interface{}, stocks []BasketStock, p BasketParams) *SignalCache {
	if market, ok := ind.(marketstrategy.Evaluator); ok {
		return precomputeMarketSignals(market, stocks, p)
	}
	if timed, ok := ind.(sessionstrategy.Evaluator); ok {
		return precomputeSessionSignals(timed, stocks, p)
	}
	set, ok := ind.(*strategy.Set)
	if !ok {
		return nil
	}
	cache := &SignalCache{ByTk: map[string][]CachedBar{}}
	checkParams := p
	checkParams.Signals = nil
	if audit := ValidateBasketInputs(stocks, checkParams); audit.FatalCount > 0 {
		cache.InputError = audit.RejectionReason()
		return cache
	}
	definitionID, definitionOK := signalDefinitionID(set)
	if !definitionOK {
		cache.InputError = "cache strategy definition unavailable"
		return cache
	}
	dataID := signalCacheDataID(stocks)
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
			cb := CachedBar{Score: score}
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
					cb.MinOppSell = r.Score
				}
				if r.Signal == strategy.Buy && r.Score > float64(cb.MaxOppBuy) {
					cb.MaxOppBuy = r.Score
				}
				if r.Signal == strategy.Sell && r.Score <= -0.5 {
					cb.NStrongSell++
				}
				if strongTechnicalBuy(r) {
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
	valuesID, valuesOK := signalCacheValuesID(cache.ByTk)
	afterID, afterOK := signalDefinitionID(set)
	if !valuesOK || !afterOK || afterID != definitionID || signalCacheDataID(stocks) != dataID {
		cache.InputError = "cache inputs or strategy changed during precomputation"
		cache.ByTk = map[string][]CachedBar{}
		return cache
	}
	cache.Binding = &SignalCacheBinding{Schema: signalCacheSchema, DataID: dataID,
		DefinitionID: definitionID, ValuesID: valuesID, EvalWindow: p.EvalWindow}
	return cache
}

func strongTechnicalBuy(r strategy.Result) bool {
	return r.Fired && r.Signal == strategy.Buy && r.Score >= 0.5
}

// BasketResult — итог корзинного прогона.
type BasketAttempt struct {
	ID, CodeID, State, TerminalHash string
	Recorded                        bool
}

type BasketSessionEquity struct {
	Date  string
	Open  float64
	Close float64
}

type BasketResult struct {
	Evaluation         *BasketEvaluationAudit   `json:",omitempty"`
	SessionEquity      []BasketSessionEquity    `json:",omitempty"`
	ReversalExit       *BasketReversalExitAudit `json:",omitempty"`
	ExitProgress       *BasketExitProgress      `json:",omitempty"`
	Admission          *BasketAdmissionAudit    `json:",omitempty"`
	Compatibility      *BasketCompatibility     `json:",omitempty"`
	SessionCalendar    *BasketCalendarAudit     `json:",omitempty"`
	EntryPolicy        *BasketEntryPolicyAudit  `json:",omitempty"`
	EntryQuality       *BasketQualityAudit      `json:",omitempty"`
	Attempt            *BasketAttempt           `json:",omitempty"`
	Full               Report
	InputAudit         BasketInputAudit
	Trades             []Trade
	Dates              int // сколько шагов/дней просимуллировано
	Cash               float64
	Positions          []BasketPosition
	EntryExecution     BasketEntryAudit
	EntryEvents        []BasketEntryEvent
	ExitExecution      BasketExitAudit
	ExitEvents         []BasketExitEvent
	PriceExecution     BasketPriceAudit
	LiquidityExecution BasketLiquidityAudit
	RiskExecution      BasketRiskAudit
	Accounting         BasketAccounting
	Feedback           BasketFeedback
	Clock              *BasketClockAudit `json:",omitempty"`
	// Proactive — статистика проактивного контура (nil — контур не работал).
	Proactive        *proactive.Stats
	RejectedOutcomes *BasketRejectedOutcomeAudit `json:",omitempty"`
}

// debugBasketPlans — отладочный хук: карты планов (тикер|дата → режим) после прогона.
var debugBasketPlans func(map[string]string)

// bpos — состояние одной бумаги внутри корзинной симуляции.
type bpos struct {
	reversal      basketReversalState
	ticker        string            // тикер (для атрибуции сделок в отчёте)
	mcCandles     []moex.Candle     // closed source-clock MC tail, never an untimed price bridge
	prices        []float64         // накопленный ряд цен закрытия (для волатильности)
	candles       []strategy.Candle // накопленные свечи для свечной стратегии
	rvolCandles   [intraday.RVOLWarmupBars]moex.Candle
	rvol          float64
	rvolIssue     string
	vwapCandles   []moex.Candle // only current program day, on the signal clock
	vwap          intraday.VWAPObservation
	last          float64   // последняя известная цена
	dayTurn       float64   // оборот сегодня, ₽ (для капа доли ордера)
	stepMins      float64   // длительность бара, мин (по фактическому шагу)
	lastT         time.Time // время предыдущего бара (для шага)
	lastDay       time.Time // календарный день предыдущего бара (сброс dayTurn)
	qty           int
	avg           float64
	stop          float64 // текущий (возможно скользящий) стоп
	take          float64 // целевая цена (для шорта — цена покрытия)
	scaled        bool    // уже выполнен первый каскадный тейк
	s2Scaled      bool    // проактивное правило S2 уже сработало для этой жизни позиции
	s2Peak        float64 // пик цены с момента входа для правила S2 (лонг — максимум, шорт — минимум)
	winPeak       float64 // пик лонга/дно шорта при управлении прибылью
	opened        int     // полный размер позиции при входе (для корректного ReturnPct)
	realized      float64 // накопленный P/L частичных выходов
	comm          float64 // комиссии по частичным выходам (для аналитики)
	lastBuy       int     // индекс шага последней покупки (для cooldown), -1 = нет
	lastBuyLocal  int
	lastLossLocal int
	lastLoss      int // индекс шага последнего убыточного закрытия (для after-loss cooldown), -1 = нет
	lastEntryFill time.Time
	lastLossClose time.Time
	lastLossPrice float64
	openBar       int // глобальный индекс бара входа (для атрибуции), -1 = нет
	signalBar     int // the originating signal; openBar is the actual execution bar
	exitAt        time.Time
	lastBar       int // last fully observed instrument bar, for causal exit decisions
	openT         int // ПЕР-ТИКЕРНЫЙ счётчик баров на входе (len(st.candles)),
	// для MaxHoldBars-горизонта фазы 8.4: глобальный индекс рядов всех бумаг
	// в одном дне даёт 20 тикеров, и «20 баров» были бы ОДНИМ календарным днём.
	// Здесь 20 пер-тикерных баров = 20 торговых дней тикера. 0 = позиции нет.
	entryScore float64 // балл входа (для пер-ячеечного контрфакта грида самонастройки)
	entryAI    bool    // вход по сигналу нейросети (ИИ-модуль)
	// Ветка проактивного контура (ТЗ B2): позиция, открытая через ветку,
	// управляется её ExitPlan (стоп/тейк из ветки + флет-выход/всплеск объёма).
	branchID           string
	branch             *proactive.Branch
	planMul            float64 // итоговый множитель размера контура на входе (1 — полный)
	brPeak             float64 // пик цены с входа (для трейла ветки)
	brAtrFrac          float64 // ATR/цена на входе (для расстояний ветки)
	brEntryBar         int     // индекс бара входа (для флет-выхода)
	brEntrySourceCount int     // source-clock age for physical execution tapes
	brLong             bool
	// Статистика закрытых сделок тикера — зеркало блока адаптации live-движка:
	// блокировка устойчиво убыточной бумаги по её симулированным сделкам.
	nTr    int     // закрытых сделок
	winsTr int     // non-losing complete outcomes, matching existing live adaptation
	pnlAll float64 // суммарный реализованный P/L
}

func (st *bpos) elapsedCooldown(at time.Time, entry, loss time.Duration) string {
	if entry > 0 && !st.lastEntryFill.IsZero() && at.Sub(st.lastEntryFill) < entry {
		return "entry_cooldown"
	}
	if loss > 0 && !st.lastLossClose.IsZero() && at.Sub(st.lastLossClose) < loss {
		return "loss_cooldown"
	}
	return ""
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
	if p.EvaluationWindow != nil {
		window := *p.EvaluationWindow
		p.EvaluationWindow = &window
	}
	if p.MinForecastNetReturn != nil {
		minimum := *p.MinForecastNetReturn
		p.MinForecastNetReturn = &minimum
	}
	p.Risk.Blackouts = append([]string(nil), p.Risk.Blackouts...)
	if p.EntryQuality != nil {
		cfg := *p.EntryQuality
		if cfg.NetRanking != nil {
			ranking := *cfg.NetRanking
			ranking.Estimates = append([]BasketNetEstimate(nil), ranking.Estimates...)
			ranking.Windows = append([]BasketNetWindowEstimate(nil), ranking.Windows...)
			cfg.NetRanking = &ranking
		}
		p.EntryQuality = &cfg
	}
	if p.Liquidity != nil {
		cfg := *p.Liquidity
		p.Liquidity = &cfg
	}
	inputAudit := ValidateBasketInputs(stocks, p)
	positionDeadlines := basketPositionDeadlines(stocks, p.PositionDeadlines, &inputAudit)
	if _, market := ind.(marketstrategy.Evaluator); market && p.Signals == nil {
		inputAudit.note("", -1, "market_strategy_requires_bound_cache", true)
	}
	compatibility := AssessBasketCompatibility(ind, p)
	for _, issue := range compatibility.Issues {
		if issue.Severity == "block" {
			inputAudit.note("", -1, issue.Code, true)
		}
	}
	if _, timed := ind.(sessionstrategy.Evaluator); timed && inputAudit.FatalCount == 0 {
		if _, ok := signalDefinitionID(ind); !ok {
			inputAudit.note("", -1, "session_strategy_definition_invalid", true)
		}
		for _, s := range stocks {
			if s.IntervalMinutes <= 0 {
				inputAudit.note(s.Ticker, -1, "session_strategy_interval_required", true)
			}
		}
	}
	profileParams := p
	if inputAudit.FatalCount == 0 && (p.RequireResearchProfile || p.ResearchProfile != nil) {
		info, err := checkBasketResearch(ind, stocks, p)
		if err != nil {
			inputAudit.note("", -1, "research_profile_rejected", true)
			inputAudit.ResearchIssue = err.Error()
		} else {
			inputAudit.Research = info
		}
	}
	if inputAudit.FatalCount == 0 && p.Signals != nil {
		if reason := signalCacheStrategyFailure(ind, p.Signals); reason != "" {
			inputAudit.note("", -1, reason, true)
		} else {
			inputAudit.SignalCache = &SignalCacheCheck{Binding: *p.Signals.Binding, DeclaredBindingsConsistent: true}
		}
	}
	if inputAudit.FatalCount > 0 {
		r := rejectedBasketInputs(p.Initial, inputAudit)
		r.Compatibility = compatibility
		if (p.RequireResearchProfile || p.ResearchProfile != nil) && (!finiteBasketValue(p.Initial) || p.Initial <= 0) {
			r.Cash = 0
		}
		r.LiquidityExecution = newBasketLiquidityAudit(p.Liquidity)
		return r
	}
	// The data ID ignores caller ticker order. Numeric cross-instrument
	// aggregates must use the same canonical order for that identity.
	stocks = append([]BasketStock(nil), stocks...)
	sort.Slice(stocks, func(i, j int) bool { return stocks[i].Ticker < stocks[j].Ticker })
	if p.Initial <= 0 {
		p.Initial = 100_000
	}
	entryAudit := newBasketEntryAudit()
	admissionAudit := newBasketAdmissionAudit(p.EntryJournal)
	exitProgress := newBasketExitProgress(p.EntryJournal, p.BlockEntriesOnPendingExit)
	reversalAudit := newBasketReversalExitAudit(p.ReversalExitMode, p.EntryJournal)
	calendarAudit := newBasketCalendarAudit(p)
	var qualityAudit *BasketQualityAudit
	if p.EntryQuality != nil {
		scope := "backtest_fluctuation_cost_screen_not_expected_edge"
		if p.EntryQuality.Rule == "net_expectation" {
			scope = "backtest_frozen_prior_simulated_net_returns"
		}
		qualityAudit = &BasketQualityAudit{Schema: "basket-entry-quality-v1", Scope: scope,
			Configuration: *p.EntryQuality, Rejected: map[string]int{}}
	}
	var policyAudit *BasketEntryPolicyAudit
	if p.EntryPolicy != nil {
		policyAudit = &BasketEntryPolicyAudit{Info: p.EntryPolicy.Info(), Rejected: map[string]int{}}
	}
	liquidityAudit := newBasketLiquidityAudit(p.Liquidity)
	var entryEvents []BasketEntryEvent
	exitAudit := newBasketExitAudit()
	var windowLimit basketVolumeLimit
	if p.Liquidity != nil {
		windowLimit = newBasketVolumeLimit(p.Liquidity.Participation, p.Liquidity.Availability)
		entryAudit.Scope = "closed_window_capacity_entries_diagnostic"
		exitAudit.Scope = "closed_window_partial_exits_diagnostic"
	}
	dualClock := basketHasExecutionClock(p.Liquidity)
	// Managed/scaled targets are close-observed decisions handled below.
	// A standing fixed target must never bypass the configured profit policy;
	// protective stops retain their independent priority in every mode.
	fixedStandingTake := p.TakeProfit && !p.ManageWinners && !p.ScaleOut
	executionStocks := basketExecutionStocks(stocks, p.Liquidity)
	priceModel := newBasketPrices(executionStocks, p)
	priceAudit := BasketPriceAudit{Scope: "actual_synthetic_basket_fills_only", FailedPrices: map[string]int{}}
	var exitEvents []BasketExitEvent
	pendingExits := map[string]BasketPendingExit{}
	hold := map[string]bool{}
	for _, h := range p.HoldOvernight {
		hold[h] = true
	}
	aiByTk := map[string][]float64{}
	netForecasts := map[string][]BasketNetForecast{}
	for _, st := range stocks {
		if p.MinForecastNetReturn != nil && len(st.NetForecasts) > 0 {
			netForecasts[st.Ticker] = append([]BasketNetForecast(nil), st.NetForecasts...)
		}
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
		t               time.Time
		k               string
		p               float64 // цена закрытия
		open            float64 // цена открытия (для внутрибаровых стоп/цели фазы 8.4)
		high            float64
		low             float64
		volume          int
		instrumentIndex int
		feature         *moex.Candle // becomes available only at this physical close
	}
	var bars []bar
	features := map[string]map[int64]*moex.Candle{}
	if dualClock {
		for _, s := range stocks {
			features[s.Ticker] = map[int64]*moex.Candle{}
			for i := range s.Candles {
				features[s.Ticker][s.Candles[i].Begin.Add(time.Duration(s.IntervalMinutes)*time.Minute).Unix()] = &s.Candles[i]
			}
		}
	}
	for _, s := range executionStocks {
		for _, c := range s.Candles {
			b := bar{t: c.Begin, k: s.Ticker, p: c.Close, open: c.Open, high: c.High, low: c.Low, volume: c.Volume}
			if dualClock {
				b.feature = features[s.Ticker][c.Begin.Add(time.Duration(s.IntervalMinutes)*time.Minute).Unix()]
			}
			bars = append(bars, b)
		}
	}
	if len(bars) == 0 {
		if p.Liquidity != nil && p.Liquidity.ParticipationWindowMinutes > 0 {
			inputAudit.note("", -1, "empty_participation_history", true)
			r := rejectedBasketInputs(p.Initial, inputAudit)
			r.LiquidityExecution = liquidityAudit
			return r
		}
		return &BasketResult{ReversalExit: reversalAudit, ExitProgress: exitProgress.snapshot(time.Time{}), Admission: admissionAudit, Compatibility: compatibility, SessionCalendar: calendarAudit, Full: Report{Label: "basket", Capital: p.Initial}, Cash: p.Initial, InputAudit: inputAudit, EntryExecution: entryAudit, ExitExecution: exitAudit, LiquidityExecution: liquidityAudit, Accounting: basketAccounting(p.Initial, p.Initial, 0, p.Cost.CommissionPct, nil, nil), Feedback: basketFeedback(0, nil)}
	}
	sort.Slice(bars, func(i, j int) bool {
		if !bars[i].t.Equal(bars[j].t) {
			return bars[i].t.Before(bars[j].t)
		}
		return bars[i].k < bars[j].k
	})

	localNext := map[string]int{}
	for i := range bars {
		bars[i].instrumentIndex = localNext[bars[i].k]
		if !dualClock || bars[i].feature != nil {
			localNext[bars[i].k]++
		}
	}

	msk := time.FixedZone("MSK", 3*60*60)
	dayOf := func(t time.Time) string { return t.In(msk).Format("2006-01-02") }

	stOf := map[string]*bpos{}
	// First observation order is deterministic: bars are sorted by time,
	// then ticker. Keep lookup separate from financial accumulation order.
	positions := make([]*bpos, 0, len(stocks))
	lotOf := map[string]int{}
	warmOf := map[string]int{}
	intervalOf := map[string]int{}
	signalIntervalOf := map[string]int{}
	sessionSource := map[string][]moex.Candle{}
	timedStrategy, timed := ind.(sessionstrategy.Evaluator)
	qualitySource := map[string][]moex.Candle{}
	turnoverSource := map[string][]moex.Candle{}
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
	for _, s := range stocks {
		lotOf[s.Ticker] = s.Lot // validated; an unknown lot is never invented
		if timed {
			sessionSource[s.Ticker] = s.Candles
		}
		if p.EntryQuality != nil {
			qualitySource[s.Ticker] = s.Candles
		}
		if p.ObservedTurnoverCurrency != "" {
			turnoverSource[s.Ticker] = s.Candles
		}
		intervalOf[s.Ticker] = s.IntervalMinutes
		signalIntervalOf[s.Ticker] = s.IntervalMinutes
		if dualClock {
			intervalOf[s.Ticker] = p.Liquidity.ExecutionIntervalMinutes
		}
		if s.IntervalMinutes <= 0 {
			entryAudit.UnknownIntervalTickers = append(entryAudit.UnknownIntervalTickers, s.Ticker)
		}
		if s.WarmupBars > warmOf[s.Ticker] {
			warmOf[s.Ticker] = s.WarmupBars
		}
	}
	var breadthDecisionAt time.Time
	var breadthAllowed bool
	breadthAt := func(at time.Time) bool {
		if !at.Equal(breadthDecisionAt) {
			breadthDecisionAt = at
			breadthAllowed = breadthOK(stocks, at, p.BreadthMin)
		}
		return breadthAllowed
	}
	belowTurnoverFloor := func(st *bpos) bool {
		if p.MinTurnover <= 0 {
			return false
		}
		if p.ObservedTurnoverCurrency != "" {
			closed := turnoverSource[st.ticker][:len(st.candles)]
			return medianObservedTurnoverPm(closed, signalIntervalOf[st.ticker]) < p.MinTurnover
		}
		return st.stepMins > 0 && medianTurnoverPm(st.candles, st.stepMins) < p.MinTurnover
	}
	barBegin := func(index int) time.Time {
		if dualClock && bars[index].feature != nil {
			return bars[index].feature.Begin
		}
		return bars[index].t
	}
	barReady := func(index, extraSignalBars int) time.Time {
		b := bars[index]
		return b.t.Add(time.Duration(intervalOf[b.k]+extraSignalBars*signalIntervalOf[b.k]) * time.Minute)
	}
	var participationBudget *BasketParticipationBudget
	participationFailure := ""
	if p.Liquidity != nil && p.Liquidity.ParticipationWindowMinutes > 0 {
		var err error
		participationBudget, err = NewBasketParticipationBudget(BasketParticipationConfig{SourceMinutes: intervalOf[stocks[0].Ticker], WindowMinutes: p.Liquidity.ParticipationWindowMinutes,
			Participation: p.Liquidity.Participation, Availability: p.Liquidity.Availability, Lots: lotOf, Journal: p.EntryJournal, CompactJournal: p.Liquidity.CompactParticipationAudit})
		if err != nil {
			return RejectBasketResearch(p, err.Error())
		}
	}
	var cancelWorkingEntry func(string, string, time.Time)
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
	// An explicit phase calendar supplies exchange hours. The configured
	// Moscow clock can still require an earlier entry cutoff or exit.
	intradayEntryAllowed := func(at time.Time) (bool, string) {
		if p.SessionCalendar == nil {
			return iday.EntryAllowed(at)
		}
		if !p.Intraday {
			return true, ""
		}
		local := at.In(msk)
		if local.Hour()*60+local.Minute() >= intraday.DefaultCloseMinutes-int(idayCfg.EntryCutoff.Minutes()) {
			return false, "configured_intraday_entry_cutoff"
		}
		return true, ""
	}
	configuredClockDenial := func(ticker string, at time.Time) string {
		if signalIntervalOf[ticker] >= 1440 {
			return ""
		}
		local := at.In(msk)
		minute := local.Hour()*60 + local.Minute()
		if p.LastEntryMinute > 0 && minute >= p.LastEntryMinute {
			return "last_entry"
		}
		if p.NoEntryFirstMin > 0 {
			opening := time.Date(local.Year(), local.Month(), local.Day(), 10, 0, 0, 0, msk)
			if p.SessionCalendar != nil {
				decision := p.SessionCalendar.WindowFor(ticker, at, at.Add(time.Nanosecond), at)
				if reviewed := intraday.ReviewedOpening(decision.PhaseFrom, at); decision.Allowed && !reviewed.IsZero() {
					opening = reviewed
				}
			}
			if at.Sub(opening).Minutes() < float64(p.NoEntryFirstMin) {
				return "first_minutes"
			}
		}
		return ""
	}
	intradayHardExitZone := func(at time.Time) bool {
		if p.SessionCalendar == nil {
			return iday.ExitZone(at)
		}
		local := at.In(msk)
		return p.Intraday && local.Hour()*60+local.Minute() >= intraday.DefaultCloseMinutes-int(idayCfg.ExitBefore.Minutes())
	}
	intradayProfitExitZone := func(ticker string, at time.Time) bool {
		if p.SessionCalendar == nil {
			return iday.ProfitExitZone(at)
		}
		local := at.In(msk)
		lead := basketPhaseMargin(p.IntradayCalendarMargins, intraday.DefaultProfitExitBefore, p.IntradayProfitExitMin)
		return p.Intraday && (local.Hour()*60+local.Minute() >= intraday.DefaultCloseMinutes-int(idayCfg.ProfitExitBefore.Minutes()) || p.SessionCalendar.ExitDueFor(ticker, at, at, lead))
	}
	calendarSignalAllowed := func(ticker string, index int) bool {
		if calendarAudit == nil {
			return true
		}
		begin, at := barBegin(index), barReady(index, 0)
		d := basketCalendarWindow(p, ticker, begin, at, at)
		if !d.Allowed {
			calendarAudit.note(ticker, "signal_source", begin, at, at, d)
			return false
		}
		end := at.Add(time.Duration(intervalOf[ticker]) * time.Minute)
		d = basketCalendarEntry(p, ticker, at, end, at)
		calendarAudit.note(ticker, "signal_admission", at, end, at, d)
		return d.Allowed
	}

	// Проактивный контур (ТЗ Часть B, шаг 4): дневной контролёр, планы сессий
	// по предыдущему дню, ветки уровней. filter_by_plan вызывается на каждом
	// кандидате входа; открытая через ветку позиция управляется ExitPlan.
	var pl *proactive.Controller
	dayAggs := map[string]map[string]proactive.DayAgg{}
	mcOn := false
	if p.Proactive != nil && p.Proactive.Enabled {
		pl = proactive.NewIsolated(*p.Proactive)
		mcOn = p.Proactive.MCSim != 0
		for _, s := range stocks {
			dayAggs[s.Ticker] = proactive.DayAggs(s.Candles)
		}
	}
	// Adaptation uses the Moscow date when the execution becomes known.
	feedbackDay := ""
	lossStreak := 0
	streakAt := func(at time.Time) int {
		if dayOf(at) != feedbackDay {
			return 0
		}
		return lossStreak
	}
	dailyLosingCloses := make(map[string]int)
	cash := p.Initial
	var trades []Trade
	turnover := 0.0

	var eqSeries []float64
	var equityDates []string
	lastEvaluationDay := ""
	var evaluation *BasketEvaluationAudit
	if p.EvaluationWindow != nil {
		evaluation = &BasketEvaluationAudit{Scope: "declared_window_observed_days_not_exchange_calendar_attestation", Window: *p.EvaluationWindow,
			AnnualizationBasis: "252_observed_evaluation_days_not_proof_of_annual_return"}
	}
	peak, maxDD := p.Initial, 0.0
	curDay := ""
	dayStartEquity := p.Initial
	proactiveBasis := p.Initial
	dayHalted := false
	drawdownHalted := false
	riskAt := time.Time{}
	riskAudit := BasketRiskAudit{MaximumDrawdownLimit: p.Risk.MaxDrawdown, PeakEquity: p.Initial}

	setOf, _ := ind.(*strategy.Set)
	// conflicted — зеркальная реализация конфликт-вето движка: если противоположную
	// сторону подала другая сработавшая стратегия достаточно сильно, вход пропускаем.
	conflicted := func(st *bpos, sig strategy.Signal, fullResults []strategy.Result) bool {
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
		if fullResults == nil {
			fullResults = setOf.EvaluateAll(st.candles)
		}
		for _, r := range fullResults {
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
	// mcGate shares the observed closed-tail preparation and deterministic
	// numerical model with the runtime wrapper. Execution remains independent.
	mcGate := func(st *bpos, br *proactive.Branch, stopDist float64, long bool, barIdx int) (bool, float64) {
		cfg := *p.Proactive
		if cfg.MCSim == 0 {
			return false, 1
		}
		price := st.last
		if len(st.mcCandles) > 0 {
			price = st.mcCandles[len(st.mcCandles)-1].Close
		}
		stopDist, takeDist := proactive.MCBarrierFractions(price, br, stopDist)
		at := barReady(barIdx, 0)
		input := proactive.PrepareMC(st.mcCandles, proactive.MCObservation{Ticker: st.ticker, AsOf: at, ObservedAt: at, IntervalMinutes: signalIntervalOf[st.ticker]})
		report := proactive.EvaluateMC(cfg, input, price, stopDist, takeDist, long, 0)
		if pl != nil {
			if report.Result.Available {
				pl.NoteMC(report.PStop, report.Status == "NO_TRADE")
			}
			if report.Status == "NO_TRADE" {
				pl.NoteMCRefusal(st.ticker, at, report.Reason)
			}
		}
		return report.Status == "NO_TRADE", report.Scale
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
	settleClose := func(st *bpos, fill float64, barIdx int, observedAt time.Time) {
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
		totalRealized := st.realized + realized
		fullNotional := st.avg * float64(st.opened)
		fullMargin := fullNotional
		if isShort {
			fullMargin /= shortLeverageOf(p)
		}
		totalCommission := st.comm + fill*s*p.Cost.CommissionPct
		turnover += fill * s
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
			Financials: &TradeFinancials{Shares: st.opened, EntryNotional: fullNotional, GrossPnL: totalRealized + totalCommission, Commission: totalCommission, NetPnL: totalRealized},
		})
		st.nTr++
		st.pnlAll += totalRealized
		closedDay := dayOf(observedAt)
		if closedDay > feedbackDay {
			feedbackDay = closedDay
			lossStreak = 0
		}
		if totalRealized < 0 {
			if closedDay == feedbackDay {
				lossStreak++
			}
			if p.MaxDailyLosingCloses > 0 {
				dailyLosingCloses[closedDay]++
			}
			st.lastLoss = barIdx
			st.lastLossLocal = bars[barIdx].instrumentIndex
			st.lastLossClose, st.lastLossPrice = observedAt, st.avg
		} else {
			if closedDay == feedbackDay {
				lossStreak = 0
			}
			st.winsTr++ // existing live adaptation treats breakeven as non-loss
		}
		// Проактивный контур: учёт закрытия (дневной P/L, статистика ветки и
		// класса размера, персистентный реестр веток) и сброс привязки к ветке.
		if pl != nil {
			pl.OnCloseSettled(st.ticker, dayOf(bars[barIdx].t), totalRealized, realized+notional*p.Cost.CommissionPct, st.branch, st.planMul)
		}
		st.branchID, st.branch, st.planMul = "", nil, 1
		st.qty, st.avg, st.stop, st.take, st.scaled, st.winPeak, st.s2Scaled, st.s2Peak = 0, 0, 0, 0, false, 0, false, 0
		st.opened, st.realized, st.comm, st.exitAt = 0, 0, 0, time.Time{}
		st.reversal = basketReversalState{}
	}
	queueExit := func(st *bpos, target int, reason string, decisionBar, extraSignalBars int) {
		if st.qty == 0 {
			return
		}
		reversalAudit.clear(&st.reversal, st.ticker, st.openBar, barReady(decisionBar, 0), reason)
		if dualClock && cancelWorkingEntry != nil {
			cancelWorkingEntry(st.ticker, "reduction_requested", barReady(decisionBar, 0))
		}
		if old, ok := pendingExits[st.ticker]; ok {
			if old.EntryBar == st.openBar && old.Target <= target {
				return
			}
			exitAudit.Superseded++
		}
		intent := BasketPendingExit{Ticker: st.ticker, EntryBar: st.openBar, DecisionBar: decisionBar, Target: target, Reason: reason}
		known := time.Time{}
		if signalIntervalOf[st.ticker] > 0 {
			known = barReady(decisionBar, 0)
		}
		if p.Liquidity != nil {
			intent.ReadyAt = barReady(decisionBar, extraSignalBars)
		}
		eligible := known
		if p.Liquidity != nil && !known.IsZero() {
			eligible = intent.ReadyAt
		}
		exitProgress.request(st.ticker, st.openBar, target, int(math.Abs(float64(st.qty))), reason, known, eligible)
		pendingExits[st.ticker] = intent
		exitAudit.Queued++
		if p.EntryJournal {
			exitEvents = append(exitEvents, BasketExitEvent{Ticker: st.ticker, EntryBar: st.openBar,
				DecisionBar: decisionBar, DecisionBarBegin: barBegin(decisionBar),
				ExecutionBar: -1, Remaining: target, Status: "queued", Reason: reason, Phase: "after_close"})
		}
	}
	requestExit := func(st *bpos, target int, reason string) {
		extra := 0
		if p.Liquidity != nil {
			extra = p.Liquidity.ExtraSignalDelayBars
		}
		queueExit(st, target, reason, st.lastBar, extra)
	}
	// equityTotal — свободный капитал + стоимость открытых позиций (для шорта —
	// нереализованный P/L: прибыль при падении цены).
	equityTotal := func() float64 {
		total := cash
		for _, st := range positions {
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
	observeEquity := func() {
		e := equityTotal()
		if pl != nil {
			// Match the broker's bound at each observed valuation.
			basis := math.Max(0, math.Min(dayStartEquity, e))
			if math.IsInf(e, 0) {
				basis = 0
			}
			if basis != proactiveBasis {
				pl.SetSessionBudget(curDay, p.Risk.MaxDailyLoss, basis)
				proactiveBasis = basis
			}
		}
		if e > peak {
			peak = e
		} else if peak > 0 {
			if dd := (peak - e) / peak; dd > maxDD {
				maxDD = dd
			}
		}
		if peak > 0 {
			riskAudit.PeakEquity = peak
			riskAudit.ObservedDrawdown = math.Max(0, (peak-e)/peak)
			if p.Risk.MaxDrawdown > 0 && riskAudit.ObservedDrawdown >= p.Risk.MaxDrawdown {
				if !drawdownHalted {
					riskAudit.FirstHaltAt = riskAt
				}
				drawdownHalted = true
				riskAudit.DrawdownHalted = true
			}
		}
	}
	// Rejected-signal scenarios use signal prices and modeled costs. Orders
	// below use priceModel and their own execution clock and constraints.
	buyFill := func(price float64) float64 {
		return p.Cost.FillPrice(price*(1+p.BuyBias), true)
	}
	sellFill := func(price float64) float64 {
		return p.Cost.FillPrice(price*(1-p.SellBias), false)
	}
	var rejected *basketRejectedTracker
	if pl != nil {
		rejected = newBasketRejectedTracker(p.Cost.CommissionPct, buyFill, sellFill)
	}
	startRejected := func(group *rejectedGroup, ticker string, index int, long bool, entry, stopDist float64) {
		at := barReady(index, 0)
		if intervalOf[ticker] <= 0 || dayOf(at) != dayOf(bars[index].t) {
			at = time.Time{}
		}
		group.start(ticker, at, long, entry, stopDist, p.Risk.PerTradeRisk*equityTotal())
	}

	// counts — число одновременных длинных и коротких позиций.
	counts := func() (int, int) {
		lo, sh := 0, 0
		for _, st := range positions {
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
	aiOf := func(st *bpos) (float64, bool) {
		if len(st.candles) == 0 {
			return 0, false
		}
		idx := len(st.candles) - 1
		bs, ok := aiByTk[st.ticker]
		if !ok || idx < 0 || idx >= len(bs) {
			return 0, false
		}
		value := bs[idx]
		if math.IsNaN(value) || math.IsInf(value, 0) || value < -1 || value > 1 {
			return 0, false
		}
		return value, true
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
	evalSet := func(st *bpos) (strategy.Signal, float64, map[string]bool, uint8, []strategy.Result) {
		cs := st.candles
		if cb, ok := cachedBar(st); ok {
			var sig strategy.Signal
			switch cb.Sig {
			case 1:
				sig = strategy.Buy
			case 2:
				sig = strategy.Sell
			}
			fired := map[string]bool{"отскок-уровень": cb.Bounce, "ложный-пробой": cb.Bounce}
			return sig, cb.Score, fired, cb.NStrongBuy, nil
		}
		if p.EvalWindow > 0 && len(cs) > p.EvalWindow {
			cs = cs[len(cs)-p.EvalWindow:]
		}
		if timed {
			// Same source-clock prefix used by the cache. Physical execution
			// bars and future source bars never enter the session strategy.
			window := sessionSource[st.ticker][:len(st.candles)]
			if p.EvalWindow > 0 && len(window) > p.EvalWindow {
				window = window[len(window)-p.EvalWindow:]
			}
			d := timedStrategy.EvaluateClosed(window, signalIntervalOf[st.ticker])
			return d.Signal, d.Score, nil, 0, nil
		}
		if setOf != nil {
			rs := setOf.EvaluateAll(cs)
			sig, score, _ := setOf.AggregateFrom(rs)
			var votes uint8
			if p.MinTechnicalBuyVotes > 0 && sig == strategy.Buy {
				for _, r := range rs {
					if strongTechnicalBuy(r) {
						votes++
					}
				}
			}
			var fullResults []strategy.Result
			// Conflict checks use the full prefix even when the signal uses a shorter window.
			if len(cs) == len(st.candles) {
				fullResults = rs
			}
			return sig, score, setOf.FiredMapFrom(rs), votes, fullResults
		}
		sig, _, score := strategy.Evaluate(ind, cs)
		return sig, score, nil, 0, nil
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
		if st.rvol < 1.2 {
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
	settleTrim := func(st *bpos, targetQty, fill float64, barIdx int, observedAt time.Time) {
		// Если ребаланс ужимает позицию до нуля, это фактическое закрытие:
		// фиксируем сделку и сбрасываем состояние, как при обычном выходе.
		if targetQty <= 0 && st.qty != 0 {
			settleClose(st, fill, barIdx, observedAt)
			return
		}
		if st.qty > 0 && targetQty < float64(st.qty) && targetQty >= 0 {
			sell := float64(st.qty) - targetQty
			realized := (fill-st.avg)*sell - st.avg*sell*p.Cost.CommissionPct - fill*sell*p.Cost.CommissionPct
			st.realized += realized
			st.comm += fill * sell * p.Cost.CommissionPct
			cash += fill*sell - fill*sell*p.Cost.CommissionPct
			turnover += fill * sell
			if pl != nil {
				pl.OnRealized(realized + st.avg*sell*p.Cost.CommissionPct)
			}
			st.qty = int(targetQty)
			return
		}
		if st.qty < 0 && targetQty < float64(-st.qty) && targetQty >= 0 {
			cover := float64(-st.qty) - targetQty
			realized := (st.avg-fill)*cover - st.avg*cover*p.Cost.CommissionPct - fill*cover*p.Cost.CommissionPct
			st.realized += realized
			st.comm += fill * cover * p.Cost.CommissionPct
			// Частичное покрытие высвобождает маржу по закрытой части. Входная комиссия
			// этой части уже была списана, поэтому в денежный поток добавляем ее обратно.
			inComm := st.avg * cover * p.Cost.CommissionPct
			cash += st.avg*cover/shortLeverageOf(p) + realized + inComm
			turnover += fill * cover
			if pl != nil {
				pl.OnRealized(realized + st.avg*cover*p.Cost.CommissionPct)
			}
			st.qty = -int(targetQty)
		}
	}
	// trimPortfolio queues reductions from the previous observed close on a
	// session rollover. It never fabricates a fill at the end of the dataset.
	// Каждая позиция,
	// чья доля депозита превышает maxBasketShare·TrimThresh, режется к целевому весу.
	trimPortfolio := func() {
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
		for _, st := range positions {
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
			l := lotOf[st.ticker]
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
			requestExit(st, int(math.Max(0, targetQty)), "scheduled_rebalance")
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
	entryScale := func(at time.Time) float64 {
		if p.FixedEntryScale > 0 {
			return p.FixedEntryScale
		}
		if p.AdvStreak > 0 && p.AdvScale > 0 && p.AdvScale < 1 && streakAt(at) >= p.AdvStreak {
			return p.AdvScale
		}
		return 1
	}
	longOrderShare := p.Risk.MaxPosShare
	if p.MaxLongOrderCapitalShare > 0 && (longOrderShare == 0 || p.MaxLongOrderCapitalShare < longOrderShare) {
		longOrderShare = p.MaxLongOrderCapitalShare
	}
	capLongOrder := func(shares int, equity, price float64) int {
		if p.MaxLongOrderCapitalShare == 0 {
			return shares
		}
		if !finiteBasketValue(equity) || equity <= 0 || !finiteBasketValue(price) || price <= 0 {
			return 0
		}
		budget := equity * longOrderShare
		if float64(shares)*price <= budget {
			return shares
		}
		shares = int(budget / price)
		if float64(shares)*price > budget {
			shares--
		}
		return shares
	}
	// Candidates contain only signal-time information. Execution waits for this
	// instrument's own subsequent observed open, with fresh risk/cash/lot checks.
	type pendingEntry struct {
		ticker                           string
		isShort                          bool
		shares                           int
		requestedShares                  int
		fill                             float64
		priceEvidence                    *BasketPriceEvidence
		stopDist                         float64
		atrFrac                          float64 // ATR(14)/цена на баре сигнала (для ATRTakeK)
		score                            float64
		netRank                          float64
		barIdx                           int
		signalBar                        int
		signalScale                      float64
		executionScale                   float64
		capitalScale                     float64
		aiScore                          float64           // сила сигнала нейросети на входе (0 — технический вход)
		trial                            bool              // пробный вход при блокировке адаптацией (размер урезан)
		branch                           *proactive.Branch // ветка контура, разрешившая вход (nil — нет)
		planMul                          float64           // итоговый множитель размера контура (1 — полный)
		liquidityRequest                 int
		priceBound, fixedStop, fixedTake float64
		reservedCash                     float64
		additionalFill                   bool
	}
	entryDeadline := func(cand pendingEntry) time.Time {
		if len(positionDeadlines) == 0 {
			return time.Time{}
		}
		return positionDeadlines[basketDeadlineKey{cand.ticker, barReady(cand.signalBar, 0).UTC()}]
	}
	entryDeadlineReached := func(cand pendingEntry, at time.Time) bool {
		due := entryDeadline(cand)
		return !due.IsZero() && !at.Before(due)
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
	type workingEntry struct {
		candidate pendingEntry
		audit     BasketExecutionOrder
		perShare  float64
	}
	workingEntries := map[string]*workingEntry{}
	orderByID := map[int]*workingEntry{}
	var orderHistory []*workingEntry
	reservedCash := 0.
	cancelWorkingEntry = func(ticker, reason string, at time.Time) {
		order := workingEntries[ticker]
		if order == nil {
			return
		}
		reservedCash -= float64(order.audit.Remaining) * order.perShare
		if math.Abs(reservedCash) < 1e-8 {
			reservedCash = 0
		}
		order.audit.Cancelled += order.audit.Remaining
		order.audit.Remaining = 0
		order.audit.Status, order.audit.Reason, order.audit.ClosedAt = "CANCELLED", reason, at
		delete(workingEntries, ticker)
	}
	recheckWorkingEntryRisk := func(at time.Time) {
		if len(workingEntries) == 0 {
			return
		}
		var reason string
		switch {
		case dayHalted || drawdownHalted:
			reason = "risk_halt_cancelled_entry"
		case pl != nil && pl.WorkingEntryRiskReason() != "":
			reason = "proactive_working_entry_budget"
		}
		equity := equityTotal()
		scale := entryScale(at)
		for _, pos := range positions {
			order := workingEntries[pos.ticker]
			if order == nil {
				continue
			}
			if reason != "" {
				cancelWorkingEntry(pos.ticker, reason, at)
				continue
			}
			// Test every commitment at the observed portfolio valuation. A
			// position cap includes fills, while an order cap covers the remainder.
			remaining := float64(order.audit.Remaining)
			price := order.audit.PriceBound
			notional := remaining * price
			if (remaining+float64(pos.qty))*price > p.Risk.MaxPosShare*equity+1e-8 ||
				p.MaxLongOrderCapitalShare > 0 && notional > p.MaxLongOrderCapitalShare*equity {
				cancelWorkingEntry(pos.ticker, "remaining_entry_exceeds_current_limits", at)
				continue
			}
			// A settled loss on any ticker can shrink the budget for this
			// remainder, including when its own tape has no new candle.
			remainingScale := scale
			if order.candidate.trial {
				remainingScale *= p.AdvTrialSize
			}
			if scale < order.candidate.executionScale && notional > equity*longOrderShare*remainingScale {
				cancelWorkingEntry(pos.ticker, "loss_streak_reduced_entry_budget", at)
			} else if sealedScale := order.candidate.capitalScale; sealedScale < 1 && notional > equity*longOrderShare*sealedScale {
				cancelWorkingEntry(pos.ticker, "remaining_entry_exceeds_current_limits", at)
			}
		}
	}
	entryCounts := map[string]int{}
	entryDayKey := func(cand pendingEntry) string { return cand.ticker + "|" + dayOf(bars[cand.barIdx].t) }
	acceptedEntries := map[string]int{}
	recordEntryAdmission := func(cand pendingEntry) {
		if p.MaxAcceptedEntriesDay <= 0 && pl == nil {
			return
		}
		day := dayOf(bars[cand.barIdx].t)
		if p.MaxAcceptedEntriesDay > 0 {
			acceptedEntries[day]++
		}
		if pl != nil {
			pl.RecordAdmission(day, cand.ticker, cand.branch, true)
		}
	}
	noteEntry := func(cand pendingEntry, reason string, shares int) {
		if reason == "filled" {
			if !cand.additionalFill {
				entryCounts[entryDayKey(cand)]++
				entryAudit.Filled++
			}
			priceAudit.record(cand.priceEvidence, shares)
		} else {
			entryAudit.Rejected[reason]++
		}
		if p.EntryJournal {
			e := BasketEntryEvent{Ticker: cand.ticker, SignalBar: cand.signalBar,
				SignalBarBegin: barBegin(cand.signalBar), ExecutionBar: cand.barIdx,
				RequestedShares: cand.requestedShares, Shares: shares, Price: cand.fill, Reason: reason, PriceEvidence: cand.priceEvidence}
			if p.FixedEntryScale > 0 || p.AdvStreak > 0 {
				e.SignalScale, e.ExecutionScale = cand.signalScale, cand.executionScale
			}
			if cand.barIdx >= 0 {
				e.ExecutionBarBegin = bars[cand.barIdx].t
				if p.Liquidity != nil {
					e.RequestAt = e.ExecutionBarBegin
					e.AvailableAt = e.RequestAt.Add(time.Duration(intervalOf[cand.ticker]) * time.Minute)
					if dualClock && cand.liquidityRequest != 0 {
						e.RequestID = cand.liquidityRequest
						e.RequestAt = orderByID[cand.liquidityRequest].audit.RequestAt
					}
				}
			}
			entryEvents = append(entryEvents, e)
		}
	}
	turnoverDay := func(at time.Time) time.Time {
		if p.ObservedTurnoverCurrency != "" {
			return basketObservedTurnoverDay(at)
		}
		return at.Truncate(24 * time.Hour)
	}
	entryFitsTurnover := func(cand pendingEntry, price float64) bool {
		if p.MaxOrderShare <= 0 {
			return true
		}
		st := stOf[cand.ticker]
		var daily float64
		if turnoverDay(bars[cand.barIdx].t).Equal(st.lastDay) {
			daily = st.dayTurn
		}
		// Use the sized order and only turnover observed before submission.
		if basketOrderTurnoverBlocked(p, daily, float64(cand.shares)*price) {
			noteEntry(cand, "order_turnover_share", 0)
			return false
		}
		return true
	}
	// Submission and observation are separate phases on the already-validated
	// aligned source clock. Current H/L/C/V are never read by reserveEntry.
	windowEntries := map[int]pendingEntry{}
	windowCapacity, windowUsed := map[int]int{}, map[int]int{}
	consumeWindowCapacity := func(index, shares int) bool {
		if participationBudget != nil {
			if err := participationBudget.Consume(bars[index].k, bars[index].t, shares); err != nil {
				participationFailure = err.Error()
				return false
			}
		}
		windowUsed[index] += shares
		return true
	}
	liquidityOpen := false
	newLiquidityRequest := func(r BasketLiquidityRequest) int {
		liquidityAudit.RequestedOrders++
		r.ID = liquidityAudit.RequestedOrders
		if p.EntryJournal {
			liquidityAudit.Requests = append(liquidityAudit.Requests, r)
		}
		return r.ID
	}
	noteLiquidityAttempt := func(a BasketLiquidityAttempt) {
		liquidityAudit.ObservedAttempts++
		if p.EntryJournal {
			liquidityAudit.Attempts = append(liquidityAudit.Attempts, a)
		}
	}
	settleEntry := func(cand pendingEntry) {
		st := stOf[cand.ticker]
		st.lastEntryFill = bars[cand.barIdx].t
		if p.Liquidity != nil {
			st.lastEntryFill = barReady(cand.barIdx, 0)
		}
		notional := cand.fill * float64(cand.shares)
		fee := notional * p.Cost.CommissionPct
		if cand.additionalFill {
			// All additions belong to the same still-working entry order. Any
			// reduction cancels that order first, so no closed shares re-enter.
			st.avg = (st.avg*float64(st.qty) + notional) / float64(st.qty+cand.shares)
			st.qty += cand.shares
			st.opened += cand.shares
			st.comm += fee
			st.lastBuyLocal = bars[cand.barIdx].instrumentIndex
			cash -= notional + fee
			turnover += notional
			if pl != nil {
				pl.OnRealized(-fee)
			}
			noteEntry(cand, "filled", cand.shares)
			return
		}
		st.qty = cand.shares
		if cand.isShort {
			st.qty = -cand.shares
			cash -= notional/shortLeverageOf(p) + fee
		} else {
			cash -= notional + fee
		}
		turnover += notional
		st.avg, st.lastBuy, st.openBar, st.signalBar = cand.fill, cand.barIdx, cand.barIdx, cand.signalBar
		st.exitAt = entryDeadline(cand)
		st.lastBuyLocal = bars[cand.barIdx].instrumentIndex
		st.openT = len(st.candles)
		st.opened, st.realized, st.comm = cand.shares, 0, fee
		st.stop, st.take = cand.fill*(1-cand.stopDist), cand.fill*(1+takeDistOf(cand))
		if cand.isShort {
			st.stop, st.take = cand.fill*(1+cand.stopDist), cand.fill*(1-takeDistOf(cand))
		}
		if p.Liquidity != nil {
			st.stop, st.take = cand.fixedStop, cand.fixedTake
		}
		st.scaled, st.winPeak, st.s2Scaled, st.s2Peak = false, 0, false, 0
		st.entryScore, st.entryAI, st.planMul = cand.score, cand.aiScore != 0, cand.planMul
		if pl != nil {
			pl.OnRealized(-fee)
		}
		if cand.branch != nil {
			st.branchID, st.branch = cand.branch.ID, cand.branch
			st.brPeak, st.brAtrFrac, st.brEntryBar, st.brLong = cand.fill, cand.atrFrac, cand.barIdx, !cand.isShort
			st.brEntrySourceCount = len(st.candles)
		}
		noteEntry(cand, "filled", cand.shares)
	}
	reserveEntry := func(cand pendingEntry) bool {
		c := p.Liquidity
		st := stOf[cand.ticker]
		ob := bars[cand.barIdx]
		lot := lotOf[cand.ticker]
		forecast := 0
		if participationBudget != nil {
			forecast, _ = participationBudget.ForecastCapacity(cand.ticker, ob.t)
		} else if st.lastBar >= 0 && bars[st.lastBar].t.Add(time.Duration(intervalOf[cand.ticker])*time.Minute).Equal(ob.t) {
			forecast = windowLimit.shares(float64(bars[st.lastBar].volume), lot)
		}
		if cand.shares > forecast {
			cand.shares = forecast
		}
		bound, failure := priceModel.entryLimit(cand.ticker, ob.t, cand.fill, c.EntryPriceBoundPct, !cand.isShort)
		if failure != "" {
			priceAudit.FailedPrices[failure]++
			noteEntry(cand, failure, 0)
			return false
		}
		cand.priceBound = bound
		cand.fixedStop, cand.fixedTake = cand.fill*(1-cand.stopDist), cand.fill*(1+takeDistOf(cand))
		perShare := cand.priceBound * (1 + p.Cost.CommissionPct)
		riskDistance := cand.priceBound - cand.fixedStop
		posPrice := cand.priceBound
		posShare := longOrderShare
		side := "BUY"
		if cand.isShort {
			side = "SELL"
			cand.fixedStop, cand.fixedTake = cand.fill*(1+cand.stopDist), cand.fill*(1-takeDistOf(cand))
			riskDistance = cand.fixedStop - cand.priceBound
			perShare = cand.fill/shortLeverageOf(p) + cand.fill*p.Cost.CommissionPct
			posPrice = cand.fill
			posShare = p.Risk.MaxShortShare
		}
		available := math.Max(0, cash-reservedCash)
		eq := equityTotal()
		if riskDistance <= 0 || !finiteBasketValue(riskDistance) || !finiteBasketValue(cand.fixedStop) || !finiteBasketValue(cand.fixedTake) || cand.fixedStop <= 0 || cand.fixedTake < 0 || cand.priceBound <= 0 || perShare <= 0 {
			noteEntry(cand, "invalid_liquidity_entry_bound", 0)
			return false
		}
		positionBudget := eq * posShare
		if cand.capitalScale < 1 {
			positionBudget *= cand.capitalScale
			posPrice = math.Max(posPrice, cand.priceBound)
		}
		cap := math.Min(available/perShare, math.Min(p.Risk.PerTradeRisk*eq/riskDistance, positionBudget/posPrice))
		if float64(cand.shares) > cap {
			cand.shares = int(cap)
		}
		if cand.capitalScale < 1 && float64(cand.shares)*posPrice > positionBudget {
			cand.shares--
		}
		cand.shares -= cand.shares % lot
		if cand.shares <= 0 {
			noteEntry(cand, "liquidity_prior_capacity_or_reserved_risk", 0)
			return false
		}
		// The minimum applies to the rounded order at submission. An
		// execution may fill fewer shares or at a better price.
		if p.MinPositionRub > 0 && cand.priceBound*float64(cand.shares) < p.MinPositionRub {
			noteEntry(cand, "minimum_position", 0)
			return false
		}
		if !entryFitsTurnover(cand, cand.priceBound) {
			return false
		}
		cand.reservedCash = float64(cand.shares) * perShare
		kind, duration := "entry_ioc", intervalOf[cand.ticker]
		if dualClock {
			kind, duration = "entry_ttl", c.EntryTTLMinutes
		}
		expiresAt := ob.t.Add(time.Duration(duration) * time.Minute)
		var limitTick, limitMetadataID string
		if cand.priceEvidence != nil {
			limitTick, limitMetadataID = cand.priceEvidence.Tick, cand.priceEvidence.MetadataID
		}
		cand.liquidityRequest = newLiquidityRequest(BasketLiquidityRequest{Ticker: cand.ticker, Side: side, Kind: kind, WindowBegin: ob.t,
			WindowEnd: expiresAt, RequestAt: ob.t, Requested: cand.requestedShares, Submitted: cand.shares,
			LimitTick: limitTick, LimitMetadataID: limitMetadataID,
			PriceBound: cand.priceBound, Stop: cand.fixedStop, Take: cand.fixedTake, CashReserved: cand.reservedCash})
		if dualClock {
			order := &workingEntry{candidate: cand, perShare: perShare, audit: BasketExecutionOrder{ID: cand.liquidityRequest, Ticker: cand.ticker,
				Status: "WORKING", SignalAt: barReady(cand.signalBar, 0), RequestAt: ob.t, ExpiresAt: expiresAt,
				Submitted: cand.shares, Remaining: cand.shares, PriceBound: cand.priceBound, Stop: cand.fixedStop, Take: cand.fixedTake}}
			order.audit.LimitTick, order.audit.LimitMetadataID = limitTick, limitMetadataID
			workingEntries[cand.ticker], orderByID[cand.liquidityRequest] = order, order
			orderHistory = append(orderHistory, order)
		}
		reservedCash += cand.reservedCash
		liquidityAudit.MaximumReservedCash = math.Max(liquidityAudit.MaximumReservedCash, reservedCash)
		windowEntries[cand.barIdx] = cand
		recordEntryAdmission(cand)
		return true
	}
	// executeEntries отбирает кандидатов по силе сигнала и исполняет их. Топ-N
	// считается отдельно для лонгов и шортов; при нехватке капитала приоритет
	// получает более сильное направление, а не просто лонг.
	var updateDayHalted func()
	executeEntries := func(cands []pendingEntry) {
		if len(cands) == 0 {
			return
		}
		// Сравниваем силу направления: для шорта более отрицательный балл сильнее.
		// Иначе все лонги всегда стоят перед шортами даже при слабом балле.
		strength := func(c pendingEntry) float64 {
			if p.MinForecastNetReturn != nil || p.EntryQuality != nil && p.EntryQuality.Rule == "net_expectation" {
				return c.netRank
			}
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
		if dualClock {
			for ticker := range workingEntries {
				if stOf[ticker].qty == 0 {
					existingLong++ // a working unfilled order reserves a position slot
				}
			}
		}
		longUsed, shortUsed := 0, 0
		for _, cand := range cands {
			spendable := cash
			if p.Liquidity != nil {
				spendable = math.Max(0, cash-reservedCash)
			}
			observeEquity()
			updateDayHalted()
			st := stOf[cand.ticker]
			if dualClock && workingEntries[cand.ticker] != nil {
				noteEntry(cand, "entry_order_already_working", 0)
				continue
			}
			if drawdownHalted {
				noteEntry(cand, "maximum_drawdown_halt", 0)
				continue
			}
			if st == nil || st.qty != 0 {
				noteEntry(cand, "position_not_flat", 0)
				continue
			}
			if p.MaxEntriesPerTickerDay > 0 && entryCounts[entryDayKey(cand)] >= p.MaxEntriesPerTickerDay {
				noteEntry(cand, "ticker_day_entry_limit", 0)
				continue
			}
			if p.MaxAcceptedEntriesDay > 0 && acceptedEntries[dayOf(bars[cand.barIdx].t)] >= p.MaxAcceptedEntriesDay {
				noteEntry(cand, "daily_accepted_entry_limit", 0)
				continue
			}
			if p.MaxDailyLosingCloses > 0 && dailyLosingCloses[dayOf(bars[cand.barIdx].t)] >= p.MaxDailyLosingCloses {
				noteEntry(cand, "daily_losing_closes_limit", 0)
				continue
			}
			if dayHalted {
				noteEntry(cand, "daily_loss_halt", 0)
				continue
			}
			if guard := exitProgress.check(bars[cand.barIdx].t, stOf, "entry_submission"); !guard.Allow {
				noteEntry(cand, guard.Reason, 0)
				continue
			}
			if math.IsNaN(cand.fill) || math.IsInf(cand.fill, 0) || cand.fill <= 0 {
				noteEntry(cand, "invalid_execution_price", 0)
				continue
			}
			local := bars[cand.barIdx].instrumentIndex
			if reason := st.elapsedCooldown(bars[cand.barIdx].t, p.EntryCooldownTime, p.LossCooldownTime); reason != "" {
				noteEntry(cand, reason, 0)
				continue
			}
			if p.Cooldown > 0 && st.lastBuyLocal >= 0 && local-st.lastBuyLocal < p.Cooldown {
				noteEntry(cand, "entry_cooldown", 0)
				continue
			}
			if p.LossCooldown > 0 && st.lastLossLocal >= 0 && local-st.lastLossLocal < p.LossCooldown {
				noteEntry(cand, "loss_cooldown", 0)
				continue
			}
			blocked, trialNow := adaptiveBlocked(st, cand.score)
			if blocked {
				noteEntry(cand, "adaptive_ticker_block", 0)
				continue
			}
			if (trialNow || cand.trial) && !(p.AdvTrialSize > 0 && p.AdvTrialSize < 1) {
				noteEntry(cand, "adaptive_trial_size_missing", 0)
				continue
			}
			if pl != nil {
				if ok, _ := pl.EntryBudgetAllowed(); !ok {
					noteEntry(cand, "proactive_execution_budget", 0)
					continue
				}
			}
			// The actual open may gap beyond the signal-time position/risk cap.
			cap, _ := rk.PositionSize(cand.fill, cand.stopDist, spendable, equityTotal())
			if cand.isShort {
				cap, _ = rk.ShortSize(cand.fill, cand.stopDist, spendable, equityTotal())
			} else {
				cap = capLongOrder(cap, equityTotal(), cand.fill)
			}
			if cand.shares > cap {
				cand.shares = cap
			}
			nowScale := entryScale(bars[cand.barIdx].t)
			priorScale := cand.signalScale
			if priorScale <= 0 {
				priorScale = 1
			}
			reduction := math.Min(1, nowScale/priorScale)
			if trialNow && !cand.trial {
				reduction *= p.AdvTrialSize
			}
			cand.shares = int(float64(cand.shares) * reduction)
			adaptiveCap := float64(cap) * nowScale
			if trialNow {
				adaptiveCap *= p.AdvTrialSize
			}
			if cand.shares > int(adaptiveCap) {
				cand.shares = int(adaptiveCap)
			}
			cand.executionScale = math.Min(nowScale, priorScale)
			cand.capitalScale = cand.executionScale
			cand.trial = trialNow || cand.trial
			if cand.trial {
				cand.capitalScale *= p.AdvTrialSize
			}

			if cand.isShort {
				if p.MaxShorts > 0 && existingShort+shortUsed >= p.MaxShorts {
					noteEntry(cand, "position_count_limit", 0)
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
				if affordable := int(spendable / perShare); cand.shares > affordable {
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
				cand.shares -= cand.shares % l
				if cand.shares <= 0 {
					noteEntry(cand, "risk_cash_or_lot_limit", 0)
					continue
				}
				if p.Liquidity == nil && p.MinPositionRub > 0 && cand.fill*float64(cand.shares) < p.MinPositionRub {
					noteEntry(cand, "minimum_position", 0)
					continue
				}
				notional := cand.fill * float64(cand.shares)
				margin := notional / lev
				entryComm := notional * p.Cost.CommissionPct
				if spendable <= 0 || margin+entryComm > spendable {
					noteEntry(cand, "insufficient_cash", 0)
					continue
				}
				if p.Liquidity != nil {
					if reserveEntry(cand) {
						shortUsed++
					}
				} else if entryFitsTurnover(cand, cand.fill) {
					recordEntryAdmission(cand)
					settleEntry(cand)
					shortUsed++
				}
				continue
			}
			if p.MaxPositions > 0 && existingLong+longUsed >= p.MaxPositions {
				noteEntry(cand, "position_count_limit", 0)
				continue
			}
			// Для лонга тоже оставляем место на комиссию: ужимаем объем к бюджету,
			// а не пропускаем целый сигнал из-за небольшой нехватки средств.
			longLot := lotOf[cand.ticker]
			if longLot < 1 {
				longLot = 1
			}
			longPerShare := cand.fill * (1 + p.Cost.CommissionPct)
			if affordable := int(spendable / longPerShare); cand.shares > affordable {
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
			cand.shares -= cand.shares % longLot
			if cand.shares <= 0 {
				noteEntry(cand, "risk_cash_or_lot_limit", 0)
				continue
			}
			if p.Liquidity == nil && p.MinPositionRub > 0 && cand.fill*float64(cand.shares) < p.MinPositionRub {
				noteEntry(cand, "minimum_position", 0)
				continue
			}
			if spendable <= 0 || cand.fill*float64(cand.shares)*(1+p.Cost.CommissionPct) > spendable {
				noteEntry(cand, "insufficient_cash", 0)
				continue
			}
			if p.Liquidity != nil {
				if reserveEntry(cand) {
					longUsed++
				}
			} else if entryFitsTurnover(cand, cand.fill) {
				recordEntryAdmission(cand)
				settleEntry(cand)
				longUsed++
			}
		}
	}

	// updateDayHalted пересчитывает дневной circuit breaker после любого закрытия.
	// Без вызова после стопа убыток одного тикера блокировал входы только со
	// следующего бара, а другие бумаги успевали войти в том же баре.
	updateDayHalted = func() {
		if p.Risk.MaxDailyLoss <= 0 || dayStartEquity <= 0 {
			return
		}
		eqNow := equityTotal()
		lossLimit := dayStartEquity * (1 - p.Risk.MaxDailyLoss)
		if eqNow <= lossLimit {
			dayHalted = true
		}
	}

	type windowExit struct {
		target, decisionBar int
		reason              string
		request             BasketLiquidityRequest
	}
	windowExits := map[int]windowExit{}
	exitObserved := map[int]bool{}
	entryBrackets := map[int]pendingEntry{}
	retainExit := func(st *bpos, target, executionBar, decisionBar int, reason string) {
		if old, ok := pendingExits[st.ticker]; ok && old.EntryBar == st.openBar && old.Target <= target {
			return
		}
		if decisionBar < 0 {
			decisionBar = executionBar
		}
		pendingExits[st.ticker] = BasketPendingExit{Ticker: st.ticker, EntryBar: st.openBar, DecisionBar: decisionBar, Target: target, Reason: reason,
			ReadyAt: bars[executionBar].t.Add(time.Duration(intervalOf[st.ticker]) * time.Minute)}
		exitAudit.Queued++
	}
	finishExit := func(st *bpos, target int, reference float64, executionBar, decisionBar int, reason string) {
		if st == nil || st.qty == 0 || target >= int(math.Abs(float64(st.qty))) {
			return
		}
		ob := bars[executionBar]
		end := ob.t.Add(time.Duration(intervalOf[st.ticker]) * time.Minute)
		known := ob.t
		if p.Liquidity != nil && !liquidityOpen {
			known = end
		}
		entryBar := st.openBar
		exitProgress.request(st.ticker, entryBar, target, int(math.Abs(float64(st.qty))), reason, known, known)
		calendarDecision := basketExecutionWindow(p, st.ticker, ob.t, end)
		if !calendarDecision.Allowed {
			if dualClock {
				cancelWorkingEntry(st.ticker, "calendar_reduction_pending", known)
			}
			retainExit(st, target, executionBar, decisionBar, reason)
			remaining := int(math.Abs(float64(st.qty)))
			exitProgress.attempt(st.ticker, entryBar, remaining, remaining, known, calendarDecision.Reason)
			exitAudit.Deferred[calendarDecision.Reason]++
			calendarAudit.note(st.ticker, "reduction_deferred", ob.t, end, known, calendarDecision)
			return
		}
		calendarAction := "reduction_admission"
		if p.Liquidity != nil && !liquidityOpen {
			calendarAction = "reduction_confirmation"
		}
		calendarAudit.note(st.ticker, calendarAction, ob.t, end, known, calendarDecision)
		if p.Liquidity != nil {
			before := int(math.Abs(float64(st.qty)))
			if before == 0 || target >= before {
				return
			}
			if dualClock {
				at := bars[executionBar].t
				if !liquidityOpen {
					at = barReady(executionBar, 0)
				}
				cancelWorkingEntry(st.ticker, "protective_or_scheduled_reduction", at)
			}
			if exitObserved[executionBar] {
				// A stop observed after an earlier partial reduction upgrades
				// its persistent target even when this window is exhausted.
				retainExit(st, target, executionBar, decisionBar, reason)
				return
			}
			ob := bars[executionBar]
			side := "SELL"
			if st.qty < 0 {
				side = "BUY"
			}
			request, ok := windowExits[executionBar]
			if !ok {
				r := BasketLiquidityRequest{Ticker: st.ticker, Side: side, Kind: "exit_persistent", Reason: reason, WindowBegin: ob.t,
					WindowEnd: ob.t.Add(time.Duration(intervalOf[st.ticker]) * time.Minute), RequestAt: ob.t, Requested: before - target, Submitted: before - target}
				if parent, attached := entryBrackets[executionBar]; attached {
					r.ParentRequestID = parent.liquidityRequest
					r.Requested = parent.shares
					r.Submitted = parent.shares
					r.Kind = "attached_stop"
					if dualClock {
						r.Requested = orderByID[parent.liquidityRequest].audit.Submitted
						r.Submitted = r.Requested
					}
				}
				r.ID = newLiquidityRequest(r)
				request = windowExit{target: target, decisionBar: decisionBar, reason: reason, request: r}
				windowExits[executionBar] = request
			}
			if liquidityOpen {
				return
			}
			exitObserved[executionBar] = true
			// Market-like adverse-window proxy. No limit/queue fill is inferred
			// from a target touch. All exit sides consume the same capacity.
			reference = ob.low
			if st.qty < 0 {
				reference = ob.high
			}
			pricing, failure := priceModel.at(st.ticker, ob.t, reference, st.qty < 0)
			capacity := windowCapacity[executionBar]
			used := windowUsed[executionBar]
			q := before - target
			if q > request.request.Submitted {
				q = request.request.Submitted
			}
			if q > capacity-used {
				q = capacity - used
			}
			q -= q % lotOf[st.ticker]
			why := "filled"
			if failure != "" {
				q = 0
				why = failure
				priceAudit.FailedPrices[failure]++
			} else if q <= 0 {
				q = 0
				why = "window_capacity_exhausted"
			}
			price := 0.
			if q > 0 && !consumeWindowCapacity(executionBar, q) {
				q = 0
				why = "participation_state_rejected"
			}
			if q > 0 {
				price = pricing.Price
				settleTrim(st, float64(before-q), price, executionBar, end)
				priceAudit.record(pricing, q)
				exitAudit.Filled++
			}
			remaining := int(math.Abs(float64(st.qty)))
			exitProgress.attempt(st.ticker, entryBar, before, remaining, end, why)
			if remaining > target {
				retainExit(st, target, executionBar, decisionBar, reason)
				exitAudit.Deferred["partial_or_unfilled_exit"]++
				if q > 0 {
					liquidityAudit.PartialExits++
				}
			} else {
				delete(pendingExits, st.ticker)
			}
			noteLiquidityAttempt(BasketLiquidityAttempt{RequestID: request.request.ID, Ticker: ob.k, Side: side, Kind: request.request.Kind, Reason: why, WindowBegin: ob.t,
				AvailableAt: request.request.WindowEnd, ObservedVolume: ob.volume, WindowCapacity: capacity, UsedBefore: used, Submitted: request.request.Submitted, Filled: q, Remaining: remaining, Price: price})
			if p.EntryJournal {
				status := "deferred"
				if q > 0 {
					status = "filled"
				}
				event := BasketExitEvent{Ticker: ob.k, EntryBar: st.openBar, DecisionBar: decisionBar, ExecutionBar: executionBar, ExecutionBarBegin: ob.t,
					Shares: q, Remaining: remaining, Price: price, PriceEvidence: pricing, Status: status, Reason: reason, Phase: "window_close", RequestAt: request.request.RequestAt, AvailableAt: request.request.WindowEnd}
				if decisionBar >= 0 {
					event.DecisionBarBegin = barBegin(decisionBar)
				}
				exitEvents = append(exitEvents, event)
			}
			observeEquity()
			updateDayHalted()
			return
		}
		pricing, priceFailure := priceModel.at(st.ticker, bars[executionBar].t, reference, st.qty < 0)
		if priceFailure != "" {
			remaining := int(math.Abs(float64(st.qty)))
			exitProgress.attempt(st.ticker, entryBar, remaining, remaining, known, priceFailure)
			exitAudit.Deferred[priceFailure]++
			priceAudit.FailedPrices[priceFailure]++
			if p.EntryJournal {
				event := BasketExitEvent{Ticker: st.ticker, EntryBar: st.openBar, DecisionBar: decisionBar,
					ExecutionBar: executionBar, ExecutionBarBegin: bars[executionBar].t,
					Remaining: int(math.Abs(float64(st.qty))), Status: "deferred", Reason: reason, Phase: "open", PriceEvidence: pricing}
				if reason == "standing_intrabar_stop" || reason == "standing_intrabar_take" {
					event.Phase = "intrabar"
				}
				if decisionBar >= 0 {
					event.DecisionBarBegin = barBegin(decisionBar)
				}
				exitEvents = append(exitEvents, event)
			}
			return
		}
		fill := pricing.Price
		before := st.qty
		if before < 0 {
			before = -before
		}
		if before == 0 || target >= before {
			return
		}
		event := BasketExitEvent{Ticker: st.ticker, EntryBar: st.openBar, DecisionBar: decisionBar,
			ExecutionBar: executionBar, ExecutionBarBegin: bars[executionBar].t,
			Shares: before - target, Remaining: target, Price: fill, Status: "filled", Reason: reason, Phase: "open", PriceEvidence: pricing}
		if reason == "standing_intrabar_stop" || reason == "standing_intrabar_take" {
			event.Phase = "intrabar"
		}
		if decisionBar >= 0 {
			event.DecisionBarBegin = barBegin(decisionBar)
		}
		if old, ok := pendingExits[st.ticker]; ok && decisionBar < 0 && (old.DecisionBar >= 0 || old.Reason != reason) {
			exitAudit.Superseded++
		}
		observedAt := ob.t
		if event.Phase == "intrabar" {
			observedAt = end
		}
		settleTrim(st, float64(target), fill, executionBar, observedAt)
		exitProgress.attempt(st.ticker, entryBar, before, target, known, "filled")
		priceAudit.record(pricing, before-target)
		observeEquity()
		delete(pendingExits, st.ticker)
		exitAudit.Filled++
		if p.EntryJournal {
			exitEvents = append(exitEvents, event)
		}
		updateDayHalted()
	}
	activatePositionDeadlines := func(at time.Time) {
		if len(positionDeadlines) == 0 {
			return
		}
		for _, pos := range positions {
			if order := workingEntries[pos.ticker]; order != nil && entryDeadlineReached(order.candidate, at) {
				cancelWorkingEntry(pos.ticker, "position_deadline_before_entry", at)
			}
			if pos.qty == 0 || pos.exitAt.IsZero() || at.Before(pos.exitAt) {
				continue
			}
			if old, exists := pendingExits[pos.ticker]; exists && old.EntryBar == pos.openBar {
				if old.Reason == basketDeadlineExitReason {
					continue
				}
				exitAudit.Superseded++
			}
			if dualClock {
				cancelWorkingEntry(pos.ticker, basketDeadlineExitReason, at)
			}
			pendingExits[pos.ticker] = BasketPendingExit{Ticker: pos.ticker, EntryBar: pos.openBar,
				DecisionBar: -1, Reason: basketDeadlineExitReason, ReadyAt: pos.exitAt}
			exitProgress.request(pos.ticker, pos.openBar, 0, max(pos.qty, -pos.qty), basketDeadlineExitReason, at, at)
			exitAudit.Queued++
			if p.EntryJournal {
				exitEvents = append(exitEvents, BasketExitEvent{Ticker: pos.ticker, EntryBar: pos.openBar,
					DecisionBar: -1, ExecutionBar: -1, RequestAt: at, AvailableAt: at, Remaining: max(pos.qty, -pos.qty),
					Status: "queued", Reason: basketDeadlineExitReason, Phase: "clock"})
			}
		}
	}
	// Open the entire timestamp group before exposing any of its close/high/low
	// or volume values. A foreign ticker's timestamp cannot execute a candidate.
	barTime := time.Time{}
	for i, b := range bars {
		if i > 0 && !b.t.Equal(barTime) {
			// All fills and marks from the preceding window are now visible.
			// Recheck risk before this opening can revalue the account.
			recheckWorkingEntryRisk(barReady(i-1, 0))
		}
		evaluated := evaluationContains(p.EvaluationWindow, b.t)
		if evaluation != nil {
			if evaluated {
				evaluation.EvaluationRows++
				if evaluation.FirstBegin.IsZero() {
					evaluation.FirstBegin = b.t
				}
				if ready := barReady(i, 0); ready.After(evaluation.LastAvailable) {
					evaluation.LastAvailable = ready
				}
			} else {
				evaluation.WarmupRows++
			}
		}
		st := stOf[b.k]
		if st == nil {
			st = &bpos{lastBuy: -1, lastLoss: -1, openBar: -1, lastBar: -1, lastBuyLocal: -1, lastLossLocal: -1, ticker: b.k}
			stOf[b.k] = st
			positions = append(positions, st)
		}
		day := dayOf(b.t)
		riskAt = b.t
		if day != curDay {
			// Observe the session rollover using previous marks. Reductions await
			// a real opening; missing intraday exits are explicit risk violations.
			trimPortfolio()
			dayStartEquity = equityTotal()
			dayHalted = false
			for _, pos := range positions {
				if p.Intraday && pos.qty != 0 && !hold[pos.ticker] && dayOf(bars[pos.openBar].t) != day {
					exitAudit.OvernightCarryViolations++
					dayHalted = true
				}
			}
			if pl != nil {
				rejected.expire("session_rollover")
				// Carry forward settled execution P/L for the next session's plan.
				proactiveBasis = dayStartEquity
				pl.SetSessionBudget(day, p.Risk.MaxDailyLoss, proactiveBasis)
				pl.SetPriorities(prioritiesBefore(day, dayAggs))
			}
			curDay = day
		}
		if evaluated {
			if day != lastEvaluationDay {
				eqSeries = append(eqSeries, equityTotal())
				if p.RecordSessionEquity {
					equityDates = append(equityDates, day)
				}
				if evaluation != nil {
					evaluation.ObservedDays++
				}
				lastEvaluationDay = day
			}
		}
		if !b.t.Equal(barTime) {
			barTime = b.t
			if p.Liquidity != nil {
				liquidityOpen = true
				reservedCash = 0
				if dualClock {
					for _, pos := range positions {
						if order := workingEntries[pos.ticker]; order != nil {
							reservedCash += float64(order.audit.Remaining) * order.perShare
						}
					}
					for _, pos := range positions {
						ticker := pos.ticker
						order := workingEntries[ticker]
						if order == nil {
							continue
						}
						if !b.t.Before(order.audit.ExpiresAt) {
							cancelWorkingEntry(ticker, "entry_ttl_expired", b.t)
						} else if p.Intraday && !hold[ticker] && dayOf(order.audit.RequestAt) != day {
							cancelWorkingEntry(ticker, "intraday_entry_expired", b.t)
						}
					}
				}
				windowEntries = map[int]pendingEntry{}
				windowExits = map[int]windowExit{}
				entryBrackets = map[int]pendingEntry{}
				windowCapacity = map[int]int{}
				windowUsed = map[int]int{}
				exitObserved = map[int]bool{}
			}
			activatePositionDeadlines(b.t)
			opens := map[string]int{}
			for j := i; j < len(bars) && bars[j].t.Equal(b.t); j++ {
				ob := bars[j]
				opens[ob.k] = j
				if pos := stOf[ob.k]; pos != nil && ob.open > 0 && !math.IsNaN(ob.open) && !math.IsInf(ob.open, 0) {
					pos.last = ob.open
				}
			}
			updateDayHalted()
			observeEquity()
			// Reductions and scheduled/gap exits precede fresh risk. Missing
			// prices retain the pending exit rather than inventing a fill.
			for j := i; j < len(bars) && bars[j].t.Equal(b.t); j++ {
				ob := bars[j]
				pos := stOf[ob.k]
				if pos == nil || pos.qty == 0 {
					continue
				}
				if ob.open <= 0 || math.IsNaN(ob.open) || math.IsInf(ob.open, 0) {
					if _, ok := pendingExits[ob.k]; ok {
						exitAudit.Deferred["missing_or_invalid_open"]++
					}
					continue
				}
				reason := ""
				if p.Intraday && !hold[ob.k] {
					if dayOf(bars[pos.openBar].t) != day {
						reason = "missed_intraday_session_exit"
					} else if basketCalendarExitDue(p, ob.k, ob.t) {
						reason = "calendar_session_exit"
					} else if intradayHardExitZone(ob.t) {
						reason = "scheduled_intraday_open_exit"
					} else if intradayProfitExitZone(ob.k, ob.t) && ((pos.qty > 0 && ob.open > pos.avg*hurdle) || (pos.qty < 0 && ob.open < pos.avg/hurdle)) {
						pricing, failure := priceModel.at(ob.k, ob.t, ob.open, pos.qty < 0)
						if failure == "" {
							shares := math.Abs(float64(pos.qty))
							// Prior partial results include their own fees. Allocate the remaining entry fee here.
							bookedNet := pos.realized - p.Cost.Commission(pos.avg*shares)
							exitFee := p.Cost.Commission(pricing.Price * shares)
							if _, profitable := execution.ProjectedExitNet(pos.qty, pos.avg, bookedNet, pricing.Price, exitFee); profitable {
								reason = "scheduled_profit_open_exit"
							}
						}
					}
				}
				if p.IntraBarStopTake && pos.stop > 0 && ((pos.qty > 0 && ob.open <= pos.stop) || (pos.qty < 0 && ob.open >= pos.stop)) {
					reason = "standing_gap_stop"
				}
				if reason != "" {
					finishExit(pos, 0, ob.open, j, -1, reason)
					continue
				}
				intent, ok := pendingExits[ob.k]
				if !ok {
					continue
				}
				if p.Liquidity != nil && ob.t.Before(intent.ReadyAt) {
					exitAudit.Deferred["extra_signal_delay"]++
					continue
				}
				if intent.EntryBar != pos.openBar {
					delete(pendingExits, ob.k)
					exitProgress.invalidate(ob.k, "stale_position_lifecycle", ob.t)
					exitAudit.Invalidated++
					continue
				}
				if mins := intervalOf[ob.k]; intent.DecisionBar >= 0 && (mins < 0 || mins > 0 && ob.t.Before(barReady(intent.DecisionBar, 0))) {
					exitAudit.Deferred["decision_candle_not_closed"]++
					continue
				}
				remaining := pos.qty
				if remaining < 0 {
					remaining = -remaining
				}
				if intent.Target >= remaining {
					delete(pendingExits, ob.k)
					exitProgress.invalidate(ob.k, "target_already_satisfied", ob.t)
					exitAudit.Invalidated++
					continue
				}
				finishExit(pos, intent.Target, ob.open, j, intent.DecisionBar, intent.Reason)
			}
			if dualClock {
				recheckWorkingEntryRisk(b.t)
				// Carry the sealed remainder; physical H/L/C/V are still hidden.
				// A changed known risk state can cancel risk, never enlarge it.
				for j := i; j < len(bars) && bars[j].t.Equal(b.t); j++ {
					ticker := bars[j].k
					order := workingEntries[ticker]
					if order == nil {
						continue
					}
					ob, pos := bars[j], stOf[ticker]
					eq := equityTotal()
					total := order.audit.Remaining + pos.qty
					sourceBegin, sourceEnd := barBegin(order.candidate.signalBar), barReady(order.candidate.signalBar, 0)
					reason := ""
					if entryDeadlineReached(order.candidate, barReady(j, 0)) {
						reason = "position_deadline_before_entry"
					} else if guard := exitProgress.check(ob.t, stOf, "working_remainder"); !guard.Allow {
						reason = guard.Reason
					} else if issue := priceModel.workingLimitIssue(ticker, ob.t, order.audit.PriceBound); issue != "" {
						reason = issue
					} else if float64(total)*(order.audit.PriceBound-order.audit.Stop) > p.Risk.PerTradeRisk*eq+1e-8 || reservedCash > cash+1e-8 {
						reason = "remaining_entry_exceeds_current_limits"
					} else if d := basketCalendarSignalAt(p, ticker, sourceBegin, sourceEnd, ob.t); !d.Allowed {
						reason = d.Reason
						calendarAudit.note(ticker, "working_entry_source_recheck", sourceBegin, sourceEnd, ob.t, d)
					} else if d := basketCalendarEntry(p, ticker, ob.t, barReady(j, 0), ob.t); !d.Allowed {
						reason = d.Reason
						calendarAudit.note(ticker, "working_entry_cancelled", ob.t, barReady(j, 0), ob.t, d)
					} else if ok, _ := intradayEntryAllowed(ob.t); !ok || configuredClockDenial(ticker, ob.t) != "" || !p.EntryPolicy.timeAllowed(ob.t) {
						reason = "remaining_entry_outside_entry_window"
					}
					if reason != "" {
						cancelWorkingEntry(ticker, reason, ob.t)
						continue
					}
					cand := order.candidate
					cand.barIdx, cand.shares = j, order.audit.Remaining
					windowEntries[j] = cand
				}
			}
			ready := make([]pendingEntry, 0, len(pending))
			waiting := pending[:0]
			for _, cand := range pending {
				if p.Intraday && !hold[cand.ticker] && dayOf(bars[cand.signalBar].t) != day {
					cand.barIdx = -1
					noteEntry(cand, "intraday_signal_expired", 0)
					continue
				}
				j, ok := opens[cand.ticker]
				if !ok {
					waiting = append(waiting, cand)
					continue
				}
				cand.barIdx = j
				ob := bars[j]
				readyAt := barReady(cand.signalBar, 0)
				if p.Liquidity != nil {
					readyAt = barReady(cand.signalBar, p.Liquidity.ExtraSignalDelayBars)
					if ob.t.Before(readyAt) {
						waiting = append(waiting, cand)
						continue
					}
				}
				if mins := intervalOf[cand.ticker]; mins < 0 || mins > 0 && ob.t.Before(readyAt) {
					noteEntry(cand, "signal_candle_not_closed", 0)
					continue
				}
				fillAt := ob.t
				if p.Liquidity != nil {
					fillAt = barReady(j, 0)
				}
				if entryDeadlineReached(cand, fillAt) {
					noteEntry(cand, "position_deadline_before_entry", 0)
					continue
				}
				// A gap in the execution tape must not turn an expired intraday
				// signal into a new entry. A configured research delay defines
				// the first eligible time for that scenario.
				if mins := signalIntervalOf[cand.ticker]; p.Intraday && mins > 0 && mins < 1440 && ob.t.After(readyAt.Add(tradehistory.EntrySignalTTL)) {
					noteEntry(cand, "intraday_signal_stale", 0)
					continue
				}
				if ob.open <= 0 || math.IsNaN(ob.open) || math.IsInf(ob.open, 0) {
					noteEntry(cand, "missing_or_invalid_open", 0)
					continue
				}
				if ok, _ := intradayEntryAllowed(ob.t); !ok || configuredClockDenial(cand.ticker, ob.t) != "" {
					noteEntry(cand, "execution_outside_entry_window", 0)
					continue
				}
				if !p.EntryPolicy.timeAllowed(ob.t) {
					noteEntry(cand, "execution_outside_policy_window", 0)
					continue
				}
				if calendarAudit != nil {
					from, until := barBegin(cand.signalBar), barReady(cand.signalBar, 0)
					knownAt := until
					if p.Intraday {
						knownAt = ob.t
					}
					d := basketCalendarSignalAt(p, cand.ticker, from, until, knownAt)
					calendarAudit.note(cand.ticker, "source_recheck", from, until, knownAt, d)
					if !d.Allowed {
						noteEntry(cand, d.Reason, 0)
						continue
					}
				}
				calendarDecision := basketCalendarEntry(p, cand.ticker, ob.t, barReady(j, 0), ob.t)
				calendarAudit.note(cand.ticker, "entry_admission", ob.t, barReady(j, 0), ob.t, calendarDecision)
				if !calendarDecision.Allowed {
					noteEntry(cand, calendarDecision.Reason, 0)
					continue
				}
				if p.Liquidity == nil {
					physical := basketExecutionWindow(p, cand.ticker, ob.t, barReady(j, 0))
					calendarAudit.note(cand.ticker, "entry_execution_feasibility", ob.t, barReady(j, 0), ob.t, physical)
					if !physical.Allowed {
						noteEntry(cand, physical.Reason, 0)
						continue
					}
				}
				pricing, priceFailure := priceModel.at(cand.ticker, ob.t, ob.open, !cand.isShort)
				cand.priceEvidence = pricing
				if priceFailure != "" {
					priceAudit.FailedPrices[priceFailure]++
					noteEntry(cand, priceFailure, 0)
					continue
				}
				cand.fill = pricing.Price
				ready = append(ready, cand)
			}
			pending = waiting
			executeEntries(ready)
			if p.Liquidity != nil {
				liquidityOpen = false
				riskAt = b.t.Add(time.Duration(intervalOf[b.k]) * time.Minute)
				// All window requests/reservations exist before revealing any
				// current H/L/C/V. At this point every aligned source closes.
				for j := i; j < len(bars) && bars[j].t.Equal(b.t); j++ {
					ob := bars[j]
					observedVolume := ob.volume
					if d := basketExecutionWindow(p, ob.k, ob.t, barReady(j, 0)); !d.Allowed {
						observedVolume = 0
						calendarAudit.UnsupportedVolumeWindows++
						calendarAudit.note(ob.k, "execution_volume_excluded", ob.t, barReady(j, 0), barReady(j, 0), d)
					}
					if participationBudget != nil {
						window, err := participationBudget.Observe(ob.k, ob.t, observedVolume, ob.t.Add(time.Duration(intervalOf[ob.k])*time.Minute))
						if err != nil {
							participationFailure = err.Error()
							windowCapacity[j] = 0
						} else {
							windowCapacity[j] = window.Offered
						}
					} else {
						windowCapacity[j] = windowLimit.shares(float64(observedVolume), lotOf[ob.k])
					}
					liquidityAudit.Windows++
					if pos := stOf[ob.k]; pos != nil {
						pos.last = ob.p
					}
				}
				for j := i; j < len(bars) && bars[j].t.Equal(b.t); j++ {
					if request, ok := windowExits[j]; ok {
						finishExit(stOf[bars[j].k], request.target, bars[j].open, j, request.decisionBar, request.reason)
					}
				}
				for j := i; j < len(bars) && bars[j].t.Equal(b.t); j++ {
					cand, ok := windowEntries[j]
					if !ok {
						continue
					}
					ob := bars[j]
					entryBrackets[j] = cand
					original := cand.shares
					capacity := windowCapacity[j]
					used := windowUsed[j]
					q := original
					if q > capacity-used {
						q = capacity - used
					}
					q -= q % lotOf[ob.k]
					reference := ob.high
					side := "BUY"
					if cand.isShort {
						reference = ob.low
						side = "SELL"
					}
					pricing, failure := priceModel.at(ob.k, ob.t, reference, !cand.isShort)
					why := "filled"
					calendarDecision := basketCalendarEntry(p, ob.k, ob.t, barReady(j, 0), barReady(j, 0))
					calendarAudit.note(ob.k, "entry_confirmation", ob.t, barReady(j, 0), barReady(j, 0), calendarDecision)
					physical := basketExecutionWindow(p, ob.k, ob.t, barReady(j, 0))
					calendarAudit.note(ob.k, "entry_execution_feasibility", ob.t, barReady(j, 0), barReady(j, 0), physical)
					if !calendarDecision.Allowed {
						q = 0
						why = calendarDecision.Reason
					} else if !physical.Allowed {
						q = 0
						why = physical.Reason
					} else if failure != "" {
						q = 0
						why = failure
						priceAudit.FailedPrices[failure]++
					} else if (!cand.isShort && pricing.Price > cand.priceBound) || (cand.isShort && pricing.Price < cand.priceBound) {
						q = 0
						why = "entry_price_bound_not_met"
					} else if q <= 0 {
						q = 0
						why = "window_capacity_exhausted"
					}
					if q > 0 {
						funding := pricing.Price * float64(q) * (1 + p.Cost.CommissionPct)
						if cand.isShort {
							funding = pricing.Price * float64(q) * (1/shortLeverageOf(p) + p.Cost.CommissionPct)
						}
						if funding > math.Max(0, cash) {
							q = 0
							why = "execution_funding_lost"
						}
					}
					price := 0.
					if q > 0 && !consumeWindowCapacity(j, q) {
						q = 0
						why = "participation_state_rejected"
					}
					if q > 0 {
						cand.shares, cand.fill, cand.priceEvidence = q, pricing.Price, pricing
						if dualClock {
							order := orderByID[cand.liquidityRequest]
							cand.additionalFill = order.audit.Filled > 0
							order.audit.Filled += q
							order.audit.Remaining -= q
							order.audit.Status = "PARTIALLY_FILLED"
							if order.audit.Remaining == 0 {
								order.audit.Status, order.audit.ClosedAt = "FILLED", barReady(j, 0)
								delete(workingEntries, cand.ticker)
							}
							reservedCash -= float64(q) * order.perShare
						}
						settleEntry(cand)
						price = cand.fill
						if q < original {
							liquidityAudit.PartialEntries++
						}
					} else {
						cand.priceEvidence = pricing
						cand.fill = 0
						noteEntry(cand, why, 0)
					}
					kind, cancelled, remaining := "entry_ioc", original-q, 0
					if dualClock {
						kind = "entry_ttl"
						order := orderByID[cand.liquidityRequest]
						cancelled, remaining = 0, order.audit.Remaining
						if remaining > 0 && !calendarDecision.Allowed {
							cancelled, remaining = remaining, 0
							cancelWorkingEntry(cand.ticker, calendarDecision.Reason, barReady(j, 0))
						} else if remaining > 0 && !barReady(j, 0).Before(order.audit.ExpiresAt) {
							cancelled, remaining = remaining, 0
							cancelWorkingEntry(cand.ticker, "entry_ttl_expired", barReady(j, 0))
						}
					}
					noteLiquidityAttempt(BasketLiquidityAttempt{RequestID: cand.liquidityRequest, Ticker: ob.k, Side: side, Kind: kind, Reason: why,
						WindowBegin: ob.t, AvailableAt: ob.t.Add(time.Duration(intervalOf[ob.k]) * time.Minute), ObservedVolume: ob.volume, WindowCapacity: capacity, UsedBefore: used,
						Submitted: original, Filled: q, Cancelled: cancelled, Remaining: remaining, Price: price})
					if !dualClock {
						reservedCash -= cand.reservedCash
					}
					observeEquity()
					updateDayHalted()
				}
			}
			observeEquity()
			if dualClock {
				updateDayHalted()
			}
		}
		hasSignalClose := !dualClock || b.feature != nil
		featureBar := b
		if dualClock && b.feature != nil {
			f := b.feature
			featureBar.t, featureBar.p, featureBar.open = f.Begin, f.Close, f.Open
			featureBar.high, featureBar.low, featureBar.volume = f.High, f.Low, f.Volume
		}
		if p.Liquidity != nil {
			riskAt = barReady(i, 0)
		}
		if rejected != nil && evaluated && rejected.tracks(b.k) {
			end := barReady(i, 0)
			allowed := basketExecutionWindow(p, b.k, b.t, end).Allowed
			rejected.observe(b.k, b.t, end, b.open, b.high, b.low, b.p, float64(b.volume), allowed)
		}
		if hasSignalClose {
			b := featureBar
			// Use the time the feature closes, including in dual-clock replay.
			if pl != nil {
				pl.Feed(b.k, day, barReady(i, 0), b.p, float64(b.volume), dayAggs[b.k])
			}
			// Оборот дня и шаг бара (поля ликвидности, зеркало q.TurnoverPM/q.DayTurnover):
			// смена календарного дня этой бумаги обнуляет счётчик оборота; шаг —
			// минимальный положительный интервал между барами (гэпы сессии не портят).
			bday, turn := turnoverDay(b.t), b.p*float64(b.volume)
			if p.ObservedTurnoverCurrency != "" {
				turn = turnoverSource[b.k][len(st.candles)].TradedValue
			}
			if !bday.Equal(st.lastDay) {
				st.dayTurn = 0
				st.lastDay = bday
			}
			st.dayTurn += turn
			if !st.lastT.IsZero() {
				if m := b.t.Sub(st.lastT).Minutes(); m > 0 && (st.stepMins == 0 || m < st.stepMins) {
					st.stepMins = m
				}
			}
			st.lastT = b.t

			st.prices = append(st.prices, b.p)
			if mcOn {
				st.mcCandles = append(st.mcCandles, moex.Candle{Begin: b.t, Open: b.open, High: b.high, Low: b.low, Close: b.p, Volume: b.volume})
				if len(st.mcCandles) > proactive.MCWindowBars {
					st.mcCandles = append([]moex.Candle(nil), st.mcCandles[len(st.mcCandles)-proactive.MCWindowBars:]...)
				}
			}
			// Retain the observed feature clock even when execution uses minute bars.
			n := len(st.candles)
			if n >= len(st.rvolCandles) {
				copy(st.rvolCandles[:], st.rvolCandles[1:])
				n = len(st.rvolCandles) - 1
			}
			st.rvolCandles[n] = moex.Candle{Begin: b.t, Volume: b.volume}
			st.rvol, st.rvolIssue = intraday.RelativeVolume(st.rvolCandles[:n+1], signalIntervalOf[b.k])
			st.candles = append(st.candles, strategy.Candle{High: b.high, Low: b.low, Close: b.p, Volume: float64(b.volume)})
			if p.VWAPFilter {
				if n := len(st.vwapCandles); n > 0 && dayOf(st.vwapCandles[n-1].Begin) != dayOf(b.t) {
					st.vwapCandles = nil
				}
				st.vwapCandles = append(st.vwapCandles, moex.Candle{Begin: b.t, Open: b.open, High: b.high, Low: b.low, Close: b.p, Volume: b.volume})
				st.vwap = intraday.ProgramVWAP(st.vwapCandles, intraday.VWAPContext{IntervalMinutes: signalIntervalOf[b.k],
					AsOf: b.t.Add(time.Duration(signalIntervalOf[b.k]) * time.Minute), Ticker: b.k, Calendar: p.SessionCalendar})
			}
			st.lastBar = i
			st.last = b.p
			// Пик цены для правила S2 (этап 3 ТЗ): лонг — максимум close с входа,
			// шорт — минимум (у шорта «пик прибыли» = дно цены).
			if st.qty > 0 && (st.s2Peak == 0 || b.p > st.s2Peak) {
				st.s2Peak = b.p
			}
			if st.qty < 0 && (st.s2Peak == 0 || b.p < st.s2Peak) {
				st.s2Peak = b.p
			}
		}
		observeEquity()

		// Feature state above is causal warmup; it cannot open or score a
		// simulated trade/day before the declared evaluation boundary.
		if !evaluated {
			continue
		}
		if p.EvaluationWindow != nil && hasSignalClose && featureBar.t.Before(p.EvaluationWindow.From) {
			continue
		}

		// Standing levels were known before this range. Stops win ambiguous
		// bars; target proxies require strict penetration, not an exact touch.
		// This conservative price proxy still does not model queue/liquidity.
		usableRange := basketRangeUsable(b.open, b.high, b.low, b.p)
		if p.IntraBarStopTake && st.qty != 0 && !usableRange {
			exitAudit.Deferred["invalid_intrabar_range"]++
		}
		if p.Liquidity != nil && p.IntraBarStopTake && st.qty != 0 && st.stop > 0 && usableRange {
			if (st.qty > 0 && b.low <= st.stop) || (st.qty < 0 && b.high >= st.stop) {
				finishExit(st, 0, st.stop, i, -1, "standing_intrabar_stop")
				updateDayHalted()
				continue
			}
			// A range touch cannot certify a target fill. Only an observed
			// close confirms a subsequent persistent market-like reduction.
			if fixedStandingTake && hasSignalClose && st.take > 0 && ((st.qty > 0 && b.p >= st.take) || (st.qty < 0 && b.p <= st.take)) {
				requestExit(st, 0, "close_confirmed_target")
				continue
			}
		}
		if p.Liquidity == nil && p.IntraBarStopTake && st.qty != 0 && st.stop > 0 && usableRange {
			if st.qty > 0 {
				if b.low <= st.stop {
					px := b.open
					if px > st.stop {
						px = st.stop
					}
					finishExit(st, 0, px, i, -1, "standing_intrabar_stop")
					updateDayHalted()
					continue
				}
				if fixedStandingTake && st.take > 0 && b.high > st.take {
					px := st.take
					finishExit(st, 0, px, i, -1, "standing_intrabar_take")
					updateDayHalted()
					continue
				}
			} else {
				if b.high >= st.stop {
					px := b.open
					if px < st.stop {
						px = st.stop
					}
					finishExit(st, 0, px, i, -1, "standing_intrabar_stop")
					updateDayHalted()
					continue
				}
				if fixedStandingTake && st.take > 0 && b.low < st.take {
					px := st.take
					finishExit(st, 0, px, i, -1, "standing_intrabar_take")
					updateDayHalted()
					continue
				}
			}
		}
		if dualClock {
			// Close-observed protective risk uses the physical clock and has no
			// discretionary signal delay. Its order starts at the next window.
			if st.qty > 0 && st.stop > 0 && b.p <= st.stop {
				queueExit(st, 0, "physical_close_stop", i, 0)
				updateDayHalted()
				continue
			}
			if st.qty > 0 && p.PanicStopPct > 0 && b.p <= st.avg*(1-p.PanicStopPct) {
				queueExit(st, 0, "physical_close_panic", i, 0)
				updateDayHalted()
				continue
			}
			if !hasSignalClose {
				continue
			}
			b = featureBar
		}
		// Current close can tighten only the NEXT bar's standing stop.
		if p.Trailing && st.qty != 0 {
			trail(st, b.p)
		}
		// Стоп-лосс: для лонга при пробитии вниз, для шорта (инвертирован) при росте.
		// Signals and legacy veto parameters cannot defer a triggered stop.
		if st.qty > 0 && st.stop > 0 && b.p <= st.stop {
			requestExit(st, 0, "close_observed_stop")
			updateDayHalted()
			continue
		}
		if st.qty < 0 && st.stop > 0 && b.p >= st.stop {
			requestExit(st, 0, "close_observed_stop")
			updateDayHalted()
			continue
		}
		// «Панический стоп» (зеркало live-движка): жёсткий кэп убытка — как только
		// нереализованный убыток превысил PanicStopPct от средней входа, выходим по
		// рынку немедленно, не дожидаясь широкого волатильного стопа.
		if p.PanicStopPct > 0 && st.avg > 0 {
			if st.qty > 0 && b.p <= st.avg*(1-p.PanicStopPct) {
				requestExit(st, 0, "close_observed_panic")
				updateDayHalted()
				continue
			}
			if st.qty < 0 && b.p >= st.avg*(1+p.PanicStopPct) {
				requestExit(st, 0, "close_observed_panic")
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
							requestExit(st, 0, "profit_grind")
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
					requestExit(st, 0, "winner_pullback")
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
						requestExit(st, 0, "profit_target")
						updateDayHalted()
						continue
					}
					if sellQty >= l {
						requestExit(st, st.qty-sellQty, "profit_scale_out")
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
				requestExit(st, 0, "profit_target")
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
							requestExit(st, 0, "profit_grind")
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
					requestExit(st, 0, "winner_pullback")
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
						requestExit(st, 0, "profit_target")
						updateDayHalted()
						continue
					}
					if coverQty >= l {
						// targetQty для trimPos — положительный абсолютный остаток;
						// знак направления trimPos определяет сам по st.qty.
						requestExit(st, size-coverQty, "profit_scale_out")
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
				requestExit(st, 0, "profit_target")
				updateDayHalted()
				continue
			}
		}
		// Горизонт удержания (фаза 8.4, свинг 1440): позиция, дожившая до
		// MaxHoldBars ПЕР-ТИКЕРНЫХ баров без стопа/цели, ставит выход на следующий
		// собственный Open — зеркало 8.3 «удержание до 20 торговых дней» (на 1440
		// 1 бар = 1 торговый день тикера; ГЛОБАЛЬНЫЙ индекс рядов НЕ годится: 20
		// глобальных баров = один календарный день на 20 бумагах). Стоит ПОСЛЕ
		// стопа и тейка: на финальном баре приоритет у худшего исхода, как в
		// SimulateExit («касание и стопа, и цели в одном баре → стоп»), а тейк
		// успевает сработать по своей цене раньше, чем закрытие по горизонту.
		if p.MaxHoldBars > 0 && st.qty != 0 && st.openT > 0 && len(st.candles)-st.openT >= p.MaxHoldBars {
			if st.qty > 0 {
				requestExit(st, 0, "max_hold_bars")
			} else {
				requestExit(st, 0, "max_hold_bars")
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
		sig, sc, fired, buyVotes, fullResults := evalSet(st)
		// Дневной circuit breaker, как в живом движке: при превышении дневного
		// лимита просадки запрещаем только новые входы; стопы и выходы работают.
		updateDayHalted()
		// Правила веток выхода (ТЗ B2): флет-выход («время без прогресса») и
		// всплеск объёма против позиции — для позиций, открытых через ветку.
		if st.branchID != "" && pl != nil && st.branch != nil {
			age := i - st.brEntryBar
			if dualClock {
				age = len(st.candles) - st.brEntrySourceCount
			}
			if ok, _ := pl.ExitCheck(st.branch, b.p, st.avg, st.qty > 0, age, int(st.stepMins), float64(b.volume)); ok {
				if st.qty > 0 {
					requestExit(st, 0, "proactive_exit")
				} else {
					requestExit(st, 0, "proactive_exit")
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
			if peakFrac >= 0.01 && drawdown >= 0.003 && st.rvol >= 1.5 && drop10 < 0 {
				l := lotOf[st.ticker]
				if l < 1 {
					l = 1
				}
				sh := int(float64(st.qty) * p.S2ScalePct)
				sh -= sh % l
				if sh > 0 && sh < st.qty {
					st.s2Scaled = true
					requestExit(st, st.qty-sh, "s2_scale_out")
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
					requestExit(st, 0, "strong_opposing_signal")
					updateDayHalted()
					continue
				}
			}
		}
		if st.qty > 0 {
			eligible := sig == strategy.Sell
			earlyLoss := false
			if st.avg > 0 && b.p > 0 {
				ret := b.p/st.avg - 1
				earlyLoss = eligible && p.EarlyExitLoss > 0 && ret <= -p.EarlyExitLoss
				if p.MinExitProfit > 0 && ret < p.MinExitProfit &&
					!(p.EarlyExitLoss > 0 && ret <= -p.EarlyExitLoss) {
					eligible = false
				}
			}
			if p.ReversalExitMode != "" {
				if _, reducing := pendingExits[st.ticker]; reducing {
					// A queued reduction remains persistent through partial/zero
					// fills; subsequent signals cannot postpone or cancel it.
					eligible = false
				} else {
					eligible = reversalAudit.observe(&st.reversal, st.ticker, st.openBar,
						b.t, signalIntervalOf[b.k], eligible, earlyLoss)
				}
			}
			if eligible {
				requestExit(st, 0, "reversal_signal")
				updateDayHalted()
				continue
			}
		}
		if st.qty < 0 && sig == strategy.Buy {
			if st.avg > 0 && b.p > 0 {
				ret := st.avg/b.p - 1
				if p.MinExitProfit > 0 && ret < p.MinExitProfit &&
					!(p.EarlyExitLoss > 0 && ret <= -p.EarlyExitLoss) {
					goto entries
				}
			}
			requestExit(st, 0, "reversal_signal") // покрытие шорта по сигналу покупки
			updateDayHalted()
			continue
		}
	entries:
		// Сигнал нейросети (ИИ-модуль): реплей обученной в реальном времени модели.
		// ИИ-кандидат добавляется к техническому (набор может молчать, а модель видеть
		// ход — как в live, где «ИИ-модуль» — полноправный член набора).
		aiSig, aiKnown := aiOf(st)
		aiLong := aiKnown && p.AIScoreMin > 0 && aiSig >= p.AIScoreMin
		aiShort := aiKnown && p.AIScoreMin > 0 && p.Short && aiSig <= -p.AIScoreMin
		var expectedNet *float64
		if series := netForecasts[b.k]; len(series) > 0 {
			index := len(st.candles) - 1
			if index >= 0 && index < len(series) && series[index].Available {
				expectedNet = &series[index].Return
			}
		}
		noteAdmission := func(side, reason string, detail ...string) {
			es, origin := sc, "technical"
			if side == "long" && aiLong && (sig != strategy.Buy || aiSig > sc) ||
				side == "short" && aiShort && (sig != strategy.Sell || aiSig < sc) {
				es, origin = aiSig, "ai"
			}
			e := BasketAdmissionEvent{Ticker: b.k, Side: side, Origin: origin, Reason: reason,
				SourceBegin: b.t, SourceIntervalMinutes: signalIntervalOf[b.k], SignalBar: i,
				SourceBars:  len(st.candles),
				DailyHalted: dayHalted, DrawdownHalted: drawdownHalted}
			if admissionAudit.Journal {
				e.Composite, e.EntryScore = admissionScore(sc), admissionScore(es)
				e.ExpectedNetReturn = expectedNet
				if p.MinTechnicalBuyVotes > 0 {
					e.TechnicalBuyVotes = &buyVotes
				}
				if p.VWAPFilter {
					observation := st.vwap
					e.VWAP = &observation
				}
			}
			if e.SourceIntervalMinutes > 0 {
				e.SourceEnd = b.t.Add(time.Duration(e.SourceIntervalMinutes) * time.Minute)
				e.DecisionAt = barReady(i, 0)
			}
			if len(detail) > 0 {
				e.Detail = detail[0]
			}
			admissionAudit.note(e)
		}
		if dualClock && workingEntries[b.k] != nil {
			if st.qty == 0 && ((sig == strategy.Buy && sc > 0) || aiLong) {
				noteAdmission("long", "working_entry")
			}
			if st.qty == 0 && ((sig == strategy.Sell && sc < 0) || aiShort) && p.Short {
				noteAdmission("short", "working_entry")
			}
			if sig == strategy.Sell {
				cancelWorkingEntry(b.k, "opposing_signal_cancelled_entry", barReady(i, 0))
			}
			continue
		}
		if st.qty == 0 && ((sig == strategy.Buy && sc > 0) || aiLong) {
			if !calendarSignalAllowed(b.k, i) {
				noteAdmission("long", "session_calendar")
				continue
			}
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
			if dayHalted || drawdownHalted {
				noteAdmission("long", "risk_halted")
				continue
			}
			if guard := exitProgress.check(barReady(i, 0), stOf, "signal_long"); !guard.Allow {
				noteAdmission("long", "pending_exit_guard", guard.Reason)
				continue
			}
			if ok, _ := intradayEntryAllowed(barReady(i, 0)); !ok {
				noteAdmission("long", "intraday_clock")
				continue
			}
			if w := warmOf[b.k]; w > 0 && len(st.prices) < w {
				noteAdmission("long", "warmup")
				continue
			}
			// Мин. балл входа (как MinEntryScore движка): отсекаем слабые. Для
			// ИИ-кандидата сравнивается уверенность модели.
			if p.EntryPolicy != nil {
				decisionAt := b.t.Add(time.Duration(signalIntervalOf[b.k]) * time.Minute).UTC()
				rvol := st.rvol
				reason := p.EntryPolicy.screen(b.k, decisionAt, es, sc, rvol, p)
				policyAudit.Evaluated++
				if reason == "" {
					policyAudit.Allowed++
				} else {
					policyAudit.Rejected[reason]++
				}
				value := func(v float64) *float64 {
					if !finiteBasketValue(v) {
						return nil
					}
					return &v
				}
				policyAudit.Events = append(policyAudit.Events, BasketEntryPolicyEvent{Ticker: b.k, Reason: reason, At: decisionAt, EntryScore: value(es), Composite: value(sc), RVOL: value(rvol)})
				if reason != "" {
					noteAdmission("long", "entry_policy", reason)
					continue
				}
			}
			if p.MinScore > 0 && es < p.MinScore {
				noteAdmission("long", "min_score")
				continue
			}
			if int(buyVotes) < p.MinTechnicalBuyVotes {
				noteAdmission("long", "technical_buy_votes")
				continue
			}
			if p.AIConfirmationMin > 0 {
				if !aiKnown || aiSig <= 0 || aiSig > 1 {
					noteAdmission("long", "ai_confirmation_unavailable")
					continue
				}
				if aiSig < p.AIConfirmationMin {
					noteAdmission("long", "ai_confirmation_below_minimum")
					continue
				}
			}
			var netRank float64
			if p.MinForecastNetReturn != nil {
				if expectedNet == nil {
					noteAdmission("long", "net_return_forecast_unavailable")
					continue
				}
				if *expectedNet <= *p.MinForecastNetReturn {
					noteAdmission("long", "net_return_forecast_below_minimum")
					continue
				}
				netRank = *expectedNet
			}
			if p.EntryQuality != nil {
				closed := qualitySource[b.k][:len(st.candles)]
				at := featureBar.t.Add(time.Duration(signalIntervalOf[b.k]) * time.Minute)
				event := AssessBasketEntryQuality(*p.EntryQuality, b.k, at, signalIntervalOf[b.k], closed, p.Cost, p.BuyBias, p.SellBias)
				qualityAudit.Evaluated++
				qualityAudit.Events = append(qualityAudit.Events, event)
				if !event.Allowed {
					qualityAudit.Rejected[event.Reason]++
					noteAdmission("long", "entry_quality", event.Reason)
					continue
				}
				qualityAudit.Allowed++
				if event.NetEstimate != nil && p.MinForecastNetReturn == nil {
					netRank = event.NetEstimate.MeanNetReturn
				}
			}
			// filter_by_plan (ТЗ B0/B4): стратегия сгенерировала сигнал, контур
			// разрешает/запрещает. Отклонённый кандидат уходит в контрфактический
			// трекинг (виртуальная сделка по стандартному выходу).
			var planBranch *proactive.Branch
			planMul := 1.0
			if pl != nil {
				ok, reason, br, mul := pl.Filter(b.k, day, barReady(i, 0), b.p, 1, aiSig)
				if !ok {
					startRejected(&rejected.plan, b.k, i, true, buyFill(b.p), entryStopDistOf(st))
					noteAdmission("long", "proactive_plan", reason)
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
					noteAdmission("long", "ai_composite")
					continue
				}
				if aiEarly {
					if p.AIMinRvolEarly > 0 && st.rvol < p.AIMinRvolEarly {
						if contrarianOK {
							contrarian = true
						} else {
							noteAdmission("long", "ai_early_rvol", st.rvolIssue)
							continue
						}
					}
				} else if p.AIMinRvol > 0 && st.rvol < p.AIMinRvol {
					if contrarianOK {
						contrarian = true
					} else {
						noteAdmission("long", "ai_rvol", st.rvolIssue)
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
					noteAdmission("long", "composite")
					continue
				}
			}
			// «Объёмный всплеск против слабого композита» (зеркало live-движка): не покупать
			// объёмный разгон при НЕположительном композите (AFLT 28.09: RVOL 3.35, sc −0.10).
			if p.RvolCompGate && p.RvolCompRvol > 0 && st.rvol >= p.RvolCompRvol && sc <= p.RvolCompComp {
				noteAdmission("long", "rvol_composite")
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
						noteAdmission("long", "ai_hard_conflict")
						continue
					}
				}
			} else if conflicted(st, strategy.Buy, fullResults) {
				if contrarianOK {
					contrarian = true
				} else {
					noteAdmission("long", "conflict")
					continue
				}
			}
			// Режим «боковик»: как в движке — либо запрет, либо повышенный порог
			// и сокращение размера (см. RangeFactor ниже).
			if len(st.prices) >= 30 {
				if rg := regimeTail(st.prices); rg.Mode == regime.Range {
					if p.AvoidSideways {
						noteAdmission("long", "sideways")
						continue
					}
					if p.RangeGuard && p.RangeMinScore > 0 && sc < p.RangeMinScore {
						noteAdmission("long", "range_score")
						continue
					}
				}
			}
			// The source candle is first usable at its close. A later open also
			// needs to satisfy the configured entry window.
			if reason := configuredClockDenial(b.k, barReady(i, 0)); reason != "" {
				noteAdmission("long", reason)
				continue
			}
			// Копеечные бумаги (зеркало --min-price): спред/комиссия съедают ход.
			if p.MinEntryPrice > 0 && b.p < p.MinEntryPrice {
				noteAdmission("long", "min_price")
				continue
			}
			// Пол оборота ленты (зеркало --min-turnover): RVOL относителен, «+22×»
			// от базы 1-10 акций — фантом объёма на пустой ленте (NKNC 02.10).
			if belowTurnoverFloor(st) {
				noteAdmission("long", "min_turnover")
				continue
			}
			// Кап волатильности для нового входа.
			if p.MaxVol > 0 && strategy.RecentVol(st.prices) > p.MaxVol {
				noteAdmission("long", "max_volatility")
				continue
			}
			// Стражи ножа/пика (движение за 10 баров).
			drop := 0.0
			if n := len(st.prices); n > 10 && st.prices[n-11] > 0 {
				drop = st.prices[n-1]/st.prices[n-11] - 1
			}
			if p.KnifePct > 0 && drop <= -p.KnifePct {
				noteAdmission("long", "falling_knife")
				continue
			}
			if p.PeakPct > 0 && drop >= p.PeakPct {
				noteAdmission("long", "peak")
				continue
			}
			// Пауза после последнего убыточного закрытия.
			if reason := st.elapsedCooldown(barReady(i, 0), p.EntryCooldownTime, p.LossCooldownTime); reason != "" {
				noteAdmission("long", reason)
				continue
			}
			if p.LossCooldownTime > 0 && p.LossRecoverPct >= 0 && st.lastLossPrice > 0 &&
				b.p*(1+p.BuyBias) <= st.lastLossPrice*(1+p.LossRecoverPct) {
				noteAdmission("long", "loss_price_not_recovered")
				continue
			}
			if p.LossCooldown > 0 && st.lastLossLocal >= 0 && b.instrumentIndex-st.lastLossLocal < p.LossCooldown-1 {
				noteAdmission("long", "loss_cooldown")
				continue
			}
			if p.Cooldown > 0 && st.lastBuyLocal >= 0 && b.instrumentIndex-st.lastBuyLocal < p.Cooldown-1 {
				noteAdmission("long", "entry_cooldown")
				continue
			}
			// Трендовый фильтр: не покупаем, пока цена ниже долгой SMA — отсекаем входы
			// «в падающий нож». При недостатке данных фильтр не применяем.
			if p.TrendBars > 0 && len(st.prices) >= p.TrendBars {
				if sma := strategy.SMA(st.prices, p.TrendBars); !math.IsNaN(sma) && b.p < sma {
					noteAdmission("long", "trend_sma")
					continue
				}
			}
			// «Моментум-гейт»: лонг только при бычьей структуре моментума (цена > SMA(30),
			// SMA(30) растёт, EMA(10) > EMA(30)). Сама стратегия «моментум» по построению
			// даёт Buy только внутри такой структуры, поэтому гейт применяется безусловно
			// (эквивалентно освобождению «моментума» в движке).
			if p.MomentumGate && len(st.prices) >= 34 && !momUp(st.prices) {
				noteAdmission("long", "momentum")
				continue
			}
			// VWAP-направление (анкер исполнения, зеркало движка): лонг только при цене
			// НЕ ниже сессионного VWAP — не покупаем против слабости ниже средневзвешенной
			// цены дня. Нет данных/объёма (Vwap==0) — фильтр не применяем.
			if p.VWAPFilter {
				if !st.vwap.Available() {
					noteAdmission("long", "vwap_unavailable", st.vwap.Issue)
					continue
				}
				if b.p < st.vwap.Value {
					noteAdmission("long", "vwap_direction")
					continue
				}
			}
			// Рыночная широта (risk-off): лонг только если достаточно много бумаг корзины
			// выше своего тренда (SMA20). В массовом падении индивидуальный отскок — «нож».
			if p.BreadthMin > 0 && !breadthAt(barReady(i, 0)) {
				noteAdmission("long", "breadth")
				continue
			}
			// Гейт режима рынка по бенчмарку (ТЗ п.6): режим 1 — только тренд вверх;
			// режим 2 — любой выраженный тренд (флэт/волатильность запрещают).
			if p.MarketRegimeGate > 0 {
				if m, ok := mktRegime[b.t.Unix()]; ok {
					if p.MarketRegimeGate == 1 && m != 1 || p.MarketRegimeGate == 2 && m != 1 && m != 3 {
						noteAdmission("long", "market_regime")
						continue
					}
				}
			}
			// RVOL-подтверждение (Scanz/TrendSpider): вход только при повышенном объёме.
			// ai-early его байпасит (свой минимум выше в ИИ-фильтрах); противофоновый — платит размером.
			if p.RVOLMin > 0 && !aiEarly && st.rvol < p.RVOLMin {
				if contrarianOK {
					contrarian = true
				} else {
					noteAdmission("long", "rvol", st.rvolIssue)
					continue
				}
			}
			// Блокировка адаптацией (зеркало live): пробный вход — сильным сетапом.
			if bl, tr := adaptiveBlocked(st, es); bl {
				noteAdmission("long", "adaptive_block")
				continue
			} else {
				trial = tr
			}
			if cash <= 0 {
				noteAdmission("long", "available_cash")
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
			riskShares = capLongOrder(riskShares, equityTotal(), b.p)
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
				noteAdmission("long", "zero_risk_or_lot_size")
				continue
			}
			if p.Liquidity == nil && p.MinPositionRub > 0 && float64(shares)*b.p < p.MinPositionRub {
				noteAdmission("long", "min_position_value")
				continue
			}
			// Адаптация: серия убытков мельчит вход, пробный вход — урезанный размер.
			signalScale := entryScale(barReady(i, 0))
			if signalScale < 1 {
				shares = int(float64(shares) * signalScale)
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
				if rej, scale := mcGate(st, planBranch, stopDist, true, i); rej {
					startRejected(&rejected.monteCarlo, b.k, i, true, buyFill(b.p), stopDist)
					noteAdmission("long", "monte_carlo")
					continue
				} else if scale > 0 && scale < 1 {
					shares = int(float64(shares) * scale)
				}
			}
			// Противофоновый вход: платим размером (×AIEarlyRelaxSize), лимит 1/день на тикер.
			if contrarian {
				dayKey := b.t.Format("2006-01-02")
				if contrarianDay[b.k] == dayKey {
					noteAdmission("long", "contrarian_daily_limit")
					continue
				}
				if p.AIEarlyRelaxSize > 0 && p.AIEarlyRelaxSize < 1 {
					shares = int(float64(shares) * p.AIEarlyRelaxSize)
				}
				contrarianDay[b.k] = dayKey
			}
			pending = append(pending, pendingEntry{
				ticker: b.k, shares: shares, requestedShares: shares,
				stopDist: stopDist, atrFrac: atrFrac, score: es, netRank: netRank, barIdx: -1, signalBar: i, signalScale: signalScale,
				aiScore: map[bool]float64{true: aiSig, false: 0}[aiDriven],
				trial:   trial, branch: planBranch, planMul: planMul,
			})
			entryAudit.Candidates++
			noteAdmission("long", "scheduled")
		}
		// Открытие шорта: сильная рекомендация продажи (Score<0) без позиции.
		if st.qty == 0 && ((sig == strategy.Sell && sc < 0) || aiShort) && p.Short {
			if !calendarSignalAllowed(b.k, i) {
				noteAdmission("short", "session_calendar")
				continue
			}
			es := sc
			aiDriven := false
			trial := false // пробный вход при блокировке адаптацией (зеркало лонга)
			if aiShort && (sig != strategy.Sell || aiSig < sc) {
				es, aiDriven = aiSig, true // уверенность модели, отрицательная (шорт)
			}
			if dayHalted || drawdownHalted {
				noteAdmission("short", "risk_halted")
				continue
			}
			if guard := exitProgress.check(barReady(i, 0), stOf, "signal_short"); !guard.Allow {
				noteAdmission("short", "pending_exit_guard", guard.Reason)
				continue
			}
			if ok, _ := intradayEntryAllowed(barReady(i, 0)); !ok {
				noteAdmission("short", "intraday_clock")
				continue
			}
			if w := warmOf[b.k]; w > 0 && len(st.prices) < w {
				noteAdmission("short", "warmup")
				continue
			}
			// Мин. балл входа для шорта (по модулю) — отсекаем слабые рекомендации.
			if p.MinScore > 0 && es > -p.MinScore {
				noteAdmission("short", "min_score")
				continue
			}
			// filter_by_plan для шорта (ТЗ B0/B4): ветка breakoutLow уровня prevLow.
			var planBranch *proactive.Branch
			planMul := 1.0
			if pl != nil {
				ok, reason, br, mul := pl.Filter(b.k, day, barReady(i, 0), b.p, -1, aiSig)
				if !ok {
					startRejected(&rejected.plan, b.k, i, false, sellFill(b.p), entryStopDistOf(st))
					noteAdmission("short", "proactive_plan", reason)
					continue
				}
				planBranch, planMul = br, mul
			}
			// ИИ-фильтры шорта (зеркало лонга).
			if aiDriven {
				if p.AIMinComp > 0 && sc > -p.AIMinComp {
					noteAdmission("short", "ai_composite")
					continue
				}
				if p.AIMinRvol > 0 && st.rvol < p.AIMinRvol {
					noteAdmission("short", "ai_rvol", st.rvolIssue)
					continue
				}
			}
			// «Композит-гейт» для шорта (зеркало): не шортиро против бычьего технофона.
			if p.CompositeGate > 0 && sc >= p.CompositeGate {
				noteAdmission("short", "composite")
				continue
			}
			// «Объёмный всплеск против слабого композита» для шорта (зеркало).
			if p.RvolCompGate && p.RvolCompRvol > 0 && st.rvol >= p.RvolCompRvol && sc >= p.RvolCompComp {
				noteAdmission("short", "rvol_composite")
				continue
			}
			if conflicted(st, strategy.Sell, fullResults) {
				noteAdmission("short", "conflict")
				continue
			}
			// Режим «боковик» для шорта.
			if len(st.prices) >= 30 {
				if rg := regimeTail(st.prices); rg.Mode == regime.Range {
					if p.AvoidSideways {
						noteAdmission("short", "sideways")
						continue
					}
					if p.RangeGuard && p.RangeMinScore > 0 && -sc < p.RangeMinScore {
						noteAdmission("short", "range_score")
						continue
					}
				}
			}
			if reason := configuredClockDenial(b.k, barReady(i, 0)); reason != "" {
				noteAdmission("short", reason)
				continue
			}
			// Копеечные бумаги (зеркало --min-price): спред/комиссия съедают ход.
			if p.MinEntryPrice > 0 && b.p < p.MinEntryPrice {
				noteAdmission("short", "min_price")
				continue
			}
			// Пол оборота ленты для шорта (зеркало --min-turnover).
			if belowTurnoverFloor(st) {
				noteAdmission("short", "min_turnover")
				continue
			}
			// Кап волатильности для нового шорта.
			if p.MaxVol > 0 && strategy.RecentVol(st.prices) > p.MaxVol {
				noteAdmission("short", "max_volatility")
				continue
			}
			// Шорт запрещён на свежем резком росте.
			drop := 0.0
			if n := len(st.prices); n > 10 && st.prices[n-11] > 0 {
				drop = st.prices[n-1]/st.prices[n-11] - 1
			}
			if p.KnifePct > 0 && drop >= p.KnifePct {
				noteAdmission("short", "rising_knife")
				continue
			}
			if reason := st.elapsedCooldown(barReady(i, 0), p.EntryCooldownTime, p.LossCooldownTime); reason != "" {
				noteAdmission("short", reason)
				continue
			}
			if p.LossCooldownTime > 0 && p.LossRecoverPct >= 0 && st.lastLossPrice > 0 &&
				b.p*(1-p.SellBias) > st.lastLossPrice*(1+p.LossRecoverPct) {
				noteAdmission("short", "loss_price_not_recovered")
				continue
			}
			if p.LossCooldown > 0 && st.lastLossLocal >= 0 && b.instrumentIndex-st.lastLossLocal < p.LossCooldown-1 {
				noteAdmission("short", "loss_cooldown")
				continue
			}
			if p.Cooldown > 0 && st.lastBuyLocal >= 0 && b.instrumentIndex-st.lastBuyLocal < p.Cooldown-1 {
				noteAdmission("short", "entry_cooldown")
				continue
			}
			// Трендовый фильтр шорта: открываем только при нисходящем тренде.
			if p.TrendBars > 0 && len(st.prices) >= p.TrendBars {
				if sma := strategy.SMA(st.prices, p.TrendBars); !math.IsNaN(sma) && b.p > sma {
					noteAdmission("short", "trend_sma")
					continue
				}
			}
			// VWAP-направление шорта (зеркало движка): короткая позиция — только при цене
			// НЕ выше сессионного VWAP (не шортировать против силы выше VWAP).
			if p.VWAPFilter {
				if !st.vwap.Available() {
					noteAdmission("short", "vwap_unavailable", st.vwap.Issue)
					continue
				}
				if b.p > st.vwap.Value {
					noteAdmission("short", "vwap_direction")
					continue
				}
			}
			// RVOL-подтверждение (Scanz/TrendSpider): вход только при повышенном объёме.
			if p.RVOLMin > 0 && st.rvol < p.RVOLMin {
				noteAdmission("short", "rvol", st.rvolIssue)
				continue
			}
			// Блокировка адаптацией (зеркало live): пробный вход — сильным сетапом.
			if bl, tr := adaptiveBlocked(st, es); bl {
				noteAdmission("short", "adaptive_block")
				continue
			} else {
				trial = tr
			}
			if cash <= 0 {
				noteAdmission("short", "available_cash")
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
				noteAdmission("short", "zero_risk_or_lot_size")
				continue
			}
			if p.Liquidity == nil && p.MinPositionRub > 0 && float64(shares)*b.p < p.MinPositionRub {
				noteAdmission("short", "min_position_value")
				continue
			}
			signalScale := entryScale(barReady(i, 0))
			if signalScale < 1 {
				shares = int(float64(shares) * signalScale)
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
				if rej, scale := mcGate(st, planBranch, stopDist, false, i); rej {
					startRejected(&rejected.monteCarlo, b.k, i, false, sellFill(b.p), stopDist)
					noteAdmission("short", "monte_carlo")
					continue
				} else if scale > 0 && scale < 1 {
					shares = int(float64(shares) * scale)
				}
			}
			pending = append(pending, pendingEntry{
				ticker: b.k, isShort: true, shares: shares, requestedShares: shares,
				stopDist: stopDist, atrFrac: atrFrac, score: es, barIdx: -1, signalBar: i, signalScale: signalScale,
				aiScore: map[bool]float64{true: aiSig, false: 0}[aiDriven],
				trial:   trial, branch: planBranch, planMul: planMul,
			})
			entryAudit.Candidates++
			noteAdmission("short", "scheduled")
		}
	}
	finalAt := barReady(len(bars)-1, 0)
	activatePositionDeadlines(finalAt)
	recheckWorkingEntryRisk(finalAt)
	// Кандидаты последнего бара не исполняем: их сигнал рассчитан по уже
	// известному close, а исполнение в этот же close было бы скрытым lookahead.
	// В live такая рекомендация ушла бы на следующий бар/сессию.
	for _, cand := range pending {
		noteEntry(cand, "no_subsequent_instrument_open", 0)
	}

	eq := equityTotal()
	eqSeries = append(eqSeries, eq)
	if evaluation != nil {
		evaluation.DailyReturnObservations = len(eqSeries) - 1
	}

	// Equal-weight Buy&Hold — независимая база сравнения для корзины: каждая бумага
	// покупается по первому доступному закрытию и держится до конца своей истории.
	var bhSum float64
	bhCount := 0
	for _, s := range stocks {
		cs := s.Candles
		if p.EvaluationWindow != nil {
			start := sort.Search(len(cs), func(i int) bool { return !cs[i].Begin.Before(p.EvaluationWindow.From) })
			cs = cs[start:]
		}
		if len(cs) > 1 && cs[0].Close > 0 && cs[len(cs)-1].Close > 0 {
			bhSum += (cs[len(cs)-1].Close/cs[0].Close - 1) * 100
			bhCount++
		}
	}

	accounting := basketAccounting(p.Initial, eq, turnover, p.Cost.CommissionPct, trades, positions)
	rep := Report{Label: "basket", Capital: eq, TotalRetPct: (eq - p.Initial) / p.Initial * 100, Research: inputAudit.Research, ResearchArtifact: p.ResearchProfile.Artifact()}
	if bhCount > 0 {
		rep.BuyHoldPct = bhSum / float64(bhCount)
	}
	rep.Trades = len(trades)
	rep.Wins = accounting.Wins
	if rep.Trades > 0 {
		rep.WinRate = float64(rep.Wins) / float64(rep.Trades) * 100
	}
	rep.MaxDrawdown = maxDD
	rep.Sharpe = sharpe(logRetsOf(eqSeries))
	rep.ProfitFactor = ratio(accounting.NetGains, accounting.NetLosses)
	rep.ProfitFactorState = accounting.ProfitFactorState
	// Годы считаем по числу дней в кривой капитала (len(eqSeries)), а не по слитому
	// числу баров всех бумаг — иначе многобумажный корзинный прогон раздувает «годы»
	// и Calmar схлопывается в ноль.
	rep.Calmar = calmar(p.Initial, eq, len(eqSeries)-1, maxDD)
	res := &BasketResult{Evaluation: evaluation, ReversalExit: reversalAudit, Admission: admissionAudit, Compatibility: compatibility, SessionCalendar: calendarAudit, EntryPolicy: policyAudit, EntryQuality: qualityAudit, Full: rep, Trades: trades, Dates: len(bars), Cash: cash, InputAudit: inputAudit,
		EntryExecution: entryAudit, EntryEvents: entryEvents, ExitExecution: exitAudit, ExitEvents: exitEvents, PriceExecution: priceAudit, LiquidityExecution: liquidityAudit, RiskExecution: riskAudit, Accounting: accounting, Feedback: basketFeedback(streakAt(finalAt), stOf)}
	if len(equityDates) > 0 {
		res.SessionEquity = make([]BasketSessionEquity, len(equityDates))
		for i, date := range equityDates {
			res.SessionEquity[i] = BasketSessionEquity{Date: date, Open: eqSeries[i], Close: eqSeries[i+1]}
		}
	}
	res.ExitProgress = exitProgress.snapshot(barReady(len(bars)-1, 0))
	if participationBudget != nil {
		audit := participationBudget.Snapshot()
		res.LiquidityExecution.Participation = &audit
	}
	if dualClock {
		res.Clock = &BasketClockAudit{Model: basketClockModel, ExecutionMinutes: p.Liquidity.ExecutionIntervalMinutes,
			EntryTTLMinutes: p.Liquidity.EntryTTLMinutes, SignalMinutes: signalIntervalOf,
			SignalRows: inputAudit.Rows, ExecutionRows: len(bars), PortfolioReturnAvailable: true}
		for _, order := range orderHistory {
			res.Clock.Orders = append(res.Clock.Orders, order.audit)
			res.Clock.ReservedCashAtDataEnd += float64(order.audit.Remaining) * order.perShare
		}
	}
	if participationFailure != "" {
		res.Full.InputError = participationFailure
		res.InputAudit.note("", -1, "participation_state_rejected", true)
	}
	for _, intent := range pendingExits {
		res.ExitExecution.Pending = append(res.ExitExecution.Pending, intent)
	}
	sort.Slice(res.ExitExecution.Pending, func(i, j int) bool { return res.ExitExecution.Pending[i].Ticker < res.ExitExecution.Pending[j].Ticker })
	res.ExitExecution.DailyHaltedAtDataEnd = dayHalted
	sort.Strings(res.EntryExecution.UnknownIntervalTickers)
	for ticker, pos := range stOf {
		if pos.qty != 0 {
			if p.Intraday && !hold[ticker] {
				res.ExitExecution.OpenIntradayAtDataEnd = append(res.ExitExecution.OpenIntradayAtDataEnd, ticker)
			}
			res.Positions = append(res.Positions, BasketPosition{Ticker: ticker, Shares: pos.qty,
				EntryPrice: pos.avg, Mark: pos.last, EntryBar: pos.openBar, SignalBar: pos.signalBar})
		}
	}
	sort.Slice(res.Positions, func(i, j int) bool { return res.Positions[i].Ticker < res.Positions[j].Ticker })
	sort.Strings(res.ExitExecution.OpenIntradayAtDataEnd)
	if pl != nil {
		rejected.expire("history_end")
		res.RejectedOutcomes = rejected.snapshot()
		st := pl.Stats()
		st.RejectedPL = res.RejectedOutcomes.Plan.NetRub
		st.RejectedWins = res.RejectedOutcomes.Plan.Wins
		res.Proactive = &st
	}
	if debugBasketPlans != nil {
		debugBasketPlans(pl.DebugPlans())
	}
	if p.RequireResearchProfile || p.ResearchProfile != nil {
		if _, err := checkBasketResearch(ind, stocks, profileParams); err != nil {
			res.Full.InputError = "research profile changed during simulation: " + err.Error()
			if res.InputAudit.Research != nil {
				res.InputAudit.Research.BindingsConsistent = false
			}
		}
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

// Use the signal candles closed by the decision. The execution loop updates
// each ticker separately, even when multiple candles close at the same time.
func breadthOK(stocks []BasketStock, at time.Time, minimum float64) bool {
	const window = 20
	var tot, up int
	for _, stock := range stocks {
		// An unspecified interval retains the legacy observation timestamp.
		cutoff := at.Add(-time.Duration(stock.IntervalMinutes) * time.Minute)
		end := sort.Search(len(stock.Candles), func(i int) bool {
			return stock.Candles[i].Begin.After(cutoff)
		})
		if end <= window {
			continue
		}
		tot++
		var prices [window]float64
		for i, candle := range stock.Candles[end-window : end] {
			prices[i] = candle.Close
		}
		if prices[window-1] > strategy.SMA(prices[:], window) {
			up++
		}
	}
	if tot == 0 {
		return true
	}
	return float64(up)/float64(tot) >= minimum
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
	return medianTurnovers(turns)
}

func medianTurnovers(turns []float64) float64 {
	sort.Float64s(turns)
	if len(turns) == 0 {
		return 0
	}
	if len(turns)%2 == 1 {
		return turns[len(turns)/2]
	}
	a, b := turns[len(turns)/2-1], turns[len(turns)/2]
	if a > math.MaxFloat64-b {
		return a/2 + b/2
	}
	return (a + b) / 2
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
