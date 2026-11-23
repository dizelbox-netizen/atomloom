// Контур 2 системы самонастройки (этап 5): стратегический автоподбор.
// Ночью (фоновая горутина движка или вручную --tune-night) на свежих сделках
// гоняется координатный спуск по ГЛОБАЛЬНЫМ порогам входа (min-score, rvol,
// min-turnover) с целевой метрикой Calmar (net P/L / макс. просадка) ПОСЛЕ
// издержек. Кандидат обязан пройти программный walk-forward гейт: обучение на
// train-префиксе, проверка на последовательных OOS-окнах; ХУДШЕЕ окно
// отрицательное → конфиг НЕ применяется (раздел 2 ТЗ, программное условие).
//
// Прошедший сравнительный гейт кандидат может наблюдаться в SHADOW.
// Результат остаётся диагностическим и не разрешает выпуск. Он считается
// на живых сделках: кандидат — чистое ужесточение фильтров, поэтому его сделки
// ⊆ живых; shadow P/L = сумма P/L сделок, которые кандидат пропустил бы.
// Это не независимая проверка портфеля и не основание менять торговый профиль.
//
// Честные ограничения: (1) кандидат — чистое ужесточение — ослабление контрфактически
// не наблюдаемо на живых сделках (сделки, которые отменил живой профиль,
// неизвестны) и отклоняется; (2) сделок, заблокированных кандидатом, считается
// «сэкономленный» P/L без перераспределения риск-бюджета; (3) оптимизация на
// trade-уровне не моделирует капитал/лимиты корзины — глубокая проверка остаётся
// за полным бэктестом (--sweep/--walk-forward).
package tune

import (
	"fmt"
	"math"
	"sort"
	"time"

	"tradertip/internal/trades"
)

// ShadowDays — длительность shadow-канарейки (торговых дней). 05.10.2026:
// сокращена 5 → 1 по решению пользователя. Сохраняем длительность, но
// наблюдение не разрешает выпуск независимо от результата сравнения.
const ShadowDays = 1

// Bases — флаговые дефолты движка (жёсткая база): кандидат контура 2 задаёт
// добавки относительно них и маппится в ступени при применении.
type Bases struct {
	MinScore    float64 // --min-score
	RVOLMin     float64 // --rvol
	MinTurnover float64 // --min-turnover
}

// Candidate is a closed-trade diagnostic, not permission to apply a profile.
type Candidate struct {
	MinScoreAdd float64 `json:"minScoreAdd"` // добавка к --min-score (≥0)
	RVOLAdd     float64 `json:"rvolAdd"`     // добавка к --rvol (≥0)
	TurnMult    float64 `json:"turnMult"`    // множитель --min-turnover (≥1)

	Source   string             `json:"source"` // night-sweep
	BuiltAt  string             `json:"builtAt"`
	Evidence HistoricalEvidence `json:"evidence"`
	CanApply bool               `json:"canApply"` // false: diagnostics never authorize release

	// Ожидаемый эффект: метрики на train-окне оптимизации (base = флаги, cand = кандидат).
	Base Metrics `json:"baseMetrics,omitempty"`
	Cand Metrics `json:"candMetrics,omitempty"`
	// WFOk is a legacy comparison flag, NOT VALIDATED_OOS or release permission.
	WFOk           bool         `json:"wfOk"`
	WorstFoldDelta float64      `json:"worstFoldDelta"`
	Folds          []FoldResult `json:"folds,omitempty"`
	Trials         []SweepTrial `json:"trials,omitempty"`
}

type SweepTrial struct {
	Round       int     `json:"round"`
	Axis        string  `json:"axis"`
	MinScoreAdd float64 `json:"minScoreAdd"`
	RVOLAdd     float64 `json:"rvolAdd"`
	TurnMult    float64 `json:"turnMult"`
	Train       Metrics `json:"train"`
}

// DefaultSweepGrid — сетка координатного спуска (только ужесточение, раздел 5 ТЗ).
var DefaultSweepGrid = SweepGrid{
	MinScoreAdds: []float64{0, 0.05, 0.10, 0.15, 0.20},
	RVOLAdds:     []float64{0, 0.10, 0.20, 0.30},
	TurnMults:    []float64{1, 1.25, 1.5, 2.0},
}

// SweepGrid — значения одной координаты спуска.
type SweepGrid struct {
	MinScoreAdds []float64
	RVOLAdds     []float64
	TurnMults    []float64
}

// candidateAllows — пропустил бы кандидат сделку с этим снимком (глобальные
// пороги; признаки с нулём — нет данных — не заваливают, как в Table.Allow).
func candidateAllows(bases Bases, c *Candidate, tr trades.Trade) bool {
	if c == nil {
		return true
	}
	if tr.Score > 0 && bases.MinScore > 0 && tr.Score < bases.MinScore+c.MinScoreAdd {
		return false
	}
	if tr.EntryRvol > 0 && bases.RVOLMin > 0 && tr.EntryRvol < bases.RVOLMin+c.RVOLAdd {
		return false
	}
	if tr.EntryTurnover > 0 && bases.MinTurnover > 0 && tr.EntryTurnover < bases.MinTurnover*c.TurnMult {
		return false
	}
	return true
}

// calmar — целевая метрика контура 2: net P/L / макс. просадка (после издержек;
// PnL в trades.Trade уже с комиссиями).
func calmar(m Metrics) float64 {
	if m.MaxDD > 0 {
		return m.PnL / m.MaxDD
	}
	if m.PnL > 0 {
		return math.Inf(1)
	}
	return 0
}

// splitByDays — индексы сделок по дням входа (МСК).
func splitByDays(all []trades.Trade) (days []string, byDay map[string][]int) {
	byDay = map[string][]int{}
	for i, tr := range all {
		et, err := time.Parse(time.RFC3339, tr.EntryTime)
		if err != nil {
			continue
		}
		d := et.In(moscow).Format("2006-01-02")
		if _, seen := byDay[d]; !seen {
			days = append(days, d)
		}
		byDay[d] = append(byDay[d], i)
	}
	sort.Strings(days)
	return days, byDay
}

// NightSweep — координатный спуск по глобальным порогам на свежих сделках.
// Оптимизация — на train-префиксе дней (~70%); сравнение — на временных окнах
// хвоста. Исходы, недоступные к границе окна, исключаются. WFOk — только
// сравнительный флаг; CanApply всегда false, включая положительный результат.
func NightSweep(all []trades.Trade, bases Bases, grid SweepGrid, folds int) *Candidate {
	c := &Candidate{Source: "night-sweep", BuiltAt: time.Now().Format(time.RFC3339), TurnMult: 1}
	var err error
	all, c.Evidence, err = historicalEvidence(all, struct {
		Bases Bases
		Grid  SweepGrid
		Folds int
	}{bases, grid, folds}, time.Now())
	if err != nil {
		c.Evidence.Reason = err.Error()
		return c
	}
	if bases.MinScore < 0 || bases.RVOLMin < 0 || bases.MinTurnover < 0 || !validSweepGrid(grid) {
		c.Evidence.Reason = "invalid or risk-relaxing diagnostic grid"
		return c
	}
	if folds < 1 {
		folds = 1
	}
	days, byDay := splitByDays(all)
	if len(days) < 8 {
		c.WFOk = false
		c.Evidence.Reason = "insufficient trading days for a historical comparison"
		return c // слишком мало дней — решение не принимаем
	}
	nTrain := len(days) * 7 / 10
	if nTrain < 4 {
		nTrain = 4
	}
	if nTrain > len(days)-folds {
		nTrain = len(days) - folds // хвост должен вместить OOS-окна
	}
	if nTrain < 2 {
		c.WFOk = false
		c.Evidence.Reason = "insufficient training days"
		return c
	}
	// — Координатный спуск на train —
	// ВАЖНО (методология): архив содержит сделки, сделанные при ИСТОРИЧЕСКИХ
	// значениях флагов (min-score менялся 0.5→0.75). Поэтому и база, и кандидат
	// фильтруются ОДИНАКОВО текущими флагами (кандидат с нулевыми добавками =
	// «текущие флаги»), и Δ между ними — чистый эффект добавок кандидата,
	// а не эффект смены флагов.
	train := make([]trades.Trade, 0, len(all))
	cutoff, _ := time.ParseInLocation("2006-01-02", days[nTrain], moscow)
	c.Evidence.TrainCutoff = cutoff.Format(time.RFC3339)
	for _, d := range days[:nTrain] {
		for _, i := range byDay[d] {
			if !exitT(all[i]).Before(cutoff) {
				c.Evidence.PurgedTrainN++
				continue
			}
			train = append(train, all[i])
		}
	}
	c.Evidence.TrainN = len(train)
	if len(train) == 0 {
		c.Evidence.Reason = "no outcomes available before the training cutoff"
		return c
	}
	identity := &Candidate{MinScoreAdd: 0, RVOLAdd: 0, TurnMult: 1}
	cur := &Candidate{MinScoreAdd: 0, RVOLAdd: 0, TurnMult: 1, Source: c.Source, BuiltAt: c.BuiltAt, Evidence: c.Evidence}
	cur.Base = computeMetrics(filterTrades(train, bases, identity))
	bestScore := calmar(cur.Base)
	cur.Cand = cur.Base
	cur.Trials = append(cur.Trials, SweepTrial{Axis: "identity", TurnMult: 1, Train: cur.Base})
	axes := []struct {
		name   string
		values func() []float64
		get    func(*Candidate) float64
		set    func(*Candidate, float64)
	}{
		{"min-score-add", func() []float64 { return grid.MinScoreAdds }, func(c *Candidate) float64 { return c.MinScoreAdd }, func(c *Candidate, v float64) { c.MinScoreAdd = v }},
		{"rvol-add", func() []float64 { return grid.RVOLAdds }, func(c *Candidate) float64 { return c.RVOLAdd }, func(c *Candidate, v float64) { c.RVOLAdd = v }},
		{"turn-mult", func() []float64 { return grid.TurnMults }, func(c *Candidate) float64 { return c.TurnMult }, func(c *Candidate, v float64) { c.TurnMult = v }},
	}
	// Координатный спуск: по одной оси за раз выбираем значение с лучшим Calmar
	// на train; цикл до отсутствия улучшений (≤3 раунда).
	const rounds = 3
	for r := 0; r < rounds; r++ {
		improved := false
		for _, ax := range axes {
			bestVal := ax.get(cur)
			for _, v := range ax.values() {
				trial := *cur
				ax.set(&trial, v)
				m := computeMetrics(filterTrades(train, bases, &trial))
				cur.Trials = append(cur.Trials, SweepTrial{Round: r + 1, Axis: ax.name,
					MinScoreAdd: trial.MinScoreAdd, RVOLAdd: trial.RVOLAdd, TurnMult: trial.TurnMult, Train: m})
				if calmar(m) > bestScore+1e-9 {
					bestScore = calmar(m)
					bestVal = v
				}
			}
			if bestVal != ax.get(cur) {
				ax.set(cur, bestVal)
				improved = true
			}
		}
		if !improved {
			break
		}
	}
	list := make([]trades.Trade, 0, len(train))
	for _, tr := range train {
		if candidateAllows(bases, cur, tr) {
			list = append(list, tr)
		}
	}
	cur.Cand = computeMetrics(list)

	// — Walk-forward гейт на OOS-хвосте (программное условие применения) —
	var oosDays []string
	for _, d := range days[nTrain:] {
		oosDays = append(oosDays, d)
	}
	span := (len(oosDays) + folds - 1) / folds
	worst := math.Inf(1)
	for f := 0; f < folds; f++ {
		lo, hi := f*span, minInt((f+1)*span, len(oosDays))
		if lo >= hi {
			break
		}
		var baseList, candList []trades.Trade
		purged := 0
		until := nextMoscowDay(oosDays[hi-1])
		for _, d := range oosDays[lo:hi] {
			for _, i := range byDay[d] {
				if !exitT(all[i]).Before(until) {
					purged++
					continue
				}
				if candidateAllows(bases, identity, all[i]) {
					baseList = append(baseList, all[i])
				}
				if candidateAllows(bases, cur, all[i]) {
					candList = append(candList, all[i])
				}
			}
		}
		mb, mc := computeMetrics(baseList), computeMetrics(candList)
		delta := math.Round((mc.PnL-mb.PnL)*100) / 100
		if delta < worst {
			worst = delta
		}
		cur.Folds = append(cur.Folds, FoldResult{
			TestFrom: oosDays[lo], TestTo: oosDays[hi-1], TestDays: hi - lo,
			Base: mb, Adapt: mc, Blocked: mb.N - mc.N, Purged: purged,
		})
	}
	// Допуск полкопейки: окна без заблокированных сделок дают Δ = 0 минус
	// погрешность float — нулевое окно не должно срывать гейт.
	cur.WorstFoldDelta = math.Round(worst*100) / 100
	cur.WFOk = worst >= -0.005
	for _, f := range cur.Folds {
		if f.Base.N == 0 {
			cur.WFOk = false
		}
	}
	if !cur.WFOk {
		cur.Evidence.Reason = "negative or empty diagnostic test window; independent portfolio validation is still required"
	}
	cur.Evidence.CandidateSHA256 = candidateHash(cur, bases)
	*c = *cur
	return c
}

// filterTrades — сделки, пропущенные кандидатом.
func filterTrades(list []trades.Trade, bases Bases, c *Candidate) []trades.Trade {
	out := make([]trades.Trade, 0, len(list))
	for _, tr := range list {
		if candidateAllows(bases, c, tr) {
			out = append(out, tr)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// String — человекочитаемый дифф кандидата против текущего профиля (для журнала
// и отчёта: «результат применения — дифф + ожидаемый эффект + основание»).
func (c *Candidate) String(bases Bases) string {
	return fmt.Sprintf("min-score %.2f→%.2f, rvol %.2f→%.2f, обороты ×%.2f (%.0f→%.0f ₽/мин); диагностический train: P/L %+.0f→%+.0f₽, PF %.2f→%.2f, DD %.0f→%.0f₽; сравнение временных окон: худшее Δ %+.0f₽ (%s); применение запрещено; data=%s; %s",
		bases.MinScore, bases.MinScore+c.MinScoreAdd, bases.RVOLMin, bases.RVOLMin+c.RVOLAdd,
		c.TurnMult, bases.MinTurnover, bases.MinTurnover*c.TurnMult,
		c.Base.PnL, c.Cand.PnL, c.Base.PF, c.Cand.PF, c.Base.MaxDD, c.Cand.MaxDD,
		c.WorstFoldDelta, wfMark(c.WFOk), c.Evidence.DataSHA256, c.Evidence.Reason)
}

func wfMark(ok bool) string {
	if ok {
		return "пройден"
	}
	return "НЕ ПРОЙДЕН"
}

// NightSweepIdentity — метрики ДЕФОЛТНОГО профиля (нулевые добавки) на свежих
// сделках: оффлайн-ожидание для детекции decay (4.4) и база сравнения.
func NightSweepIdentity(all []trades.Trade, bases Bases) *Candidate {
	list, evidence, err := historicalEvidence(all, bases, time.Now())
	if err != nil {
		evidence.Reason = err.Error()
		return &Candidate{Source: "identity-diagnostic", TurnMult: 1, Evidence: evidence}
	}
	identity := &Candidate{MinScoreAdd: 0, RVOLAdd: 0, TurnMult: 1}
	list = filterTrades(list, bases, identity)
	m := computeMetrics(list)
	return &Candidate{Source: "identity-diagnostic", BuiltAt: time.Now().Format(time.RFC3339), TurnMult: 1, Base: m, Cand: m, Evidence: evidence}
}

func validSweepGrid(g SweepGrid) bool {
	for _, axis := range []struct {
		values []float64
		min    float64
	}{{g.MinScoreAdds, 0}, {g.RVOLAdds, 0}, {g.TurnMults, 1}} {
		if len(axis.values) == 0 {
			return false
		}
		for _, v := range axis.values {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < axis.min {
				return false
			}
		}
	}
	return true
}
