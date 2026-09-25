package aistrat

// reversal_test.go — юнит-тесты реверс-фильтра (DetectReversal): синтетические серии
// баров, без внешних зависимостей и сети.

import (
	"testing"
)

func reversalTestCfg() ReversalCfg {
	return ReversalCfg{
		Enabled:       true,
		LookbackBars:  18,
		DeclinePct:    0.004,
		BouncePct:     0.001,
		ChasePct:      0.012,
		LowWindowBars: 8,
		MinReturnPct:  0.004,
		StopBufferPct: 0.002,
		MinMinima:     3,
	}
}

// Бычий разворот ПОСЛЕ ТРЁХ нисходящих минимумов падающего ножа: три последовательно
// всё более глубокие впадины (99.6 → 99.2 → 98.9) с промежуточными отскоками, затем
// отскок от третьего (самого глубокого) дна — точка входа, как и требует правило
// «дождаться трёх минимумов, входить не на первом падении».
func TestBullReversal(t *testing.T) {
	// Три впадины: LOW идёт волнами вниз (99.70→99.60, 99.50→99.20, 99.10→98.90),
	// между ними короткие отскоки, в конце — отскок от третьего дна.
	lows := []float64{100.00, 99.85, 99.70, 99.80, 99.95, 99.60, 99.72, 99.88,
		99.50, 99.62, 99.78, 99.20, 99.32, 99.48, 99.10, 99.22, 99.38, 98.90,
		98.98, 99.12}
	closes := []float64{100.00, 99.90, 99.75, 99.78, 99.82, 99.68, 99.70, 99.74,
		99.58, 99.62, 99.66, 99.28, 99.34, 99.40, 99.16, 99.24, 99.30, 98.95,
		99.02, 99.12}
	highs := []float64{100.20, 100.00, 99.82, 99.95, 99.92, 99.75, 99.88, 99.85,
		99.70, 99.80, 99.84, 99.36, 99.48, 99.52, 99.30, 99.40, 99.42, 99.04,
		99.10, 99.20}

	rev := DetectReversal(nil, closes, highs, lows, reversalTestCfg())
	if rev == nil {
		t.Fatal("ожидали BUY-разворот на отскоке от третьего дна, получили nil")
	}
	if rev.Side != "BUY" {
		t.Fatalf("сторона: BUY, получено %s", rev.Side)
	}
	if rev.Entry != 99.12 || rev.Target != 100.00 {
		t.Fatalf("entry=%.2f target=%.2f (ожидали 99.12/100.00)", rev.Entry, rev.Target)
	}
	if rev.Stop >= 98.90 {
		t.Fatalf("стоп %.2f должен быть ниже дна 98.90", rev.Stop)
	}
}

// НЕ покупаем на ПЕРВОМ падении: один нисходящий минимум (чистый свал к одному дну
// с отскоком) — это одна впадина < MinMinima=3 → реверса быть не должно. Именно так
// ловились убыточные входы «по первому падению».
func TestBullReversalRejectsSingleMinimum(t *testing.T) {
	var closes, highs, lows []float64
	// Падение со 100 до ~99.0 одним слэшем (одна впадина), затем отскок.
	for i := 0; i < 18; i++ {
		c := 100.0 - 0.055*float64(i)
		closes = append(closes, c)
		highs = append(highs, c+0.10)
		lows = append(lows, c-0.10)
	}
	closes = append(closes, 99.20, 99.35)
	lows = append(lows, 98.90, 98.95)
	highs = append(highs, 99.22, 99.38)
	if rev := DetectReversal(nil, closes, highs, lows, reversalTestCfg()); rev != nil {
		t.Fatalf("одна впадина (<3 минимумов) — BUY не ожидался: %+v", rev)
	}
}

// Медвежий разворот ПОСЛЕ ТРЁХ восходящих пиков (зеркало TestBullReversal).
func TestBearReversalAfterThreePeaks(t *testing.T) {
	highs := []float64{100.00, 100.15, 100.30, 100.18, 100.05, 100.40, 100.28, 100.12,
		100.50, 100.38, 100.22, 100.80, 100.68, 100.52, 101.10, 100.98, 100.82, 101.40,
		101.30, 101.18}
	closes := []float64{100.00, 100.10, 100.24, 100.20, 100.12, 100.34, 100.30, 100.18,
		100.44, 100.40, 100.28, 100.72, 100.68, 100.56, 101.02, 100.98, 100.86, 101.32,
		101.28, 101.16}
	lows := []float64{99.90, 100.00, 100.10, 100.05, 99.98, 100.20, 100.14, 100.02,
		100.30, 100.24, 100.12, 100.60, 100.52, 100.40, 100.90, 100.84, 100.70, 101.20,
		101.12, 101.00}

	rev := DetectReversal(nil, closes, highs, lows, reversalTestCfg())
	if rev == nil {
		t.Fatal("ожидали SELL-разворот после трёх пиков, получили nil")
	}
	if rev.Side != "SELL" {
		t.Fatalf("сторона: SELL, получено %s", rev.Side)
	}
	if rev.Entry != 101.16 || rev.Target != 99.98 {
		t.Fatalf("entry=%.2f target=%.2f (ожидали 101.16/99.98)", rev.Entry, rev.Target)
	}
	if rev.Stop <= 101.40 {
		t.Fatalf("стоп %.2f должен быть выше пика 101.40", rev.Stop)
	}
}

// Нет движения (флэт) — реверса быть не должно.
func TestNoReversalFlat(t *testing.T) {
	var closes, highs, lows []float64
	for i := 0; i < 24; i++ {
		v := 100.0 + 0.005*float64(i%3)
		closes = append(closes, v)
		highs = append(highs, v+0.02)
		lows = append(lows, v-0.02)
	}
	if rev := DetectReversal(nil, closes, highs, lows, reversalTestCfg()); rev != nil {
		t.Fatalf("на флэте реверс не ожидался: %+v", rev)
	}
}

// Дно слишком давно (недавнего падения/восстановления нет) — сигнала нет.
func TestLowTooOld(t *testing.T) {
	var closes, highs, lows []float64
	// падение в начале окна
	for i := 0; i < 7; i++ {
		c := 100.0 - 0.2*float64(i)
		closes = append(closes, c)
		highs = append(highs, c+0.2)
		lows = append(lows, c-0.2)
	}
	// далее флэт 7..23: дно (≈98.6) слишком далеко от последнего бара
	for i := 7; i < 24; i++ {
		c := 98.6
		closes = append(closes, c)
		highs = append(highs, c+0.2)
		lows = append(lows, c-0.2)
	}
	if rev := DetectReversal(nil, closes, highs, lows, reversalTestCfg()); rev != nil {
		t.Fatalf("дно старое — сигнала быть не должно: %+v", rev)
	}
}

// Отскок уже «убежал» от дна дальше ChasePct (вход был бы гонкой) — сигнала нет.
func TestChaseTooFar(t *testing.T) {
	var closes, highs, lows []float64
	// падение со ~100 до ~96.6
	for i := 0; i < 18; i++ {
		c := 100.0 - 0.2*float64(i)
		closes = append(closes, c)
		highs = append(highs, c+0.1)
		lows = append(lows, c-0.1)
	}
	// отскок: последние два бара резко вверх, последний на +1.55% от дна 96.5
	closes = append(closes, 97.0, 98.0)
	lows = append(lows, 96.4, 96.4)
	highs = append(highs, 97.1, 98.1)
	if rev := DetectReversal(nil, closes, highs, lows, reversalTestCfg()); rev != nil {
		t.Fatalf("отскок убежал за ChasePct — сигнала быть не должно: %+v", rev)
	}
}

// mergePlans: реверс перекрывает прогноз при конфликте и при HOLD-прогнозе.
func TestMergePlans(t *testing.T) {
	mk := func(sig string, ret float64) *ForecastTradePlan {
		return &ForecastTradePlan{Signal: sig, ReturnPct: ret}
	}
	// Прогноз = HOLD → берём реверс BUY.
	if p := mergePlans(mk("HOLD", 0), mk("BUY", 0.5)); p.Signal != "BUY" {
		t.Fatalf("HOLD+BUY → ожидали BUY, получили %s", p.Signal)
	}
	// Прогноз = SELL (экстраполяция), реверс = BUY (live-разворот) → реверс.
	if p := mergePlans(mk("SELL", 0.55), mk("BUY", 0.42)); p.Signal != "BUY" {
		t.Fatalf("SELL+BUY → ожидали реверс BUY, получили %s", p.Signal)
	}
	// Прогноз = BUY с большей доходностью → прогноз.
	if p := mergePlans(mk("BUY", 0.9), mk("BUY", 0.5)); p.ReturnPct != 0.9 || p.Signal != "BUY" {
		t.Fatalf("BUY+BUY → ожидали прогноз 0.9, получили %.2f/%s", p.ReturnPct, p.Signal)
	}
	// Нет реверса → прогноз как есть.
	if p := mergePlans(mk("SELL", 0.5), nil); p.Signal != "SELL" {
		t.Fatalf("SELL+nil → ожидали SELL, получили %s", p.Signal)
	}
}

// Фильтр выключен — молчит.
func TestDisabled(t *testing.T) {
	cfg := reversalTestCfg()
	cfg.Enabled = false
	closes := []float64{100, 99, 98, 97, 96, 95.5, 96, 96.5}
	highs := append([]float64{}, closes...)
	lows := append([]float64{}, closes...)
	if rev := DetectReversal(nil, closes, highs, lows, cfg); rev != nil {
		t.Fatalf("выключенный фильтр не должен срабатывать: %+v", rev)
	}
}

// TestDescendingMinima — счётчик «падений ножа»: три впадины → 3, чистое падение к
// одному дну → 1, флэт → 0.
func TestDescendingMinima(t *testing.T) {
	// Три последовательно более глубокие впадины (99.7 → 99.4 → 99.0) с отскоками.
	three := []float64{100, 99.85, 99.7, 99.8, 99.9, 99.4, 99.6, 99.7, 99.0, 99.2}
	if got := descendingMinima(three); got != 3 {
		t.Fatalf("descendingMinima(три впадины) = %d, ожидали 3", got)
	}
	// Один свал к одному дну 99.0 (без промежуточных отскоков) → 1.
	one := []float64{100, 99.8, 99.6, 99.4, 99.2, 99.0, 99.1}
	if got := descendingMinima(one); got != 1 {
		t.Fatalf("descendingMinima(одна впадина) = %d, ожидали 1", got)
	}
	// Флэт → 0.
	flat := []float64{100, 100, 100, 100, 100}
	if got := descendingMinima(flat); got != 0 {
		t.Fatalf("descendingMinima(флэт) = %d, ожидали 0", got)
	}
	// Единичный/пустой ряд → 0.
	if got := descendingMinima(nil); got != 0 {
		t.Fatalf("descendingMinima(nil) = %d, ожидали 0", got)
	}
}
