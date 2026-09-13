package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"tradertip/internal/backtest"
)

// Файл main_backtest.go — вспомогательные функции режима бэктеста: корзинный сбор
// свечей, печать отчёта, описание стоп/тейк и признак «держать через ночь».
// Импорты чинятся через goimports.

// loadBasketStocks параллельно тянет свечи всех бумаг списка для корзинного
// бэктеста (интервал interval мин, глубина daysBack дней) и собирает их в корзину.
// lotSizes — реальные лоты MOEX; без них дешёвые бумаги с лотами 1000+ моделировались
// бы фрагментацией по одной акции, что завышает число сделок и занижает минимальный бюджет.
func loadBasketStocks(ctx context.Context, src CandleSource, stocks []Stock, interval, daysBack int, lotSizes map[string]int) []backtest.BasketStock {
	from := historyFrom(time.Now(), interval, daysBack)
	var bsp []backtest.BasketStock
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, s := range stocks {
		s := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			candles, err := src.Candles(ctx, s.Ticker, interval, from, time.Now())
			if err != nil || len(candles) == 0 {
				return
			}
			lot := 1
			if s.Lot > 0 {
				lot = s.Lot
			} else if l := lotSizes[s.Ticker]; l > 0 {
				lot = l
			}
			mu.Lock()
			bsp = append(bsp, backtest.BasketStock{Ticker: s.Ticker, Lot: lot, Candles: candles})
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

// calmarStr печатает Calmar с учетом бесконечного риска-профиля (профит без DD).
func calmarStr(v float64) string {
	if math.IsInf(v, 1) {
		return "∞"
	}
	if math.IsNaN(v) || math.IsInf(v, -1) {
		return "n/a"
	}
	return fmt.Sprintf("%.2f", v)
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
