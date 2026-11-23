package aistrat

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeRawDay пишет сырой день: по одному файлу на тикер в структуре raw/ГГГГ/ММ/ДД/.
func writeRawDay(t *testing.T, root string, day time.Time, ticker string, bars []BarRecord) {
	t.Helper()
	dir := filepath.Join(root,
		fmt.Sprintf("%04d", day.Year()), fmt.Sprintf("%02d", int(day.Month())), fmt.Sprintf("%02d", day.Day()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sb string
	for _, b := range bars {
		// This helper writes a known synthetic minute/share source, never migrates an old file.
		b.Bar.DurationMinutes = 1
		b.Observation = ObservationContext{Schema: DenseFeatureSchema, IntervalMinutes: 1}
		indicators := make([]float64, indicatorCount())
		copy(indicators, b.Ind)
		b.Ind = indicators
		sb += encodeLine(b)
	}
	if err := os.WriteFile(filepath.Join(dir, ticker+".txt"), []byte(sb), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestGetDayDataCacheIsolation проверяет: повторный вызов в пределах TTL НЕ перечитывает
// диск (возвращает кэш), и вызывающий может переиспользовать буфер возвращённого среза
// (как делает DayBars через data[:0]) без повреждения кэша для следующего вызова.
func TestGetDayDataCacheIsolation(t *testing.T) {
	root := t.TempDir()
	r := NewDataRecorder(Config{}, nil)
	r.dir = root

	day := time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC)
	tm := func(min int) time.Time {
		return time.Date(2026, 2, 3, 10, min, 0, 0, time.UTC)
	}
	bars := []BarRecord{
		{Ticker: "SBER", Bar: Bar{Time: tm(0), Open: 100, High: 102, Low: 99, Close: 101, Volume: 10}, Ind: []float64{1, 2, 3}},
		{Ticker: "SBER", Bar: Bar{Time: tm(1), Open: 101, High: 103, Low: 100, Close: 102, Volume: 11}, Ind: []float64{4, 5, 6}},
	}
	writeRawDay(t, root, day, "SBER", bars)

	got, err := r.getDayData(day)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("ожидалось 2 бара, получили %d", len(got))
	}

	// Повреждаем буфер, как это делает DayBars (data[:0] + фильтр по тикеру).
	got[0].Bar.Close = 999
	mut := got[:0]
	for _, b := range got {
		if b.Ticker == "SBER" {
			mut = append(mut, b)
		}
	}
	_ = mut

	// Повторный вызов в пределах TTL — кэш должен вернуть НЕзатронутые данные (копию).
	again, err := r.getDayData(day)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 2 {
		t.Fatalf("повторный вызов: ожидалось 2 бара, получили %d", len(again))
	}
	if again[0].Bar.Close == 999 {
		t.Fatal("кэш повреждён: повторный вызов вернул изменённый бар вместо копии")
	}
	if again[0].Bar.Close != 101 {
		t.Fatalf("кэш повреждён: Close=%v, ожидалось 101", again[0].Bar.Close)
	}
	if got, want := len(again[0].Ind), indicatorCount(); got != want {
		t.Fatalf("индикаторы потеряны: len=%d, хотим %d", got, want)
	}
}
