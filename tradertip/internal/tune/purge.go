package tune

// Stale-policy review produces a candidate delta without changing execution.
// Small positive samples or missing observations do not authorize removal.

import (
	"sort"
	"time"
)

// PurgeStale retains its old signature but applied count is always zero.
func (p *LiveProvider) PurgeStale(at time.Time) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	var changes []PolicyDelta
	for _, scope := range []struct {
		name   string
		states map[string]*CellState
	}{{"axis", p.tbl.Axes}, {"cell", p.tbl.Cells}} {
		keys := make([]string, 0, len(scope.states))
		for key := range scope.states {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			st := scope.states[key]
			if !purgeRestricted(st) || !staleTighten(st, at) || (!purgeProfitable(st) && st.N != 0) {
				continue
			}
			after := *st
			purgeClear(&after)
			changes = append(changes, PolicyDelta{Scope: scope.name, Key: key, Before: *st, After: after})
		}
	}
	if len(changes) > 0 {
		p.proposePolicyLocked("purge", changes, at)
	}
	return 0
}

// purgeClear обнуляет лестницу ужесточения состояния, сохраняя статистику.
func purgeClear(st *CellState) {
	st.Forbidden = false
	st.MinScoreSteps = 0
	st.RVOLSteps = 0
	st.TurnSteps = 0
	st.ExtraSteps = 0
	st.Gates = Thresholds{}
}

// purgeRestricted — есть ли у состояния активное ужесточение/запрет.
func purgeRestricted(st *CellState) bool {
	return st != nil && (st.Forbidden || st.MinScoreSteps > 0 || st.RVOLSteps > 0 ||
		st.TurnSteps > 0 || st.ExtraSteps > 0)
}

// purgeMinN — минимум живых сделок для снятия запрета. Намеренно МЕНЬШЕ
// MinCellN (10): порог 10 существует для ДОБАВЛЕНИЯ ограничений (цена ошибки —
// убыток), для СНЯТИЯ достаточно меньших доказательств — в худшем случае бандит
// вернёт запрет по свежей статистике, а не будет месяц резать прибыльный контекст.
const purgeMinN = 3

// purgeProfitable — живая статистика ячейки положительная: достаточно сделок,
// винрейт не хуже половины и суммарный P/L в плюсе.
func purgeProfitable(st *CellState) bool {
	return st.N >= purgeMinN && float64(st.Wins)/float64(st.N) >= 0.5 && st.PnL > 0
}

// staleTighten — ужесточение устарело: LastTighten пуст (унаследовано от
// bootstrap/прошлых запусков) или старше суток. Свежие решения бандита чистка
// не трогает — она про «запреты-вампиры» другой эпохи рынка, а не про свежую
// корректировку (максимум потерь от снятия — бандит вернёт запрет по новым
// сделкам; потеря от НЕснятого устаревшего — месяцы заблокированной прибыли).
func staleTighten(st *CellState, nowT time.Time) bool {
	if st.LastTighten == "" {
		return true
	}
	lt := parseOr(st.LastTighten, time.Time{})
	if lt.IsZero() {
		return true
	}
	return nowT.Sub(lt) > RelaxForbiddenAfterDays*24*time.Hour
}
