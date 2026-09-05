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
}

// Trade — одна закрытая сделка.
type Trade struct {
	EntryTime, ExitTime int
	ReturnPct           float64 // чистая доходность сделки, % (с комиссиями)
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
	full := simulate(ind, candles, p, "полный")
	var oos Report
	if p.OOSFrac > 0 && p.OOSFrac < 1 {
		cut := int(float64(len(candles)) * (1 - p.OOSFrac))
		if cut < 2 {
			cut = 2
		}
		if cut < len(candles) {
			oos = simulate(ind, candles[cut:], p, "out-of-sample")
		}
	}
	return &Result{Full: full, OOS: oos, Trades: collectTrades(ind, candles, p)}
}

// simulate прогоняет стратегию по сегменту свечей и возвращает метрики.
func simulate(ind interface{}, candles []moex.Candle, p Params, label string) Report {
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
	grossProfit, grossLoss := 0.0, 0.0

	peak := p.Initial
	maxDD := 0.0
	prevEq := p.Initial
	var logRets []float64

	// closeOut закрывает позицию по цене i-й свечи (выходной день), считает
	// метрики сделки и освобождает капитал. Используется на сигнале продажи,
	// на последней свече истории и на внутридневном принудительном выходе.
	// Возврат — доходность на вложенный капитал (с комиссией на вход и выход),
	// т.е. на entry*shares, как и в roe(); раньше в знаменателе не хватало
	// множителя shares, из-за чего каждая сделка выглядела «прибыльной» и
	// profit factor всегда был бесконечным.
	closeOut := func(i int) {
		proceeds := shares * prices[i] * (1 - p.Cost.CommissionPct)
		ret := (proceeds/(entry*shares*(1+p.Cost.CommissionPct)) - 1) * 100
		if ret > 0 {
			grossProfit += ret
		} else {
			grossLoss += -ret
		}
		if proceeds > entry*shares*(1+p.Cost.CommissionPct) {
			wins++
		}
		cash = proceeds
		shares = 0
		trades++
		inTrade = false
	}

	// Индексы последних свечей торговых дней (внутридневной режим).
	endOfDay := endOfDayIndices(candles) // []int, хронологически
	eod := make(map[int]bool, len(endOfDay))
	for _, i := range endOfDay {
		eod[i] = true
	}

	for i := range prices {
		sig, _, _ := strategy.Evaluate(ind, cs[:i+1])
		// Признак покупки в текущем баре: позицию, только что открытую на
		// последней свече дня, внутридневной выход не закрывает в том же баре
		// (иначе сделка вырождается в «купил и сразу продал» с двойной комиссией).
		justBought := false

		switch {
		case !inTrade && sig == strategy.Buy:
			entry = prices[i]
			shares = cash / (prices[i] * (1 + p.Cost.CommissionPct))
			cash = 0
			inTrade = true
			justBought = true
		case inTrade && sig == strategy.Sell:
			closeOut(i)
		}

		// Внутридневной режим «максимального выхода до закрытия дня»: позиция,
		// которую не держим через ночь, закрывается на последней свече дня.
		// Открытая только что (justBought), она ещё не «прошла день» — не трогаем.
		if inTrade && !justBought && p.Intraday && !p.HoldOvernight && eod[i] {
			closeOut(i)
		}

		eq := cash + shares*prices[i]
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
	rep.ProfitFactor = ratio(grossProfit, grossLoss)

	bh := buyHoldIndex(ind, cs)
	if bh >= 0 && prices[bh] > 0 {
		rep.BuyHoldPct = (prices[len(prices)-1]/prices[bh] - 1) * 100
	}
	return rep
}

// buyHoldIndex — первый индекс не-Hold сигнала (точка старта Buy&Hold).
func buyHoldIndex(ind interface{}, cs []strategy.Candle) int {
	for i := range cs {
		if s, _, _ := strategy.Evaluate(ind, cs[:i+1]); s != strategy.Hold {
			return i
		}
	}
	return -1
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

	// Закрытие (по сигналу или внутридневному выходу) фиксирует сделку.
	close := func(i int) {
		trades = append(trades, Trade{EntryTime: entryIdx, ExitTime: i, ReturnPct: roe(entry, prices[i], p.Cost.CommissionPct)})
		inTrade = false
	}

	endOfDay := endOfDayIndices(candles)
	eod := make(map[int]bool, len(endOfDay))
	for _, i := range endOfDay {
		eod[i] = true
	}

	for i := range prices {
		sig, _, _ := strategy.Evaluate(ind, cs[:i+1])
		justBought := false
		switch {
		case !inTrade && sig == strategy.Buy:
			entry = prices[i]
			entryIdx = i
			inTrade = true
			justBought = true
		case inTrade && sig == strategy.Sell:
			close(i)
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
