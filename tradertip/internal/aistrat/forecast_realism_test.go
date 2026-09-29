package aistrat

import (
	"math"
	"testing"
)

// TestForecastLevelAnchoredNet — уровень прогнозной кривой нейросети должен держаться
// вблизи последней реальной цены (несмещённый прогноз будущей цены — текущая), а не
// «уплывать» в произвольный уровень за счёт накопленного шумa (fnetMeanRev). При этом
// кривая должна оставаться живой (не вырождаться в прямую — холмы от GARCH-шума).
func TestForecastLevelAnchoredNet(t *testing.T) {
	closes := risingDay(100)
	mins := make([]int, len(closes))
	for i := range mins {
		mins[i] = 600 + i*5 // 10:00..14:55
	}
	seed := closes[len(closes)-1]
	m := newFnet()
	vol := realizedVol(closes)
	fc := m.predictPath(closes, mins, 900, 5, 1440, vol, len("SBER"), nil)
	if len(fc) == 0 {
		t.Fatal("прогноз не построился")
	}
	maxDev, minP, maxP := 0.0, math.Inf(1), math.Inf(-1)
	for _, b := range fc {
		d := math.Abs(math.Log(b.close / seed))
		if d > maxDev {
			maxDev = d
		}
		if b.close < minP {
			minP = b.close
		}
		if b.close > maxP {
			maxP = b.close
		}
	}
	t.Logf("seed=%.2f maxDevLog=%.4f (%.2f%%) range %.2f..%.2f bars=%d",
		seed, maxDev, math.Exp(maxDev)*100-100, minP, maxP, len(fc))
	// Уровень не должен уплывать за ~20% (жёсткий потолок; типично гораздо меньше),
	// иначе «уровень не совпадает с реальным графиком».
	if maxDev > 0.18 {
		t.Fatalf("прогнозный уровень уплыл на %.1f%% от последней цены — mean-reversion слаб", math.Exp(maxDev)*100-100)
	}
	// Кривая не вырождается в плоскую линию (есть холмы/движение).
	if maxP-minP < seed*0.001 {
		t.Fatalf("прогноз почти плоский (range %.4f) — холмы потеряны", maxP-minP)
	}
}
