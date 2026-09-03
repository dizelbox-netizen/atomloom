package main

import (
	"fmt"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// Backtest прогоняет стратегию по историческим свечам (хронологический порядок)
// и печатает отчёт с метриками.
//
// Модель исполнения упрощённая: капитал полностью вкладывается в бумагу на
// сигнале ПОКУПАТЬ и фиксируется на сигнале ПРОДАВАТЬ, обе сделки по цене закрытия
// текущей свечи. Комиссии и проскальзывание не учитываются.
func Backtest(ind strategy.Indicator, candles []moex.Candle) {
	if len(candles) == 0 {
		fmt.Println("нет свечей для бэктеста.")
		return
	}

	prices := make([]float64, len(candles))
	times := make([]time.Time, len(candles))
	for i, c := range candles {
		prices[i] = c.Close
		times[i] = c.Begin
	}

	const initial = 100_000.0
	cash := initial
	shares := 0.0
	inTrade := false
	entry := 0.0
	trades := 0
	wins := 0

	peak := initial
	maxDD := 0.0

	// Индекс, с которого стратегия начинает давать сигналы (для честного buy&hold).
	buyHoldEntry := 0
	for i := range prices {
		if s, _ := ind.Signal(prices[:i+1]); s != strategy.Hold {
			buyHoldEntry = i
			break
		}
	}

	for i := range prices {
		sig, _ := ind.Signal(prices[:i+1])

		switch {
		case !inTrade && sig == strategy.Buy:
			entry = prices[i]
			shares = cash / prices[i]
			cash = 0
			inTrade = true
		case inTrade && sig == strategy.Sell:
			cash = shares * prices[i]
			shares = 0
			trades++
			if prices[i] > entry {
				wins++
			}
			inTrade = false
		}

		equity := cash + shares*prices[i]
		if equity > peak {
			peak = equity
		}
		if dd := (peak - equity) / peak; dd > maxDD {
			maxDD = dd
		}
	}

	// Незакрытая позиция: фиксируем результат по последней цене.
	if inTrade {
		cash = shares * prices[len(prices)-1]
		trades++
		if prices[len(prices)-1] > entry {
			wins++
		}
	}

	final := cash
	strategyReturn := (final - initial) / initial * 100
	buyHoldReturn := 0.0
	if buyHoldEntry < len(prices) && prices[buyHoldEntry] > 0 {
		buyHoldReturn = (prices[len(prices)-1]/prices[buyHoldEntry] - 1) * 100
	}
	winRate := 0.0
	if trades > 0 {
		winRate = float64(wins) / float64(trades) * 100
	}

	fmt.Printf("%sБэктест стратегии%s\n", colorYellow, colorReset)
	fmt.Printf("Период: %s → %s (%d свечей)\n",
		times[0].Format("2006-01-02"), times[len(times)-1].Format("2006-01-02"), len(candles))
	fmt.Printf("Капитал: %.2f → %.2f (%.2f%%)\n", initial, final, strategyReturn)
	fmt.Printf("Buy&Hold за тот же период: %+.2f%%\n", buyHoldReturn)
	fmt.Printf("Сделок: %d | выигрышных: %d (win rate %.1f%%)\n", trades, wins, winRate)
	fmt.Printf("Максимальная просадка: %.2f%%\n", maxDD*100)
}
