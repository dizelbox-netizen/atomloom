package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

// minutesTestBars — синтетический ряд 1-м баров: по nPerDay баров на каждый из
// days торговых дней (последовательные дни, 10:00 МСК), цены ползут вверх.
func minutesTestBars(t *testing.T, days, nPerDay int) []aistrat.Bar {
	t.Helper()
	var bars []aistrat.Bar
	for d := 0; d < days; d++ {
		base := time.Date(2026, 1, 5+d, 10, 0, 0, 0, minutesMSK)
		for i := 0; i < nPerDay; i++ {
			px := 100 + float64(d*100+i)/20
			bars = append(bars, aistrat.Bar{
				Time: base.Add(time.Duration(i) * time.Minute),
				Open: px - 0.05, High: px + 0.1, Low: px - 0.1, Close: px,
				Volume: 1000 + float64(i),
			})
		}
	}
	return bars
}

func minutesTestAI(t *testing.T) (*aistrat.AIStrategy, string) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	rawDir, err := cfg.Dir("raw")
	if err != nil {
		t.Fatalf("raw dir: %v", err)
	}
	return ai, rawDir
}

// TestWriteRawBackfillDays — первичный прогон пишет raw-файлы каждого дня в
// ai_strategy_data/raw/ГГГГ/ММ/ДД/<тикер>.txt без потери начальных баров.
// RawOHLCVSchema хранит исходные свечи; индикаторы рассчитываются отдельно.
func TestWriteRawBackfillDays(t *testing.T) {
	t.Parallel()
	ai, rawDir := minutesTestAI(t)
	const ticker = "SBER"
	bars := minutesTestBars(t, 3, 300)
	n := ai.WriteRawBackfill(ticker, bars, "")
	if n != len(bars) {
		t.Fatalf("сохранено %d из %d исходных баров", n, len(bars))
	}
	path := filepath.Join(rawDir, "2026", "01", "07", ticker+".txt")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение raw дня: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 300 {
		t.Fatalf("в raw дне %d строк вместо 300", len(lines))
	}
	for i, line := range lines {
		columns := strings.Split(line, "\t")
		want := bars[600+i]
		if len(columns) != 7 || columns[0] != want.Time.Format(time.RFC3339Nano) || !strings.HasPrefix(columns[6], "@raw:") {
			t.Fatalf("неверный raw формат или время строки %d: %q", i, line)
		}
		var metadata struct {
			Schema          string `json:"schema"`
			IntervalMinutes int    `json:"intervalMinutes"`
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(columns[6], "@raw:")), &metadata); err != nil || metadata.Schema != aistrat.RawOHLCVSchema || metadata.IntervalMinutes != 1 {
			t.Fatalf("неверная схема или интервал строки %d: %s", i, columns[6])
		}
		for j, value := range []float64{want.Open, want.High, want.Low, want.Close, want.Volume} {
			got, err := strconv.ParseFloat(columns[j+1], 64)
			if err != nil || got != value {
				t.Fatalf("OHLCV изменён в строке %d, поле %d: %v вместо %v, %v", i, j, got, value, err)
			}
		}
	}
}

// TestWriteRawBackfillSkipsOldDays — докачка с skipThroughDay не перезаписывает
// уже записанные дни (у холодного окна первые бары дня были бы без предыстории),
// но переписывает самый свежий день ряда.
func TestWriteRawBackfillSkipsOldDays(t *testing.T) {
	t.Parallel()
	ai, rawDir := minutesTestAI(t)
	const ticker = "GAZP"
	bars := minutesTestBars(t, 3, 300) // 05.01, 06.01, 07.01
	ai.WriteRawBackfill(ticker, bars, "")

	// Удаляем средний день — докачка НЕ должна его восстановить (день <= skip).
	midPath := filepath.Join(rawDir, "2026", "01", "06", ticker+".txt")
	if err := os.Remove(midPath); err != nil {
		t.Fatalf("remove mid: %v", err)
	}
	bars2 := minutesTestBars(t, 3, 320) // свежие данные, длиннее
	n := ai.WriteRawBackfill(ticker, bars2, "2026-01-06")
	if n == 0 {
		t.Fatal("докачка должна записать хотя бы последний день")
	}
	if _, err := os.Stat(midPath); !os.IsNotExist(err) {
		t.Errorf("пропущенный день (<= skip) не должен перезаписываться: stat err=%v", err)
	}
	lastPath := filepath.Join(rawDir, "2026", "01", "07", ticker+".txt")
	data, err := os.ReadFile(lastPath)
	if err != nil {
		t.Fatalf("самый свежий день должен быть перезаписан: %v", err)
	}
	if got := len(strings.Split(strings.TrimSpace(string(data)), "\n")); got == 0 {
		t.Error("самый свежий день пуст")
	}
}

// TestLastRawBarTime — по найденному в raw последнему бару инкрементальная докачка
// стартует с кануна этого дня (предыстория окон индикаторов), а не с нуля.
func TestLastRawBarTime(t *testing.T) {
	t.Parallel()
	ai, rawDir := minutesTestAI(t)
	const ticker = "LKOH"
	bars := minutesTestBars(t, 2, 300) // 05.01 и 06.01
	ai.WriteRawBackfill(ticker, bars, "")
	anchor := time.Date(2026, 1, 20, 0, 0, 0, 0, minutesMSK)
	from := time.Date(2020, 1, 1, 0, 0, 0, 0, minutesMSK)
	last, ok := lastRawBarTime(rawDir, ticker, from, anchor)
	if !ok {
		t.Fatal("последний бар в raw не найден")
	}
	want := time.Date(2026, 1, 6, 14, 59, 0, 0, minutesMSK)
	if !last.Equal(want) {
		t.Errorf("последний бар = %s, ожидался %s", last, want)
	}
	// Пустой каталог — ok=false (полный прогон).
	if _, ok := lastRawBarTime(rawDir, "NOPE", from, anchor); ok {
		t.Error("для отсутствующего тикера ok должен быть false")
	}
}

// TestFirstRawBarTime — первый записанный бар тикера находится обходом от from
// (различение «история накоплена» vs «в raw только пара недавних дней»).
func TestFirstRawBarTime(t *testing.T) {
	t.Parallel()
	ai, rawDir := minutesTestAI(t)
	const ticker = "FIVE"
	bars := minutesTestBars(t, 2, 300) // 05.01 и 06.01
	ai.WriteRawBackfill(ticker, bars, "")
	anchor := time.Date(2026, 1, 20, 0, 0, 0, 0, minutesMSK)
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, minutesMSK)
	first, ok := firstRawBarTime(rawDir, ticker, from, anchor)
	if !ok {
		t.Fatal("первый бар в raw не найден")
	}
	// Сбор исходных свечей не зависит от прогрева индикаторов и сохраняет 10:00.
	want := time.Date(2026, 1, 5, 10, 0, 0, 0, minutesMSK)
	if !first.Equal(want) {
		t.Errorf("первый бар = %s, ожидался %s", first, want)
	}
	if _, ok := firstRawBarTime(rawDir, "NOPE", from, anchor); ok {
		t.Error("для отсутствующего тикера ok должен быть false")
	}
}
