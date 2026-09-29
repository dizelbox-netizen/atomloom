package aistrat

import (
	"math/rand"
	"testing"
	"time"
)

// TestDayBarsSingleTickerEquiv — быстрый путь чтения дня по одному тикеру (getTickerDayData,
// используемый DayBars при известном тикере) возвращает ровно те же бары, что и полное
// чтение getDayData, отфильтрованное по тикеру. Защита от расхождения дедупа/сортировки.
func TestDayBarsSingleTickerEquiv(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	rawRoot, _ := cfg.Dir("raw")
	day := time.Now().AddDate(0, 0, -3)
	rng := rand.New(rand.NewSource(7))
	writeWSDay(t, rawRoot, day, "SBER", wssyntheticDay(100, rng))
	writeWSDay(t, rawRoot, day, "GAZP", wssyntheticDay(150, rand.New(rand.NewSource(8))))

	s := NewAIStrategy(cfg, func(string) {})
	got := s.DayBars(day, "SBER") // быстрый путь
	full, err := s.rec.getDayData(day)
	if err != nil {
		t.Fatal(err)
	}
	var want []BarRecord
	for _, b := range full {
		if b.Ticker == "SBER" {
			want = append(want, b)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("len fast=%d want(full/TICKER)=%d", len(got), len(want))
	}
	for i := range got {
		if !got[i].Bar.Time.Equal(want[i].Bar.Time) || got[i].Bar.Close != want[i].Bar.Close {
			t.Fatalf("бар %d расходится: fast %v/%v vs full %v/%v",
				i, got[i].Bar.Time, got[i].Bar.Close, want[i].Bar.Time, want[i].Bar.Close)
		}
	}
}
