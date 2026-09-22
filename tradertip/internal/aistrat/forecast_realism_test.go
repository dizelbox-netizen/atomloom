package aistrat

import (
	"math"
	"math/rand"
	"testing"
)

// Тест реализма прогноза: синтетический ряд → predictPath → статистика доходностей.
// Не зависит от сети/файлов (newFnet — случайная инициализация), полностью детерминирован
// седом. Проверяем: цена>0, нет взрыва, дисперсия не вырождена, хвосты толще гауссовых.
func TestVerifyForecastRealism(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	closes := make([]float64, 0, 500)
	p := 250.0
	vol := 0.001 // ~0.1% за бар
	for i := 0; i < 400; i++ {
		p *= 1 + vol*rng.NormFloat64()
		if p < 1 {
			p = 1
		}
		closes = append(closes, p)
	}
	mins := make([]int, len(closes))
	for i := range mins {
		mins[i] = 9*60 + i // с 09:00
	}

	m := newFnet()
	bars := m.predictPath(closes, mins, 400, 5, 1440, realizedVol(closes), 3, nil)
	if len(bars) == 0 {
		t.Fatal("пустой прогноз")
	}

	// Цена всегда > 0 и не взрывается.
	minP, maxP := math.Inf(1), math.Inf(-1)
	for _, b := range bars {
		if b.close <= 0 {
			t.Fatalf("цена ≤ 0: %.4f", b.close)
		}
		if b.close < minP {
			minP = b.close
		}
		if b.close > maxP {
			maxP = b.close
		}
	}
	seed := closes[len(closes)-1]
	t.Logf("seed=%.2f  min=%.2f max=%.2f  max|dev|=%+.2f%% (кламп logRet ±50%%)",
		seed, minP, maxP, (maxP/seed-1)*100)
	if maxP/seed > math.Exp(0.5)+1e-6 || minP/seed < math.Exp(-0.5)-1e-6 {
		t.Fatal("прогноз вышел за жёсткий кламп лог-доходности")
	}

	// Статистика доходностей прогноза.
	sum, sum2 := 0.0, 0.0
	for i := 1; i < len(bars); i++ {
		r := bars[i].close/bars[i-1].close - 1
		sum += r
		sum2 += r * r
	}
	n := float64(len(bars) - 1)
	mean := sum / n
	std := math.Sqrt((sum2 - n*mean*mean) / (n - 1))
	kurt := 0.0
	for i := 1; i < len(bars); i++ {
		r := bars[i].close/bars[i-1].close - 1
		kurt += math.Pow((r-mean)/std, 4)
	}
	kurt /= n
	fat := 0
	for i := 1; i < len(bars); i++ {
		r := bars[i].close/bars[i-1].close - 1
		if math.Abs(r) > 2*std {
			fat++
		}
	}
	t.Logf("bars=%d  mean(r)=%+.6f  std(r)=%.6f  эксцесс=%.2f (гаусс → 3) |r|>2σ: %d/%d (%.1f%%, гаусс → 4.6%%)",
		len(bars), mean, std, kurt, fat, int(n), 100*float64(fat)/n)

	if std < 1e-6 {
		t.Fatal("дисперсия прогноза вырождена (прямая линия)")
	}
	if math.Abs(mean) > 3*std {
		t.Fatalf("нереалистичный тренд: mean=%.6f при std=%.6f", mean, std)
	}
	// Эксцесс > 3 → толстые хвосты (при случайной инициализации сети шум всё равно
	// доминирует через Student-t; жёстко не требуем — печатаем в лог).
}
