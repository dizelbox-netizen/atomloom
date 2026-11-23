package main

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"tradertip/internal/backtest"
	"tradertip/internal/console"
	"tradertip/internal/moex"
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
			// A present reference/configuration value is still historically
			// unverified; an absent value must not become a one-share lot.
			lot := 0
			if s.Lot > 0 {
				lot = s.Lot
			} else if l := lotSizes[s.Ticker]; l > 0 {
				lot = l
			}
			mu.Lock()
			bsp = append(bsp, backtest.BasketStock{Ticker: s.Ticker, Lot: lot, Candles: candles, IntervalMinutes: interval})
			mu.Unlock()
		}()
	}
	wg.Wait()
	return bsp
}

// A cached price history does not supply an instrument lot. Missing reference
// values stay absent for Basket's rejection instead of becoming lot one.
func cachedBasketStocks(candles map[string][]moex.Candle, tickers []string, interval int, lotSizes map[string]int) []backtest.BasketStock {
	result := make([]backtest.BasketStock, 0, len(tickers))
	for _, ticker := range tickers {
		result = append(result, backtest.BasketStock{Ticker: ticker, Lot: lotSizes[ticker], Candles: candles[ticker], IntervalMinutes: interval})
	}
	return result
}

// printReport печатает метрики бэктест-отчёта (полный или OOS).
func printReport(r backtest.Report) {
	if r.InputError != "" {
		console.Status("error", r.InputError)
		return
	}
	retCol := colorMuted
	if r.TotalRetPct > 0 {
		retCol = colorGood
	} else if r.TotalRetPct < 0 {
		retCol = colorBad
	}
	console.Card(r.Label, []console.KVRow{
		{Key: "капитал", Val: fmt.Sprintf("%.2f → %s (%s)", 100_000.0, console.Wh(fmt.Sprintf("%.2f", r.Capital)), console.NumPct(r.TotalRetPct/100, 2)), Color: retCol},
		{Key: "Buy&Hold за период", Val: console.NumPct(r.BuyHoldPct/100, 2)},
		{Key: "сделок", Val: fmt.Sprintf("%d | выигрышных: %s (win rate %.1f%%) | profit factor %s",
			r.Trades, console.Wh(strconv.Itoa(r.Wins)), r.WinRate, pfStr(r.ProfitFactor))},
		{Key: "риски", Val: fmt.Sprintf("просадка %.2f%% | Sharpe (год.): %.2f | Calmar: %.2f",
			r.MaxDrawdown*100, r.Sharpe, r.Calmar)},
	})
}

// volStopDesc описывает способ установки стоп/тейк для стартовой конфигурации.
// localDailyFromRaw is an OHLCV aggregation, not the last five-minute candle
// relabeled as a whole trading day. Calendar completeness remains unverified.
func localDailyFromRaw(ticker string, days int) []moex.Candle {
	return aggregateDailyCandles(simDayCandles(ticker, days))
}

func aggregateDailyCandles(bars []moex.Candle) []moex.Candle {
	loc := time.FixedZone("MSK", 3*60*60)
	var out []moex.Candle
	var currentDay string
	for i, c := range bars {
		if c.Begin.IsZero() || c.Volume < 0 || !positiveFiniteCandle(c) {
			return nil
		}
		if i > 0 && !c.Begin.After(bars[i-1].Begin) {
			return nil
		}
		day := c.Begin.In(loc).Format("2006-01-02")
		if day != currentDay {
			out = append(out, c)
			currentDay = day
			continue
		}
		p := &out[len(out)-1]
		if c.Volume > int(^uint(0)>>1)-p.Volume {
			return nil
		}
		p.High = math.Max(p.High, c.High)
		p.Low = math.Min(p.Low, c.Low)
		p.Close = c.Close
		p.Volume += c.Volume
	}
	return out
}

func positiveFiniteCandle(c moex.Candle) bool {
	for _, x := range []float64{c.Open, c.High, c.Low, c.Close} {
		if x <= 0 || math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return c.High >= math.Max(c.Open, c.Close) && c.Low <= math.Min(c.Open, c.Close) && c.High >= c.Low
}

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
