package main

// behavior_fetch.go — сбор 10-летней дневной истории по рабочему списку бумаг
// для поведенческого слоя (--behavior-fetch=N). Данные качаются с MOEX ISS
// (internal/moex, дневные свечи нативны) в дисковый кэш data/behavior/cache/
// инкрементально: докачивается только хвост после последнего дня в кэше.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

// behaviorCacheDir — каталог кэша дневных баров.
func behaviorCacheDir() string { return filepath.Join("data", "behavior", "cache") }

// loadBehaviorCache читает кэш тикера (nil, если файла нет).
func loadBehaviorCache(ticker string) []behavior.Bar {
	var bars []behavior.Bar
	b, err := os.ReadFile(filepath.Join(behaviorCacheDir(), ticker+".json"))
	if err != nil || len(b) == 0 {
		return nil
	}
	if json.Unmarshal(b, &bars) != nil {
		return nil
	}
	return bars
}

// saveBehaviorCache пишет кэш тикера.
func saveBehaviorCache(ticker string, bars []behavior.Bar) error {
	if err := os.MkdirAll(behaviorCacheDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(bars, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(behaviorCacheDir(), ticker+".json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(behaviorCacheDir(), ticker+".json"))
}

// runBehaviorFetchCLI — инкрементальный сбор дневной истории по списку бумаг.
func runBehaviorFetchCLI(days int, stocks []Stock) {
	till := time.Now()
	fmt.Printf("[behavior] сбор %d дней дневных свечей по %d бумагам → %s\n",
		days, len(stocks), behaviorCacheDir())
	client := moex.NewResilient(30*time.Second,
		datacenter.RetryOpts{Attempts: 3, BaseDelay: 200 * time.Millisecond, MaxDelay: 2 * time.Second}, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	okN, skipN, errN := 0, 0, 0
	for i, st := range stocks {
		bars := loadBehaviorCache(st.Ticker)
		var from time.Time
		if len(bars) > 0 {
			last := bars[len(bars)-1].Date
			if till.Sub(last) < 20*time.Hour {
				skipN++ // кэш уже свежий
				continue
			}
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
		// Дедупликация по дате (канун может пересекаться с кэшем).
		seen := map[string]bool{}
		for _, b := range bars {
			seen[b.Date.Format("2006-01-02")] = true
		}
		for _, c := range cs {
			day := c.Begin.Format("2006-01-02")
			if seen[day] || c.Volume == 0 || c.Open <= 0 || c.Close <= 0 {
				continue
			}
			bars = append(bars, behavior.Bar{Date: c.Begin, Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Volume: c.Volume})
		}
		if err := saveBehaviorCache(st.Ticker, bars); err != nil {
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
