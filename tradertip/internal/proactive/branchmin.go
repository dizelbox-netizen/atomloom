// Package proactive — проактивный контур: план сессии, ветки уровней,
// Монте-Карло при входе (mc.go) и майнинг правил ведения позиции по ветвям
// (branchmin.go).
//
// branchmin.go — «ведение по ветвям» (13.10.2026, решение пользователя после
// СТОП статических веток B1/B2): не предсказывать ветку, а измерить из истории,
// в каких СОСТОЯНИЯХ открытой позиции выход сейчас был бы лучше фактического
// держания (и наоборот). Для каждой закрытой сделки по минутным барам
// восстанавливаются точки решения (нереализованный P/L, откат от пика MFE,
// время в позиции, всплеск объёма против позиции); контрфактика точки —
// «продать по close этого бара против фактической цены выхода». Комиссии
// сравнение не меняют: в обеих ветках ровно один выход. Правила-кандидаты
// проверяются на 3 walk-forward окнах по датам выхода (знак разницы должен
// совпадать минимум на двух) — тот же гейт, что у A/B проактивного контура.
package proactive

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/trades"
)

// BranchMinReport — отчёт майнинга правил ведения.
type BranchMinReport struct {
	BuiltAt string         `json:"builtAt"`
	Days    int            `json:"days"`
	Trades  int            `json:"trades"` // сделок с данными минуток
	Skipped int            `json:"skipped"`
	Points  int            `json:"points"` // точек решения (баров в позициях)
	Buckets []BranchBucket `json:"buckets"`
	Rules   []BranchRule   `json:"rules"`
	Note    []string       `json:"note,omitempty"`
}

// BranchBucket — агрегат точек решения по состоянию позиции: avgDiff — средняя
// разница «цена сейчас против фактического выхода», % от входа (со знаком
// позиции, лонг и шорт унифицированы): >0 — выход в этом состоянии был бы
// лучше держания, <0 — держание лучше.
type BranchBucket struct {
	Key     string  `json:"key"`
	N       int     `json:"n"`
	AvgDiff float64 `json:"avgDiff"`
	Median  float64 `json:"median"`
	Wins    int     `json:"wins"` // точек, где выход сейчас лучше (diff < 0)
}

// BranchRule — правило-кандидат и его вердикт по окнам.
type BranchRule struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Desc    string          `json:"desc"`
	Kind    string          `json:"kind"` // "exit" — правило выхода, "hold" — правило держания
	N       int             `json:"n"`
	AvgDiff float64         `json:"avgDiff"` // % от входа
	Windows []BranchRuleWin `json:"windows"`
	Verdict string          `json:"verdict"`
}

// BranchRuleWin — окно walk-forward.
type BranchRuleWin struct {
	Label   string  `json:"label"`
	N       int     `json:"n"`
	AvgDiff float64 `json:"avgDiff"`
	Ok      bool    `json:"ok"` // знак совпадает с направлением правила
}

// branchPoint — точка решения на минутном баре открытой позиции.
type branchPoint struct {
	tradeID    string // тикер + дата (идентификатор сделки для «первого срабатывания»)
	ticker     string
	exitDay    string // дата фактического выхода (для walk-forward окон)
	up         float64
	giveback   float64
	tmin       int
	volAgainst bool
	diff       float64 // (close − exitPrice)×dir / entry: >0 — выход сейчас лучше
}

// branchRuleDef — параметры правила-кандидата.
type branchRuleDef struct {
	id, name, desc, kind string
	match                func(p branchPoint) bool
}

var branchRuleDefs = []branchRuleDef{
	{
		id: "profit-giveback-04", kind: "exit",
		name:  "Отдача прибыли: +1% и откат 0.4%",
		desc:  "P/L ≥ +1% и откат от пика ≥ 0.4% — выходить, не ждать возврата к нулю",
		match: func(p branchPoint) bool { return p.up >= 0.01 && p.giveback >= 0.004 },
	},
	{
		id: "profit-giveback-08", kind: "exit",
		name:  "Глубокая отдача: +1% и откат 0.8%",
		desc:  "P/L ≥ +1% и откат от пика ≥ 0.8% — ход развернулся, выходить",
		match: func(p branchPoint) bool { return p.up >= 0.01 && p.giveback >= 0.008 },
	},
	{
		id: "flat-time-20", kind: "exit",
		name:  "Сползание: 0±0.3% дольше 20 мин",
		desc:  "Позиция стоит около нуля (|P/L| ≤ 0.3%) больше 20 минут — время работает против",
		match: func(p branchPoint) bool { return p.up <= 0.003 && p.up >= -0.003 && p.tmin >= 20 },
	},
	{
		id: "flat-time-45", kind: "exit",
		name:  "Сползание: 0±0.3% дольше 45 мин",
		desc:  "То же с более длинным терпением (45 минут)",
		match: func(p branchPoint) bool { return p.up <= 0.003 && p.up >= -0.003 && p.tmin >= 45 },
	},
	{
		id: "vol-spike-against", kind: "exit",
		name:  "Всплеск объёма против позиции",
		desc:  "P/L ≥ 0 и бар объёмом ≥×3 медианы против позиции — раздача, выходить",
		match: func(p branchPoint) bool { return p.up >= 0 && p.volAgainst },
	},
	{
		id: "cut-loss-time", kind: "exit",
		name:  "Ранняя резка: −0.8% дольше 30 мин",
		desc:  "P/L ≤ −0.8% и прошло ≥30 минут — не ждать стопа, резать",
		match: func(p branchPoint) bool { return p.up <= -0.008 && p.tmin >= 30 },
	},
	{
		id: "hold-runner", kind: "hold",
		name:  "Держать линейку: +1.5% без отката",
		desc:  "P/L ≥ +1.5% и откат от пика ≤ 0.2% — не выходить, ход продолжается",
		match: func(p branchPoint) bool { return p.up >= 0.015 && p.giveback <= 0.002 },
	},
}

// MineBranches — майнинг: точки решения по всем сделкам с минутками, агрегаты
// по состояниям, правила-кандидаты с walk-forward вердиктом. text — отчёт
// для toolOutput.
func MineBranches(days int, all []trades.Trade, bars map[string][]aistrat.Bar) (*BranchMinReport, string) {
	rep := &BranchMinReport{Days: days, BuiltAt: time.Now().Format("2006-01-02T15:04")}
	var pts []branchPoint
	for _, tr := range all {
		entry, err1 := time.Parse(time.RFC3339, tr.EntryTime)
		exit, err2 := time.Parse(time.RFC3339, tr.ExitTime)
		if err1 != nil || err2 != nil || !exit.After(entry) || tr.EntryPrice <= 0 || tr.Qty <= 0 {
			continue
		}
		day := entry.Format("2006-01-02")
		db := dayBars(bars[tr.Ticker], day)
		if len(db) < 5 {
			rep.Skipped++
			continue
		}
		dir := 1.0
		if tr.IsShort {
			dir = -1.0
		}
		// Вход — первый бар минуты входа (время сделки внутри минуты), выход —
		// первый бар на/после времени выхода: точки решения строго между ними.
		entryIdx := sort.Search(len(db), func(i int) bool { return !db[i].Time.Before(entry.Truncate(time.Minute)) })
		exitIdx := len(db)
		for i := entryIdx; i < len(db); i++ {
			if !db[i].Time.Before(exit) {
				exitIdx = i
				break
			}
		}
		if entryIdx >= len(db) || exitIdx-entryIdx < 2 {
			rep.Skipped++
			continue
		}
		rep.Trades++
		pts = append(pts, collectPoints(db, entryIdx, exitIdx, tr, dir, day)...)
	}
	rep.Points = len(pts)
	finalizeReport(rep, pts)
	return rep, renderBranchText(rep)
}

// dayBars — минутки тикера за одну дату.
func dayBars(all []aistrat.Bar, day string) []aistrat.Bar {
	var out []aistrat.Bar
	for _, b := range all {
		if b.Time.Format("2006-01-02") == day {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// collectPoints — точки решения сделки: на каждом баре позиции состояние
// (P/L, откат от пика, время, всплеск объёма) и контрфактическая разница
// «выход сейчас против фактического выхода» (>0 — выход сейчас был бы лучше:
// лонг продал бы дороже, шорт закрыл бы дешевле). Одна точка на бар.
func collectPoints(db []aistrat.Bar, entryIdx, exitIdx int, tr trades.Trade, dir float64, day string) []branchPoint {
	entryBar := db[entryIdx]
	var peak float64
	var out []branchPoint
	for i := entryIdx; i < exitIdx; i++ {
		b := db[i]
		up := dir * (b.Close - tr.EntryPrice) / tr.EntryPrice
		if i > entryIdx {
			if up > peak {
				peak = up
			}
		} else {
			peak = up
		}
		tmin := int(b.Time.Sub(entryBar.Time).Minutes())
		// Всплеск объёма против позиции: бар ≥×3 медианы объёма сделки и
		// закрывается против направления (лонг: вниз, шорт: вверх).
		var volAgainst bool
		if i > entryIdx {
			med := medianVol(db[entryIdx:i])
			if med > 0 && b.Volume >= 3*med {
				against := dir*(b.Close-b.Open) < 0
				volAgainst = against
			}
		}
		diff := dir * (b.Close - tr.ExitPrice) / tr.EntryPrice
		out = append(out, branchPoint{
			tradeID:    tr.Ticker + "|" + day,
			ticker:     tr.Ticker,
			exitDay:    day,
			up:         up,
			giveback:   peak - up,
			tmin:       tmin,
			volAgainst: volAgainst,
			diff:       diff,
		})
	}
	return out
}

func medianVol(bars []aistrat.Bar) float64 {
	if len(bars) == 0 {
		return 0
	}
	v := make([]float64, len(bars))
	for i, b := range bars {
		v[i] = b.Volume
	}
	sort.Float64s(v)
	return v[len(v)/2]
}

// finalizeReport — бакеты по состояниям (первое попадание сделки в состояние)
// и правила-кандидаты с walk-forward вердиктом.
func finalizeReport(rep *BranchMinReport, pts []branchPoint) {
	// ── Бакеты состояний: первая точка сделки в каждом состоянии, чтобы
	// долгие позиции не весили больше коротких ──
	type agg struct {
		n, wins int
		diffs   []float64
	}
	bAgg := map[string]*agg{}
	seenB := map[string]bool{} // tradeID|бакет → посчитано
	for _, p := range pts {
		k := branchBucketKey(p)
		if seenB[p.tradeID+"|"+k] {
			continue
		}
		seenB[p.tradeID+"|"+k] = true
		a := bAgg[k]
		if a == nil {
			a = &agg{}
			bAgg[k] = a
		}
		a.n++
		a.diffs = append(a.diffs, p.diff)
		if p.diff > 0 {
			a.wins++
		}
	}
	for k, a := range bAgg {
		sort.Float64s(a.diffs)
		sum := 0.0
		for _, d := range a.diffs {
			sum += d
		}
		rep.Buckets = append(rep.Buckets, BranchBucket{
			Key: k, N: a.n, AvgDiff: sum / float64(a.n) * 100,
			Median: a.diffs[len(a.diffs)/2] * 100, Wins: a.wins,
		})
	}
	sort.Slice(rep.Buckets, func(i, j int) bool { return rep.Buckets[i].N > rep.Buckets[j].N })

	// ── Правила-кандидаты: первое срабатывание на сделку, walk-forward 3 окна
	// по датам выхода, вердикт — знак устойчив минимум на 2 окнах и N ≥ 30 ──
	rep.Note = append(rep.Note,
		"Разница — «цена сейчас против фактического выхода», % от входа: плюс — выход в этой точке был бы лучше держания (лонг: продал бы дороже, шорт: дешевле).",
		"Комиссии сравнение не искажают: в обеих ветках ровно один выход. Правило подтверждено, если знак сохраняется минимум на 2 из 3 walk-forward окон (по датам выхода) и N ≥ 30.")
	for _, def := range branchRuleDefs {
		var rp []branchPoint
		perTrade := map[string]bool{}
		for _, p := range pts {
			if !def.match(p) {
				continue
			}
			if perTrade[p.tradeID] {
				continue // первое срабатывание на сделку
			}
			perTrade[p.tradeID] = true
			rp = append(rp, p)
		}
		r := BranchRule{ID: def.id, Name: def.name, Desc: def.desc, Kind: def.kind, N: len(rp)}
		if len(rp) == 0 {
			r.Verdict = "данных нет"
			rep.Rules = append(rep.Rules, r)
			continue
		}
		sum := 0.0
		for _, p := range rp {
			sum += p.diff
		}
		r.AvgDiff = sum / float64(len(rp)) * 100
		// Ожидаемый знак: правило выхода полезно, если выход сейчас лучше
		// держания (diff > 0); правило держания — если держание лучше (diff < 0).
		wantExitBetter := def.kind == "exit"
		sort.Slice(rp, func(i, j int) bool { return rp[i].exitDay < rp[j].exitDay })
		third := len(rp) / 3
		if third == 0 {
			third = 1
		}
		okWins := 0
		for w := 0; w < 3; w++ {
			lo := w * third
			hi := lo + third
			if w == 2 {
				hi = len(rp)
			}
			if lo >= len(rp) {
				break
			}
			part := rp[lo:hi]
			s := 0.0
			for _, p := range part {
				s += p.diff
			}
			avg := s / float64(len(part)) * 100
			ok := (avg > 0) == wantExitBetter
			if ok {
				okWins++
			}
			r.Windows = append(r.Windows, BranchRuleWin{
				Label:   fmt.Sprintf("окно %d", w+1),
				N:       len(part),
				AvgDiff: avg,
				Ok:      ok,
			})
		}
		switch {
		case r.N >= 30 && okWins >= 2:
			r.Verdict = "подтверждено — кандидат в движок"
		case r.N >= 30:
			r.Verdict = "знак не устойчив по окнам — не подтверждено"
		default:
			r.Verdict = "мало данных (N < 30)"
		}
		rep.Rules = append(rep.Rules, r)
	}
}

// branchBucketKey — человекочитаемое состояние позиции: P/L × откат от пика ×
// время × всплеск.
func branchBucketKey(p branchPoint) string {
	var pl string
	switch {
	case p.up < -0.01:
		pl = "P/L < −1%"
	case p.up < -0.003:
		pl = "P/L −1…−0.3%"
	case p.up <= 0.003:
		pl = "P/L ±0.3%"
	case p.up < 0.01:
		pl = "P/L +0.3…+1%"
	case p.up < 0.02:
		pl = "P/L +1…+2%"
	default:
		pl = "P/L > +2%"
	}
	var gb string
	switch {
	case p.giveback < 0.002:
		gb = "откат <0.2%"
	case p.giveback < 0.005:
		gb = "откат 0.2–0.5%"
	default:
		gb = "откат >0.5%"
	}
	var tb string
	switch {
	case p.tmin < 15:
		tb = "<15 мин"
	case p.tmin <= 60:
		tb = "15–60 мин"
	default:
		tb = ">60 мин"
	}
	vs := ""
	if p.volAgainst {
		vs = " · всплеск против"
	}
	return pl + " · " + gb + " · " + tb + vs
}

// renderBranchText — текстовый отчёт для toolOutput и CLI.
func renderBranchText(rep *BranchMinReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "== Ведение по ветвям: майнинг правил выхода/держания (%d дн) ==\n", rep.Days)
	fmt.Fprintf(&sb, "Сделок с минутками: %d (пропущено без данных: %d), точек решения: %d\n\n", rep.Trades, rep.Skipped, rep.Points)
	sb.WriteString("-- Правила-кандидаты (разница: цена сейчас против фактического выхода, % от входа) --\n")
	for _, r := range rep.Rules {
		fmt.Fprintf(&sb, "%s [%s]: N=%d, разница %+.2f%% — %s\n", r.Name, r.Kind, r.N, r.AvgDiff, r.Verdict)
		for _, w := range r.Windows {
			fmt.Fprintf(&sb, "    %s: N=%d, %+.2f%%\n", w.Label, w.N, w.AvgDiff)
		}
	}
	sb.WriteString("\n-- Состояния позиции (топ-15 по N; минус = выход был бы лучше) --\n")
	for i, b := range rep.Buckets {
		if i >= 15 {
			break
		}
		fmt.Fprintf(&sb, "%-52s N=%-5d сред %+.2f%%  мед %+.2f%%  выход лучше в %d%%\n",
			b.Key, b.N, b.AvgDiff, b.Median*100, pct(b.N, b.Wins))
	}
	return sb.String()
}

func pct(n, k int) int {
	if n == 0 {
		return 0
	}
	return 100 * k / n
}
