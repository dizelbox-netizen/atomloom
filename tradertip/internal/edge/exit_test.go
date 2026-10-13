package edge

// Файл exit_test.go — Фаза 8.3 аудита: reference-тесты движка симуляции правил
// выхода (SimulateExit). Сеть не используется. Проверяются: бар-внутренний
// порядок (касание стопа и цели в одном баре → ХУДШИЙ исход — стоп), гэп мимо
// стопа/цели (исполнение по open), трейлинг подтягивает стоп после 1R, шорт
// зеркален, нехватка данных → ok=false.

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/moex"
)

// mkExitCandles — свечи с заданными (всеми) полями OHLC; день — по индексу барСи.
func mkExitBar(d int, b int, o, h, l, c float64) moex.Candle {
	msk := time.FixedZone("MSK", 3*60*60)
	return moex.Candle{
		Begin: time.Date(2023, 1, 2+d, 10+b, 0, 0, 0, msk),
		Open:  o, High: h, Low: l, Close: c, Volume: 1000,
	}
}

// mkExitSeries — серия с 28 стабильными барами прогрева (по 4 бара в день,
// 7 дней): 10:00..13:00, диапазон High−Low = 1 (ATR ≈ 1), затем бар входа в
// день 7 и сценарий (бары дня 8).
func mkExitSeries(scenario []moex.Candle) []moex.Candle {
	cs := make([]moex.Candle, 0, 30+len(scenario))
	msk := time.FixedZone("MSK", 3*60*60)
	for i := 0; i < 7; i++ { // 28 баров: 7 дней × 4
		for b := 0; b < 4; b++ {
			cs = append(cs, moex.Candle{
				Begin: time.Date(2023, 1, 2+i, 10+b, 0, 0, 0, msk),
				Open:  100, High: 100.5, Low: 99.5, Close: 100.5, Volume: 1000,
			})
		}
	}
	// Бар входа (индекс 28): день 7, бар 10:00, close=100.
	cs = append(cs, mkExitBar(7, 0, 100, 101, 99, 100))
	return append(cs, scenario...)
}

func TestExitWorstOfStopAndTakeSameBar(t *testing.T) {
	// Касание и стопа (5% = 95), и цели (2R = 110) в одном баре → выход по стопу.
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 100, 110, 95, 105), // оба касания в этом баре
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "w", StopPct: 0.05, TakeR: 2, HoldDays: 1}
	e, ok := SimulateExit(s, dx, 28, +1, cfg)
	if !ok {
		t.Fatal("сделка должна состояться")
	}
	if e.Reason != ExitReasonStop {
		t.Fatalf("худший исход при касании обоих — стоп, got reason %d (цель=%d)", e.Reason, ExitReasonTake)
	}
	// exit по стоповой цене 95 (open 100 > 95 → не гэп).
	if math.Abs(e.Price-95) > 1e-9 {
		t.Fatalf("выход по стопу: got %.3f, ожидали 95", e.Price)
	}
	if math.Abs(e.Ret-(-5)) > 1e-9 {
		t.Fatalf("ret: got %.3f, ожидали −5%%", e.Ret)
	}
}

func TestExitTakeOnly(t *testing.T) {
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 100, 110, 99, 108), // цель 110, стопа (95) не касание
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "w", StopPct: 0.05, TakeR: 2, HoldDays: 1}
	e, ok := SimulateExit(s, dx, 28, +1, cfg)
	if !ok || e.Reason != ExitReasonTake {
		t.Fatalf("ожидали выход по цели, got ok=%v reason=%d", ok, e.Reason)
	}
	if math.Abs(e.Price-110) > 1e-9 {
		t.Fatalf("цена цели: got %.3f, ожидали 110", e.Price)
	}
}

func TestExitGapThroughStopExitsAtOpen(t *testing.T) {
	// Гэп вниз через стоп (95): open=94 < 95 → исполнение по open=94.
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 94, 96, 92, 93),
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "w", StopPct: 0.05, TakeR: 0, HoldDays: 1}
	e, ok := SimulateExit(s, dx, 28, +1, cfg)
	if !ok || e.Reason != ExitReasonStop {
		t.Fatalf("ожидали стоп, got ok=%v reason=%d", ok, e.Reason)
	}
	if math.Abs(e.Price-94) > 1e-9 {
		t.Fatalf("гэп через стоп → open: got %.3f, ожидали 94", e.Price)
	}
}

func TestExitTrailingPullsStopAfter1R(t *testing.T) {
	// Стоп 1×ATR (ATR прогрева ≈1; вход-бар даёт чуть выше — tolerance) → стоп
	// ≈ 99, 1R ≈ 1%; трейл 0.5×ATR после 1R (≈101.05).
	// Бар1: close 102 — трейл активирован, стоп ≈ 102−0.525 ≈ 101.47; low 101.6
	// не пробивает (иначе трейл резал бы на первом баре — консервативно по
	// закрытиям, это осознанное поведение двига).
	// Бар2: close 103 — peak 103, стоп ≈ 102.47; low 101.2 ≤ 102.47 → стоп.
	// Цена выхода: open 103 > стоп → по стоповой (не гэп).
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 102, 103, 101.6, 102),
		mkExitBar(8, 1, 103, 103.5, 101.2, 103),
		mkExitBar(8, 2, 101, 102, 100, 101),
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "t", StopATR: 1, TakeR: 0, TrailATR: 0.5, TrailAfterR: 1, HoldDays: 1}
	e, ok := SimulateExit(s, dx, 28, +1, cfg)
	if !ok {
		t.Fatal("сделка должна состояться")
	}
	if e.Reason != ExitReasonTrail {
		t.Fatalf("ожидали выход по трейлинг-стопу (подтянут стоп — это ТРЕЙЛ, не исходный стоп), got reason=%d", e.Reason)
	}
	if e.Price < 102.4 || e.Price > 102.6 {
		t.Fatalf("трейлинг-стоп: got %.3f, ожидали ≈ 102.5 (peak 103 − 0.5×ATR)", e.Price)
	}
	if e.Ret < 2.3 {
		t.Fatalf("трейл должен фиксировать прибыль в плюсе: ret=%.3f", e.Ret)
	}
}

func TestExitShortMirror(t *testing.T) {
	// Шорт: стоп 5% сверху (105), цель 2R вниз (90).
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 100, 105, 90, 95), // оба касания → худший исход — стоп (105)
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "s", StopPct: 0.05, TakeR: 2, HoldDays: 1}
	e, ok := SimulateExit(s, dx, 28, -1, cfg)
	if !ok || e.Reason != ExitReasonStop {
		t.Fatalf("шорт: ожидали стоп (худший), got ok=%v reason=%d", ok, e.Reason)
	}
	// exit 105 (open 100 < 105 → по стопу), ret = (1 − 105/100)*100 = −5%.
	if math.Abs(e.Ret-(-5)) > 1e-9 {
		t.Fatalf("шорт ret: got %.3f, ожидали −5%%", e.Ret)
	}
}

func TestExitHorizonRanOut(t *testing.T) {
	// Дожили до конца горизонта без триггеров → выход по закрытию последнего бара.
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 100, 101, 99, 100.9),
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "h", StopPct: 0.05, TakeR: 0, HoldDays: 1}
	e, ok := SimulateExit(s, dx, 28, +1, cfg)
	if !ok || e.Reason != ExitReasonHorizon {
		t.Fatalf("ожидали удержание до горизонта, got ok=%v reason=%d", ok, e.Reason)
	}
	if math.Abs(e.Price-100.9) > 1e-9 {
		t.Fatalf("цена горизонта: got %.3f, ожидали 100.9", e.Price)
	}
	if dx.dayByBar[e.Bar] != dx.dayByBar[28]+1 {
		t.Fatalf("выход не в день+1: bar=%d", e.Bar)
	}
}

func TestExitNoDataNaNFalse(t *testing.T) {
	s := mkExitSeries(nil)
	dx := indexDays(s)
	cfg := ExitCfg{Name: "e", StopPct: 0.05, HoldDays: 1}
	// Последний бар ряда — горизонт за историей.
	if _, ok := SimulateExit(s, dx, len(s)-1, +1, cfg); ok {
		t.Fatal("горизонт за историей обязан вернуть ok=false")
	}
}

func TestExitSeriesCountsTrail(t *testing.T) {
	// Серия из TestExitTrailingPullsStopAfter1R (единственный выход — трейл):
	// SimulateSeries должен отнести его в ByTrail, а не ByStop (ТЗ 8.3 п.5).
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 102, 103, 101.6, 102),
		mkExitBar(8, 1, 103, 103.5, 101.2, 103),
		mkExitBar(8, 2, 101, 102, 100, 101),
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "t", StopATR: 1, TakeR: 0, TrailATR: 0.5, TrailAfterR: 1, HoldDays: 1}
	pt := TFLongPoint{Ticker: "T", Day: "2023-01-09", Dir: 1, Bar: 28, Strat: "пробой-ретест"}
	st := SimulateSeries(map[string][]moex.Candle{"T": s}, map[string]dayIndexer{"T": dx}, []TFLongPoint{pt}, cfg, 0, 0)
	if st.N != 1 {
		t.Fatalf("ожидали 1 сделку, got n=%d", st.N)
	}
	if st.ByTrail != 1 || st.ByStop != 0 {
		t.Fatalf("трейл-выход должен попасть в ByTrail: ByTrail=%d ByStop=%d", st.ByTrail, st.ByStop)
	}
}

func TestYearNetSlices(t *testing.T) {
	// Разрез календарного года: сделки 2024/2025/2026 разделяются по Day.
	st := &ExitStats{Rets: []float64{1, 2, -3, 4}, Days: nil}
	pts := []TFLongPoint{
		{Day: "2024-01-05", Dir: 1}, {Day: "2024-06-07", Dir: -1},
		{Day: "2025-03-03", Dir: 1}, {Day: "2026-01-01", Dir: -1},
	}
	y25 := yearNet(pts, st, "2025")
	if y25 == nil {
		t.Fatal("2025 срез не должен быть пустым")
	}
	if y25.N != 1 || y25.Mean != -3 {
		t.Fatalf("2025: ожидали N=1 Mean=-3, got N=%d Mean=%+.3f", y25.N, y25.Mean)
	}
	if y := yearNet(pts, st, "2021"); y == nil || y.N != 0 {
		t.Fatalf("года без сделок — это пустой срез (n=0), а не nil")
	}
}

func TestExitStopConfigsCount(t *testing.T) {
	cs := stopConfigs("П", 1)
	if len(cs) != 1+7 {
		t.Fatalf("этап A: ожидали 8 конфигураций (база+7 стопов), got %d", len(cs))
	}
	if len(takeConfigs(cs[1])) != 4 || len(trailConfigs(cs[1])) != 3 {
		t.Fatalf("этапы B/C: ожидали 4 цели и 3 трейла")
	}
}

func TestExitOpenNextEntersAtNextOpen(t *testing.T) {
	// Фаза 8.4, шаг 3: реальный тайминг входа. Сигнал по закрытию бара 28
	// (close=100); допущение 8.3 входит по close 100, а реальная позиция — по
	// открытию следующего бара (open=106, гэп вверх), стоп/цель от этой цены.
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 106, 108, 100, 104),
	})
	dx := indexDays(s)
	cfg := ExitCfg{Name: "w", StopPct: 0.08, TakeR: 2, HoldDays: 1}

	e8, ok8 := SimulateExit(s, dx, 28, +1, cfg)         // 8.3: вход по close
	en, okn := SimulateExitOpenNext(s, dx, 28, +1, cfg) // 8.4: вход по open D+1
	if !ok8 || !okn {
		t.Fatalf("обе сделки должны состояться: ok8=%v okn=%v", ok8, okn)
	}
	// Бар D+1: low 100 ≥ стоп 8.3 (92) и ≥ стоп 8.4 (106×0.92=97.52); high 108 <
	// цели 116 (8.3) и 118.36 (8.4) → обе доживают до горизонта (close 104).
	if e8.Reason != ExitReasonHorizon || en.Reason != ExitReasonHorizon {
		t.Fatalf("обе должны дожить до горизонта: 8.3=%d 8.4=%d", e8.Reason, en.Reason)
	}
	if math.Abs(e8.Ret-4) > 1e-6 {
		t.Fatalf("8.3 ret: got %.3f, ожидали +4%% (вход 100, горизонт 104)", e8.Ret)
	}
	want := (104.0/106.0 - 1) * 100
	if math.Abs(en.Ret-want) > 1e-9 {
		t.Fatalf("8.4 ret: got %.3f, ожидали %.3f (вход по open 106)", en.Ret, want)
	}
	// Гэп вверх D→D+1 дороже для реального тайминга, чем допущение 8.3.
	if en.Ret > e8.Ret {
		t.Fatalf("гэп вверх не должен улучшать сделку: 8.4=%+.3f%% > 8.3=%+.3f%%", en.Ret, e8.Ret)
	}
}

func TestExitOpenNextSameNAs83(t *testing.T) {
	// Шаг 3: оба тайминга обязаны засчитать ОДНО и то же число сделок на
	// целых данных (отбор точек и горизонт совпадают; differs только цена входа).
	// Проверяем на срезах «как в прогоне»: серия = 30 баров прогрева + 40 баров,
	// из последних 10 точек строятся форвард-гипотезы и обе серии должны им
	// соответствовать по n.
	rng := make([]moex.Candle, 0, 70)
	msk := time.FixedZone("MSK", 3*60*60)
	for i := 0; i < 14; i++ { // 14 дней × 5 баров
		for b := 0; b < 5; b++ {
			o := 100 + float64(b%3)
			rng = append(rng, moex.Candle{
				Begin: time.Date(2024, 2, 1+i, 10+b, 0, 0, 0, msk),
				Open:  o, High: o + 2, Low: o - 2, Close: o + 1, Volume: 1000,
			})
		}
	}
	dx := indexDays(rng)
	cfg := ExitCfg{Name: "w", StopPct: 0.08, TakeR: 2, HoldDays: 5}
	n83, nReal := 0, 0
	for i := 30; i < len(rng)-5; i++ {
		if _, ok := SimulateExit(rng, dx, i, +1, cfg); ok {
			n83++
		}
		if _, ok := SimulateExitOpenNext(rng, dx, i, +1, cfg); ok {
			nReal++
		}
	}
	if n83 != nReal {
		t.Fatalf("число сделок должно совпадать: 8.3=%d, реальный=%d", n83, nReal)
	}
	if n83 == 0 {
		t.Fatal("на данных нет ни одной сделки — тест бессмыслен")
	}
}

func TestExitDirTradesHoldAndShort(t *testing.T) {
	// Фаза 8.5, шаг 3: SimulateSeriesDirTradesFor возвращает шорт-сделки поштучно
	// с длительностью удержания в ТОРГОВЫХ днях. Серия: бар входа (idx 28, close 100,
	// день 7), затем пологий рост в дни 8–9 (шорт в минусе, ни стоп 8%, ни цель 2R).
	s := mkExitSeries([]moex.Candle{
		mkExitBar(8, 0, 94, 96, 90, 95),
		mkExitBar(8, 1, 95, 97, 91, 96),
		mkExitBar(9, 0, 96, 98, 92, 96),
	})
	cfg := ExitCfg{Name: "w", StopPct: 0.08, TakeR: 2, HoldDays: 2}
	pts := []TFLongPoint{{Ticker: "T", Day: "2023-01-09", Dir: -1, Bar: 28, Strat: "отскок-тренд"}}
	cm := map[string][]moex.Candle{"T": s}
	// openNext=true — реальный тайминг (вход по open D+1); тут шорт входит по 94.
	trs := SimulateSeriesDirTradesFor(cm, pts, cfg, 0, 0, -1, true)
	if len(trs) != 1 {
		t.Fatalf("ожидали 1 шорт-сделку, got %d", len(trs))
	}
	tr := trs[0]
	if tr.Dir != -1 || tr.Ticker != "T" {
		t.Fatalf("атрибуция шорта: %+v", tr)
	}
	// Горизонт 2 дня: вход день 8 (бар 29 по open 94), выход — последний бар дня 9
	// (бар 31): удержание day(31)−day(28) = 9−7 = 2 торговых дня.
	if tr.Hold != 2 {
		t.Fatalf("держание шорта: got %d, ожидали 2 торговых дня", tr.Hold)
	}
	// Выход по закрытию последнего бара горизонта: цена 96; вход open 94 → шорт в минусе.
	if tr.Reason != ExitReasonHorizon {
		t.Fatalf("шорт должен дожить до горизонта, got reason=%d", tr.Reason)
	}
	want := (1 - 96.0/94.0) * 100
	if math.Abs(tr.Ret-want) > 1e-9 {
		t.Fatalf("брутто-доходность шорта: got %.4f, ожидали %.4f (вход 94, горизонт 96)", tr.Ret, want)
	}
	// Лонг-направление этим же вызовом — отдельная выборка.
	if longs := SimulateSeriesDirTradesFor(cm, pts, cfg, 0, 0, 1, true); len(longs) != 0 {
		t.Fatalf("точка шорта не должна попасть в лонги, got %d", len(longs))
	}
}
