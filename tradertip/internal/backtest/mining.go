package backtest

// Майнинг прибыльных ячеек контекста (07.10.2026, запрос пользователя «перестроить
// алгоритмы подбора — должна найтись конфигурация, приносящая максимальную прибыль»).
//
// Диагноз: слоёный оптимизатор ищет ОДНУ глобальную конфигурацию порогов; когда
// средний сырой край сигналов ≈ 0 (замер 06.10: +0.00% до издержек, −0.3% после),
// глобальный оптимум вырождается в «минимум сделок» — прибыльной глобальной
// конфигурации не существует по построению. Край, если он есть, живёт в ЯЧЕЙКАХ
// контекста: конкретная бумага × час дня × диапазон RVOL/волатильности/оборотов/
// широты/VWAP-дистанции. Майнер перебирает 1D- и 2D-ячейки на ВСЕХ кандидатах
// входа (точки DiagnoseFull с сырым форвардом NET издержек) и отбирает те, что:
//   - имеют достаточно наблюдений (n ≥ nMin),
//   - положительное ожидание NET,
//   - устойчивы по walk-forward: ожидание > 0 минимум в 2 из 3 последовательных
//     окон торговых дней (защита от «удачного месяца» одной бумаги),
//   - |t|-статистика ≥ minT.
// Для устойчиво убыточных ячеек симметрично формируются правила ЗАПРЕТА.
// Результат — правила динамической конфигурации, выразимые в live: оси
// «тикер X»/«NNч режим» контура 1, пороговые флаги, запрет ячейки контура 1.

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// MineCell — одна ячейка контекста и её статистика.
type MineCell struct {
	Dim     string    `json:"dim"`            // измерение: тикер | час | rvol | воля | обороты | vwap | балл | широта | нож | пик
	Bucket  string    `json:"bucket"`         // имя диапазона/значения
	Dim2    string    `json:"dim2,omitempty"` // второе измерение (2D-ячейка)
	Bucket2 string    `json:"bucket2,omitempty"`
	N       int       `json:"n"`      // кандидатов
	Expect  float64   `json:"expect"` // средний NET-форвард, %
	Sum     float64   `json:"sum"`    // суммарный NET, %
	Wins    int       `json:"wins"`
	T       float64   `json:"t"`      // t-статистика среднего
	WinExp  []float64 `json:"winExp"` // средний NET по walk-forward окнам (≤3)
	Stable  bool      `json:"stable"` // знак ожидания устойчив в ≥2/3 окон и |t| ≥ minT
}

// MiningRules — правила динамической конфигурации, выведенные из ячеек.
type MiningRules struct {
	Trade   []string   `json:"trade"`   // устойчиво прибыльные ячейки (текст правил)
	Avoid   []string   `json:"avoid"`   // устойчиво убыточные (кандидаты на запрет)
	Tickers []MineCell `json:"tickers"` // 1D-срез по бумагам
	Hours   []MineCell `json:"hours"`   // 1D-срез по часам
}

// MiningEnsemble — эффект «торгуем только разрешённые ячейки» против «торгуем всё».
type MiningEnsemble struct {
	AllowedN      int     `json:"allowedN"`
	AllowedSum    float64 `json:"allowedSum"`    // суммарный NET, %
	AllowedExpect float64 `json:"allowedExpect"` // средний NET разрешённых, %
	Coverage      float64 `json:"coverage"`      // доля разрешённых от всех кандидатов
}

// MiningReport — отчёт майнинга.
type MiningReport struct {
	Signals   int            `json:"signals"`
	Days      int            `json:"days"`
	From      string         `json:"from"`
	To        string         `json:"to"`
	CostPct   float64        `json:"costPct"`
	RawExpect float64        `json:"rawExpect"`
	NMin      int            `json:"nMin"`
	Cells     []MineCell     `json:"cells"`
	Positive  []MineCell     `json:"positive"` // устойчиво прибыльные
	Negative  []MineCell     `json:"negative"` // устойчиво убыточные
	Rules     MiningRules    `json:"rules"`
	Ensemble  MiningEnsemble `json:"ensemble"`
	Warn      []string       `json:"warn,omitempty"`
}

// mineDim — измерение контекста: имя и категоризация точки.
type mineDim struct {
	dim  string
	fn   func(DiagPoint) string
	skip func(DiagPoint) bool
}

// mineDims — измерения и диапазоны. Границы ЗАФИКСИРОВАНЫ (не подбираются по
// данным — иначе майнинг сам становится переобучением): рабочие зоны порогов
// живого профиля и терцили ликвидности/волатильности.
var mineDims = []mineDim{
	{"тикер", func(p DiagPoint) string { return p.Ticker }, nil},
	{"час", func(p DiagPoint) string { return fmt.Sprintf("%02d", p.Min/60) }, nil},
	{"rvol", func(p DiagPoint) string {
		switch {
		case p.RVOL < 0.7:
			return "<0.7"
		case p.RVOL < 1.0:
			return "0.7–1.0"
		case p.RVOL < 1.5:
			return "1.0–1.5"
		default:
			return "≥1.5"
		}
	}, nil},
	{"воля", func(p DiagPoint) string {
		v := p.Vol * 100
		switch {
		case v < 1:
			return "<1%"
		case v < 2:
			return "1–2%"
		case v < 4:
			return "2–4%"
		default:
			return "≥4%"
		}
	}, nil},
	{"обороты", func(p DiagPoint) string {
		switch {
		case p.TurnPm <= 0:
			return "нет данных"
		case p.TurnPm < 100000:
			return "<100k/мин"
		case p.TurnPm < 1000000:
			return "100k–1M/мин"
		default:
			return "≥1M/мин"
		}
	}, nil},
	{"vwap", func(p DiagPoint) string {
		v := p.VwapD * 100
		switch {
		case v <= -0.5:
			return "≤−0.5%"
		case v <= 0:
			return "−0.5–0%"
		case v <= 0.5:
			return "0–0.5%"
		default:
			return ">0.5%"
		}
	}, nil},
	{"балл", func(p DiagPoint) string {
		switch {
		case p.Score < 0.5:
			return "<0.5"
		case p.Score < 0.8:
			return "0.5–0.8"
		default:
			return "≥0.8"
		}
	}, nil},
	{"широта", func(p DiagPoint) string {
		if p.Brdth < 0 {
			return "нет данных"
		}
		switch {
		case p.Brdth < 0.35:
			return "<0.35 (risk-off)"
		case p.Brdth < 0.65:
			return "0.35–0.65"
		default:
			return "≥0.65 (risk-on)"
		}
	}, nil},
	{"нож", func(p DiagPoint) string {
		f := p.Fall * 100
		switch {
		case f < 0.5:
			return "<0.5%"
		case f < 2:
			return "0.5–2%"
		default:
			return "≥2%"
		}
	}, nil},
	{"пик", func(p DiagPoint) string {
		r := p.Rise * 100
		switch {
		case r < 0.5:
			return "<0.5%"
		case r < 2:
			return "0.5–2%"
		default:
			return "≥2%"
		}
	}, nil},
}

// minePairs — пары измерений для 2D-ячеек (осмысленные сочетания контекста).
var minePairs = [][2]string{
	{"тикер", "час"},
	{"час", "rvol"},
	{"час", "vwap"},
	{"rvol", "vwap"},
	{"тикер", "rvol"},
	{"широта", "vwap"},
	{"балл", "rvol"},
	{"час", "обороты"},
	{"широта", "час"},
}

// MineCells — майнинг ячеек по точкам кандидатов (DiagnoseFull).
// nMin — минимум наблюдений в ячейке; minT — минимальная |t|-статистика;
// costPct — круг издержек в % (для отображения; форварды точек уже NET).
func MineCells(pts []DiagPoint, nMin int, minT float64, costPct float64) *MiningReport {
	rep := &MiningReport{NMin: nMin, CostPct: costPct}
	if len(pts) == 0 {
		rep.Warn = append(rep.Warn, "кандидатов нет — майнинг невозможен")
		return rep
	}
	if nMin <= 0 {
		nMin = 30
	}
	if minT <= 0 {
		minT = 1.0
	}
	daySet := map[string]bool{}
	var fwds []float64
	winOf := map[string]int{}
	for _, p := range pts {
		fwds = append(fwds, p.Fwd)
		daySet[p.Day] = true
	}
	rep.Signals = len(pts)
	rep.Days = len(daySet)
	var sortedDays []string
	for d := range daySet {
		sortedDays = append(sortedDays, d)
	}
	sort.Strings(sortedDays)
	rep.From, rep.To = sortedDays[0], sortedDays[len(sortedDays)-1]
	rep.RawExpect = mean(fwds)
	// 3 walk-forward окна по последовательным торговым дням.
	const nW = 3
	per := (len(sortedDays) + nW - 1) / nW
	for i, d := range sortedDays {
		w := i / per
		if w >= nW {
			w = nW - 1
		}
		winOf[d] = w
	}

	cellAgg := map[string]*mineAgg{}
	get := func(k string) *mineAgg {
		a := cellAgg[k]
		if a == nil {
			a = &mineAgg{winSum: make([]float64, nW), winN: make([]int, nW)}
			cellAgg[k] = a
		}
		return a
	}
	addPt := func(k string, p DiagPoint) {
		a := get(k)
		a.n++
		a.sum += p.Fwd
		a.sumSq += p.Fwd * p.Fwd
		if p.Fwd > 0 {
			a.wins++
		}
		w := winOf[p.Day]
		a.winSum[w] += p.Fwd
		a.winN[w]++
	}
	dimOf := map[string]mineDim{}
	for _, d := range mineDims {
		dimOf[d.dim] = d
	}
	// 1D-ячейки.
	for _, p := range pts {
		for _, d := range mineDims {
			if d.skip != nil && d.skip(p) {
				continue
			}
			addPt(d.dim+"|"+d.fn(p)+"||", p)
		}
	}
	// 2D-ячейки по осмысленным парам.
	for _, p := range pts {
		for _, pr := range minePairs {
			d1, d2 := dimOf[pr[0]], dimOf[pr[1]]
			if (d1.skip != nil && d1.skip(p)) || (d2.skip != nil && d2.skip(p)) {
				continue
			}
			addPt(d1.dim+"|"+d1.fn(p)+"|"+d2.dim+"|"+d2.fn(p), p)
		}
	}

	for k, a := range cellAgg {
		if a.n < nMin {
			continue
		}
		parts := splitCellKey(k)
		c := MineCell{Dim: parts[0], Bucket: parts[1], Dim2: parts[2], Bucket2: parts[3],
			N: a.n, Expect: a.sum / float64(a.n), Sum: a.sum, Wins: a.wins}
		if a.n > 1 {
			variance := (a.sumSq - a.sum*a.sum/float64(a.n)) / float64(a.n-1)
			if variance > 0 {
				c.T = c.Expect / math.Sqrt(variance/float64(a.n))
			}
		}
		for i := range a.winSum {
			if a.winN[i] > 0 {
				c.WinExp = append(c.WinExp, a.winSum[i]/float64(a.winN[i]))
			}
		}
		posWins, negWins := 0, 0
		for _, e := range c.WinExp {
			if e > 0 {
				posWins++
			} else if e < 0 {
				negWins++
			}
		}
		need := 2
		if len(c.WinExp) < nW {
			need = 1 // дней хватает только на 2 окна
		}
		c.Stable = posWins >= need && c.Expect > 0 && math.Abs(c.T) >= minT
		negStable := negWins >= need && c.Expect < 0 && math.Abs(c.T) >= minT
		rep.Cells = append(rep.Cells, c)
		if c.Stable {
			rep.Positive = append(rep.Positive, c)
		}
		if negStable {
			rep.Negative = append(rep.Negative, c)
		}
		switch {
		case c.Dim2 == "" && c.Dim == "тикер":
			rep.Rules.Tickers = append(rep.Rules.Tickers, c)
		case c.Dim2 == "" && c.Dim == "час":
			rep.Rules.Hours = append(rep.Rules.Hours, c)
		}
	}
	sortMineCells(rep.Positive)
	sortMineCells(rep.Negative)
	sortMineCells(rep.Rules.Tickers)
	sortMineCells(rep.Rules.Hours)
	for _, c := range rep.Positive {
		rep.Rules.Trade = append(rep.Rules.Trade, mineRuleStr(c))
	}
	for _, c := range rep.Negative {
		rep.Rules.Avoid = append(rep.Rules.Avoid, mineRuleStr(c))
	}
	rep.Ensemble = mineEnsemble(pts, rep.Positive, dimOf)
	if len(rep.Positive) == 0 {
		rep.Warn = append(rep.Warn, fmt.Sprintf("устойчиво прибыльных ячеек не найдено (n≥%d, |t|≥%.1f, ≥2/3 окон) — на этой истории край не живёт в статических порогах входа; искать в выходах/горизонте удержания", nMin, minT))
	}
	return rep
}

// mineAgg — накопители статистики ячейки.
type mineAgg struct {
	n      int
	sum    float64
	sumSq  float64
	wins   int
	winSum []float64
	winN   []int
}

// splitCellKey — разбор ключа ячейки "dim|bucket|dim2|bucket2".
func splitCellKey(k string) (parts [4]string) {
	idx := 0
	start := 0
	for i := 0; i < len(k) && idx < 3; i++ {
		if k[i] == '|' {
			parts[idx] = k[start:i]
			idx++
			start = i + 1
		}
	}
	parts[3] = k[start:]
	return
}

func sortMineCells(cs []MineCell) {
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].Expect != cs[j].Expect {
			return cs[i].Expect > cs[j].Expect
		}
		if math.Abs(cs[i].T) != math.Abs(cs[j].T) {
			return math.Abs(cs[i].T) > math.Abs(cs[j].T)
		}
		return cs[i].N > cs[j].N
	})
}

// mineEnsemble — контрфактика «торгуем только разрешённые ячейки»: сколько
// кандидатов покрыто положительными правилами (1D ИЛИ 2D) и их суммарный NET
// против «торговали всё» (RawExpect по всей выборке).
func mineEnsemble(pts []DiagPoint, allowed []MineCell, dimOf map[string]mineDim) MiningEnsemble {
	if len(allowed) == 0 || len(pts) == 0 {
		return MiningEnsemble{}
	}
	one := map[string]map[string]bool{}
	two := map[string]map[string]bool{} // "dim|dim2" → "b1|b2"
	for _, c := range allowed {
		if c.Dim2 == "" {
			m := one[c.Dim]
			if m == nil {
				m = map[string]bool{}
				one[c.Dim] = m
			}
			m[c.Bucket] = true
		} else {
			k := c.Dim + "|" + c.Dim2
			m := two[k]
			if m == nil {
				m = map[string]bool{}
				two[k] = m
			}
			m[c.Bucket+"|"+c.Bucket2] = true
		}
	}
	var en MiningEnsemble
	for _, p := range pts {
		ok := false
		for dim, m := range one {
			d := dimOf[dim]
			if d.skip != nil && d.skip(p) {
				continue
			}
			if m[d.fn(p)] {
				ok = true
				break
			}
		}
		if !ok {
			for k, m := range two {
				var d1, d2 string
				for i := 0; i < len(k); i++ {
					if k[i] == '|' {
						d1, d2 = k[:i], k[i+1:]
						break
					}
				}
				a, b := dimOf[d1], dimOf[d2]
				if (a.skip != nil && a.skip(p)) || (b.skip != nil && b.skip(p)) {
					continue
				}
				if m[a.fn(p)+"|"+b.fn(p)] {
					ok = true
					break
				}
			}
		}
		if ok {
			en.AllowedN++
			en.AllowedSum += p.Fwd
		}
	}
	if en.AllowedN > 0 {
		en.AllowedExpect = en.AllowedSum / float64(en.AllowedN)
	}
	en.Coverage = float64(en.AllowedN) / float64(len(pts))
	return en
}

// mineRuleStr — человеческое правило ячейки.
func mineRuleStr(c MineCell) string {
	cell := c.Bucket
	if c.Dim2 != "" {
		cell = c.Bucket + " × " + c.Bucket2
	}
	dim := c.Dim
	if c.Dim2 != "" {
		dim = c.Dim + "×" + c.Dim2
	}
	return fmt.Sprintf("%s «%s»: n=%d, ожидание %+.2f%%, t=%.1f, по окнам %s",
		dim, cell, c.N, c.Expect, c.T, fmtWinExp(c.WinExp))
}

func fmtWinExp(w []float64) string {
	parts := make([]string, len(w))
	for i, e := range w {
		parts[i] = fmt.Sprintf("%+.2f", e)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
