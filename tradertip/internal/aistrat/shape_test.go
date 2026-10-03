package aistrat

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// Проверка shape-прогноза: если у акции в истории «типичный» день растёт утром и
// падает после обеда, то прогноз обязан повторять этот рисунок (идти вниз во второй
// половине), оставаться ограниченным и не вырождаться в прямую.
func TestShapeForecastFollowsProfile(t *testing.T) {
	step := 5
	const n = 40 // 40 анализ-баров по 5 мин: 600..795, пик ~680, спад после
	// Синтетическая история: 30 дней, каждый с ростом к середине и спадом после
	// (типичный внутридневной рисунок «разгон → затухание»).
	peak := 16 // бар пика (мин 680)
	shape := make([]float64, n)
	for j := 0; j < n; j++ {
		switch {
		case j <= peak:
			shape[j] = 0.5 * float64(j) / float64(peak)
		default:
			shape[j] = 0.5 - 0.5*float64(j-peak)/float64(n-peak) // падение к концу дня
		}
	}
	open := 100.0
	days := make([]dayL, 0, 30)
	rng := rand.New(rand.NewSource(11))
	mkCloses := func(j int, noise float64) float64 { return open * (1 + 0.01*shape[j] + noise) }
	for d := 0; d < 30; d++ {
		closes := make([]float64, n)
		mins := make([]int, n)
		for j := 0; j < n; j++ {
			closes[j] = mkCloses(j, 0.002*rng.NormFloat64())
			mins[j] = 600 + j*step
		}
		wd := time.Weekday(int(time.Monday) + d%5) // только будни
		days = append(days, dayL{date: time.Now(), dow: wd, closes: closes, mins: mins})
	}
	sp := buildShapeProfile("TEST", days, step, 3, 3, 0, 0)
	if sp == nil || sp.nDays < 5 {
		t.Fatalf("профиль не собрался (nDays=%d)", sp.nDays)
	}

	// «Сегодня» — тот же рисунок, но «сейчас» ПРАЗДНИК середины дня: реальные бары
	// только до curIdx (мин 690, после пика — нисходящая ветка), дальше — прогноз.
	curIdx := 18 // бар 18 = мин 690
	todayCloses := make([]float64, curIdx+1)
	todayMins := make([]int, curIdx+1)
	for j := 0; j <= curIdx; j++ {
		todayCloses[j] = mkCloses(j, 0)
		todayMins[j] = 600 + j*step
	}
	s := &AIStrategy{cfg: Config{Shape: ShapeCfg{MomentumStrength: 0.3, EMAStrength: 0.25, TailDF: 4, GarchLambda: 0.94, VolScale: 1.0}}}
	// сед стабилен — прогноз не «дрожит» между вызовами; горизонт 695..795 (спад профиля)
	run := func() []fBar {
		return s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step,
			todayMins[curIdx]+step, 600+n*step, "TEST", nil)
	}
	a := run()
	b := run()
	if len(a) != len(b) {
		t.Fatalf("недетерминированная длина: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if math.Abs(a[i].close-b[i].close) > 1e-9 {
			t.Fatalf("прогноз «дрожит» между вызовами: %.6f vs %.6f", a[i].close, b[i].close)
		}
	}

	if len(a) == 0 {
		t.Fatal("пустой прогноз")
	}
	seed := todayCloses[len(todayCloses)-1]
	last := a[len(a)-1].close
	first := a[0].close
	t.Logf("seed=%.2f  first=%.2f  last=%.2f  Δ=%.3f%%", seed, first, last, (last/seed-1)*100)
	for _, p := range a {
		if p.close <= 0 || p.close > seed*(1+0.2) {
			t.Fatalf("нереалистичная цена: %.2f", p.close)
		}
	}
	// Рисунок «спад после пика»: средняя точка дальше от начала должна быть ниже.
	if last >= first {
		t.Fatalf("прогноз не повторяет типичный спад дня: first=%.3f last=%.3f (ожидали last<first)", first, last)
	}
	if math.Abs(last-seed)/seed > 0.1 {
		t.Fatalf("прогноз улетел: last=%.3f seed=%.3f", last, seed)
	}
}

// TestShapeForecastRealisticDynamics — при ДЕФОЛТНОМ конфиге (амплитуда профиля по
// walk-forward оптимуму, noise_scale 1.0) график прогноза обязан быть ЖИВОЙ линией с
// реалистичным рельефом реальной волатильности дня, а не почти горизонтальной линией.
// Регрессия на два вырождения: сплющивание амплитудой 0.02/шумом 0.3 (линия-флэт,
// «типичный день» не виден) и полный шум/профиль без точности (уровень уплывает).
func TestShapeForecastRealisticDynamics(t *testing.T) {
	step := 5
	const n = 40
	peak := 16
	shape := make([]float64, n)
	for j := 0; j < n; j++ {
		switch {
		case j <= peak:
			shape[j] = 0.5 * float64(j) / float64(peak)
		default:
			shape[j] = 0.5 - 0.5*float64(j-peak)/float64(n-peak)
		}
	}
	open := 100.0
	days := make([]dayL, 0, 30)
	rng := rand.New(rand.NewSource(7))
	mkCloses := func(j int, noise float64) float64 { return open * (1 + 0.01*shape[j] + noise) }
	for d := 0; d < 30; d++ {
		closes := make([]float64, n)
		mins := make([]int, n)
		for j := 0; j < n; j++ {
			closes[j] = mkCloses(j, 0.002*rng.NormFloat64())
			mins[j] = 600 + j*step
		}
		days = append(days, dayL{date: time.Now(), dow: time.Weekday(int(time.Monday) + d%5), closes: closes, mins: mins})
	}
	sp := buildShapeProfile("TEST", days, step, 3, 3, 0, 0)
	curIdx := 18
	todayCloses := make([]float64, curIdx+1)
	todayMins := make([]int, curIdx+1)
	for j := 0; j <= curIdx; j++ {
		// «Сегодня» с реалистичным шумом (как живые бары): иначе реализованная
		// волатильность дня ≈ 0 и OU-текстура вырождается в тестовых данных.
		todayCloses[j] = mkCloses(j, 0.002*rng.NormFloat64())
		todayMins[j] = 600 + j*step
	}
	s := &AIStrategy{cfg: DefaultConfig()}
	fc := s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step,
		todayMins[curIdx]+step, 600+n*step, "TEST", nil)
	if len(fc) == 0 {
		t.Fatal("пустой прогноз")
	}
	seed := todayCloses[len(todayCloses)-1]
	minP, maxP := math.Inf(1), math.Inf(-1)
	for _, b := range fc {
		if b.close < minP {
			minP = b.close
		}
		if b.close > maxP {
			maxP = b.close
		}
	}
	t.Logf("seed=%.2f range %.2f..%.2f (размах %.2f%%)", seed, minP, maxP, (maxP/minP-1)*100)
	// Линия живая: размах хода минимум ~0.15% цены (при сплющенной амплитуде 0.02
	// И сжатом шуме 0.3 размах был бы ~0.01% и тест падал бы).
	if maxP-minP < seed*0.0015 {
		t.Fatalf("прогноз почти горизонтальный (размах %.4f при seed %.2f) — динамика дня потеряна", maxP-minP, seed)
	}
	// Уровень привязан к факту: не улетает за ±10% от текущей цены.
	for _, b := range fc {
		if b.close <= 0 || b.close > seed*(1+0.1) || b.close < seed*(1-0.1) {
			t.Fatalf("нереалистичная цена: %.2f (seed %.2f)", b.close, seed)
		}
	}
}

// TestShapeForecastStableAcrossStart — текстура прогноза (холмы/доли) НЕ должна зависеть
// от точки старта построения (ползунок «at»): для плоского профиля и плоского «сегодня»
// прогноз, начатый в 11:20 и в 12:20, обязан давать ОДИНАКОВЫЕ цены на общих будущих
// минутах. Раньше шум сеялся по (тикер, позиция старта cur) — сдвиг точки на один бар
// ПЕРЕТАСОВЫВАЛ все холмы и линия «резко меняла структуру». Теперь шум дневной-константен
// (shapeOUDay) и не зависит от cur.
func TestShapeForecastStableAcrossStart(t *testing.T) {
	step := 5
	nb := 1440 / step
	sp := &shapeProfile{ticker: "SBER", step: step, nb: nb, nDays: 10,
		mean: make([]float64, nb), sigma: make([]float64, nb)} // плоский «типичный» день (0)
	// «Сегодня» — плоский день: moments=0, seed=100, realizedVol≈0 → остаётся только шумовая
	// текстура (она и проверяется на стабильность); моментум/наклон EMA отсутствуют.
	todayCloses := make([]float64, 60)
	todayMins := make([]int, 60)
	for j := 0; j < 60; j++ {
		todayCloses[j] = 100
		todayMins[j] = 600 + j*step // 10:00..14:55
	}
	s := &AIStrategy{cfg: Config{Shape: ShapeCfg{MomentumStrength: 0.3, EMAStrength: 0.25,
		TailDF: 4, GarchLambda: 0.94, VolScale: 1.0, BiasStrength: 0}}}

	startA := todayMins[16] + step // «сейчас» 11:20 (мин 680)
	startB := todayMins[28] + step // «сейчас» 12:20 (мин 740), позже в тот же день
	endMin := 1440
	day := time.Now()
	run := func(start int) map[int]float64 {
		m := map[int]float64{}
		for _, b := range s.shapeForecast(sp, day, todayCloses, todayMins, step, start, endMin, "SBER", nil) {
			m[b.min] = b.close
		}
		return m
	}
	a := run(startA)
	b := run(startB)
	// Общий будущий интервал (мин ≥ 745): текстура обязана совпадать между двумя запусками.
	n := 0
	for min, pa := range a {
		if pb, ok := b[min]; ok {
			if math.Abs(pa-pb) > 1e-9 {
				t.Fatalf("текстура прогноза зависит от точки старта: мин %d → %.6f vs %.6f", min, pa, pb)
			}
			n++
		}
	}
	if n == 0 {
		t.Fatal("нет перекрывающихся будущих минут для сравнения")
	}
}

// Калиброванное смещение по ГОРИЗОНТУ (walk-forward самообучение) должно НАКЛОНЯТЬ
// основной shape-график к факту: calib=прогноз−факт>0 (прогноз систематически выше
// факта на этом горизонте) — линию ОПУСКАЕМ; calib<0 (факт выше прогноза) — ПОДНИМАЕМ.
// Индекс калибровки — часов вперёд от точки старта (t−cur)/60.
func TestShapeForecastAppliesCalibDrift(t *testing.T) {
	step := 5
	const n = 40 // баров с 10:00 (600): последний 795 → старт 800, горизонт до 900
	nb := 1440 / step
	sp := &shapeProfile{ticker: "SBER", step: step, nb: nb, nDays: 10,
		mean: make([]float64, nb), sigma: make([]float64, nb)} // плоский типичный день (0)
	todayCloses := make([]float64, n)
	todayMins := make([]int, n)
	for j := 0; j < n; j++ {
		todayCloses[j] = 100
		todayMins[j] = 600 + j*step
	}
	s := &AIStrategy{cfg: Config{Shape: ShapeCfg{MomentumStrength: 0.3, EMAStrength: 0.25,
		TailDF: 4, GarchLambda: 0.94, VolScale: 1.0, BiasStrength: 1.0}}}
	startMin := todayMins[n-1] + step
	endMin := 900 // до 15:00; максимум (900−795)/60 ≈ 1.75 ч вперёд

	base := s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step, startMin, endMin, "SBER", nil)

	// положительное смещение на горизонтах 0ч и 1ч (прогноз>факт) → линия ОПУСКАЕТСЯ
	var up [24]float64
	up[0], up[1] = 0.001, 0.001
	biasedUp := s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step, startMin, endMin, "SBER", &up)
	if len(base) != len(biasedUp) {
		t.Fatal("длина с/без калибровки разошлась")
	}
	if drop := base[len(base)-1].close - biasedUp[len(biasedUp)-1].close; drop <= 0 {
		t.Errorf("положительное смещение (перекос вверх) должно ОПУСТИТЬ линию к концу дня, drop=%.4f", drop)
	}

	// отрицательное смещение (факт>прогноз) → линию ПОДНИМАЕТ
	var dn [24]float64
	dn[0], dn[1] = -0.001, -0.001
	biasedDn := s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step, startMin, endMin, "SBER", &dn)
	if rise := biasedDn[len(biasedDn)-1].close - base[len(base)-1].close; rise <= 0 {
		t.Errorf("отрицательное смещение (недокосяк) должно ПОДНЯТЬ линию к концу дня, rise=%.4f", rise)
	}
}

// TestFeatVecAt — вектор состояния: до прогрева nil; после — 13 компонент, z-нормализован
// (сильный ход → большой |r|), RSI в [-1,1], время растёт с бакетом.
func TestFeatVecAt(t *testing.T) {
	nb := 288
	lp := make([]float64, nb)
	for i := 1; i < nb; i++ {
		lp[i] = lp[i-1] + 0.0002*float64(i%7-3)
	}
	if v := featVecAt(lp, 10, nb); v != nil {
		t.Fatalf("до прогрева вектора быть не должно, got %v", v)
	}
	v := featVecAt(lp, 100, nb)
	if len(v) != 13 {
		t.Fatalf("ожидали 13 признаков, got %d", len(v))
	}
	if v[10] < -1 || v[10] > 1 {
		t.Fatalf("RSI вне [-1,1]: %v", v[10])
	}
	if math.Abs(v[12]-float64(100)/float64(nb)) > 1e-9 {
		t.Fatalf("время дня неверно: %v", v[12])
	}
	// сильный тренд → |r16| больше, чем на ровном пути
	lp2 := make([]float64, nb)
	for i := 1; i < nb; i++ {
		lp2[i] = lp2[i-1] + 0.003
	}
	v2 := featVecAt(lp2, 100, nb)
	if math.Abs(v2[4]) <= math.Abs(v[4]) {
		t.Fatalf("на тренде |r16| должен быть больше: %v vs %v", math.Abs(v2[4]), math.Abs(v[4]))
	}
}

// TestAnalogStateCollect — kNN по состояниям: находит кандидатов на синтетической
// истории (дни-копии с разным шумом), кандидаты имеют валидный остаток дня и отсортированы
// по расстоянию; уважает AnalogK.
func TestAnalogStateCollect(t *testing.T) {
	step := 5
	nb := 1440 / step
	days := make([]dayL, 0, 10)
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, mskZone)
	for d := 0; d < 10; d++ {
		closes := make([]float64, nb)
		mins := make([]int, nb)
		p := 100.0
		for b := 0; b < nb; b++ {
			mins[b] = b * step
			p *= 1 + 0.0002*math.Sin(float64(b)/7) // волнистый путь
			closes[b] = p
		}
		days = append(days, dayL{date: base.AddDate(0, 0, d), dow: base.AddDate(0, 0, d).Weekday(), closes: closes, mins: mins})
	}
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	sh := ShapeCfg{AnalogK: 5, AnalogState: true}
	todayC := days[9].closes
	todayM := days[9].mins
	cur := 14 * 60 // 14:00
	cands := analogStateCollect(sp, sh, todayC, todayM, cur, 0.002)
	if len(cands) < 2 {
		t.Fatalf("ожидались кандидаты (история почти идентична), got %d", len(cands))
	}
	if len(cands) > sh.AnalogK {
		t.Fatalf("kNN должен уважать AnalogK, got %d", len(cands))
	}
	for i := 1; i < len(cands); i++ {
		if cands[i].dist < cands[i-1].dist {
			t.Fatal("кандидаты должны быть отсортированы по расстоянию")
		}
	}
	// остаток дня кандидата: в точке якоря 0, дальше — конечные значения
	c := cands[0]
	if c.rel[cur/step] != 0 {
		t.Fatalf("остаток дня в якоре должен быть 0, got %v", c.rel[cur/step])
	}
}

// TestAnalogCandsOf — диспетчер: AnalogState=false → старый сбор (форма окна);
// true + нет истории для вектора → откат на старый сбор.
func TestAnalogCandsOf(t *testing.T) {
	step := 5
	nb := 1440 / step
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, mskZone)
	mkDay := func(d int, drift float64) dayL {
		closes := make([]float64, nb)
		mins := make([]int, nb)
		p := 100.0
		for b := 0; b < nb; b++ {
			mins[b] = b * step
			p *= 1 + drift + 0.0001*math.Sin(float64(b)/5)
			closes[b] = p
		}
		return dayL{date: base.AddDate(0, 0, d), dow: base.AddDate(0, 0, d).Weekday(), closes: closes, mins: mins}
	}
	days := []dayL{mkDay(0, 0.0001), mkDay(1, 0.0001), mkDay(2, 0.0001), mkDay(3, 0.0001), mkDay(4, 0.0001), mkDay(5, -0.0002)}
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	today := days[5]
	cur := 15 * 60

	old := analogCandsOf(sp, ShapeCfg{AnalogK: 4, AnalogState: false}, today.closes, today.mins, cur, 0.002)
	if len(old) < 2 {
		t.Fatalf("старый сбор должен найти аналоги, got %d", len(old))
	}
	newC := analogCandsOf(sp, ShapeCfg{AnalogK: 4, AnalogState: true}, today.closes, today.mins, cur, 0.002)
	if len(newC) < 2 {
		t.Fatalf("новый сбор должен найти состояния-аналоги, got %d", len(newC))
	}
}

// TestAnalogVolNorm — вол-нормализация аналогов (AnalogVolNorm): день-кандидат с волей
// ВДВОЕ выше сегодняшней вносит остаток пути с завышенным размахом — при нормализации его
// относительный ход сжимается к сегодняшней воле, и размах агрегата уменьшается. Без
// флага — прежнее поведение (масштаб кандидата не трогается). Пики/низы прогноза должны
// соответствовать ТЕКУЩЕМУ режиму бумаги (жалоба на нереалистичные диапазоны).
func TestAnalogVolNorm(t *testing.T) {
	step := 5
	nb := 1440 / step
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, mskZone)
	// Спокойный «сегодняшний» день (воля 0.0002/бар) и шумные дни-кандидаты (0.0008/бар),
	// форма хода одинаковая — различие только в масштабе воли.
	mkDay := func(d int, vol float64) dayL {
		closes := make([]float64, nb)
		mins := make([]int, nb)
		p := 100.0
		for b := 0; b < nb; b++ {
			mins[b] = b * step
			p *= 1 + vol*math.Sin(float64(b)/7)
			closes[b] = p
		}
		return dayL{date: base.AddDate(0, 0, d), dow: base.AddDate(0, 0, d).Weekday(), closes: closes, mins: mins}
	}
	today := mkDay(9, 0.0002)
	days := []dayL{mkDay(0, 0.0008), mkDay(1, 0.0008), mkDay(2, 0.0008), mkDay(3, 0.0008), mkDay(4, 0.0008), today}
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	cur := 14 * 60
	cfg := ShapeCfg{AnalogK: 5, AnalogState: true}

	off := analogCandsOf(sp, cfg, today.closes, today.mins, cur, 0.0002)
	norm := analogCandsOf(sp, func() ShapeCfg { c := cfg; c.AnalogVolNorm = true; return c }(), today.closes, today.mins, cur, 0.0002)
	if len(off) < 2 || len(norm) != len(off) {
		t.Fatalf("ожидались кандидаты в обоих режимах: off=%d norm=%d", len(off), len(norm))
	}
	// Размах (max−min) хвоста кандидатов: с нормализацией заметно меньше (кламп k≤0.5,
	// у кандидатов воля 4× сегодняшней → k=0.5 → размах ~вдвое меньше).
	swing := func(c []analogCand) float64 {
		hi, lo := 0.0, 0.0
		for _, cc := range c {
			for _, v := range cc.rel {
				if v > hi {
					hi = v
				}
				if v < lo {
					lo = v
				}
			}
		}
		return hi - lo
	}
	sOff, sNorm := swing(off), swing(norm)
	if sNorm >= sOff {
		t.Fatalf("вол-нормализация должна сжимать размах шумных аналогов: %.5f → %.5f", sOff, sNorm)
	}
	if sNorm < sOff*0.3 || sNorm > sOff*0.7 {
		t.Fatalf("ожидали сжатие ~0.5× (кламп k), got %.5f → %.5f", sOff, sNorm)
	}
}
