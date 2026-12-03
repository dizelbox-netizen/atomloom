package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"
	"tradertip/internal/backtest"
	"tradertip/internal/console"
	"tradertip/internal/moex"
)

type singleBasketRunner func(interface{}, []backtest.BasketStock, backtest.BasketParams) *backtest.BasketResult

// A single instrument uses the same registered engine and data/metadata/risk
// checks as a basket. There is no separate fill, accounting or capital model.
func runSingleBasketExperiment(ind interface{}, stock backtest.BasketStock, p backtest.BasketParams, oos float64) *backtest.Result {
	return runSingleBasketWith(ind, stock, p, oos, runBasketExperiment)
}

func rejectSingleBasket(p backtest.BasketParams, reason string) *backtest.Result {
	rejected := backtest.RejectBasketResearch(p, reason).Full
	oos := rejected
	oos.Label = "out-of-sample"
	return &backtest.Result{Full: rejected, OOS: oos}
}

func copySingleStock(stock backtest.BasketStock, count int) backtest.BasketStock {
	stock.Candles = append([]moex.Candle(nil), stock.Candles[:count]...)
	if len(stock.AI) > 0 {
		stock.AI = append([]float64(nil), stock.AI[:count]...)
	}
	stock.ExecutionCandles = append([]moex.Candle(nil), stock.ExecutionCandles...)
	return stock
}

// The runner argument only isolates tests; the application wrapper above always
// supplies its durable registered boundary. No CLI flag can select a runner.
func runSingleBasketWith(ind interface{}, stock backtest.BasketStock, p backtest.BasketParams, oos float64, run singleBasketRunner) *backtest.Result {
	if run == nil || math.IsNaN(oos) || math.IsInf(oos, 0) || oos < 0 || oos >= 1 {
		return rejectSingleBasket(p, "single backtest requires a finite OOS fraction in [0,1)")
	}
	if len(stock.AI) > 0 && len(stock.AI) != len(stock.Candles) {
		return rejectSingleBasket(p, "single backtest AI/source lengths differ")
	}
	if oos == 0 {
		r := run(ind, []backtest.BasketStock{copySingleStock(stock, len(stock.Candles))}, p)
		r.Full.Label = "single asset · BACKTEST"
		return &backtest.Result{Full: r.Full, Trades: r.Trades}
	}
	if p.EvaluationWindow != nil || p.Signals != nil {
		return rejectSingleBasket(p, "single OOS split conflicts with an explicit evaluation window or bound signal cache")
	}
	if stock.IntervalMinutes <= 0 || stock.IntervalMinutes > 1440 {
		return rejectSingleBasket(p, "single OOS split requires an explicit source clock")
	}
	cut := int(float64(len(stock.Candles)) * (1 - oos))
	if cut < 2 || len(stock.Candles)-cut < 2 {
		return rejectSingleBasket(p, "single OOS split requires at least two own observations in each segment")
	}
	development := copySingleStock(stock, cut)
	developmentUntil := development.Candles[cut-1].Begin.Add(time.Duration(stock.IntervalMinutes) * time.Minute)
	if len(development.ExecutionCandles) > 0 {
		if p.Liquidity == nil || p.Liquidity.ExecutionIntervalMinutes <= 0 {
			return rejectSingleBasket(p, "single OOS execution tape requires an explicit physical clock")
		}
		tape := development.ExecutionCandles[:0]
		for _, bar := range development.ExecutionCandles {
			if !bar.Begin.Add(time.Duration(p.Liquidity.ExecutionIntervalMinutes) * time.Minute).After(developmentUntil) {
				tape = append(tape, bar)
			}
		}
		development.ExecutionCandles = tape
	}
	dev := run(ind, []backtest.BasketStock{development}, p)
	dev.Full.Label = "development"
	if dev.Full.InputError != "" {
		rejected := rejectSingleBasket(p, "development rejected; held-out run not started")
		rejected.Full = dev.Full
		return rejected
	}
	held := copySingleStock(stock, len(stock.Candles))
	until := held.Candles[len(held.Candles)-1].Begin.Add(time.Duration(stock.IntervalMinutes) * time.Minute)
	heldParams := p
	heldParams.EvaluationWindow = &backtest.BasketEvaluationWindow{From: held.Candles[cut].Begin, Until: until}
	if len(held.ExecutionCandles) > 0 {
		tape := held.ExecutionCandles[:0]
		for _, bar := range held.ExecutionCandles {
			if !bar.Begin.Add(time.Duration(p.Liquidity.ExecutionIntervalMinutes) * time.Minute).After(until) {
				tape = append(tape, bar)
			}
		}
		held.ExecutionCandles = tape
	}
	test := run(ind, []backtest.BasketStock{held}, heldParams)
	test.Full.Label = "out-of-sample"
	return &backtest.Result{Full: dev.Full, OOS: test.Full, Trades: dev.Trades, OOSTrades: test.Trades}
}

func runSingleBacktests(ctx context.Context, src CandleSource, ind interface{}, stocks []Stock, lots map[string]int, p backtest.BasketParams, years int, oos float64, combinedMC bool) {
	if years <= 0 || years > time.Now().Year()-1 {
		console.Status("error", "Период одиночного бэктеста должен быть положительным и не превышать диапазон календаря")
		return
	}
	loaded := loadBasketStocks(ctx, src, stocks, 1440, 365*years, lots)
	byTicker := make(map[string]backtest.BasketStock, len(loaded))
	for _, stock := range loaded {
		byTicker[stock.Ticker] = stock
	}
	var returns []float64
	totalTrades := 0
	for _, stock := range stocks {
		data, ok := byTicker[stock.Ticker]
		if !ok {
			console.Status("warn", fmt.Sprintf("%s: история не получена", stock.Ticker))
			continue
		}
		result := runSingleBasketExperiment(ind, data, p, oos)
		fmt.Printf("\n  %s · %s\n", stock.Ticker, stock.Name)
		printReport(result.Full)
		if result.Full.InputError != "" {
			continue
		}
		if oos > 0 {
			printReport(result.OOS)
		}
		returns = append(returns, result.Full.TotalRetPct)
		totalTrades += result.Full.Trades
	}
	if len(returns) > 0 {
		sort.Float64s(returns)
		total, positive := 0.0, 0
		for _, value := range returns {
			total += value
			if value > 0 {
				positive++
			}
		}
		median := returns[len(returns)/2]
		if len(returns)%2 == 0 {
			median = (returns[len(returns)/2-1] + median) / 2
		}
		console.Section(fmt.Sprintf("Описательная сводка по %d отдельным депозитам", len(returns)))
		console.Card("Отдельные инструменты; это не результат общего портфеля", []console.KVRow{
			{Key: "средняя доходность", Val: console.NumPct(total/float64(len(returns))/100, 2)},
			{Key: "медиана", Val: console.NumPct(median/100, 2)},
			{Key: "положительных инструментов", Val: fmt.Sprintf("%d из %d", positive, len(returns))},
			{Key: "закрытых сделок", Val: fmt.Sprint(totalTrades)},
		})
	}
	if combinedMC {
		console.Hint("Общий Monte Carlo не рассчитывается по сделкам независимых депозитов; для общего капитала используйте --backtest-basket.")
	}
	console.Hint("Проверка отдельного периода не означает статистический допуск. Источники, исполнения и открытые позиции сохранены в реестре исследований.")
}
