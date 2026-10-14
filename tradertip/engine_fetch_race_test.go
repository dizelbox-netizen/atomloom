package main

// engine_behavior_race_test.go — регрессионный тест инцидента старта 15.10.2026
// («fatal error: concurrent map writes» в fetchAllQuotes): 112 параллельных
// горутин писали в общую карту candlesBy без мьютекса. Тест гоняет
// fetchAllQuotes на 112 фейковых бумагах под -race — любая гонка улавливается.

import (
	"context"

	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// behFakeSource — источник свечей с имитацией задержки (форсирует параллелизм).
type behFakeSource struct{}

func (s *behFakeSource) Candles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]moex.Candle, error) {
	time.Sleep(time.Millisecond)
	return []moex.Candle{{Begin: time.Now(), Open: 100, Close: 100, High: 101, Low: 99, Volume: 100}}, nil
}

// TestFetchAllQuotesConcurrentMap — фикс конкурентной записи в candlesBy.
func TestFetchAllQuotesConcurrentMap(t *testing.T) {
	src := &behFakeSource{}
	set := strategy.NewSet(strategy.SetConfig{}) // минимальный набор стратегий
	stocks := make([]Stock, 112)
	for i := range stocks {
		stocks[i] = Stock{Ticker: "T" + itoa100(i), Name: "тест"}
	}
	quotes, candlesBy := fetchAllQuotes(context.Background(), src, set, stocks, 5, 5, 0, 0, 20, 0, 0, 0.01, false, 0, false)
	if len(quotes) != len(stocks) {
		t.Fatalf("котировок %d, ожидалось %d", len(quotes), len(stocks))
	}
	// Свечи дошли до общей карты для каждой бумаги (записи не потеряны).
	for _, st := range stocks {
		if len(candlesBy[st.Ticker]) == 0 {
			t.Fatalf("свечи %s не дошли до candlesBy", st.Ticker)
		}
	}
}

// itoa100 — строковый индекс без fmt (тестовый хелпер).
func itoa100(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('a'+i/10)) + string(rune('a'+i%10))
}
