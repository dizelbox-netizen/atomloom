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
}

// BasketResult — итог корзинного прогона.
type BasketResult struct {
	Full   Report
	Trades []Trade
	Dates  int // сколько шагов/дней просимуллировано
}

// bpos — состояние одной бумаги внутри корзинной симуляции.
type bpos struct {
	prices  []float64 // накопленный ряд цен для стратегии
	last    float64   // последняя известная цена
	qty     int
	avg     float64
	stop    float64 // текущий (возможно скользящий) стоп
	lastBuy int     // индекс шага последней покупки (для cooldown)
}

// RunBasket прогоняет стратегию ind по «корзине» stocks и возвращает метрики,
// повторяющие поведение движка: общий капитал, отдельные позиции на бумагу,
// риск-размер, trailing-стоп, cooldown и внутридневной выход к закрытию дня.
func RunBasket(ind strategy.Indicator, stocks []BasketStock, p BasketParams) *BasketResult {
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
		t time.Time
		k string
		p float64
	}
	var bars []bar
	for _, s := range stocks {
		for _, c := range s.Candles {
			bars = append(bars, bar{c.Begin, s.Ticker, c.Close})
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
	// trail — скользящий стоп: движется только вверх за ценой.
	trail := func(st *bpos, price float64) {
		if c := price * (1 - stopDistOf(st)); c > st.stop {
			st.stop = c
		}
	}
	// close — полная продажа позиции по цене fill; фиксирует сделку и прибыль.
	closePos := func(st *bpos, fill float64, barIdx int) {
		if st.qty <= 0 {
			return
		}
		notional := st.avg * float64(st.qty)
		buyComm := notional * p.Cost.CommissionPct
		sellComm := fill * float64(st.qty) * p.Cost.CommissionPct
		realized := (fill-st.avg)*float64(st.qty) - buyComm - sellComm
		ret := 0.0
		if notional > 0 {
			ret = realized / notional * 100
		}
		if realized >= 0 {
			profit += realized
		} else {
			loss += -realized
		}
		trades = append(trades, Trade{ExitTime: barIdx, ReturnPct: ret})
		cash += fill * float64(st.qty)
		st.qty, st.avg = 0, 0
	}
	// equityTotal — свободный капитал + стоимость открытых позиций.
	equityTotal := func() float64 {
		total := cash
		for _, st := range stOf {
			if st.qty > 0 {
				total += float64(st.qty) * st.last
			}
		}
		return total
	}
	// eod — выход всех внутридневных позиций в конце дня (кроме HoldOvernight).
	// Прибыльные «сметаем», убыточные закрываем, чтобы не тащить через ночь.
	eod := func(barIdx int) {
		if !p.Intraday {
			return
		}
		for k, st := range stOf {
			if st.qty <= 0 || hold[k] {
				continue
			}
			if st.last > st.avg*hurdle {
				closePos(st, st.last, barIdx) // фиксация прибыли
				continue
			}
			closePos(st, st.last, barIdx) // жёсткий рез убытка к закрытию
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
			// День закончился: внутридневной выход по ценам последнего бара дня и точка
			// капитала на конец дня (для кривой equity/Sharpe).
			eod(i)
			eqSeries = append(eqSeries, equityTotal())
			curDay = day
		}

		st.prices = append(st.prices, b.p)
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

		if p.Trailing && st.qty > 0 {
			trail(st, b.p)
		}
		// Стоп-лосс: цена пробила текущий стоп → продажа всего по рынку.
		if st.qty > 0 && st.stop > 0 && b.p <= st.stop {
			closePos(st, b.p, i)
			continue
		}
		sig, _ := ind.Signal(st.prices)
		if st.qty > 0 && sig == strategy.Sell {
			closePos(st, b.p*(1-p.SellBias), i)
			continue
		}
		if st.qty == 0 && sig == strategy.Buy && scoreOf(ind, st.prices) > 0 {
			if p.Cooldown > 0 && st.lastBuy > 0 && i-st.lastBuy < p.Cooldown {
				continue
			}
			if cash <= 0 {
				continue
			}
			stopDist := stopDistOf(st)
			shares, _ := rk.PositionSize(b.p, stopDist, cash, equityTotal())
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
		}
	}
	eod(len(bars) - 1)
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
	return &BasketResult{Full: rep, Trades: trades, Dates: len(bars)}
}

// scoreOf возвращает численный балл силы бумаги (0/Scored/VolScored), как в движке.
func scoreOf(ind strategy.Indicator, prices []float64) float64 {
	switch v := ind.(type) {
	case strategy.VolScored:
		return v.ScoreVol(prices, nil)
	case strategy.Scored:
		return v.Score(prices)
	case strategy.Indicator:
		s, _ := v.Signal(prices)
		switch s {
		case strategy.Buy:
			return 1
		case strategy.Sell:
			return -1
		}
	}
	return 0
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
