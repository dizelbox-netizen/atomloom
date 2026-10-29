package tune

// Файл purge.go — ручная чистка устаревших запретов контура 1 (--tune-purge-stale).
//
// Мотив (13.10.2026): бандит, ужесточавший ячейки на сентябрьской статистике
// (утро/боковик/вечер сливали), оставил запертыми оси, которые в октябре уже
// прибыльны («час 11» +2046₽/WR 69%, «ликв низкая 30-100k» +2048₽/WR 75%,
// «режим боковик» +1574₽/WR 75% и др.). Спуск контура в observe при деградации
// и мораторий фазы 5 новые запреты не принимают, но СТАРЫЕ продолжают
// действовать — они резали тысячи входов 12–13.10, включая сильные сетапы.
// PurgeStale снимает запреты/ужесточения с осей и ячеек, чья живая статистика
// уже прибыльна, и с пустых (N=0) ячеек «очищенных» часов (их запрет — то же
// устаревшее сентябрьское доказательство, но без собственной статистики).
// Возвращает число очищенных правил. Версия таблицы и журнал обновляются на
// каждое изменение (источник «purge»); перед первой мутацией — снапшот для
// отката. Вызывается офлайн (--tune-purge-stale) при остановленном движке.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// PurgeStale — ручная чистка устаревших запретов контура 1 (см. док-комментарий файла).
func (p *LiveProvider) PurgeStale(nowT time.Time) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Часы, разрешённые к чистке: ось «час NN» с прибыльной живой статистикой.
	clearedHours := map[string]bool{}
	n := 0
	mutate := false // снапшот делаем один раз, перед первой мутацией
	ts := nowT.Format(time.RFC3339)
	purge := func(st *CellState, key, why string) {
		if !mutate {
			p.snapshotLocked("перед чисткой устаревших запретов (--tune-purge-stale)")
			mutate = true
		}
		reason := fmt.Sprintf("чистка устаревшего запрета: %s", why)
		st.LastChange = ts
		st.SinceChange = 0
		purgeClear(st)
		p.tbl.Version++
		p.tbl.Updated = ts
		p.dirty = true
		p.jrnl.log(JournalEntry{Ts: ts, Param: "запрет/ужесточение (чистка)", Old: 1, New: 0,
			Cell: key, Reason: reason, Source: "purge", Version: p.tbl.Version, Status: "applied"})
		n++
	}

	// 1. Оси: устаревшее ужесточение при положительной живой статистике — снимаем всё.
	for key, st := range p.tbl.Axes {
		if !purgeRestricted(st) || !staleTighten(st, nowT) || !purgeProfitable(st) {
			continue
		}
		if strings.HasPrefix(key, "час ") {
			clearedHours[strings.TrimSpace(strings.TrimPrefix(key, "час "))] = true
		}
		purge(st, key, fmt.Sprintf("живая статистика оси N=%d WR=%.0f%% P/L %+.0f₽ положительна (правило унаследовано от другой эпохи рынка)", st.N, 100*float64(st.Wins)/float64(st.N), st.PnL))
	}

	// 2. Ячейки: своя прибыльная статистика — чистим; пустые (N=0) ячейки часа,
	// чья ось очищена, — тоже (наследие того же правила).
	for key, st := range p.tbl.Cells {
		if !purgeRestricted(st) || !staleTighten(st, nowT) {
			continue
		}
		if purgeProfitable(st) {
			purge(st, key, fmt.Sprintf("живая статистика ячейки N=%d WR=%.0f%% P/L %+.0f₽ положительна", st.N, 100*float64(st.Wins)/float64(st.N), st.PnL))
			continue
		}
		if st.N == 0 {
			parts := strings.SplitN(key, "|", 2)
			if len(parts) > 0 && strings.HasSuffix(parts[0], "ч") {
				if h, err := strconv.Atoi(strings.TrimSuffix(parts[0], "ч")); err == nil && clearedHours[strconv.Itoa(h)] {
					purge(st, key, "ячейка пуста (N=0), часовая ось очищена — запрет наследован от устаревшего правила")
				}
			}
		}
	}

	// 3. Пустые состояния (N=0) — запрет/ужесточение без единой живой сделки
	// (поручение владельца 26.10.2026 «снять только устаревшие запреты без
	// живой статистики (N=0)»: правило другой эпохи рынка, которое бандит не
	// может ни подтвердить, ни опровергнуть — оно просто режет входы в целый
	// контекст). Защитные запреты по реально убыточным ячейкам (N>0, P/L<0)
	// НЕ трогаются этим шагом — их доказательства живые. Свежие решения
	// бандита (LastTighten свежий) не трогаем — как и в основных проходах.
	for key, st := range p.tbl.Axes {
		if st == nil || st.N != 0 || !purgeRestricted(st) || !staleTighten(st, nowT) {
			continue
		}
		purge(st, key, "состояние пусто (N=0): запрет/ужесточение без живой статистики — устаревшее правило")
	}
	for key, st := range p.tbl.Cells {
		if st == nil || st.N != 0 || !purgeRestricted(st) || !staleTighten(st, nowT) {
			continue
		}
		purge(st, key, "ячейка пуста (N=0): запрет/ужесточение без живой статистики — устаревшее правило")
	}
	return n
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
