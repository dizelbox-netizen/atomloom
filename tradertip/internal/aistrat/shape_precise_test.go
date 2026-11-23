package aistrat

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// shape_precise_test.go — тесты механизмов ТОЧНОСТИ shape-прогноза: веса свежести
// (RecencyHalflife), фильтр выбросных дней (OutlierMult), условный профиль «аналоговых
// дней» (AnalogK/AnalogWeight) и структурный прогон walk-forward оценки (--shape-eval).

// mkShapeDays строит историю дней: nA дней с рисунком A (пик на баре 10), затем nB дней
// с рисунком B (пик на баре 30). Бары анализа 5м с 10:00, n=40 баров.
func mkShapeDays(nA, nB int) []dayL {
	const n = 40
	day := func(peakBar int, amp float64) []float64 {
		closes := make([]float64, n)
		for j := 0; j < n; j++ {
			closes[j] = 100 * (1 + amp*math.Exp(-math.Pow(float64(j-peakBar)/4, 2)))
		}
		return closes
	}
	var days []dayL
	for i := 0; i < nA+nB; i++ {
		closes := day(10, 0.005)
		if i >= nA {
			closes = day(30, 0.005)
		}
		mins := make([]int, n)
		for j := range mins {
			mins[j] = 600 + j*5
		}
		days = append(days, dayL{date: time.Date(2025, 1, i+1, 0, 0, 0, 0, time.Local),
			dow: time.Weekday(int(time.Monday) + i%5), closes: closes, mins: mins})
	}
	return days
}

// Веса свежести: при малом полураспаде недавний рисунок дня B доминирует в профиле,
// при выключенных весах профиль — среднее рисунков A и B (пик A виден, пик B размыт).
// Бакеты: бар j = мин 600+j*5 → бакет 120+j; пик A на баре 10 → бакет 130, пик B на
// баре 30 → бакет 150.
func TestShapeProfileRecencyWeights(t *testing.T) {
	days := mkShapeDays(9, 1) // 9 дней с пиком на баре 10, последний — с пиком на баре 30
	spOld := buildShapeProfile("TEST", days, 5, 1, 3, 0, 0)
	spNew := buildShapeProfile("TEST", days, 5, 1, 3, 0.5, 0)
	// без весов: пик раннего рисунка A выражен, пик свежего B размыт
	if spOld.mean[150] >= spOld.mean[130] {
		t.Fatalf("без весов свежести профиль должен повторять доминирующий рисунок A: mean[150]=%.5f mean[130]=%.5f", spOld.mean[150], spOld.mean[130])
	}
	// с полураспадом 0.5 свежий день (B) весит как ~все A вместе: пик B выдвигается
	if spNew.mean[150] <= spNew.mean[130] {
		t.Fatalf("веса свежести должны выдвинуть свежий рисунок B: mean[150]=%.5f mean[130]=%.5f", spNew.mean[150], spNew.mean[130])
	}
}

// Фильтр выбросных дней: один «бешеный» день (гэповые качели) не должен попадать в профиль
// и раздувать разброс; без фильтра — попадает.
func TestShapeProfileOutlierFilter(t *testing.T) {
	const n = 40
	mk := func() []dayL {
		rng := rand.New(rand.NewSource(7))
		var days []dayL
		for i := 0; i < 20; i++ {
			closes := make([]float64, n)
			p := 100.0
			for j := 0; j < n; j++ {
				p *= 1 + 0.0005*rng.NormFloat64()
				closes[j] = p
			}
			mins := make([]int, n)
			for j := range mins {
				mins[j] = 600 + j*5
			}
			days = append(days, dayL{date: time.Date(2025, 1, i+1, 0, 0, 0, 0, time.Local),
				dow: time.Weekday(int(time.Monday) + i%5), closes: closes, mins: mins})
		}
		// выбросной день: качели ±3% на каждом баре
		closes := make([]float64, n)
		p := 100.0
		for j := 0; j < n; j++ {
			p *= 1 + 0.03*rng.NormFloat64()
			closes[j] = p
		}
		mins := make([]int, n)
		for j := range mins {
			mins[j] = 600 + j*5
		}
		days = append(days, dayL{date: time.Date(2025, 2, 1, 0, 0, 0, 0, time.Local), dow: time.Monday, closes: closes, mins: mins})
		return days
	}
	sp := buildShapeProfile("TEST", mk(), 5, 1, 3, 0, 3)
	if sp.nDays != 20 {
		t.Fatalf("выбросной день должен быть отфильтрован: nDays=%d", sp.nDays)
	}
	spAll := buildShapeProfile("TEST", mk(), 5, 1, 3, 0, 0)
	if spAll.nDays != 21 {
		t.Fatalf("без фильтра выбросной день должен остаться: nDays=%d", spAll.nDays)
	}
	// разброс профиля с фильтром заметно меньше (выброс не раздувает сигму)
	maxSig, maxSigAll := 0.0, 0.0
	for i := range sp.sigma {
		if sp.sigma[i] > maxSig {
			maxSig = sp.sigma[i]
		}
		if spAll.sigma[i] > maxSigAll {
			maxSigAll = spAll.sigma[i]
		}
	}
	if maxSig >= maxSigAll {
		t.Fatalf("фильтр выбросов должен снижать разброс профиля: %.5f vs %.5f", maxSig, maxSigAll)
	}
}

// Аналоговые дни (kNN): сегодня повторяет утро рисунка B (флэт) — с включёнными аналогами
// прогноз наследует хвост B (рост к пику на баре 30), без аналогов — безусловный профиль
// тянет вниз/флэт (смесь A-спада и B-роста).
func TestShapeForecastAnalogDays(t *testing.T) {
	days := mkShapeDays(15, 15) // 15 дней A (пик рано, спад) + 15 дней B (флэт, пик поздно)
	step := 5
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)

	// «сегодня» — флэт до бара 19 (мин 695): похоже на утро B, не на разгон A
	curIdx := 19
	todayCloses := make([]float64, curIdx+1)
	todayMins := make([]int, curIdx+1)
	for j := 0; j <= curIdx; j++ {
		todayCloses[j] = 100
		todayMins[j] = 600 + j*step
	}
	endMin := 600 + 39*step + 5

	base := ShapeCfg{MomentumStrength: 0.3, EMAStrength: 0.25, TailDF: 4, GarchLambda: 0.94, VolScale: 0}
	off := base
	on := base
	on.AnalogK, on.AnalogWeight = 8, 1.0

	sOff := &AIStrategy{cfg: Config{Shape: off}}
	sOn := &AIStrategy{cfg: Config{Shape: on}}

	a := sOff.shapeForecast(sp, time.Date(2025, 2, 3, 0, 0, 0, 0, time.Local), todayCloses, todayMins, step, todayMins[curIdx]+step, endMin, "TEST", nil)
	b := sOn.shapeForecast(sp, time.Date(2025, 2, 3, 0, 0, 0, 0, time.Local), todayCloses, todayMins, step, todayMins[curIdx]+step, endMin, "TEST", nil)
	if len(a) == 0 || len(b) == 0 {
		t.Fatal("пустой прогноз")
	}
	seed := todayCloses[curIdx] // 100 — уровень «сейчас», от него строится прогноз
	// Аналоги (B-хвост: горб к пику на баре 30 ≈ мин 750) — прогноз должен дать горб
	// выше, чем безусловный профиль (смесь A-спада и B-роста даёт лишь половину горба).
	peakOn := func(pts []fBar, lo, hi int) float64 {
		mx := 0.0
		for _, p := range pts {
			if p.min >= lo && p.min <= hi && p.close > mx {
				mx = p.close
			}
		}
		return mx
	}
	peakB := peakOn(b, 700, 900)
	peakA := peakOn(a, 700, 900)
	if peakB < seed+0.0035*seed {
		t.Fatalf("аналоговый прогноз должен следовать хвосту B (горб ~+0.5%%): peak=%.3f", peakB)
	}
	if peakB <= peakA+0.0005*seed {
		t.Fatalf("аналоговый прогноз должен быть точнее к хвосту B: analog=%.3f profile=%.3f", peakB, peakA)
	}
}

// Структурный прогон walk-forward оценки точности shape-прогноза на синтетическом raw:
// метрики считаются, блоки формируются, калибровка сохраняется и подхватывается прогнозом.
func TestWalkForwardShapeEval(t *testing.T) {
	root := t.TempDir()
	today := time.Now()
	rng := rand.New(rand.NewSource(42))
	for i := 1; i <= 24; i++ {
		date := today.AddDate(0, 0, -i)
		writeWSDay(t, root, date, "SBER", wssyntheticDay(100+float64(i), rng))
		writeWSDay(t, root, date, "GAZP", wssyntheticDay(150+float64(i), rng))
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, func(string) {})

	rep, err := s.WalkForwardShape(root, 20, 7)
	if err != nil {
		t.Fatalf("WalkForwardShape: %v", err)
	}
	if rep.Tickers != 2 {
		t.Errorf("ожидал 2 тикера, получил %d", rep.Tickers)
	}
	if rep.Forecasts == 0 || rep.Points == 0 {
		t.Error("нет as-of прогнозов/точек сравнения — механизм не работает")
	}
	if len(rep.Blocks) == 0 {
		t.Error("нет блоков накопления калибровки")
	}
	for _, b := range rep.Blocks {
		if b.Forecasts == 0 {
			t.Error("блок без прогнозов")
		}
		if b.BaseRmsePct <= 0 {
			t.Error("база (флэт от цены) должна быть положительной")
		}
	}
	// калибровка сохранена на диск и загружена в память
	if _, err := os.Stat(rep.SavedCalib); err != nil {
		t.Errorf("калибровка не сохранена: %v", err)
	}
	if s.sCalib == nil {
		t.Error("sCalib не заполнен после прогона")
	}
	// отчёт печатается без паники
	_ = rep.Summary()
}

// Регрессия стабильности: аналоговые дни не должны ломать детерминированность прогноза
// (два вызова подряд — одинаковый результат) и стабильность текстуры при сдвиге старта.
func TestShapeForecastAnalogDeterministic(t *testing.T) {
	days := mkShapeDays(12, 12)
	step := 5
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	todayCloses := make([]float64, 24)
	todayMins := make([]int, 24)
	rng := rand.New(rand.NewSource(3))
	p := 100.0
	for j := 0; j < 24; j++ {
		p *= 1 + 0.0004*rng.NormFloat64()
		todayCloses[j] = p
		todayMins[j] = 600 + j*step
	}
	s := &AIStrategy{cfg: Config{Shape: ShapeCfg{MomentumStrength: 0.3, EMAStrength: 0.25,
		TailDF: 4, GarchLambda: 0.94, VolScale: 1.0, AnalogK: 6, AnalogWeight: 0.8}}}
	day := time.Date(2025, 2, 3, 0, 0, 0, 0, time.Local)
	a := s.shapeForecast(sp, day, todayCloses, todayMins, step, todayMins[23]+step, 1200, "TEST", nil)
	b := s.shapeForecast(sp, day, todayCloses, todayMins, step, todayMins[23]+step, 1200, "TEST", nil)
	if len(a) != len(b) {
		t.Fatalf("недетерминированная длина: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if math.Abs(a[i].close-b[i].close) > 1e-9 {
			t.Fatalf("аналоговый прогноз недетерминирован: %.6f vs %.6f", a[i].close, b[i].close)
		}
	}
	for _, p := range a {
		if p.close <= 0 {
			t.Fatalf("некорректная цена прогноза: %.4f", p.close)
		}
	}
}

// decodeLineClose должен читать время/закрытие из реального формата TSV-строки raw.
func TestDecodeLineClose(t *testing.T) {
	rec := BarRecord{
		Observation: ObservationContext{Schema: DenseFeatureSchema, IntervalMinutes: 1},
		Ticker:      "SBER",
		Bar:         Bar{DurationMinutes: 1, Time: time.Date(2025, 3, 5, 10, 5, 0, 0, mskZone), Open: 100, High: 101, Low: 99, Close: 100.5, Volume: 10},
		Ind:         make([]float64, indicatorCount()),
	}
	line := encodeLine(rec)
	tm, c, ok := decodeLineClose(line)
	if !ok {
		t.Fatal("строка не разобрана")
	}
	if math.Abs(c-100.5) > 1e-9 {
		t.Fatalf("закрытие: %.4f", c)
	}
	if tm.In(mskZone).Hour() != 10 || tm.In(mskZone).Minute() != 5 {
		t.Fatalf("время: %v", tm)
	}
	if _, _, ok := decodeLineClose("мусор"); ok {
		t.Fatal("мусор не должен разбираться")
	}
}

// bucketLogPath: forward-fill пропущенных бакетов (день с паузой в торгах).
func TestBucketLogPathForwardFill(t *testing.T) {
	step := 5
	sp := &shapeProfile{ticker: "TEST", step: step, nb: 1440 / step}
	closes := []float64{100, 101, 102, 103}
	mins := []int{600, 605, 620, 625} // пропуск бакета 610..615
	path := bucketLogPath(sp, closes, mins)
	if math.Abs(path[600/step]) > 1e-9 {
		t.Fatalf("первый бакет должен быть нулевым: %.5f", path[600/step])
	}
	if math.Abs(path[610/step]-math.Log(101/100.)) > 1e-9 {
		t.Fatalf("пропущенный бакет должен наследовать предыдущий: %.5f", path[610/step])
	}
	if math.Abs(path[625/step]-math.Log(103/100.)) > 1e-9 {
		t.Fatalf("последний бакет: %.5f", path[625/step])
	}
	if p := bucketLogPath(sp, []float64{100}, []int{600}); len(p) != sp.nb {
		t.Fatal("длина пути должна равняться числу бакетов")
	}
	_ = filepath.Join
}
