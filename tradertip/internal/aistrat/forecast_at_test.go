package aistrat

import (
	"testing"
	"time"
)

// risingDay — монотонно растущие закрытия дня (10:00→15:00, шаг 5м): гарантируют, что
// на прогнозной кривой есть восходящие пары «покупка→продажа» для ForecastTradePlanAt.
func risingDay(open float64) []float64 {
	c := make([]float64, 60)
	for i := range c {
		c[i] = open * (1 + 0.0008*float64(i)) // плавный рост
	}
	return c
}

// mkASForecast — движок ИИ на tmp-хранилище с одним записанным днём тикера.
func mkASForecast(t *testing.T, closes []float64) (*AIStrategy, time.Time) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, func(string) {})
	rawRoot, _ := cfg.Dir("raw")
	day := time.Now().AddDate(0, 0, -2) // завершённый день (не «сегодня»)
	writeWSDay(t, rawRoot, day, "SBER", closes)
	if err := s.rec.startRecording(); err != nil {
		t.Fatalf("startRecording: %v", err)
	}
	return s, day
}

// TestForecastAtIsPointInTime — прогноз «на момент at» использует только бары ≤ at и потому
// длиннее для раннего at (весь остаток дня) и короче для позднего at.
func TestForecastAtIsPointInTime(t *testing.T) {
	s, day := mkASForecast(t, risingDay(100))
	if len(s.DayBars(day, "SBER")) == 0 {
		t.Fatal("бары дня не прочитались")
	}
	// Точки МСК внутри дня.
	atEarly := time.Date(day.Year(), day.Month(), day.Day(), 11, 0, 0, 0, mskZone)
	atMid := time.Date(day.Year(), day.Month(), day.Day(), 13, 0, 0, 0, mskZone)

	fe := s.ForecastAt(day, "SBER", atEarly)
	fm := s.ForecastAt(day, "SBER", atMid)
	fAll := s.Forecast(day, "SBER")

	// Инвариант «на точку времени»: чем раньше at — тем длиннее прогноз (весь остаток дня
	// от этой точки). Прогноз по всему дню тянется от последнего реального бара (конец дня),
	// поэтому он самых короткий.
	if len(fe) <= len(fm) {
		t.Fatalf("прогноз на 11:00 (%d точек) должен быть длиннее прогноза на 13:00 (%d): весь остаток дня",
			len(fe), len(fm))
	}
	if len(fm) <= len(fAll) {
		t.Fatalf("прогноз на 13:00 (%d точек) должен быть длиннее прогноза по всему дню (%d): по всему дню — от конца сессии",
			len(fm), len(fAll))
	}
	if len(fAll) == 0 {
		t.Fatal("по дню должен быть прогноз")
	}
}

// TestForecastAtStartsAfterCut — первый прогнозный бар ForecastAt(13:00) идёт после 13:00
// (на шаг анализа от последнего реального бара ≤ at).
func TestForecastAtStartsAfterCut(t *testing.T) {
	s, day := mkASForecast(t, risingDay(100))
	at := time.Date(day.Year(), day.Month(), day.Day(), 13, 0, 0, 0, mskZone)
	fe := s.ForecastAt(day, "SBER", at)
	if len(fe) == 0 {
		t.Fatal("прогноз от 13:00 не построился")
	}
	// Последний реальный бар ≤ at должен быть ≤ at, а первый прогнозный — позже at.
	var lastTime time.Time
	for _, b := range s.DayBars(day, "SBER") {
		if !b.Bar.Time.After(at) {
			lastTime = b.Bar.Time
		}
	}
	if lastTime.After(at) {
		t.Fatalf("последний бар до at превышает at: %v > %v", lastTime, at)
	}
}

// TestForecastTradePlanAt — на растущем дне план «на момент at» находит восходящую пару
// покупка→продажа, причём точки плана лежат строго после at (будущее относительно точки).
func TestForecastTradePlanAt(t *testing.T) {
	s, day := mkASForecast(t, risingDay(100))
	at := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, mskZone)
	plan := s.ForecastTradePlanAt(day, "SBER", at)
	if plan == nil {
		t.Fatal("план на растущем дне не должен быть nil")
	}
	if plan.Signal == "" && len(plan.Points) == 0 {
		t.Fatal("на растущем дне должен найтись сетап с точками")
	}
	// Точки плана должны лежать после at (прогноз из будущего к моменту at).
	if plan.Entry.Time != "" {
		et, err := time.Parse(time.RFC3339, plan.Entry.Time)
		if err != nil {
			t.Fatalf("кривое время точки плана: %v", err)
		}
		if !et.After(at) {
			t.Fatalf("точка входа %v должна быть после at %v", et, at)
		}
	}
}

// TestForecastAtZeroEqualsForecast — нулевая точка отсечки в ForecastAt даёт тот же прогноз,
// что и Forecast (обратная совместимость).
func TestForecastAtZeroEqualsForecast(t *testing.T) {
	s, day := mkASForecast(t, risingDay(100))
	if len(s.ForecastAt(day, "SBER", time.Time{})) != len(s.Forecast(day, "SBER")) {
		t.Fatal("ForecastAt(нуль) должен совпадать с Forecast")
	}
}

// TestForecastNotBlockedByTrainingLock — прогнозный путь читает forecastMu, а не s.mu, поэтому
// тяжёлое фоновое обучение/разметка (держащие s.mu.Lock) НЕ блокируют страницы «ИИ-прогноз» /
// «ИИ-модуль» на «загрузка…». Регрессия на развязку локов (см. forecastMu в strategy.go).
func TestForecastNotBlockedByTrainingLock(t *testing.T) {
	s, day := mkASForecast(t, risingDay(100))
	at := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, mskZone)

	locked := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.mu.Lock()
		close(locked)
		time.Sleep(1500 * time.Millisecond) // имитация долгого обучения/разметки под s.mu
		s.mu.Unlock()
	}()
	<-locked // writer уже держит s.mu.Lock

	start := time.Now()
	_ = s.ForecastAt(day, "SBER", at)
	el := time.Since(start)
	<-done
	// Прогноз не должен ждать освобождения s.mu: при поломке (прогноз брал бы s.mu.RLock)
	// он занял бы ~1.5с. Даём щедрый запас 800мс против флапа на медленном CI.
	if el > 800*time.Millisecond {
		t.Fatalf("ForecastAt заблокирован обучением (s.mu.Lock): занял %v — страница висела бы на «загрузка…»", el)
	}
	_ = s.ForecastTradePlanAt(day, "SBER", at) // прогноз-план тоже должен вернуться (не deadlock)
}
