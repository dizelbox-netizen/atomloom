package aistrat

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// mkCtxBars — серия 1-м баров одной сессии: цена растёт от open с шагом step.
func mkCtxBars(day time.Time, n int, open, step float64) []Bar {
	out := make([]Bar, 0, n)
	for i := 0; i < n; i++ {
		c := open + step*float64(i)
		out = append(out, Bar{Time: day.Add(time.Duration(10*60+i) * time.Minute),
			Open: c, High: c * 1.001, Low: c * 0.999, Close: c, Volume: 100})
	}
	return out
}

// TestCtxFillBarMultiSession — «вектор развития» по много-сессионному ряду: возвраты
// на горизонтах считаются и ЧЕРЕЗ границу дня (Ret48 утреннего бара — от баров прошлой
// сессии), PosDay ведётся по диапазону текущей сессии; междневные якоря без архива —
// нули (нейтрально).
func TestCtxFillBarMultiSession(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	s := NewAIStrategy(cfg, nil)
	d1 := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	d2 := d1.AddDate(0, 0, 1)
	var bars []Bar
	bars = append(bars, mkCtxBars(d1, 70, 100, 0.1)...)
	bars = append(bars, mkCtxBars(d2, 70, 110, 0.1)...)
	recs := s.makeRecordsWith("TEST", bars, strategy.NewSet(strategy.SetConfig{}))
	if len(recs) == 0 {
		t.Fatal("анализ-бары не построены")
	}
	last := recs[len(recs)-1]
	// Возврат на 1 бар: соседний бар того же дня.
	if got, want := last.CtxRets[0], (last.Bar.Close/recs[len(recs)-2].Bar.Close-1)*100; math.Abs(got-want) > 1e-9 {
		t.Fatalf("Ret1 = %v, ожидали %v", got, want)
	}
	firstD2 := -1
	for i, r := range recs {
		if dayKeyOf(r.Bar.Time) == dayKeyOf(d2) {
			firstD2 = i
			break
		}
	}
	if firstD2 < 0 {
		t.Fatal("не нашли бары второй сессии")
	}
	// Возврат на 48 баров у первого бара дня 2 уходит в день 1 (i=70, i-48=22 < 70).
	f2 := recs[firstD2]
	if got, want := f2.CtxRets[5], (f2.Bar.Close/bars[70-48].Close-1)*100; math.Abs(got-want) > 1e-9 {
		t.Fatalf("Ret48 через границу дня = %v, ожидали %v", got, want)
	}
	// Междневные якоря без архива — нули.
	if f2.GapPct != 0 || f2.RetDayPct != 0 || f2.RetWeekPct != 0 {
		t.Fatalf("без архива якоря должны быть 0: gap=%v day=%v week=%v", f2.GapPct, f2.RetDayPct, f2.RetWeekPct)
	}
	// PosDay у последнего бара растущей сессии — у вершины диапазона (~1).
	if last.PosDay < 0.9 || last.PosDay > 1.001 {
		t.Fatalf("PosDay у вершины растущей сессии = %v, ожидали ~1 в [0..1]", last.PosDay)
	}
}

// TestSessionAnchors — сессионные якоря «день/неделю назад» из сырого архива:
// prevClose — закрытие последней сессии перед днём, weekClose — закрытие 5-й сессии
// назад (выходные пропускаются по наличию файла).
func TestSessionAnchors(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	r := NewDataRecorder(cfg, nil)
	r.dir = cfg.Storage.Path // без startRecording: путь raw строится от корня хранилища
	base := time.Date(2026, 10, 12, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	// 5 дней подряд с данными (закрытия растут 101→105 по мере удаления в прошлое):
	// 11.10 close 101 (последняя сессия перед днём), 7.10 close 105 (5-я назад).
	for back := 1; back <= 5; back++ {
		day := base.AddDate(0, 0, -back)
		p := filepath.Join(r.cfg.BaseDir(), "raw", day.Format("2006"), day.Format("01"), day.Format("02"), "SBER.txt")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		c := 100 + float64(back)
		// Полная строка формата encodeLine: время|O|H|L|C|V|инд|стратегии|knife|…
		ts := day.Format("2006-01-02") + "T18:45:00+03:00"
		row := ts + "\t100\t100\t99\t" + fmt.Sprintf("%.1f", c) + "\t1000\t1,2,3,4,5,6,7,8,9,10,11,12,13,14\t\t0\t-1\t-1\t-1\t0\t-1\t-1\t-1\t-1\t-1\t-1\t-1\t-1\t-1\n"
		if err := os.WriteFile(p, []byte(row), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prev, week := r.sessionAnchors("SBER", base)
	if prev != 101 {
		t.Fatalf("prevClose = %v, ожидали 101 (закрытие 11.10)", prev)
	}
	if week != 105 {
		t.Fatalf("weekClose = %v, ожидали 105 (закрытие 7.10 — 5-я сессия назад)", week)
	}
	// Кэш: повторный вызов отдаёт то же.
	if p2, w2 := r.sessionAnchors("SBER", base); p2 != prev || w2 != week {
		t.Fatalf("кэш якорей разошёлся: %v/%v", p2, w2)
	}
}

// TestCrossDayCtx — междневной контекст ИИ-прогноза: гэп и ход вчера в единицах
// дневной воли, позиция закрытия вчера в её диапазоне, недельный дрейф.
func TestCrossDayCtx(t *testing.T) {
	mkDay := func(date time.Time, open, close float64) dayL {
		var closes []float64
		n := 40
		for i := 0; i < n; i++ {
			closes = append(closes, open+(close-open)*float64(i)/float64(n-1))
		}
		return dayL{date: date, closes: closes}
	}
	base := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	var days []dayL
	// 5 дней падения (96→95, 97→96, …, 100→99), сегодня открывается гэпом вверх до 101.
	for i := 5; i >= 1; i-- {
		days = append(days, mkDay(base.AddDate(0, 0, -i), 100-float64(5-i), 99-float64(5-i)))
	}
	days = append(days, mkDay(base, 101, 101))
	ctx := dayCtxFeat(days, len(days)-1)
	if len(ctx) != 5 {
		t.Fatalf("длина контекста = %d, ожидали 5", len(ctx))
	}
	if ctx[0] <= 0 {
		t.Fatalf("гэп вверх должен быть > 0: %v", ctx[0])
	}
	if ctx[1] >= 0 {
		t.Fatalf("ход вчера (падение) должен быть < 0: %v", ctx[1])
	}
	if ctx[2] < 0 || ctx[2] > 1 {
		t.Fatalf("позиция закрытия вчера вне [0..1]: %v", ctx[2])
	}
	if ctx[3] <= 0 {
		t.Fatalf("недельный дрейф: открытие 101 против закрытия 5 сессий назад 95 должен быть > 0: %v", ctx[3])
	}
	// Открытие НИЖЕ закрытия 5 сессий назад — недельный дрейф отрицательный.
	daysGapDown := append(append([]dayL(nil), days[:len(days)-1]...), mkDay(base, 94, 94))
	ctxDown := dayCtxFeat(daysGapDown, len(daysGapDown)-1)
	if ctxDown[3] >= 0 {
		t.Fatalf("недельный дрейф при открытии 94 против 95 должен быть < 0: %v", ctxDown[3])
	}
	// Мало истории (одна сессия в окне) — недельные компоненты нулевые.
	ctx1 := dayCtxFeat(days[:2], 1)
	if ctx1[3] != 0 || ctx1[4] != 0 {
		t.Fatalf("без недели компоненты 3/4 должны быть 0: %v", ctx1)
	}
	// Пустая история — нейтральный вектор.
	empty := dayCtxFeat(nil, 0)
	if empty[0] != 0 || empty[2] != 0.5 {
		t.Fatalf("нейтральный контекст неверен: %v", empty)
	}
}

// TestEncodeDecodeCtxColumns — колонки «вектора развития» переживают round-trip,
// старые строки без колонок декодируются в сентинел −1.
func TestEncodeDecodeCtxColumns(t *testing.T) {
	rec := mkBar(time.Date(2026, 10, 12, 12, 25, 0, 0, time.UTC), 691.4)
	rec.CtxRets = [6]float64{0.1, -0.2, 0.3, -0.4, 0.5, -0.6}
	rec.GapPct, rec.RetDayPct, rec.RetWeekPct, rec.PosDay = 0.4, 1.2, -2.3, 0.35
	dec, ok := decodeLine("SBER", encodeLine(rec))
	if !ok {
		t.Fatal("не удалось декодировать новую строку")
	}
	for i := 0; i < 6; i++ {
		if math.Abs(dec.CtxRets[i]-rec.CtxRets[i]) > 1e-6 {
			t.Fatalf("CtxRets[%d] разошёлся: %v vs %v", i, dec.CtxRets[i], rec.CtxRets[i])
		}
	}
	if dec.GapPct != 0.4 || dec.RetDayPct != 1.2 || dec.RetWeekPct != -2.3 || math.Abs(dec.PosDay-0.35) > 1e-6 {
		t.Fatalf("междневные колонки разошлись: %+v", dec)
	}
	// Строка прошлого поколения (13 колонок, с RangePos-блоком, без вектора развития).
	old := "2026-09-21T10:05:00Z\t250.5\t252\t249\t250.5\t1000\t1,2,3,4,5,6,7,8,9,10,11,12,13,14\t\t0\t0.5\t0.2\t1.5\t2"
	dec2, ok := decodeLine("SBER", old)
	if !ok {
		t.Fatal("не удалось декодировать строку прошлого поколения")
	}
	if dec2.RangePos != 0.5 || dec2.BarsFromMin != 2 {
		t.Fatalf("колонки прошлого поколения сломаны: %+v", dec2)
	}
	if dec2.CtxRets[0] != -1 || dec2.GapPct != -1 || dec2.PosDay != -1 {
		t.Fatalf("старая строка должна давать сентинел −1 в векторе развития: %+v", dec2)
	}
}

// TestPathVecCtxLength — вектор пути ИИ-прогноза несёт междневной контекст:
// длина pathNFeat (18+2), пустой ctx — нейтральные компоненты.
func TestPathVecCtxLength(t *testing.T) {
	nb := 288
	lp := make([]float64, nb)
	for i := 1; i < nb; i++ {
		lp[i] = lp[i-1] + 0.0002*float64(i%7-3)
	}
	v := pathFeatVec(lp, 100, nb, 5, []float64{0.1, -0.1, 0.7, 0.2, 0.1})
	if v == nil {
		t.Fatal("вектор не собрался")
	}
	if len(v) != pathNFeat {
		t.Fatalf("длина вектора = %d, ожидали %d", len(v), pathNFeat)
	}
	// Компоненты 13..17 — междневной контекст как передан.
	if v[13] != 0.1 || v[15] != 0.7 || v[16] != 0.2 {
		t.Fatalf("контекст в векторе разошёлся: %v", v[13:18])
	}
	// kNN-веса покрывают весь вектор состояния (13 + 5 контекста).
	if len(featWeights) != 18 {
		t.Fatalf("featWeights = %d, ожидали 18", len(featWeights))
	}
	// featVecAt без контекста — прежние 13 компонент (совместимость).
	if fv := featVecAt(lp, 100, nb); len(fv) != 13 {
		t.Fatalf("featVecAt = %d компонент, ожидали 13", len(fv))
	}
	if fv := featVecCtx(lp, 100, nb, nil); len(fv) != 18 || fv[14] != 0 {
		t.Fatalf("featVecCtx с пустым ctx должен давать 18 компонент с нейтралью, got %v", fv)
	}
}
