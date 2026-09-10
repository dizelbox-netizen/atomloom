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
	"tradertip/internal/moex"
	"tradertip/internal/regime"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// BasketStock — одна бумага корзины с историей свечей.
type BasketStock struct {
	Ticker  string
	Lot     int
	Candles []moex.Candle
}

// BasketParams — параметры корзинного прогона (зеркало настроек движка).
type BasketParams struct {
	Initial       float64             // стартовый капитал
	Cost          execution.CostModel // комиссии/спред/скольжение
	Risk          risk.Config         // риск-размер позиции (PerTradeRisk, MaxPosShare)
	Trailing      bool                // скользящий стоп вверх за ценой
	MinStopPct    float64             // нижняя граница стопа (против ложных стопов)
	Intraday      bool                // внутридневной выход к закрытию дня
	HoldOvernight []string            // тикеры, разрешённые держать через ночь
	BuyBias       float64             // запас выше рынка для покупки (маркетибельная лимитка)
	SellBias      float64             // запас ниже рынка для продажи
	Cooldown      int                 // мин. баров между покупками одной бумаги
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
	RVOLMin      float64 // RVOL-подтверждение входов: относительный объём (сумма последних 5 баров к предыдущим 5) >= порога; 0 — выкл
	MinScore     float64 // мин. балл композита для НОВЫХ входов (лонга и шорта по модулю); 0 — выкл
	MaxPositions int     // лимит одновременных длинных позиций (топ-N); 0 — без ограничения
	MaxShorts    int     // лимит одновременных шортов; 0 — без ограничения
	Rebalance    bool    // ребаланс-тримм перевесов к целевому весу (частичный выход)
	TrimThresh   float64 // множитель целевого веса позиции, после которого триммим (по умолч. 1.5)
	InverseVol   bool    // риск-парити: размер позиции обратно пропорционален волатильности (Composer)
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
	prices  []float64         // накопленный ряд цен закрытия (для волатильности)
	candles []strategy.Candle // накопленные свечи для свечной стратегии
	last    float64           // последняя известная цена
	qty     int
	avg     float64
	stop    float64 // текущий (возможно скользящий) стоп
	lastBuy int     // индекс шага последней покупки (для cooldown)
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
	hurdle := 1 + 2*(p.Cost.CommissionPct+p.Cost.SpreadPct+p.Cost.SlippagePct)
	if hurdle < 1.001 {
		hurdle = 1.001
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

	stOf := map[string]*bpos{}
	lotOf := map[string]int{}
	for _, s := range stocks {
		l := s.Lot
		if l < 1 {
			l = 1
		}
		lotOf[s.Ticker] = l
	}
	rk := risk.New(p.Risk)
	msk := time.FixedZone("MSK", 3*60*60)
	dayOf := func(t time.Time) string { return t.In(msk).Format("2006-01-02") }

	cash := p.Initial
	var trades []Trade
	profit, loss := 0.0, 0.0

	var eqSeries []float64
	peak, maxDD := p.Initial, 0.0
	curDay := ""

	// stopDistOf — расстояние стопа от цены (2× волатильности, но не теснее пола).
	stopDistOf := func(st *bpos) float64 {
		d := 2 * strategy.RecentVol(st.prices)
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
			cash += fill * s
		} else {
			isShort = true
			// Шорт: на входе «продали» по avg, на выходе выкупаем по fill.
			inComm := notional * p.Cost.CommissionPct
			outComm := fill * s * p.Cost.CommissionPct
			realized = (st.avg-fill)*s - inComm - outComm
			lev := p.Leverage
			if lev <= 0 {
				lev = 1
			}
			if notional > 0 {
				ret = realized / (notional / lev) * 100 // доходность на маржу
			}
			cash += realized
		}
		if realized >= 0 {
			profit += realized
		} else {
			loss += -realized
		}
		trades = append(trades, Trade{ExitTime: barIdx, ReturnPct: ret, Short: isShort})
		st.qty, st.avg, st.stop = 0, 0, 0
	}
	// equityTotal — свободный капитал + стоимость открытых позиций (для шорта —
	// нереализованный P/L: прибыль при падении цены).
	equityTotal := func() float64 {
		total := cash
		for _, st := range stOf {
			if st.qty > 0 {
				total += float64(st.qty) * st.last
			} else if st.qty < 0 {
				total += (st.avg - st.last) * float64(-st.qty)
			}
		}
		return total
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
			closePos(st, st.last, barIdx)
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
	// trimPos режет позицию до targetQty (по знаку направления) частичным закрытием
	// избытка по худшей цене исполнения; реализованную прибыль/убыток не считаем
	// отдельной сделкой (чтобы не засорять win rate триммингом), но учитываем в P/L.
	trimPos := func(st *bpos, targetQty, fill float64) {
		if st.qty > 0 && targetQty < float64(st.qty) && targetQty >= 0 {
			sell := float64(st.qty) - targetQty
			realized := (fill-st.avg)*sell - st.avg*sell*p.Cost.CommissionPct - fill*sell*p.Cost.CommissionPct
			cash += fill * sell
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
			cash += realized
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
		targetVal := dep * maxBasketShare * p.TrimThresh
		for k, st := range stOf {
			if st.qty == 0 || st.last <= 0 {
				continue
			}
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
			fill := st.last * (1 - p.SellBias) // для шорта buyBias ниже
			if st.qty < 0 {
				fill = st.last * (1 + p.BuyBias)
			}
			trimPos(st, targetQty, fill)
		}
	}

	for i, b := range bars {
		st := stOf[b.k]
		if st == nil {
			st = &bpos{}
			stOf[b.k] = st
		}
		day := dayOf(b.t)
		if day != curDay {
			// День закончился: внутридневной выход по ценам последнего бара дня, ребаланс-
			// тримм перевесов и точка капитала на конец дня (для кривой equity/Sharpe).
			eod(i)
			trimPortfolio(i)
			eqSeries = append(eqSeries, equityTotal())
			curDay = day
		}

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

		if p.Trailing && st.qty != 0 {
			trail(st, b.p)
		}
		// Стоп-лосс: для лонга при пробитии вниз, для шорта (инвертирован) при росте.
		if st.qty > 0 && st.stop > 0 && b.p <= st.stop {
			closePos(st, b.p, i)
			continue
		}
		if st.qty < 0 && st.stop > 0 && b.p >= st.stop {
			closePos(st, b.p, i)
			continue
		}
		sig, _, sc := strategy.Evaluate(ind, st.candles)
		if st.qty > 0 && sig == strategy.Sell {
			closePos(st, b.p*(1-p.SellBias), i)
			continue
		}
		if st.qty < 0 && sig == strategy.Buy {
			closePos(st, b.p*(1+p.BuyBias), i) // покрытие шорта по сигналу покупки
			continue
		}
		if st.qty == 0 && sig == strategy.Buy && sc > 0 {
			// Мин. балл композита для входа (как MinEntryScore движка): отсекаем слабые.
			if p.MinScore > 0 && sc < p.MinScore {
				continue
			}
			if p.Cooldown > 0 && st.lastBuy > 0 && i-st.lastBuy < p.Cooldown {
				continue
			}
			// Трендовый фильтр: не покупаем, пока цена ниже долгой SMA — отсекаем входы
			// «в падающий нож». При недостатке данных фильтр не применяем.
			if p.TrendBars > 0 && len(st.prices) >= p.TrendBars {
				if sma := strategy.SMA(st.prices, p.TrendBars); !math.IsNaN(sma) && b.p < sma {
					continue
				}
			}
			// RVOL-подтверждение (Scanz/TrendSpider): вход только при повышенном объёме.
			if p.RVOLMin > 0 && rvolOf(st) < p.RVOLMin {
				continue
			}
			// Топ-N ротация (Trade Ideas): при достигнутом лимите долгих позиций не входим.
			if p.MaxPositions > 0 {
				if lo, _ := counts(); lo >= p.MaxPositions {
					continue
				}
			}
			if cash <= 0 {
				continue
			}
			stopDist := stopDistOf(st)
			shares, _ := rk.PositionSize(b.p, stopDist, cash, equityTotal())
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
			if l := lotOf[b.k]; l > 1 {
				shares = (shares / l) * l
			}
			if shares <= 0 {
				continue
			}
			fill := b.p * (1 + p.BuyBias)
			if fill*float64(shares)*(1+p.Cost.CommissionPct) > cash {
				continue
			}
			cash -= fill * float64(shares) * (1 + p.Cost.CommissionPct)
			st.qty, st.avg, st.lastBuy = shares, fill, i
			st.stop = b.p * (1 - stopDist)
			continue
		}
		// Открытие шорта: сильная рекомендация продажи (Score<0) без позиции.
		if st.qty == 0 && sig == strategy.Sell && sc < 0 && p.Short {
			// Мин. балл композита для шорта (по модулю) — отсекаем слабые рекомендации.
			if p.MinScore > 0 && sc > -p.MinScore {
				continue
			}
			if p.Cooldown > 0 && st.lastBuy > 0 && i-st.lastBuy < p.Cooldown {
				continue
			}
			// Трендовый фильтр шорта: открываем только при нисходящем тренде.
			if p.TrendBars > 0 && len(st.prices) >= p.TrendBars {
				if sma := strategy.SMA(st.prices, p.TrendBars); !math.IsNaN(sma) && b.p > sma {
					continue
				}
			}
			// RVOL-подтверждение (Scanz/TrendSpider): вход только при повышенном объёме.
			if p.RVOLMin > 0 && rvolOf(st) < p.RVOLMin {
				continue
			}
			// Топ-N ротация (Trade Ideas): при достигнутом лимите шортов не входим.
			if p.MaxShorts > 0 {
				if _, sh := counts(); sh >= p.MaxShorts {
					continue
				}
			}
			if cash <= 0 {
				continue
			}
			stopDist := stopDistOf(st)
			shares, _ := rk.ShortSize(b.p, stopDist, cash, equityTotal())
			if p.Regime && len(st.prices) >= 30 {
				if rg := regime.Detect(st.prices); rg.SizeFactor > 0 {
					shares = int(float64(shares) * rg.SizeFactor)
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
			if l := lotOf[b.k]; l > 1 {
				shares = (shares / l) * l
			}
			if shares <= 0 {
				continue
			}
			fill := b.p * (1 - p.SellBias)
			lev := p.Leverage
			if lev <= 0 {
				lev = 1
			}
			// Маржа (замороженные средства) не должна превысить свободный капитал.
			if fill*float64(shares)*(1+p.Cost.CommissionPct)/lev > cash {
				continue
			}
			st.qty, st.avg, st.lastBuy = -shares, fill, i
			st.stop = b.p * (1 + stopDist)
		}
	}
	eod(len(bars) - 1)
	trimPortfolio(len(bars) - 1)
	eq := equityTotal()
	eqSeries = append(eqSeries, eq)

	rep := Report{Label: "basket", Capital: eq, TotalRetPct: (eq - p.Initial) / p.Initial * 100}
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
	rep.Calmar = calmar(p.Initial, eq, len(eqSeries), maxDD)
	return &BasketResult{Full: rep, Trades: trades, Dates: len(bars)}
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
