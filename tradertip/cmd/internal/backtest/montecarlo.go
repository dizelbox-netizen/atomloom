package backtest

import (
	"math/rand"
	"sort"
)

// MCReport — результат Monte Carlo симуляций.
type MCReport struct {
	Runs    int     // число симуляций
	RuinPct float64 // % симуляций, где депозит «слелся» (<= RuinFrac начального)
	MCDD5   float64 // 5-й перцентиль макс. просадки (лучший случай)
	MCDD95  float64 // 95-й перцентиль макс. просадки (почти худший случай)
	MedRet  float64 // медианная итоговая доходность, %
}

// MonteCarlo пересемплирует доходности сделок (bootstrap с возвратом) и строит
// N независимых путей одного размера. Считает, во скольких из них капитал упал
// ниже RuinFrac*Initial (стратегия «солила» депозит), и распределение просадок.
// seed фиксирован для воспроизводимости тестов.
func MonteCarlo(trades []Trade, initial float64, n int, ruinFrac float64, seed int64) MCReport {
	rep := MCReport{Runs: n}
	if n <= 0 || len(trades) == 0 {
		return rep
	}
	rng := rand.New(rand.NewSource(seed))
	type mcTrade struct {
		ret    float64
		weight float64
	}
	tradesMC := make([]mcTrade, len(trades))
	for i, tr := range trades {
		weight := tr.Margin / initial
		if weight <= 0 {
			weight = 1 // совместимость со старыми сделками без размера позиции
		}
		tradesMC[i] = mcTrade{ret: tr.ReturnPct / 100, weight: weight}
	}
	dd := make([]float64, 0, n)
	finalMult := make([]float64, 0, n)
	ruined := 0
	for s := 0; s < n; s++ {
		eq := 1.0
		peak := 1.0
		maxD := 0.0
		for range tradesMC {
			tr := tradesMC[rng.Intn(len(tradesMC))]
			eq *= 1 + tr.ret*tr.weight
			if eq <= 0 {
				// Отрицательный капитал в реальном счете невозможен: это слив.
				eq = 0
				if maxD < 1 {
					maxD = 1
				}
				break
			}
			if eq > peak {
				peak = eq
			}
			if d := (peak - eq) / peak; d > maxD {
				maxD = d
			}
		}
		finalMult = append(finalMult, eq)
		dd = append(dd, maxD)
		if eq <= ruinFrac {
			ruined++
		}
	}
	sort.Float64s(dd)
	sort.Float64s(finalMult)
	rep.RuinPct = float64(ruined) / float64(n) * 100
	rep.MCDD5 = percentile(dd, 0.05)
	rep.MCDD95 = percentile(dd, 0.95)
	rep.MedRet = (percentile(finalMult, 0.5) - 1) * 100
	return rep
}

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(q * float64(len(sorted)-1))
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	if idx < 0 {
		idx = 0
	}
	return sorted[idx]
}
