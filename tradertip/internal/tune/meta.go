// Метанаблюдатель (этап 7): еженедельная сводка самонаблюдения системы —
// какие ячейки контекста улучшились/ухудшились, какие параметры система меняла
// и окупились ли изменения.
//
// Источники (состояние метанаблюдателя — сами данные, поэтому он бесстатен и
// переживает рестарты):
//   - enriched-архив сделок: статистика ячеек контекста по двум соседним
//     неделям (винрейт/P·L), чтобы видеть, куда рынок сместился и где
//     корректировки попали в цель;
//   - param_journal.jsonl: какие параметры система меняла за неделю
//     (applied/rolled-back) с причинами и сделками-доказательствами;
//   - CheckEconomics: вклад корректировок против дефолтных флагов (4.2) —
//     основа вердикта «окупились ли изменения».
//
// Честное ограничение: ячейки, которые активный профиль ЗАБЛОКИРОВАЛ, в архиве
// сделок не представлены — их «ухудшение» метанаблюдатель видеть не может
// (нет контрфактических сделок); для них остаётся вклад экономики целиком.
package tune

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"time"

	"strconv"
	"strings"
	"tradertip/internal/trades"
)

// MetaWeekDays — длина окна метанаблюдателя (торговых дней).
const MetaWeekDays = 7

// CellMove — изменение ячейки контекста неделя-к-неделе.
type CellMove struct {
	Key              string  // ключ ячейки/оси
	N                int     // сделок в текущей неделе
	PrevWR, CurrWR   float64 // винрейт прошлой/текущей недели
	PrevPnL, CurrPnL float64
	DeltaWR          float64 // п.п.
	Verdict          string  // улучшилась | ухудшилась | стабильно
}

// MetaReport — еженедельная сводка метанаблюдателя.
type MetaReport struct {
	WeekFrom, WeekTo   string // торговые дни текущей недели (последние MetaWeekDays)
	PrevFrom           string // начало предыдущей недели
	Improved, Worsened []CellMove
	Changes            []JournalEntry // применённые/откаченные изменения за неделю
	Proposed           int            // предложений в observe за неделю
	RolledBack         int
	Economics          []EconWindow
	Verdict            string
}

// metaState — статистика ячейки за окно.
type metaState struct {
	n, wins int
	pnl     float64
}

func (s metaState) wr() float64 {
	if s.n == 0 {
		return 0
	}
	return float64(s.wins) / float64(s.n)
}

// metaCellStates — статистика по всем ключам ячеек/осей сделок окна.
func metaCellStates(list []trades.Trade) map[string]metaState {
	out := map[string]metaState{}
	for _, tr := range list {
		et, err := time.Parse(time.RFC3339, tr.EntryTime)
		if err != nil {
			continue
		}
		cell := Cell{
			Hour:      et.In(time.FixedZone("MSK", 3*60*60)).Hour(),
			Regime:    tr.Regime,
			Liquidity: LiquidityCluster(tr.EntryTurnover),
			Vol:       VolCluster(tr.Vol),
		}
		add := func(key string) {
			s := out[key]
			s.n++
			s.pnl += tr.PnL
			if tr.PnL >= 0 {
				s.wins++
			}
			out[key] = s
		}
		for i, key := range []string{
			cell.String(),
			fmt.Sprintf("час %02d", cell.Hour),
			"ликв " + cell.Liquidity,
			"режим " + orNone(cell.Regime),
			"волат " + cell.Vol,
		} {
			_ = i
			add(key)
		}
	}
	return out
}

// readJournal — применённые/откаты/предложения журнала за окно [from, to].
func readJournal(path string, from, to time.Time) (applied []JournalEntry, proposed, rolled int, err error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, 0, nil // журнала ещё нет — изменений не было
		}
		return nil, 0, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e JournalEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		ts, err := time.Parse(time.RFC3339, e.Ts)
		if err != nil || ts.Before(from) || ts.After(to) {
			continue
		}
		switch e.Status {
		case "applied":
			applied = append(applied, e)
		case "proposed":
			proposed++
		case "rolled-back":
			rolled++
			applied = append(applied, e)
		}
	}
	return applied, proposed, rolled, sc.Err()
}

// MetaObserve — сводка метанаблюдателя за неделю (последние MetaWeekDays
// торговых дней архива против предыдущих MetaWeekDays). tbl — текущая таблица
// профиля (может быть пустой); journalPath — файл param_journal.jsonl.
func MetaObserve(all []trades.Trade, bases Bases, tbl *LiveTable, journalPath string, nowT time.Time) *MetaReport {
	rep := &MetaReport{}
	days, byDay := splitByDays(all)
	if len(days) < 2*MetaWeekDays {
		rep.Verdict = fmt.Sprintf("истории мало (%d торг. дней) — сводка недели не сформирована", len(days))
		return rep
	}
	hi := len(days)
	lo := hi - MetaWeekDays
	plo := lo - MetaWeekDays
	week, prevWeek := days[lo:hi], days[plo:lo]
	rep.WeekFrom, rep.WeekTo = week[0], week[len(week)-1]
	rep.PrevFrom = prevWeek[0]

	// — Ячейки: неделя к неделе —
	var curList, prevList []trades.Trade
	for _, d := range week {
		for _, i := range byDay[d] {
			curList = append(curList, all[i])
		}
	}
	for _, d := range prevWeek {
		for _, i := range byDay[d] {
			prevList = append(prevList, all[i])
		}
	}
	cur, prev := metaCellStates(curList), metaCellStates(prevList)
	keys := make([]string, 0, len(cur))
	for k := range cur {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c, p := cur[k], prev[k]
		if c.n < 10 || p.n < 10 {
			continue // мало сделок в одной из недель — сравнение шумовое
		}
		d := (c.wr() - p.wr()) * 100
		v := "стабильно"
		switch {
		case d >= 10:
			v = "улучшилась"
		case d <= -10:
			v = "ухудшилась"
		default:
			continue // стабильные ячейки в сводку не печатаем
		}
		m := CellMove{Key: k, N: c.n, PrevWR: p.wr(), CurrWR: c.wr(),
			PrevPnL: p.pnl, CurrPnL: c.pnl, DeltaWR: math.Round(d*10) / 10, Verdict: v}
		if v == "улучшилась" {
			rep.Improved = append(rep.Improved, m)
		} else {
			rep.Worsened = append(rep.Worsened, m)
		}
	}
	// Сортировка по силе сдвига.
	sort.Slice(rep.Improved, func(i, j int) bool { return rep.Improved[i].DeltaWR > rep.Improved[j].DeltaWR })
	sort.Slice(rep.Worsened, func(i, j int) bool { return rep.Worsened[i].DeltaWR < rep.Worsened[j].DeltaWR })

	// — Журнал: что система меняла —
	from := parseOr(prevWeek[0]+"T00:00:00Z", nowT.AddDate(0, 0, -14))
	to := nowT
	if jt, err := time.Parse("2006-01-02", rep.WeekTo); err == nil {
		to = jt.Add(24 * time.Hour)
	}
	if applied, proposed, rolled, err := readJournal(journalPath, from, to); err == nil {
		rep.Changes = applied
		rep.Proposed = proposed
		rep.RolledBack = rolled
	}

	// — Экономика и вердикт «окупились ли изменения» —
	rep.Economics = EconomicsOf(all, bases, tbl)
	nApplied := 0
	for _, ch := range rep.Changes {
		if ch.Status == "applied" {
			nApplied++
		}
	}
	// Изменения «на действии» видны и по таблице профиля (журнал мог ротироваться
	// или коррекции применены раньше окна сводки).
	hasCorrections := tblHasCorrections(tbl)
	switch {
	case nApplied == 0 && rep.RolledBack == 0 && !hasCorrections:
		rep.Verdict = "применённых изменений за неделю не было — вопрос окупаемости не применим"
	case economicsHasUnknown(rep.Economics):
		rep.Verdict = "Недостаточно данных для оценки гейтов: разница P/L не определена. Нужны исходные признаки и флаговые базы; независимый допуск отсутствует."
	case len(rep.Economics) > 0 && rep.Economics[len(rep.Economics)-1].Contribution >= 0:
		rep.Verdict = fmt.Sprintf("диагностическая разница подмножества %+.0f₽ (отфильтровано %d записей, из них прибыльных %d); причинный эффект и независимый допуск не подтверждены",
			rep.Economics[len(rep.Economics)-1].Contribution,
			rep.Economics[len(rep.Economics)-1].BlockedN, rep.Economics[len(rep.Economics)-1].BlockedWinners)
	case len(rep.Economics) > 0:
		rep.Verdict = fmt.Sprintf("отрицательная диагностическая разница подмножества %+.0f₽; требуется независимая проверка, автоматического отката нет",
			rep.Economics[len(rep.Economics)-1].Contribution)
	default:
		rep.Verdict = "экономика недоступна (мало истории) — вердикт отложен"
	}
	return rep
}

func economicsHasUnknown(windows []EconWindow) bool {
	for _, w := range windows {
		if !w.ContributionKnown {
			return true
		}
	}
	return false
}

// tblHasCorrections — есть ли в таблице активные коррекции (глобальная линия
// или любое правило ячейки/оси).
func tblHasCorrections(tbl *LiveTable) bool {
	if tbl == nil {
		return false
	}
	if tbl.Global != nil && tbl.Global.tightened() {
		return true
	}
	for _, m := range []map[string]*CellState{tbl.Cells, tbl.Axes} {
		for _, st := range m {
			if st.tightened() {
				return true
			}
		}
	}
	return false
}

// PrintMeta печатает сводку метанаблюдателя.
func PrintMeta(rep *MetaReport, w io.Writer) {
	fmt.Fprintf(w, "═══ МЕТАНАБЛЮДАТЕЛЬ: неделя %s…%s (против %s…) ═══\n",
		rep.WeekFrom, rep.WeekTo, rep.PrevFrom)
	fmt.Fprintln(w, "── Ячейки: улучшились ──")
	if len(rep.Improved) == 0 {
		fmt.Fprintln(w, "  —")
	}
	for _, m := range rep.Improved {
		fmt.Fprintf(w, "  %-42s N=%3d WR %.0f%%→%.0f%% (%+.1f п.п.) P/L %+.0f→%+.0f₽\n",
			m.Key, m.N, m.PrevWR*100, m.CurrWR*100, m.DeltaWR, m.PrevPnL, m.CurrPnL)
	}
	fmt.Fprintln(w, "── Ячейки: ухудшились ──")
	if len(rep.Worsened) == 0 {
		fmt.Fprintln(w, "  —")
	}
	for _, m := range rep.Worsened {
		fmt.Fprintf(w, "  %-42s N=%3d WR %.0f%%→%.0f%% (%+.1f п.п.) P/L %+.0f→%+.0f₽\n",
			m.Key, m.N, m.PrevWR*100, m.CurrWR*100, m.DeltaWR, m.PrevPnL, m.CurrPnL)
	}
	fmt.Fprintf(w, "\n── Изменения параметров за неделю: применено %d, предложений (observe) %d, откатов %d ──\n",
		len(rep.Changes), rep.Proposed, rep.RolledBack)
	for _, ch := range rep.Changes {
		fmt.Fprintf(w, "  %s [%s] %s: %v→%v — %s (v%d, %s)\n",
			ch.Ts[:10], ch.Status, ch.Param, ch.Old, ch.New, ch.Cell, ch.Version, ch.Source)
	}
	fmt.Fprintln(w, "\n── Экономика корректировок (4.2) ──")
	for i, win := range rep.Economics {
		if !win.ContributionKnown {
			fmt.Fprintf(w, "  окно %d (%s…%s): разница не определена, недостаточно контекста для %d из %d записей (%s)\n", i+1, win.From, win.To, win.UnknownN, win.N, win.Reason)
			continue
		}
		fmt.Fprintf(w, "  окно %d (%s…%s): диагностическая разница %+.0f₽, отфильтровано %d записей (прибыльных %d)\n",
			i+1, win.From, win.To, win.Contribution, win.BlockedN, win.BlockedWinners)
	}
	// Мораторий фазы 5 (07.10.2026): статус каждого правила — сколько сделок
	// доказательств на момент принятия; до EvidenceMinTrades — «до-мораторий»
	// (кандидат на ревизию по фазе-1 данным).
	fmt.Fprintln(w, "\n── Статус правил (мораторий фазы 5: правило принимается при N ≥ 50) ──")
	if len(rep.Changes) == 0 {
		fmt.Fprintln(w, "  изменений за неделю нет")
	}
	for _, ch := range rep.Changes {
		n := extractEvidenceN(ch.Reason)
		status := "принято (агрегат)"
		switch {
		case n > 0 && n < EvidenceMinTrades:
			status = fmt.Sprintf("до-мораторий (N=%d < %d) — кандидат на ревизию по фазе-1 данным", n, EvidenceMinTrades)
		case n == 0:
			status = "нет данных о выборке — кандидат на ревизию"
		}
		fmt.Fprintf(w, "  %s [%s] %s %s: доказательств N=%d — %s\n",
			ch.Ts[:10], ch.Status, ch.Param, ch.Cell, n, status)
	}
	fmt.Fprintf(w, "\nВЕРДИКТ: %s\n", rep.Verdict)
}

// extractEvidenceN — число сделок-доказательств из reason-строки журнала
// («N=23 WR=40% …» → 23).
func extractEvidenceN(reason string) int {
	idx := strings.Index(reason, "N=")
	if idx < 0 {
		return 0
	}
	rest := reason[idx+2:]
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0
	}
	return n
}
