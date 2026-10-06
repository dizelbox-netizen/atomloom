// Контур 2 системы самонастройки (этап 5): стратегический автоподбор.
// Ночью (фоновая горутина движка или вручную --tune-night) на свежих сделках
// гоняется координатный спуск по ГЛОБАЛЬНЫМ порогам входа (min-score, rvol,
// min-turnover) с целевой метрикой Calmar (net P/L / макс. просадка) ПОСЛЕ
// издержек. Кандидат обязан пройти программный walk-forward гейт: обучение на
// train-префиксе, проверка на последовательных OOS-окнах; ХУДШЕЕ окно
// отрицательное → конфиг НЕ применяется (раздел 2 ТЗ, программное условие).
//
// Прошедший гейт кандидат едет в SHADOW (canary, раздел 4.3 ТЗ): минимум
// 5 торговых дней параллельно живому профилю. Shadow считается контрфактически
// на живых сделках: кандидат — чистое ужесточение фильтров, поэтому его сделки
// ⊆ живых; shadow P/L = сумма P/L сделок, которые кандидат пропустил бы.
// Применение — только если shadow стабильно лучше живого по net P&L, не хуже
// по просадке и по PF. Профиль контура 2 — глобальная базовая линия: ячейки
// контура 1 ужесточают его сверху (аддитивно).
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
// сокращена 5 → 1 по решению пользователя — контур 2 не должен неделю ждать
// вердикта; страховка от шума однодневного окна — walk-forward-гейт кандидата
// и контур самоокупаемости (4.1), который откатывает деградировавший пакет.
const ShadowDays = 1

// Bases — флаговые дефолты движка (жёсткая база): кандидат контура 2 задаёт
// добавки относительно них и маппится в ступени при применении.
type Bases struct {
	MinScore    float64 // --min-score
	RVOLMin     float64 // --rvol
	MinTurnover float64 // --min-turnover
}

// Candidate — профиль контура 2, кандидат на shadow и применение.
type Candidate struct {
	MinScoreAdd float64 `json:"minScoreAdd"` // добавка к --min-score (≥0)
	RVOLAdd     float64 `json:"rvolAdd"`     // добавка к --rvol (≥0)
	TurnMult    float64 `json:"turnMult"`    // множитель --min-turnover (≥1)

	Source  string `json:"source"` // night-sweep
	BuiltAt string `json:"builtAt"`

	// Ожидаемый эффект: метрики на train-окне оптимизации (base = флаги, cand = кандидат).
	Base Metrics `json:"baseMetrics,omitempty"`
	Cand Metrics `json:"candMetrics,omitempty"`
	// Walk-forward: худшее OOS-окно решает применение.
	WFOk           bool         `json:"wfOk"`
	WorstFoldDelta float64      `json:"worstFoldDelta"`
	Folds          []FoldResult `json:"folds,omitempty"`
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
		d := et.Format("2006-01-02")
		if _, seen := byDay[d]; !seen {
			days = append(days, d)
		}
		byDay[d] = append(byDay[d], i)
	}
	sort.Strings(days)
	return days, byDay
}

// NightSweep — координатный спуск по глобальным порогам на свежих сделках.
// Оптимизация — на train-префиксе дней (~70%); валидация — walk-forward на
// последовательных OOS-окнах хвоста. Возвращает кандидата с вердиктом WF;
// WFOk=false → кандидат применению не подлежит (вызываемая сторона проверяет).
func NightSweep(all []trades.Trade, bases Bases, grid SweepGrid, folds int) *Candidate {
	c := &Candidate{Source: "night-sweep", BuiltAt: time.Now().Format(time.RFC3339), TurnMult: 1}
	if len(all) == 0 {
		c.WFOk = false
		c.WorstFoldDelta = math.Inf(-1)
		return c
	}
	if folds < 1 {
		folds = 1
	}
	days, byDay := splitByDays(all)
	if len(days) < 8 {
		c.WFOk = false
		c.WorstFoldDelta = math.Inf(-1)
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
		c.WorstFoldDelta = math.Inf(-1)
		return c
	}
	// — Координатный спуск на train —
	// ВАЖНО (методология): архив содержит сделки, сделанные при ИСТОРИЧЕСКИХ
	// значениях флагов (min-score менялся 0.5→0.75). Поэтому и база, и кандидат
	// фильтруются ОДИНАКОВО текущими флагами (кандидат с нулевыми добавками =
	// «текущие флаги»), и Δ между ними — чистый эффект добавок кандидата,
	// а не эффект смены флагов.
	train := make([]trades.Trade, 0, len(all))
	for _, d := range days[:nTrain] {
		for _, i := range byDay[d] {
			train = append(train, all[i])
		}
	}
	identity := &Candidate{MinScoreAdd: 0, RVOLAdd: 0, TurnMult: 1}
	cur := &Candidate{MinScoreAdd: 0, RVOLAdd: 0, TurnMult: 1}
	cur.Base = computeMetrics(filterTrades(train, bases, identity))
	bestScore := calmar(cur.Base)
	cur.Cand = cur.Base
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
	oos := make([]trades.Trade, 0, len(all))
	var oosDays []string
	for _, d := range days[nTrain:] {
		oosDays = append(oosDays, d)
		for _, i := range byDay[d] {
			oos = append(oos, all[i])
		}
	}
	span := (len(oosDays) + folds - 1) / folds
	worst := math.Inf(1)
	for f := 0; f < folds; f++ {
		lo, hi := f*span, minInt((f+1)*span, len(oosDays))
		if lo >= hi {
			break
		}
		var baseList, candList []trades.Trade
		for _, d := range oosDays[lo:hi] {
			for _, i := range byDay[d] {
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
			Base: mb, Adapt: mc, Blocked: mb.N - mc.N,
		})
	}
	// Допуск полкопейки: окна без заблокированных сделок дают Δ = 0 минус
	// погрешность float — нулевое окно не должно срывать гейт.
	cur.WorstFoldDelta = math.Round(worst*100) / 100
	cur.WFOk = worst >= -0.005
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
	return fmt.Sprintf("min-score %.2f→%.2f, rvol %.2f→%.2f, обороты ×%.2f (%.0f→%.0f ₽/мин); ожидаемый эффект на train: P/L %+.0f→%+.0f₽, PF %.2f→%.2f, DD %.0f→%.0f₽; walk-forward: худшее OOS-окно %+.0f₽ (%s)",
		bases.MinScore, bases.MinScore+c.MinScoreAdd, bases.RVOLMin, bases.RVOLMin+c.RVOLAdd,
		c.TurnMult, bases.MinTurnover, bases.MinTurnover*c.TurnMult,
		c.Base.PnL, c.Cand.PnL, c.Base.PF, c.Cand.PF, c.Base.MaxDD, c.Cand.MaxDD,
		c.WorstFoldDelta, wfMark(c.WFOk))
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
	identity := &Candidate{MinScoreAdd: 0, RVOLAdd: 0, TurnMult: 1}
	list := filterTrades(all, bases, identity)
	m := computeMetrics(list)
	return &Candidate{MinScoreAdd: 0, RVOLAdd: 0, TurnMult: 1, Base: m, Cand: m, WFOk: true}
}
