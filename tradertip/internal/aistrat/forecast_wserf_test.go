package aistrat

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// forecast_wserf_test.go — тесты walk-forward САМООБУЧЕНИЯ нейросети прогноза графика:
// разбор raw (окно, исключение текущего дня), структурный прогон всего механизма
// (прогноз дня → самоанализ → переобучение) и сохранение модели+калибровки.

// writeWSDay записывает сырой файл дня тикера (анализ-бары 5м) из массива закрытий.
func writeWSDay(t *testing.T, root string, date time.Time, ticker string, closes []float64) {
	t.Helper()
	dir := filepath.Join(root,
		fmt.Sprintf("%d", date.Year()),
		fmt.Sprintf("%02d", int(date.Month())),
		fmt.Sprintf("%02d", date.Day()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	start := time.Date(date.Year(), date.Month(), date.Day(), 10, 0, 0, 0, time.Local)
	for i, c := range closes {
		rec := BarRecord{
			Ticker:      ticker,
			Observation: ObservationContext{Schema: DenseFeatureSchema, IntervalMinutes: 5}, Bar: Bar{DurationMinutes: 5, Time: start.Add(time.Duration(i*5) * time.Minute),
				Open: c, High: c * 1.01, Low: c * 0.99, Close: c, Volume: 100},
			Ind: make([]float64, indicatorCount()),
		}
		sb.WriteString(encodeLine(rec))
	}
	if err := os.WriteFile(filepath.Join(dir, ticker+".txt"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// wssyntheticDay строит закрытия дня: случайное блуждание вокруг цены open.
// Возвращает 60 закрытий (хватает на >fnetK+1 бара прогноза/обучения).
func wssyntheticDay(open float64, rng *rand.Rand) []float64 {
	closes := make([]float64, 60)
	p := open
	for i := 0; i < 60; i++ {
		p *= 1 + 0.0008*rng.NormFloat64()
		if p < 1 {
			p = 1
		}
		closes[i] = p
	}
	return closes
}

// TestCollectForecastDaysОкно — разбор raw: попадают только серии в окне с достаточным
// числом баров, текущий незакрытый день исключается.
func TestCollectForecastDaysWindow(t *testing.T) {
	root := t.TempDir()
	today := time.Now()
	// три дня: 5 дней назад, вчера и сегодня (незакрытый — должен быть исключён)
	old := today.AddDate(0, 0, -5)
	yday := today.AddDate(0, 0, -1)
	writeWSDay(t, root, old, "SBER", wssyntheticDay(100, rand.New(rand.NewSource(1))))
	writeWSDay(t, root, yday, "SBER", wssyntheticDay(120, rand.New(rand.NewSource(2))))
	writeWSDay(t, root, today, "SBER", wssyntheticDay(140, rand.New(rand.NewSource(3))))
	// слишком короткая серия (меньше fnetK+1) не берётся
	writeWSDay(t, root, old.AddDate(0, 0, -2), "GAZP", wssyntheticDay(200, rand.New(rand.NewSource(4)))[:10])

	days, err := collectForecastDays(root, 5, 730, today)
	if err != nil {
		t.Fatalf("collectForecastDays: %v", err)
	}
	got := map[string]bool{}
	for _, d := range days {
		got[d.ticker+"@"+d.date.Format("2006-01-02")] = true
	}
	// сегодня исключён, короткая серия GAZP исключена
	if got["SBER@"+today.Format("2006-01-02")] {
		t.Error("незакрытый текущий день не должен попадать в обучающую историю")
	}
	if !got["SBER@"+yday.Format("2006-01-02")] {
		t.Error("вчерашний день должен попасть")
	}
	if !got["SBER@"+old.Format("2006-01-02")] {
		t.Error("недельной давности день должен попасть")
	}
	if len(days) != 2 {
		t.Errorf("ожидал 2 серии, получил %d (%v)", len(days), days)
	}
	for _, d := range days {
		if d.ticker == "SBER" && len(d.closes) != 60 {
			t.Errorf("SBER должен иметь 60 закрытий, получил %d", len(d.closes))
		}
	}
}

// TestWalkForwardSelfTrain — структурный прогон всего механизма самообучения на
// синтетических сырых данных: прогноз дня текущей моделью, самоанализ, переобучение,
// сохранение модели и калибровки смещения.
func TestWalkForwardSelfTrain(t *testing.T) {
	root := t.TempDir()
	today := time.Now()
	rng := rand.New(rand.NewSource(99))
	// 20 дней назад × 2 тикера (все файлы — «вчера и ранее» относительно today)
	for i := 1; i <= 20; i++ {
		date := today.AddDate(0, 0, -i)
		writeWSDay(t, root, date, "SBER", wssyntheticDay(100+float64(i), rng))
		writeWSDay(t, root, date, "GAZP", wssyntheticDay(150+float64(i), rng))
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, func(string) {})
	// Маленький нагрев и частое переобучение — быстрый автотест механизма.
	rep, err := s.WalkForwardForecast(root, 730, 2, 10, 3)
	if err != nil {
		t.Fatalf("WalkForwardForecast: %v", err)
	}
	if rep.Tickers != 2 {
		t.Errorf("ожидал 2 тикера, получил %d", rep.Tickers)
	}
	if rep.EvalDays == 0 {
		t.Error("должны были быть оценены отложенные дни (self-analysis)")
	}
	if rep.Examples == 0 {
		t.Error("нет примеров самоанализа")
	}
	if len(rep.Blocks) == 0 {
		t.Error("нет блоков переобучения (self-learning)")
	}
	totalDays := 0
	seen := false
	for _, b := range rep.Blocks {
		totalDays += b.Days
		if b.Examples > 0 {
			seen = true
		}
	}
	if totalDays != rep.EvalDays {
		t.Errorf("сумма дней блоков %d ≠ EvalDays %d", totalDays, rep.EvalDays)
	}
	if !seen {
		t.Error("блоки без примеров — механизм не работает")
	}
	// Модель и калибровка сохранились и загружаются.
	if _, err := os.Stat(rep.SavedModel); err != nil {
		t.Errorf("модель не сохранена: %v", err)
	}
	if _, err := os.Stat(rep.SavedCalib); err != nil {
		t.Errorf("калибровка не сохранена: %v", err)
	}
	// Калибровка смещения доступна для прогноза живой сети.
	// После прогона s.fCalib заполнен; прогноз сети не должен паниковать ни с калибровкой,
	// ни без неё (см. predictPath с ненулевым calib).
	var hb *[24]float64
	if c := s.calibFor("SBER"); c != nil {
		hb = c
	}
	closes := wssyntheticDay(100, rng)
	mins := make([]int, len(closes))
	for i := range mins {
		mins[i] = 10*60 + i*5
	}
	bars := s.fnet.predictPath(closes, mins, mins[len(mins)-1]+5, 5, 1440, 0.001, len("SBER"), hb)
	if len(bars) == 0 {
		t.Error("прогноз с калибровкой пуст")
	}
	for _, b := range bars {
		if b.close <= 0 {
			t.Errorf("некорректная цена прогноза: %v", b.close)
			break
		}
	}
	// Отчёт печатается без паники.
	_ = rep.Summary()
}

// Регрессионный тест самоблокировки: Open() держит s.mu (запись) и внутри зовёт
// loadCalib, который НЕ должен брать s.mu снова (RWMutex не реентерабелен — повторный
// Lock = вечное зависание при запуске, web не грузится, рекомендации не пишутся).
func TestOpenNoDeadlockWithCalib(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir() // изолируем хранилище
	// кладём файл калибровки, чтобы loadCalib отработал и попытался записать s.fCalib
	dir, _ := cfg.Dir("models")
	store := &fCalibStore{Step: cfg.AnalysisIntervalMin, Per: map[string][24]float64{"SBER": {}}}
	if b, err := json.Marshal(store); err == nil {
		if err := os.WriteFile(filepath.Join(dir, "forecast_calib.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := NewAIStrategy(cfg, func(string) {})

	done := make(chan struct{})
	go func() {
		srv.Open() // вешает, если loadCalib самоблокируется на s.mu
		close(done)
	}()
	select {
	case <-done:
		// ок — Open() вернулся
	case <-time.After(5 * time.Second):
		t.Fatal("Open() зависла: loadCalib взял s.mu повторно (самоблокировка)")
	}
	if srv.fCalib == nil {
		t.Fatal("калибровка не загрузилась из файла")
	}
}
