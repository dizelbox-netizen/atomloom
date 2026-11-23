package aistrat

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// pathDays — синтетическая история для модели пути: N дней, каждый с разгоном утра
// (величина своя у дня, по ней модель учится) и ЛИНЕЙНЫМ спадом после пика, равным
// −0.5×утреннего хода. Реальный плоский прогрев и хвост дают достаточно наблюдений
// для признаков и отложенного конуса; пустые часы до открытия ими не считаются.
const pathFixtureWarmup = 32
const pathFixtureBars = pathFixtureWarmup + 40 + 32

func pathFixturePrice(index int, move float64) float64 {
	j := index - pathFixtureWarmup
	if j < 0 {
		return 100
	}
	if j <= 16 {
		return 100 * (1 + move*float64(j)/16)
	}
	if j > 40 {
		j = 40
	}
	return 100 * (1 + move) * (1 - .5*move*float64(j-16)/24)
}

func pathDays(n int, noise float64, seed int64) []dayL {
	step := 5
	const nBars = pathFixtureBars
	days := make([]dayL, 0, n)
	rng := rand.New(rand.NewSource(seed))
	for d := 0; d < n; d++ {
		m := 0.004 + 0.004*rng.Float64() // утренний ход дня +0.4..0.8%
		closes := make([]float64, nBars)
		mins := make([]int, nBars)
		for j := 0; j < nBars; j++ {
			closes[j] = pathFixturePrice(j, m)
			closes[j] *= 1 + noise*rng.NormFloat64()
			mins[j] = 600 + j*step
		}
		wd := time.Weekday(int(time.Monday) + d%5)
		days = append(days, dayL{date: time.Now().AddDate(0, 0, -n+d), dow: wd, closes: closes, mins: mins})
	}
	return days
}

// TestPathModelLearnsIntradayReversal — модель пути по вектору признаков обязана
// выучить детерминированную связь «сильное утро → спад после обеда» (подход ИИ2:
// вектор → медиана будущей доходности по горизонтам) и построить через неё
// реалистичный путь: узлы отрицательные и нарастают к дальнему горизонту.
func TestPathModelLearnsIntradayReversal(t *testing.T) {
	step := 5
	days := pathDays(30, 0.0005, 42)
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	if sp == nil || sp.nDays < 5 {
		t.Fatalf("профиль не собрался (nDays=%d)", sp.nDays)
	}
	sh := ShapeCfg{PathEnabled: true, TailDF: 4, GarchLambda: 0.94, VolScale: 1.0, NoiseScale: 1.0}
	pv := trainPathModel(sp, sh)
	if pv == nil {
		t.Fatal("модель пути не обучилась на синтетике с зависимостью")
	}
	// «Сегодня» — разгон утра +0.8% до бара 18 (мин 690).
	const curIdx = pathFixtureWarmup + 18
	todayCloses := make([]float64, curIdx+1)
	todayMins := make([]int, curIdx+1)
	for j := 0; j <= curIdx; j++ {
		todayCloses[j] = pathFixturePrice(j, .008)
		todayMins[j] = 600 + j*step
	}
	todayPath := bucketLogPath(sp, todayCloses, todayMins)
	anchor := todayMins[curIdx] / step
	tv := pathFeatVec(todayPath, anchor, sp.nb, step, todayCtxFeat(sp, todayCloses))
	if tv == nil {
		t.Fatal("вектор признаков текущей точки не собрался")
	}
	preds := pv.predictNodes(tv)
	if len(preds) == 0 {
		t.Fatal("узлы пути не предсказаны")
	}
	medByH := map[int]float64{}
	for _, p := range preds {
		if p.lo > p.med+1e-12 || p.hi < p.med-1e-12 {
			t.Fatalf("конус узла h=%d не накрывает медиану: lo=%.5f med=%.5f hi=%.5f", p.h, p.lo, p.med, p.hi)
		}
		medByH[p.h] = p.med
	}
	med6, med12, med24 := medByH[6], medByH[12], medByH[24]
	t.Logf("медианы узлов: h6=%.4f%% h12=%.4f%% h24=%.4f%%", med6*100, med12*100, med24*100)
	if med12 >= 0 || med24 >= 0 {
		t.Fatalf("модель не выучила спад после сильного утра: h12=%.4f h24=%.4f", med12, med24)
	}
	if med24 >= med6 {
		t.Fatalf("спад не нарастает к дальнему горизонту: h6=%.4f h24=%.4f", med6, med24)
	}

	// Жёлтый путь через shapeForecast: спад, якорность в узлах, детерминизм.
	s := &AIStrategy{cfg: Config{Shape: sh}}
	sp.pv = pv
	endMin := 600 + pathFixtureBars*step
	run := func() []fBar {
		return s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step,
			todayMins[curIdx]+step, endMin, "TEST", nil)
	}
	a, b := run(), run()
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("прогноз пуст/недетерминирован по длине: %d vs %d", len(a), len(b))
	}
	seed := todayCloses[curIdx]
	first, last := a[0].close, a[len(a)-1].close
	t.Logf("seed=%.2f first=%.2f last=%.2f Δ=%.3f%%", seed, first, last, (last/seed-1)*100)
	if last >= first {
		t.Fatalf("путь не отражает прогнозный спад: first=%.3f last=%.3f", first, last)
	}
	if math.Abs(math.Log(first/seed)) > 0.004 {
		t.Fatalf("путь оторвался от последней цены: first=%.3f seed=%.3f", first, seed)
	}
	// Якорность в узлах: точка на минуте узла h равна seed×exp(med_h) (текстура в узлах нулевая).
	nodeMin := map[int]int{}
	ni := 0
	for _, p := range preds {
		b := anchor + p.h
		if b*sp.step < endMin {
			nodeMin[b*sp.step] = ni
		}
		ni++
	}
	if len(nodeMin) == 0 {
		t.Fatal("узлы не попали в отрезок прогноза")
	}
	for _, fb := range a {
		idx, ok := nodeMin[fb.min]
		if !ok {
			continue
		}
		want := seed * math.Exp(preds[idx].med)
		if math.Abs(fb.close-want) > want*0.001 {
			t.Fatalf("путь не проходит через узел h=%d: %.3f ≠ %.3f", preds[idx].h, fb.close, want)
		}
	}
}

// TestPathVecConeHonest — при шуме в истории конус lo/hi не вырождается и накрывает
// линию (lo ≤ close ≤ hi во всех точках прогноза).
func TestPathVecConeHonest(t *testing.T) {
	step := 5
	days := pathDays(30, 0.002, 7)
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	sh := ShapeCfg{PathEnabled: true, TailDF: 4, GarchLambda: 0.94, VolScale: 1.0, NoiseScale: 1.0}
	sp.pv = trainPathModel(sp, sh)
	if sp.pv == nil {
		t.Fatal("модель пути не обучилась")
	}
	const curIdx = pathFixtureWarmup + 18
	todayCloses := make([]float64, curIdx+1)
	todayMins := make([]int, curIdx+1)
	for j := 0; j <= curIdx; j++ {
		todayCloses[j] = pathFixturePrice(j, .006)
		todayMins[j] = 600 + j*step
	}
	s := &AIStrategy{cfg: Config{Shape: sh}}
	pts := s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step,
		todayMins[curIdx]+step, 600+pathFixtureBars*step, "TEST", nil)
	if len(pts) == 0 {
		t.Fatal("прогноз пуст")
	}
	nCone, covered := 0, 0
	for _, p := range pts {
		if p.lo == 0 || p.hi == 0 {
			continue
		}
		nCone++
		if p.lo <= p.close && p.close <= p.hi {
			covered++
		}
	}
	if nCone == 0 {
		t.Fatal("конус не построен (band нулевые)")
	}
	if covered != nCone {
		t.Fatalf("конус не накрывает линию: %d/%d", covered, nCone)
	}
}

// TestPathModelFallbackInsufficient — мало дней в окне: модель не обучается, и
// shapeForecast откатывается на прежний путь (профиль/аналоги), не возвращая пустоту.
func TestPathModelFallbackInsufficient(t *testing.T) {
	step := 5
	days := pathDays(4, 0.001, 5)
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	sh := ShapeCfg{PathEnabled: true, TailDF: 4, GarchLambda: 0.94, VolScale: 1.0, NoiseScale: 1.0}
	if pv := trainPathModel(sp, sh); pv != nil {
		t.Fatal("модель обучилась на 4 днях — порог pathMinDays нарушен")
	}
	const curIdx = pathFixtureWarmup + 18
	todayCloses := make([]float64, curIdx+1)
	todayMins := make([]int, curIdx+1)
	for j := 0; j <= curIdx; j++ {
		todayCloses[j] = pathFixturePrice(j, .005)
		todayMins[j] = 600 + j*step
	}
	s := &AIStrategy{cfg: Config{Shape: sh}}
	pts := s.shapeForecast(sp, time.Now(), todayCloses, todayMins, step,
		todayMins[curIdx]+step, 600+pathFixtureBars*step, "TEST", nil)
	if len(pts) == 0 {
		t.Fatal("фолбэк на профиль не отработал: пустой прогноз")
	}
}

// TestPathVecStableAcrossAnchors — текстура дня сеется по (тикер, дата): при
// перестроении прогноза на другую точку at детерминизм сохраняется, а путь остаётся
// в разумных пределах (кламп узлов ±10%).
func TestPathVecStableAcrossAnchors(t *testing.T) {
	step := 5
	days := pathDays(30, 0.002, 99)
	sp := buildShapeProfile("TEST", days, step, 1, 3, 0, 0)
	sh := ShapeCfg{PathEnabled: true, TailDF: 4, GarchLambda: 0.94, VolScale: 1.0, NoiseScale: 1.0}
	sp.pv = trainPathModel(sp, sh)
	if sp.pv == nil {
		t.Fatal("fixture must exercise the path branch")
	}
	s := &AIStrategy{cfg: Config{Shape: sh}}
	day := time.Date(2026, 10, 2, 0, 0, 0, 0, time.Local)
	n := pathFixtureBars
	closes := make([]float64, n)
	mins := make([]int, n)
	for j := 0; j < n; j++ {
		closes[j] = pathFixturePrice(j, .006)
		mins[j] = 600 + j*step
	}
	for _, curIdx := range []int{pathFixtureWarmup + 20, pathFixtureWarmup + 24, pathFixtureWarmup + 28} {
		pts := s.shapeForecast(sp, day, closes[:curIdx+1], mins[:curIdx+1], step,
			mins[curIdx]+step, 600+n*step, "TEST", nil)
		if len(pts) == 0 {
			t.Fatalf("прогноз на якоре %d пуст", curIdx)
		}
		seed := closes[curIdx]
		for _, p := range pts {
			if p.close <= 0 || math.Abs(math.Log(p.close/seed)) > pathNodeClamp*1.5 {
				t.Fatalf("якорь %d: нереалистичная цена %.3f при seed %.3f", curIdx, p.close, seed)
			}
		}
	}
}
