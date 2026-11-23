// Grid results produce persistent research proposals. Planning is pure and
// preserves stronger existing restrictions. No automatic profile release.
package tune

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// GridCellRule — одно правило грида для применения: порог |балла| входа,
// подобранный контрфактом по сделкам лучшего прогона для сочетания тикер × час × режим.
type GridCellRule struct {
	Key    string  `json:"key"`    // «SBER 12ч боковик»
	Ticker string  `json:"ticker"` // тикер (пусто — агрегат по контексту)
	Hour   int     `json:"hour"`
	Regime string  `json:"regime"`
	BestTh float64 `json:"bestTh"` // подобранный порог |балла| входа
	KeptN  int     `json:"keptN"`  // сколько сделок остаётся при пороге
}

// stepsForThreshold — число ступеней min-score (+0.05) для порога против базы.
// Порог слабее базы (или равен) — 0 ступеней (применение только ужесточает).
func stepsForThreshold(th, base float64) int {
	if th <= base+1e-9 {
		return 0
	}
	steps := int(math.Ceil((th - base) / StepMinScore))
	if steps > 6 { // 6 ступеней × 0.05 = макс +0.30 к порогу балла входа
		steps = 6
	}
	if steps < 0 {
		steps = 0
	}
	return steps
}

// ApplyGridCells — применяет правила грида: агрегаты по осям «тикер X» и
// «NNч режим» (взвешенное по числу сделок среднее порогов) записываются в
// tune-live.json. Возвращает число изменённых состояний.
func (p *LiveProvider) ApplyGridCells(rules []GridCellRule, bases Bases, at time.Time) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(rules) == 0 {
		return 0
	}
	if !validBases(bases) {
		return 0
	}
	for _, r := range rules {
		if math.IsNaN(r.BestTh) || math.IsInf(r.BestTh, 0) || r.BestTh < 0 || r.KeptN < 0 || r.Hour < 0 || r.Hour > 23 {
			return 0
		}
	}
	planned := clonePolicyTable(p.tbl)
	planGridCells(planned, rules, bases)
	p.proposePolicyLocked("grid", struct {
		Rules []GridCellRule
		Bases Bases
		Axes  map[string]*CellState
	}{rules, bases, planned.Axes}, at)
	return 0
}

func planGridCells(tbl *LiveTable, rules []GridCellRule, bases Bases) int {
	if len(rules) == 0 {
		return 0
	}
	applied := 0
	// Агрегация: ось тикера (среднее порогов правил тикера) и ось «час+режим».
	type agg struct {
		thSum  float64
		weight int
		parts  []string
	}
	byTicker := map[string]*agg{}
	byHourRegime := map[string]*agg{}
	for _, r := range rules {
		if r.BestTh <= bases.MinScore+1e-9 || r.KeptN <= 0 {
			continue
		}
		if r.Ticker != "" {
			a := byTicker[r.Ticker]
			if a == nil {
				a = &agg{}
				byTicker[r.Ticker] = a
			}
			a.thSum += r.BestTh * float64(r.KeptN)
			a.weight += r.KeptN
			a.parts = append(a.parts, r.Key)
		}
		hr := fmt.Sprintf("%02dч %s", r.Hour, orNone(r.Regime))
		b := byHourRegime[hr]
		if b == nil {
			b = &agg{}
			byHourRegime[hr] = b
		}
		b.thSum += r.BestTh * float64(r.KeptN)
		b.weight += r.KeptN
	}
	setAxis := func(key string, steps int, desc string) {
		if steps <= 0 {
			return
		}
		st := tbl.Axes[key]
		if st == nil {
			st = &CellState{}
		}
		if st.MinScoreSteps >= steps {
			return // без изменений
		}
		st.MinScoreSteps = steps
		tbl.Axes[key] = st
		applied++
	}
	// Тикеры — по убыванию веса (детерминированный порядок для журнала).
	var tickers []string
	for tk := range byTicker {
		tickers = append(tickers, tk)
	}
	sort.Strings(tickers)
	for _, tk := range tickers {
		a := byTicker[tk]
		avgTh := a.thSum / float64(a.weight)
		setAxis("тикер "+tk, stepsForThreshold(avgTh, bases.MinScore),
			fmt.Sprintf("тикер %s (средний порог %.2f по %d сделкам)", tk, avgTh, a.weight))
	}
	var hrs []string
	for hr := range byHourRegime {
		hrs = append(hrs, hr)
	}
	sort.Strings(hrs)
	for _, hr := range hrs {
		a := byHourRegime[hr]
		avgTh := a.thSum / float64(a.weight)
		setAxis(hr, stepsForThreshold(avgTh, bases.MinScore),
			fmt.Sprintf("контекст %s (средний порог %.2f по %d сделкам)", hr, avgTh, a.weight))
	}
	return applied
}
