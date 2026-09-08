package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"tradertip/internal/backtest"
	"tradertip/internal/moex"
)

// Файл main_backtest.go — вспомогательные функции режима бэктеста: корзинный сбор
// свечей, печать отчёта, описание стоп/тейк и признак «держать через ночь».
// Импорты чинятся через goimports.

// loadBasketStocks параллельно тянет свечи всех бумаг списка для корзинного
// бэктеста (интервал interval мин, глубина daysBack дней) и собирает их в корзину.
func loadBasketStocks(ctx context.Context, client *moex.Client, stocks []Stock, interval, daysBack int) []backtest.BasketStock {
	from := time.Now().AddDate(0, 0, -daysBack)
	var bsp []backtest.BasketStock
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, s := range stocks {
		s := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			candles, err := client.Candles(ctx, s.Ticker, interval, from, time.Now())
			if err != nil || len(candles) == 0 {
				return
			}
			mu.Lock()
			bsp = append(bsp, backtest.BasketStock{Ticker: s.Ticker, Lot: 1, Candles: candles})
			mu.Unlock()
		}()
	}
	wg.Wait()
	return bsp
}

// printReport печатает метрики бэктест-отчёта (полный или OOS).
func printReport(r backtest.Report) {
	fmt.Printf("\n%sБэктест: %s%s\n", colorYellow, r.Label, colorReset)
	fmt.Printf("Капитал: %.2f → %.2f (%+.2f%%)\n", 100_000.0, r.Capital, r.TotalRetPct)
	fmt.Printf("Buy&Hold за период: %+.2f%%\n", r.BuyHoldPct)
	fmt.Printf("Сделок: %d | выигрышных: %d (win rate %.1f%%) | profit factor %s\n",
		r.Trades, r.Wins, r.WinRate, pfStr(r.ProfitFactor))
	fmt.Printf("Макс. просадка: %.2f%% | Sharpe (год.): %.2f | Calmar: %.2f\n",
		r.MaxDrawdown*100, r.Sharpe, r.Calmar)
}

// volStopDesc описывает способ установки стоп/тейк для стартовой конфигурации.
func volStopDesc(useVol bool, stopPct, takePct float64) string {
	if useVol {
		return "из волатильности (2×/3×)"
	}
	return fmt.Sprintf("фиксир. стоп %.1f%% / тейк %.1f%%", stopPct*100, takePct*100)
}

func pfStr(v float64) string {
	if math.IsInf(v, 1) {
		return "∞"
	}
	return fmt.Sprintf("%.2f", v)
}

// holdOvernight — держать ли тикер через ночь во внутридневном режиме бэктеста
// (тикер есть в списке --intraday-hold, без учёта регистра).
func holdOvernight(list, ticker string) bool {
	for _, t := range strings.Split(list, ",") {
		if strings.ToUpper(strings.TrimSpace(t)) == strings.ToUpper(ticker) {
			return true
		}
	}
	return false
}
