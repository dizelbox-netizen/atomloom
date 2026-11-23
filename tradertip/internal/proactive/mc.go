// mc.go — Монте-Карло при входе (ТЗ B5): исторический bootstrap приращений
// бумаги, оценка P(стоп сработает раньше тейка), распределения исходов и
// ожидаемой просадки внутри сделки. Контур использует результат для (а) отказа
// от ветки с плохими шансами и (б) риск-ориентированного размера позиции.
// ЗАПРЕЩЕНО (B3): выдавать точечный прогноз цены — только вероятности исходов.
package proactive

import (
	"math"
	"sort"
)

const MCSimulationPolicy = "iid-close-barrier-proxy-splitmix64-v1"

// SplitMix64 fixes the numerical stream independently of the Go runtime's
// random implementation. Rejection sampling avoids modulo bias for Intn.
type mcRandom struct{ state uint64 }

func (r *mcRandom) index(n int) int {
	bound := uint64(n)
	threshold := (-bound) % bound
	for {
		r.state += 0x9e3779b97f4a7c15
		z := r.state
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		z ^= z >> 31
		if z >= threshold {
			return int(z % bound)
		}
	}
}

// MCRes — сводка Монте-Карло по одному кандидату на сделку.
type MCRes struct {
	Available bool
	Issue     string
	NSim      int     // прогонов
	PStop     float64 // P(стоп сработал раньше тейка)
	Med       float64 // медиана исхода (доля от входа: +тейк/−стоп с учетом знака)
	P5        float64 // 5-й процентиль исхода
	P95       float64 // 95-й процентиль исхода
	ExpDD     float64 // ожидаемая максимальная просадка внутри сделки (доля)
}

// RunMC is an IID close-path/barrier proxy. It does not model execution,
// intrabar order, fees, spread, liquidity, calibration or market uncertainty.
// Available means a numeric simulation completed, never trading authority.
// RunMC — бутстрап-симуляция nSim траекторий цены на горизонте позиции.
//   - incr — эмпирические приращения цены p_i/p_{i-1} бумаги (5-м бары);
//   - stopFrac/takeFrac — расстояния стопа и тейка от входа (доли цены);
//   - long — направление (для шорта стоп/тейк зеркалятся);
//   - seed фиксирует генератор: один и тот же кандидат даёт один и тот же
//     результат (воспроизводимость A/B).
//
// Исход: стоп (−stopFrac для лонга), тейк (+takeFrac) или терминальная цена на
// maxBars (если ни барьер не коснулся). Горизонт по умолчанию — 78 баров (6.5 ч).
func RunMC(incr []float64, nSim, maxBars int, stopFrac, takeFrac float64, long bool, seed uint64) MCRes {
	unavailable := func(issue string) MCRes { return MCRes{PStop: .5, Issue: issue} }
	if nSim <= 0 || maxBars <= 0 || !runtimeFinite(stopFrac) || !runtimeFinite(takeFrac) || stopFrac <= 0 || stopFrac >= 1 || takeFrac <= 0 || takeFrac >= 1 {
		return unavailable("mc_parameters_invalid")
	}
	if nSim > 20000 || maxBars > 1024 || int64(nSim)*int64(maxBars) > 8000000 || len(incr) > 1000000 {
		return unavailable("mc_compute_budget_exceeded")
	}
	if len(incr) < MCMinimumIncrements {
		return unavailable("mc_sample_insufficient")
	}
	for _, v := range incr {
		if !runtimeFinite(v) || v <= 0 {
			return unavailable("mc_increment_invalid")
		}
	}
	res := MCRes{NSim: nSim, Available: true}
	rng := mcRandom{state: seed}
	n := len(incr)
	stops := 0
	rets := make([]float64, nSim)
	dds := make([]float64, nSim)
	for s := 0; s < nSim; s++ {
		x := 1.0     // цена/вход
		worst := 0.0 // худшая экскурсия против позиции (доля)
		out := 0.0
		hit := false
		for b := 0; b < maxBars; b++ {
			x *= incr[rng.index(n)]
			var adv float64 // движение против позиции
			if long {
				adv = 1 - x
			} else {
				adv = x - 1
			}
			if adv > worst {
				worst = adv
			}
			if long {
				if x <= 1-stopFrac {
					out, hit = -stopFrac, true
					stops++
					break
				}
				if x >= 1+takeFrac {
					out, hit = takeFrac, true
					break
				}
			} else {
				if x >= 1+stopFrac {
					out, hit = -stopFrac, true
					stops++
					break
				}
				if x <= 1-takeFrac {
					out, hit = takeFrac, true
					break
				}
			}
		}
		if !hit {
			// Ни барьер не коснулся за горизонт: исход — терминальная цена.
			if long {
				out = x - 1
			} else {
				out = 1 - x
			}
		}
		rets[s] = out
		dds[s] = worst
	}
	res.PStop = float64(stops) / float64(nSim)
	sortF := append([]float64(nil), rets...)
	sort.Float64s(sortF)
	res.P5 = sortF[len(sortF)/20]
	res.Med = sortF[len(sortF)/2]
	res.P95 = sortF[len(sortF)-1-len(sortF)/20]
	sum := 0.0
	for _, d := range dds {
		sum += d / float64(nSim)
	}
	res.ExpDD = sum
	for _, v := range []float64{res.PStop, res.Med, res.P5, res.P95, res.ExpDD} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return unavailable("mc_numeric_overflow")
		}
	}
	return res
}
