// Корзинный бэктест по правилам реального движка (тип Engine): прогоняет стратегию
// по нескольким бумагам одновременно, повторяя логику автоторговли — риск-размер
// позиции, cooldown, маркетибельные лимитные заявки с издержками, скользящий стоп,
// внутридневной выход к закрытию дня. Существующий backtest.Run прогоняет ОДНУ бумагу
// всем капиталом и не отражает корзину/риск/внутридневной выход — этот файл закрывает
// пробел, чтобы было чем честно настраивать робота на прибыль.
package backtest

import (
	"math"
	"sort"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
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
}

// BasketParams — параметры корзинного прогона (зеркало настроек движка).
type BasketParams struct {
	Initial    float64             // стартовый капитал
	Cost       execution.CostModel // комиссии/спред/скольжение
	Risk       risk.Config         // риск-размер позиции (PerTradeRisk, MaxPosShare, MaxShortShare)
	Trailing   bool                // скользящий стоп вверх за ценой
	MinStopPct float64             // нижняя граница стопа (против ложных стопов)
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
	MaxVol       float64 // кап реализованной волатильности новых входов; 0 — выкл
	KnifePct     float64 // запрет входа на свежем резком падении/росте
	PeakPct      float64 // запрет лонга на свежем резком росте; 0 — выкл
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
	MaxPositions    int     // лимит одновременных длинных позиций (топ-N); 0 — без ограничения
	MaxShorts       int     // лимит одновременных шортов; 0 — без ограничения
	Rebalance       bool    // ребаланс-тримм перевесов к целевому весу (частичный выход)
	TrimThresh      float64 // множитель целевого веса позиции, после которого триммим (по умолч. 1.5)
	InverseVol      bool    // риск-парити: размер позиции обратно пропорционален волатильности (Composer)
}

// maxBasketShare — верхний предел доли депозита на одну позицию (для ребаланс-тримма).
const maxBasketShare = 0.05

// BasketResult — итог корзинного прогона.
type BasketResult struct {
	Full   Report
	Trades []Trade
	Dates  int // сколько шагов/дней просимуллировано
}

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
	winPeak  float64 // пик лонга/дно шорта при управлении прибылью
	opened   int     // полный размер позиции при входе (для корректного ReturnPct)
	realized float64 // накопленный P/L частичных выходов
	comm     float64 // комиссии по частичным выходам (для аналитики)
	lastBuy  int     // индекс шага последней покупки (для cooldown), -1 = нет
	lastLoss int     // индекс шага последнего убыточного закрытия (для after-loss cooldown), -1 = нет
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
		high   float64
		low    float64
		volume float64
	}
	var bars []bar
	for _, s := range stocks {
		for _, c := range s.Candles {
			bars = append(bars, bar{c.Begin, s.Ticker, c.Close, c.High, c.Low, float64(c.Volume)})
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
	iday := intraday.New(idayCfg)
	cash := p.Initial
	var trades []Trade
	profit, loss := 0.0, 0.0

	var eqSeries []float64
	peak, maxDD := p.Initial, 0.0
	curDay := ""
	dayStartEquity := p.Initial
	dayHalted := false

	setOf, _ := ind.(*strategy.Set)
	// conflicted — зеркальная реализация конфликт-вето движка: если противоположную
	// сторону подала другая сработавшая стратегия достаточно сильно, вход пропускаем.
	conflicted := func(st *bpos, sig strategy.Signal) bool {
		if p.ContradictThr <= 0 || setOf == nil {
			return false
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

	// stopDistOf — расстояние стопа от цены (2× волатильности, но не теснее пола).
	stopDistOf := func(st *bpos) float64 {
		d := 2 * strategy.RecentVol(st.prices)
		if d < p.MinStopPct {
			d = p.MinStopPct
		}
		return d
	}
	// entryStopDistOf — как live baseQuote: первоначальный стоп от ATR(14),
	// с fallback на 2×RecentVol при короткой истории. Скользящий стоп в live
	// обновляется от реализованной волатильности, поэтому оставляем отдельный путь.
	entryStopDistOf := func(st *bpos) float64 {
		d := 0.0
		if atr := strategy.ATR(st.candles, 14); !math.IsNaN(atr) && st.last > 0 {
			d = 2 * atr / st.last
		}
		if d <= 0 {
			d = 2 * strategy.RecentVol(st.prices)
		}
		if d < p.MinStopPct {
			d = p.MinStopPct
		}
		return d
	}
	// trail — скользящий стоп: для лонга движется только вверх за ценой, для шорта —
	// вниз (стоп шорта при росте цены).
	trail := func(st *bpos, price float64) {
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
		})
		if realized < 0 {
			st.lastLoss = barIdx
		}
		st.qty, st.avg, st.stop, st.take, st.scaled, st.winPeak = 0, 0, 0, 0, false, 0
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
	// evalSet — единая оценка набора: один проход сводит сигнал, балл и карту
	// сработавших стратегий (fired) без двойного счёта, как в живом движке
	// (baseQuote → set.EvaluateAllForTicker). Для не-набора — обычный Evaluate.
	evalSet := func(ind interface{}, cs []strategy.Candle) (strategy.Signal, string, float64, map[string]bool) {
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

	// pendingEntry — кандидат на вход в текущем баре. Он создаётся только после всех
	// фильтров и расчёта размера, но исполняется после топ-N отбора. Это устраняет
	// зависимость от алфавитного порядка бумаг.
	type pendingEntry struct {
		ticker   string
		isShort  bool
		shares   int
		fill     float64
		stopDist float64
		score    float64
		barIdx   int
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
				st.opened, st.realized, st.comm = cand.shares, 0, entryComm
				st.stop = cand.fill * (1 + cand.stopDist)
				st.take = cand.fill * (1 - 2*cand.stopDist)
				st.scaled, st.winPeak = false, 0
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
			st.opened, st.realized, st.comm = cand.shares, 0, cand.fill*float64(cand.shares)*p.Cost.CommissionPct
			st.stop = cand.fill * (1 - cand.stopDist)
			st.take = cand.fill * (1 + 2*cand.stopDist)
			st.scaled, st.winPeak = false, 0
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
			st = &bpos{lastBuy: -1, lastLoss: -1, ticker: b.k}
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
			curDay = day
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
		// Стоп-лосс: для лонга при пробитии вниз, для шорта (инвертирован) при росте.
		if st.qty > 0 && st.stop > 0 && b.p <= st.stop {
			closePos(st, sellFill(b.p), i)
			updateDayHalted()
			continue
		}
		if st.qty < 0 && st.stop > 0 && b.p >= st.stop {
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
		// Пробой-ретест в движке включен только в первые 30 минут сессии. Без
		// этого фильтра корзинный бэктест превращал одноразовую стратегию
		// открытия в постоянные сигналы и завышал частоту сделок.
		if setOf != nil {
			setOf.SetBreakoutWindow(breakoutOpenWindow(b.t))
		}
		sig, _, sc, fired := evalSet(ind, st.candles)
		// Дневной circuit breaker, как в живом движке: при превышении дневного
		// лимита просадки запрещаем только новые входы; стопы и выходы работают.
		updateDayHalted()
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
		if st.qty == 0 && sig == strategy.Buy && sc > 0 {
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
			// Мин. балл композита для входа (как MinEntryScore движка): отсекаем слабые.
			if p.MinScore > 0 && sc < p.MinScore {
				continue
			}
			// «Композит-гейт» (как в live-движке): не входить в лонг против технофона,
			// когда композит заметно медвежий (напр. лонг по сильному ИИ при sc = −0.17).
			// Подтверждённый отскок (BounceRelaxGate) смягчает гейт — зеркало движка.
			gate := p.CompositeGate
			if bounceRelax(fired, st) {
				gate = p.BounceRelaxGate
			}
			if p.CompositeGate > 0 && sc <= -gate {
				continue
			}
			// «Объёмный всплеск против слабого композита» (зеркало live-движка): не покупать
			// объёмный разгон при НЕположительном композите (AFLT 28.09: RVOL 3.35, sc −0.10).
			if p.RvolCompGate && p.RvolCompRvol > 0 && rvolOf(st) >= p.RvolCompRvol && sc <= p.RvolCompComp {
				continue
			}
			if conflicted(st, strategy.Buy) {
				continue
			}
			// Режим «боковик»: как в движке — либо запрет, либо повышенный порог
			// и сокращение размера (см. RangeFactor ниже).
			if len(st.prices) >= 30 {
				if rg := regime.Detect(st.prices); rg.Mode == regime.Range {
					if p.AvoidSideways {
						continue
					}
					if p.RangeGuard && p.RangeMinScore > 0 && sc < p.RangeMinScore {
						continue
					}
				}
			}
			// Дедлайн новых входов (как --last-entry): после него не входим, чтобы
			// не закрываться принудительно к закрытию дня («жёсткий рез»).
			if p.LastEntryMinute > 0 {
				tt := b.t.In(time.FixedZone("MSK", 3*60*60))
				if tt.Hour()*60+tt.Minute() >= p.LastEntryMinute {
					continue
				}
			}
			// Утренний гейт (зеркало --no-entry-first): не входить в первые N минут сессии.
			if p.NoEntryFirstMin > 0 {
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
			// RVOL-подтверждение (Scanz/TrendSpider): вход только при повышенном объёме.
			if p.RVOLMin > 0 && rvolOf(st) < p.RVOLMin {
				continue
			}
			if cash <= 0 {
				continue
			}
			stopDist := entryStopDistOf(st)
			riskShares, _ := rk.PositionSize(b.p, stopDist, cash, equityTotal())
			shares := riskShares
			// Режим рынка режет размер в «волатильном» состоянии — как в движке
			// (engine.go: SizeFactor). Повтор памятки: до округления до лота.
			if p.Regime && len(st.prices) >= 30 {
				if rg := regime.Detect(st.prices); rg.SizeFactor > 0 {
					shares = int(float64(shares) * rg.SizeFactor)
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
			pending = append(pending, pendingEntry{
				ticker: b.k, shares: shares, fill: buyFill(b.p),
				stopDist: stopDist, score: sc, barIdx: i,
			})
		}
		// Открытие шорта: сильная рекомендация продажи (Score<0) без позиции.
		if st.qty == 0 && sig == strategy.Sell && sc < 0 && p.Short {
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
			// Мин. балл композита для шорта (по модулю) — отсекаем слабые рекомендации.
			if p.MinScore > 0 && sc > -p.MinScore {
				continue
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
				if rg := regime.Detect(st.prices); rg.Mode == regime.Range {
					if p.AvoidSideways {
						continue
					}
					if p.RangeGuard && p.RangeMinScore > 0 && -sc < p.RangeMinScore {
						continue
					}
				}
			}
			// Дедлайн новых входов (как --last-entry): после него не входим, чтобы
			// не закрываться принудительно к закрытию дня («жёсткий рез»).
			if p.LastEntryMinute > 0 {
				tt := b.t.In(time.FixedZone("MSK", 3*60*60))
				if tt.Hour()*60+tt.Minute() >= p.LastEntryMinute {
					continue
				}
			}
			// Утренний гейт (зеркало --no-entry-first): не входить в первые N минут сессии.
			if p.NoEntryFirstMin > 0 {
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
			if cash <= 0 {
				continue
			}
			stopDist := entryStopDistOf(st)
			riskShares, _ := rk.ShortSize(b.p, stopDist, cash, equityTotal())
			shares := riskShares
			if p.Regime && len(st.prices) >= 30 {
				if rg := regime.Detect(st.prices); rg.SizeFactor > 0 {
					shares = int(float64(shares) * rg.SizeFactor)
				}
			}
			// Мягкий боковик-фильтр шорта.
			if p.RangeGuard && p.RangeFactor >= 0 && p.RangeFactor < 1 && len(st.prices) >= 30 {
				if rg := regime.Detect(st.prices); rg.Mode == regime.Range {
					shares = int(float64(shares) * p.RangeFactor)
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
			pending = append(pending, pendingEntry{
				ticker: b.k, isShort: true, shares: shares, fill: sellFill(b.p),
				stopDist: stopDist, score: sc, barIdx: i,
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
	return &BasketResult{Full: rep, Trades: trades, Dates: len(bars)}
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
