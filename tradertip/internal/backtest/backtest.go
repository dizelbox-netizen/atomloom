// Пакет backtest — блок бэктестинга и валидации стратегии. Прогоняет стратегию
// по историческим (обычно многолетним дневным) свечам с учётом комиссий и
// проскальзывания, считает метрики (доходность, Buy&Hold, win rate, max drawdown,
// Sharpe, profit factor), делает out-of-sample проверку на отложенном периоде и
// Monte Carlo симуляции (сколько раз стратегия «сольёт» депозит).
package backtest

import (
	"math"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// Params — параметры прогона.
type Params struct {
	Initial     float64             // стартовый капитал
	Cost        execution.CostModel // комиссии/спред/проскальзывание
	OOSFrac     float64             // доля истории, откладываемая для out-of-sample (0..1)
	MaxDrawdown float64             // «готовый» порог просадки (для справки)
	// Intraday — внутридневной режим: открытая позиция принудительно закрывается
	// на последней свече торгового дня, чтобы не тащить её через ночь.
	Intraday bool
	// HoldOvernight — если внутридневной режим включён, а значение true, то нашу
	// (единственную) бумагу разрешено держать через ночь, принудительный выход
	// не применяется.
	HoldOvernight bool
	// Short — разрешена ли маржинальная торговля/шорты: по сильной рекомендации
	// продажи (Score<0) без позиции открывается короткая позиция и покрывается к
	// закрытию дня. P/L шорта — при падении цены.
	Short bool
	// Leverage — плечо при открытии шорта (маржа = notional/Leverage). 0 → 1.
	Leverage float64
}

// Trade — одна закрытая сделка.
type Trade struct {
	EntryTime, ExitTime int
	ReturnPct           float64 // чистая доходность сделки, % (с комиссиями)
	Short               bool    // открыта как короткая позиция (шорт)
	Ticker              string  // бумага (заполняется корзинным бэктестом; в одиночном пусто)
	// Margin — маржа/вложенный капитал сделки. Для лонга это номинал, для шорта —
	// номинал/плечо. Если 0, Monte Carlo считает сделку полнослизовой (совместимость
	// со старым одиночным бэктестом).
	Margin float64
	// Score/AIStrat — балл входа и признак ИИ-входа (заполняет корзинный бэктест):
	// пер-ячеечный контрфакт грида самонастройки («Подобрать сейчас»).
	Score   float64
	AIStrat bool
}

// Report — набор метрик одного прогона.
type Report struct {
	Label        string  // "полный" | "out-of-sample"
	Capital      float64 // финальный капитал
	TotalRetPct  float64 // общая доходность, %
	BuyHoldPct   float64 // Buy&Hold за тот же период, %
	Trades       int
	Wins         int
	WinRate      float64 // %
	MaxDrawdown  float64 // доля (0.2 => 20%)
	Sharpe       float64 // годовая, по дневным изменениям капитала
	ProfitFactor float64
	Calmar       float64 // годовая доходность (CAGR) к максимальной просадке
}

// Result — итог прогона: полный отчёт + OOS-валидация + список сделок.
type Result struct {
	Full   Report
	OOS    Report
	Trades []Trade
}

// Run выполняет бэктест по свечам (дневным) в хронологическом порядке.
// ind — любая стратегия (legacy по Close или свечная OHLC+объём), оценивается
// единообразно через strategy.Evaluate.
func Run(ind interface{}, candles []moex.Candle, p Params) *Result {
	if p.Initial <= 0 {
		p.Initial = 100_000
	}
	full := simulate(ind, candles, p, "полный", 0)
	var oos Report
	if p.OOSFrac > 0 && p.OOSFrac < 1 {
		cut := int(float64(len(candles)) * (1 - p.OOSFrac))
		if cut < 2 {
			cut = 2
		}
		if cut < len(candles) {
			// OOS получает прогрев индикаторов из предыдущих баров, но торговлю
			// начинает только с cut. Без прогрева первая часть OOS была бы пустой
			// из-за недостатка данных, а метрики были бы занижены.
			warmup := 200
			from := cut - warmup
			if from < 0 {
				from = 0
			}
			oos = simulate(ind, candles[from:], p, "out-of-sample", cut-from)
		}
	}
	return &Result{Full: full, OOS: oos, Trades: collectTrades(ind, candles, p)}
}

// simulate прогоняет стратегию по сегменту свечей и возвращает метрики.
func simulate(ind interface{}, candles []moex.Candle, p Params, label string, tradeStart int) Report {
	prices := make([]float64, len(candles))
	cs := make([]strategy.Candle, len(candles))
	for i, c := range candles {
		prices[i] = c.Close
		cs[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	rep := Report{Label: label, Capital: p.Initial}
	if len(prices) == 0 {
		return rep
	}

	cash := p.Initial
	shares := 0.0
	inTrade := false
	entry := 0.0
	trades, wins := 0, 0
	profitAmount, lossAmount := 0.0, 0.0

	peak := p.Initial
	maxDD := 0.0
	prevEq := p.Initial
	var logRets []float64

	// closeOut закрывает позицию по цене i-й свечи (выходной день), считает
	// метрики сделки и освобождает капитал. Используется на сигнале продажи,
	// на последней свече истории и на внутридневном принудительном выходе.
	// Возврат — доходность на вложенный капитал (с комиссией на вход и выход),
	// т.е. на entry*|shares|. Позиция знаковая: shares<0 — шорт, его P/L при падении
	// цены (entry - exit), income только на покрытии.
	closeOut := func(i int) {
		px := prices[i]
		if shares > 0 {
			exitPx := p.Cost.FillPrice(px, false)
			proceeds := shares * exitPx * (1 - p.Cost.CommissionPct)
			invested := entry * shares * (1 + p.Cost.CommissionPct)
			pnl := proceeds - invested
			if pnl >= 0 {
				profitAmount += pnl
			} else {
				lossAmount += -pnl
			}
			if pnl > 0 {
				wins++
			}
			cash = proceeds
		} else {
			// Шорт: на входе «продали» |shares| по entry (капитал высвобожден), на
			// выходе выкупаем по цене исполнения buy-fill. Прибыль при падении цены,
			// доходность на маржу.
			s := -shares
			exitPx := p.Cost.FillPrice(px, true)
			grossSell := entry * s
			buyCost := exitPx * s
			pnl := grossSell*(1-p.Cost.CommissionPct) - buyCost*(1+p.Cost.CommissionPct)
			lev := p.Leverage
			if lev < 1 {
				lev = 1
			}
			if pnl >= 0 {
				profitAmount += pnl
			} else {
				lossAmount += -pnl
			}
			if pnl > 0 {
				wins++
			}
			cash += pnl
		}
		shares = 0
		trades++
		inTrade = false
	}

	// Нереализованная стоимость позиции: лонг = shares*price, шорт = (entry-price)*|shares|.
	unrealized := func(px float64) float64 {
		if shares > 0 {
			return shares * px
		}
		return (entry - px) * (-shares)
	}

	// Индексы последних свечей торговых дней (внутридневной режим).
	endOfDay := endOfDayIndices(candles) // []int, хронологически
	eod := make(map[int]bool, len(endOfDay))
	for _, i := range endOfDay {
		eod[i] = true
	}

	for i := range prices {
		if i < tradeStart {
			eq := cash + unrealized(prices[i])
			if eq > peak {
				peak = eq
			}
			if dd := (peak - eq) / peak; dd > maxDD {
				maxDD = dd
			}
			// Прогрев не должен разбавлять Sharpe нулевыми доходностями:
			// метрика считается только по торговому участку OOS.
			if i >= tradeStart && i > 0 && prevEq > 0 {
				logRets = append(logRets, math.Log(eq/prevEq))
			}
			prevEq = eq
			continue
		}
		if setOf, ok := ind.(*strategy.Set); ok {
			setOf.SetBreakoutWindow(breakoutOpenWindow(candles[i].Begin))
		}
		sig, _, score := strategy.Evaluate(ind, cs[:i+1])
		// Признак входа в текущем баре: позицию, только что открытую на последней
		// свече дня, внутридневной выход не закрывает в том же баре (иначе сделка
		// вырождается в «купил и сразу продал» с двойной комиссией).
		justBought := false

		switch {
		case !inTrade && sig == strategy.Buy:
			entry = p.Cost.FillPrice(prices[i], true)
			shares = cash / (entry * (1 + p.Cost.CommissionPct))
			cash = 0
			inTrade = true
			justBought = true
		case !inTrade && sig == strategy.Sell && p.Short && score < 0:
			// Открытие шорта: маржа = notional/Leverage.
			entry = p.Cost.FillPrice(prices[i], false)
			lev := p.Leverage
			if lev < 1 {
				lev = 1
			}
			shares = -(cash * lev) / (entry * (1 + p.Cost.CommissionPct))
			inTrade = true
			justBought = true
		case inTrade && sig == strategy.Sell && shares > 0:
			closeOut(i)
		case inTrade && sig == strategy.Buy && shares < 0:
			closeOut(i) // покрытие шорта по сигналу покупки
		}

		// Внутридневной режим «максимального выхода до закрытия дня»: позиция,
		// которую не держим через ночь, закрывается на последней свече дня.
		// Открытая только что (justBought), она ещё не «прошла день» — не трогаем.
		if inTrade && !justBought && p.Intraday && !p.HoldOvernight && eod[i] {
			closeOut(i)
		}

		eq := cash + unrealized(prices[i])
		if eq > peak {
			peak = eq
		}
		if dd := (peak - eq) / peak; dd > maxDD {
			maxDD = dd
		}
		if i > 0 && prevEq > 0 {
			logRets = append(logRets, math.Log(eq/prevEq))
		}
		prevEq = eq
	}
	if inTrade { // незакрытая позиция — фиксируем по последней цене
		closeOut(len(prices) - 1)
	}

	rep.Capital = cash
	rep.TotalRetPct = (cash - p.Initial) / p.Initial * 100
	rep.Trades = trades
	rep.Wins = wins
	if trades > 0 {
		rep.WinRate = float64(wins) / float64(trades) * 100
	}
	rep.MaxDrawdown = maxDD
	rep.Sharpe = sharpe(logRets)
	// Profit factor считаем в деньгах, а не в процентах: при плече и изменяющемся
	// капитале процентные потери/прибыли несопоставимы по вкладу в итог.
	rep.ProfitFactor = ratio(profitAmount, lossAmount)
	rep.Calmar = calmar(p.Initial, cash, len(prices)-tradeStart, maxDD)

	bh := tradeStart
	if bh >= 0 && bh < len(prices) && prices[bh] > 0 {
		rep.BuyHoldPct = (prices[len(prices)-1]/prices[bh] - 1) * 100
	}
	return rep
}

// buyHoldIndex — точка старта Buy&Hold. Возврат к первому доступному закрытию
// делает базу честной: ранее она сдвигалась на первую рекомендацию и зависела
// от прогрева индикаторов, что искажало сравнение стратегий.
func buyHoldIndex(_ interface{}, cs []strategy.Candle) int {
	if len(cs) == 0 || cs[0].Close <= 0 {
		return -1
	}
	return 0
}

// collectTrades возвращает список закрытых сделок (для Monte Carlo).
func collectTrades(ind interface{}, candles []moex.Candle, p Params) []Trade {
	prices := make([]float64, len(candles))
	cs := make([]strategy.Candle, len(candles))
	for i, c := range candles {
		prices[i] = c.Close
		cs[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
	}
	var trades []Trade
	entry := 0.0
	entryIdx := 0
	inTrade := false
	short := false // текущая позиция — шорт

	// Закрытие (по сигналу или внутридневному выходу) фиксирует сделку.
	close := func(i int) {
		ret := 0.0
		if short {
			// Вход шорта — продажа по sell-fill, покрытие — покупка по buy-fill.
			// Возвращаем P/L на маржу, как в основном прогоне.
			exitPx := p.Cost.FillPrice(prices[i], true)
			pnl := entry*(1-p.Cost.CommissionPct) - exitPx*(1+p.Cost.CommissionPct)
			lev := p.Leverage
			if lev < 1 {
				lev = 1
			}
			ret = pnl / (entry / lev) * 100
		} else {
			exitPx := p.Cost.FillPrice(prices[i], false)
			proceeds := exitPx * (1 - p.Cost.CommissionPct)
			invested := entry * (1 + p.Cost.CommissionPct)
			ret = (proceeds/invested - 1) * 100
		}
		trades = append(trades, Trade{EntryTime: entryIdx, ExitTime: i, ReturnPct: ret, Short: short})
		inTrade = false
	}

	endOfDay := endOfDayIndices(candles)
	eod := make(map[int]bool, len(endOfDay))
	for _, i := range endOfDay {
		eod[i] = true
	}

	for i := range prices {
		if setOf, ok := ind.(*strategy.Set); ok {
			setOf.SetBreakoutWindow(breakoutOpenWindow(candles[i].Begin))
		}
		sig, _, score := strategy.Evaluate(ind, cs[:i+1])
		justBought := false
		switch {
		case !inTrade && sig == strategy.Buy:
			entry = p.Cost.FillPrice(prices[i], true)
			entryIdx = i
			inTrade = true
			short = false
			justBought = true
		case !inTrade && sig == strategy.Sell && p.Short && score < 0:
			entry = p.Cost.FillPrice(prices[i], false)
			entryIdx = i
			inTrade = true
			short = true
			justBought = true
		case inTrade && sig == strategy.Sell && !short:
			close(i)
		case inTrade && sig == strategy.Buy && short:
			close(i) // покрытие шорта
		}
		// Внутридневной выход не трогает позицию, открытую в том же баре.
		if inTrade && !justBought && p.Intraday && !p.HoldOvernight && eod[i] {
			close(i)
		}
	}
	if inTrade {
		close(len(prices) - 1)
	}
	return trades
}

// endOfDayIndices возвращает индексы последних свечей каждого торгового дня
// (в хронологическом порядке). При дневных свечах каждая свеча — отдельный день.
func endOfDayIndices(candles []moex.Candle) []int {
	var out []int
	var lastDay string
	for i, c := range candles {
		d := c.Begin.Format("2006-01-02")
		if d != lastDay {
			if i > 0 {
				out = append(out, i-1) // закрываем предыдущий день его последней свечой
			}
			lastDay = d
		}
	}
	if len(candles) > 0 {
		out = append(out, len(candles)-1) // последняя свеча истории
	}
	return out
}

// roe — доходность сделки на капитал (с учётом комиссии на вход и выход).
func roe(entry, exit, commission float64) float64 {
	costIn := entry * (1 + commission)
	proceeds := exit * (1 - commission)
	return (proceeds/costIn - 1) * 100
}

func sharpe(logRets []float64) float64 {
	if len(logRets) < 2 {
		return 0
	}
	m := 0.0
	for _, r := range logRets {
		m += r
	}
	m /= float64(len(logRets))
	v := 0.0
	for _, r := range logRets {
		d := r - m
		v += d * d
	}
	std := math.Sqrt(v / float64(len(logRets)-1))
	if std <= 0 {
		return 0
	}
	return m / std * math.Sqrt(252)
}

func ratio(profit, loss float64) float64 {
	if loss <= 0 {
		if profit > 0 {
			return math.Inf(1)
		}
		return 0
	}
	return profit / loss
}

// calmar считает отношение годовой доходности (CAGR) к максимальной просадке.
// bars — число свечей; годы аппроксимируем как bars/252 (торговых дней в году).
func calmar(initial, final float64, bars int, maxDD float64) float64 {
	if initial <= 0 || final <= 0 || bars <= 0 {
		return 0
	}
	// Профит без просадки — лучший риск-скорректированный результат. Возвращаем
	// +Inf, чтобы оптимизатор не предпочитал ему конечный Calmar с просадкой.
	if maxDD <= 0 {
		if final > initial {
			return math.Inf(1)
		}
		return 0
	}
	years := float64(bars) / 252
	if years <= 0 {
		return 0
	}
	cagr := math.Pow(final/initial, 1/years) - 1
	return cagr / maxDD
}
