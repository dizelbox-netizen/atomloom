// Файл grid_apply.go — применение результатов фонового грида самонастройки
// («Подобрать сейчас» на /auto-tune, 05.10.2026): пер-тикерные и пер-ячеечные
// правила «умной настройки» (тикер × час × режим) записываются в живую таблицу
// tune-live.json как состояния осей с порогом min-score, каждая корректировка —
// в журнал параметров с причиной. Правило применяется только как УЖЕСТОЧЕНИЕ
// против флаговой базы (инвариант провайдера: Active только добавляет шаги).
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
func (p *LiveProvider) ApplyGridCells(rules []GridCellRule, bases Bases, nowT time.Time) int {
	p.mu.Lock()
	defer p.mu.Unlock()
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
		st := p.tbl.Axes[key]
		if st == nil {
			st = &CellState{}
		}
		if st.MinScoreSteps == steps {
			return // без изменений
		}
		old := st.MinScoreSteps
		st.MinScoreSteps = steps
		st.LastChange = nowT.Format(time.RFC3339)
		p.tbl.Axes[key] = st
		p.jrnl.log(JournalEntry{Ts: nowT.Format(time.RFC3339), Param: "min-score-add (грид)",
			Old: float64(old) * StepMinScore, New: float64(steps) * StepMinScore, Cell: key,
			Reason: "грид самонастройки: " + desc, Source: "грид", Status: "applied"})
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
	if applied > 0 {
		p.tbl.Version++
		p.saveLocked()
	}
	return applied
}
