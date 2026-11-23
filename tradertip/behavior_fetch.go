package main

// behavior_fetch.go — сбор 10-летней дневной истории по рабочему списку бумаг
// для поведенческого слоя (--behavior-fetch=N). Данные качаются с MOEX ISS
// (internal/moex, дневные свечи нативны) в дисковый кэш data/behavior/cache/
// инкрементально: завершённые дни в перекрывающемся хвосте заменяются целиком.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/datacenter"
	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

// behaviorCacheDir — каталог кэша дневных баров.
func behaviorCacheDir() string { return defaultBehaviorPaths().cacheDir() }

var behaviorTickerPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func readBehaviorCacheFile(path string) ([]behavior.Bar, error) {
	b, err := behavior.ReadStudyMember(path, 64<<20)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var bars []behavior.Bar
	if err := json.Unmarshal(b, &bars); err != nil {
		return nil, fmt.Errorf("invalid daily cache: %w", err)
	}
	if len(bars) == 0 {
		return nil, fmt.Errorf("existing daily cache is empty")
	}
	if err := validateBehaviorBars(bars); err != nil {
		return nil, err
	}
	return bars, nil
}

func validateBehaviorBar(b behavior.Bar) error {
	if b.Date.IsZero() || b.Volume < 0 {
		return fmt.Errorf("invalid daily date or volume")
	}
	for _, price := range []float64{b.Open, b.High, b.Low, b.Close} {
		if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			return fmt.Errorf("invalid daily price")
		}
	}
	if b.High < math.Max(b.Open, b.Close) || b.Low > math.Min(b.Open, b.Close) || b.Low > b.High {
		return fmt.Errorf("invalid daily OHLC bounds")
	}
	return nil
}

func validateBehaviorBars(bars []behavior.Bar) error {
	prev := ""
	for _, b := range bars {
		if err := validateBehaviorBar(b); err != nil {
			return err
		}
		day := b.Date.In(risk.MSK).Format("2006-01-02")
		if day <= prev {
			return fmt.Errorf("duplicate or unordered daily cache")
		}
		prev = day
	}
	return nil
}

// mergeBehaviorCandles never sums cumulative daily volume or keeps a partial
// cached OHLC over a revised source bar. Current MSK day is not a closed candle.
// Validation is all-or-nothing; callers must not save on any error.
func mergeBehaviorCandles(existing []behavior.Bar, incoming []moex.Candle, now time.Time) ([]behavior.Bar, error) {
	if err := validateBehaviorBars(existing); err != nil {
		return nil, err
	}
	today := now.In(risk.MSK).Format("2006-01-02")
	byDay := make(map[string]behavior.Bar, len(existing)+len(incoming))
	put := func(b behavior.Bar) error {
		if err := validateBehaviorBar(b); err != nil {
			return err
		}
		day := b.Date.In(risk.MSK).Format("2006-01-02")
		if day > today {
			return fmt.Errorf("future daily candle")
		}
		if day == today {
			return nil
		}
		b.Date, _ = time.ParseInLocation("2006-01-02", day, risk.MSK)
		byDay[day] = b
		return nil
	}
	for _, b := range existing {
		if err := put(b); err != nil {
			return nil, err
		}
	}
	seen := make(map[string]bool, len(incoming))
	for _, c := range incoming {
		day := c.Begin.In(risk.MSK).Format("2006-01-02")
		if seen[day] {
			return nil, fmt.Errorf("duplicate daily source candle")
		}
		seen[day] = true
		if err := put(behavior.Bar{Date: c.Begin, Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Volume: c.Volume}); err != nil {
			return nil, err
		}
	}
	merged := make([]behavior.Bar, 0, len(byDay))
	for _, b := range byDay {
		merged = append(merged, b)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Date.Before(merged[j].Date) })
	return merged, nil
}

// loadBehaviorCache is the legacy optional display helper. Studies use the
// checked reader directly and must distinguish missing from invalid sources.
func loadBehaviorCache(ticker string) []behavior.Bar {
	if !behaviorTickerPattern.MatchString(ticker) {
		return nil
	}
	bars, _ := readBehaviorCacheFile(filepath.Join(behaviorCacheDir(), ticker+".json"))
	return bars
}

func saveBehaviorCache(ticker string, bars []behavior.Bar) error {
	return saveBehaviorCacheAt(defaultBehaviorPaths(), ticker, bars)
}
func saveBehaviorCacheAt(paths behaviorPaths, ticker string, bars []behavior.Bar) error {
	if !behaviorTickerPattern.MatchString(ticker) {
		return fmt.Errorf("invalid ticker for daily cache")
	}
	if err := os.MkdirAll(paths.cacheDir(), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(bars, "", " ")
	if err != nil {
		return err
	}
	return durablefile.Write(filepath.Join(paths.cacheDir(), ticker+".json"), raw, 0600)
}

// runBehaviorFetchCLI — инкрементальный сбор дневной истории по списку бумаг.
func runBehaviorFetchCLI(days int, stocks []Stock) {
	runBehaviorFetchCLIAt(defaultBehaviorPaths(), days, stocks)
}
func runBehaviorFetchCLIAt(paths behaviorPaths, days int, stocks []Stock) {
	now := time.Now()
	local := now.In(risk.MSK)
	till := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, risk.MSK).AddDate(0, 0, -1)
	fmt.Printf("[behavior] сбор %d дней дневных свечей по %d бумагам → %s\n",
		days, len(stocks), paths.cacheDir())
	client := moex.NewResilient(30*time.Second,
		datacenter.RetryOpts{Attempts: 3, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second}, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	okN, skipN, errN := 0, 0, 0
	for i, st := range stocks {
		if !behaviorTickerPattern.MatchString(st.Ticker) {
			fmt.Printf("  [%d/%d]: invalid ticker\n", i+1, len(stocks))
			errN++
			continue
		}
		bars, err := readBehaviorCacheFile(filepath.Join(paths.cacheDir(), st.Ticker+".json"))
		if err != nil {
			fmt.Printf("  [%d/%d] %s: cache rejected: %v\n", i+1, len(stocks), st.Ticker, err)
			errN++
			continue
		}
		var from time.Time
		if len(bars) > 0 {
			last := bars[len(bars)-1].Date
			from = last.AddDate(0, 0, -5) // канун — окно на гэп
		} else {
			from = till.AddDate(0, 0, -days)
		}
		cs, err := client.Candles(ctx, st.Ticker, 1440, from, till)
		if err != nil {
			fmt.Printf("  [%d/%d] %s: ошибка %v\n", i+1, len(stocks), st.Ticker, err)
			errN++
			continue
		}
		if len(cs) == 0 {
			skipN++
			continue
		}
		bars, err = mergeBehaviorCandles(bars, cs, now)
		if err != nil {
			fmt.Printf("  [%d/%d] %s: source merge rejected: %v\n", i+1, len(stocks), st.Ticker, err)
			errN++
			continue
		}
		if err := saveBehaviorCacheAt(paths, st.Ticker, bars); err != nil {
			fmt.Printf("  [%d/%d] %s: сохранение: %v\n", i+1, len(stocks), st.Ticker, err)
			errN++
			continue
		}
		okN++
		if (i+1)%20 == 0 || i+1 == len(stocks) {
			fmt.Printf("  [%d/%d] готово (свежих %d, пропущено %d, ошибок %d)\n", i+1, len(stocks), okN, skipN, errN)
		}
	}
	fmt.Printf("[behavior] сбор завершён: обновлено %d, свежих %d, ошибок %d\n", okN, skipN, errN)
}
