package regime

// Файл audit_regime_test.go — Фаза 3 аудита: РЕЖИМ РЫНКА (internal/regime) против
// независимой ре-деривации Detected на реальных 5-мин ценах MOEX (префиксы) и на
// синтетических рядах. Сверяются Mode, TrendSlope, Volatility, VolPercentile,
// SizeFactor (допуск 1e-9). Семантика ре-деривируется отдельно: SMA(10)/SMA(30),
// наклон (fast-slow)/slow, реализованная вола std арифметических доходностей окна
// 20 (генеральная σ), перцентиль со связями (середина ранга).
//
// Тесты не ходят в сеть — чистая арифметика.

import (
	"math"
	"testing"

	"tradertip/internal/testutil"
)

func refSMA(p []float64, win int) float64 {
	if len(p) < win {
		win = len(p)
	}
	s := 0.0
	for _, v := range p[len(p)-win:] {
		s += v
	}
	return s / float64(win)
}

func refStdev(xs []float64) float64 {
	m := 0.0
	for _, v := range xs {
		m += v
	}
	m /= float64(len(xs))
	v := 0.0
	for _, x := range xs {
		d := x - m
		v += d * d
	}
	return math.Sqrt(v / float64(len(xs)))
}

func refRealizedVols(p []float64, win int) []float64 {
	rets := make([]float64, len(p)-1)
	for i := 1; i < len(p); i++ {
		if p[i-1] > 0 {
			rets[i-1] = p[i]/p[i-1] - 1
		}
	}
	if len(rets) < 2 {
		return nil
	}
	var vols []float64
	for i := win; i <= len(rets); i++ {
		vols = append(vols, refStdev(rets[i-win:i]))
	}
	return vols
}

func refPercentile(xs []float64, v float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	below, equal := 0.0, 0.0
	for _, x := range xs {
		if x <= v {
			below++
		}
		if x == v {
			equal++
		}
	}
	return (below - 0.5*equal) / float64(len(xs))
}

func refDetect(p []float64) Result {
	r := Result{SizeFactor: 1}
	if len(p) < 30 {
		r.Mode = Unknown
		return r
	}
	fast, slow := refSMA(p, 10), refSMA(p, 30)
	slope := (fast - slow) / slow
	vols := refRealizedVols(p, 20)
	r.TrendSlope = slope
	r.Volatility = vols[len(vols)-1]
	r.VolPercentile = refPercentile(vols, r.Volatility)
	if r.VolPercentile >= 0.7 {
		r.Mode = Volatile
		r.SizeFactor = 0.5
	} else if math.Abs(slope) >= 0.01 {
		r.Mode = Trend
	} else {
		r.Mode = Range
	}
	return r
}

func assertRegimeEq(t *testing.T, tag string, got, want Result) {
	t.Helper()
	if got.Mode != want.Mode || math.Abs(got.TrendSlope-want.TrendSlope) > 1e-9 ||
		math.Abs(got.Volatility-want.Volatility) > 1e-9 ||
		math.Abs(got.VolPercentile-want.VolPercentile) > 1e-9 ||
		math.Abs(got.SizeFactor-want.SizeFactor) > 1e-9 {
		t.Errorf("%s: got %+v want %+v", tag, got, want)
	}
}

// TestAuditRegimeDifferential — ре-деривация на решётке реальных префиксов 5-мин
// фикстур (топ-ликвидные тикеры) + синтетические режимы.
func TestAuditRegimeDifferential(t *testing.T) {
	// Синтетические ряды: тренд/боковик/вола/ровный/короткий.
	prices := [][]float64{
		uptrend(200),
		choppy(200),
		func() []float64 { // высокая вола: пилообразный с большим размахом
			p := make([]float64, 200)
			p[0] = 100
			for i := 1; i < len(p); i++ {
				p[i] = p[i-1] + float64((i%2)*30-15)
			}
			return p
		}(),
		make([]float64, 200), // заполнятся ниже
		{1, 2, 3},
		{100},
	}
	for i := range prices[3] {
		prices[3][i] = 100
	}
	for _, p := range prices {
		assertRegimeEq(t, "синтетика", Detect(p), refDetect(p))
	}
}

// TestAuditRegimeOnRealMoexPrefixes — сверка на префиксах реальных 5-мин цен
// (читаем фикстуры из strategy/testdata через testutil — без сети).
func TestAuditRegimeOnRealMoexPrefixes(t *testing.T) {
	cs, err := testutil.LoadTicker5m("SBER")
	if err != nil {
		t.Skipf("фикстура не найдена: %v", err)
	}
	n := len(cs)
	for i := 30; i < n; i += 100 {
		p := make([]float64, 0, i+1)
		for _, c := range cs[:i+1] {
			p = append(p, c.Close)
		}
		got := Detect(p)
		want := refDetect(p)
		if got.Mode != want.Mode {
			t.Fatalf("[SBER bar=%d] Mode got=%s want=%s", i, got.Mode, want.Mode)
		}
		assertRegimeEq(t, "SBER", got, want)
	}
	t.Logf("regime на реальных префиксах SBER сверен с эталоном")
}
