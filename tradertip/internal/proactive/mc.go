// mc.go — Монте-Карло при входе (ТЗ B5): исторический bootstrap приращений
// бумаги, оценка P(стоп сработает раньше тейка), распределения исходов и
// ожидаемой просадки внутри сделки. Контур использует результат для (а) отказа
// от ветки с плохими шансами и (б) риск-ориентированного размера позиции.
// ЗАПРЕЩЕНО (B3): выдавать точечный прогноз цены — только вероятности исходов.
package proactive

import (
	"math/rand"
	"sort"
)

// MCRes — сводка Монте-Карло по одному кандидату на сделку.
type MCRes struct {
	NSim  int     // прогонов
	PStop float64 // P(стоп сработал раньше тейка)
	Med   float64 // медиана исхода (доля от входа: +тейк/−стоп с учетом знака)
	P5    float64 // 5-й процентиль исхода
	P95   float64 // 95-й процентиль исхода
	ExpDD float64 // ожидаемая максимальная просадка внутри сделки (доля)
}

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
	res := MCRes{NSim: nSim}
	if nSim <= 0 || maxBars <= 0 || stopFrac <= 0 || takeFrac <= 0 || len(incr) < 50 {
		res.PStop = 0.5 // данных мало — нейтральная оценка, гейт молчит
		res.Med, res.P5, res.P95 = 0, -stopFrac, takeFrac
		return res
	}
	rng := rand.New(rand.NewSource(int64(seed)))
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
			x *= incr[rng.Intn(n)]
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
		sum += d
	}
	res.ExpDD = sum / float64(nSim)
	return res
}
