// Package edge — диагностика предсказательной силы сигнального слоя (фаза 1
// переработки, 07.10.2026): forward-доходность срабатываний стратегий и закрытых
// входов на горизонтах 1ч/6ч/EOD против бюджета издержек, вне торговли и без
// порогов (пороги и гейты «портят» выборку — здесь они не применяются).
//
// Вопрос, на который отвечает отчёт: «есть ли у сигналов эдж вообще?» —
// expectancy брутто на сделку по каждой стратегии × горизонту, t-статистика,
// доля положительных, в разбивке по тикеру/часу/ячейкам контекста. Вердикты:
// эдж < 0.15%/сделку — мёртв; 0.15–0.3% — на грани (только пассивный вход);
// > 0.3% — живой. Артефакт — EDGE.md (таблица «стратегия × горизонт ×
// expectancy × t × n × издержки × нетто-вердикт») + edge-report.json.
package edge

import (
	"math"
	"sort"
	"time"
)

// Константы горизонтов в барах 5-минуток и вердиктные пороги (из ТЗ фазы 1).
const (
	Horizon1hBars = 12   // 1 час на 5-минутках
	Horizon6hBars = 72   // 6 часов
	VerdictDead   = 0.15 // % на сделку: ниже — мёртв
	VerdictLiving = 0.30 // % на сделку: выше — живой, пороги осмыслены
)

// Costs — бюджет издержек (модель internal/execution): комиссия, спред,
// слиппедж в долях цены за одну сторону.
type Costs struct {
	CommissionPct float64 // доля от суммы сделки, за сторону
	SpreadPct     float64 // полный спред (агрессивный вход платит его целиком)
	SlippagePct   float64
}

// AggressiveRoundTripPct — агрессивный вход и выход по рынку: обе стороны
// платят комиссию + полный спред + слиппедж.
func (c Costs) AggressiveRoundTripPct() float64 {
	return 2 * (c.CommissionPct + c.SpreadPct + c.SlippagePct) * 100
}

// PassiveEntryRoundTripPct — вход пассивной лимиткой (платит полспреда),
// выход агрессивный. Частичное исполнение и упущенные сделки моделируются
// отдельно (ExecReport) — здесь бюджет «если исполнилась».
func (c Costs) PassiveEntryRoundTripPct() float64 {
	return (2*c.CommissionPct + 0.5*c.SpreadPct + c.SpreadPct + 2*c.SlippagePct) * 100
}

// Point — одна точка срабатывания стратегии/входа с форвардами.
type Point struct {
	Ticker string
	Day    string
	Min    int     // минуты суток МСК (час входа для разбивки)
	Strat  string  // стратегия-источник сигнала
	Dir    int     // +1 покупка, −1 продажа
	Score  float64 // сила сигнала
	Fwd1h  float64 // %, знак с учётом направления (NaN — мало баров)
	Fwd6h  float64
	FwdEOD float64
	// Признаки контекста (для разбивок; ноль/nil — не зафиксировано).
	RVOL    float64
	TurnPm  float64
	TrendOK bool
	Breadth float64
	Regime  string
	Fall    float64 // падение за 10 баров, ≥0 (нож)
	Rise    float64 // рост за 10 баров, ≥0 (пик)
	Vol     float64 // реализованная вола (кап max-vol)
	// Следующий бар (модель пассивного входа, фаза 4): лимитка по своей цене
	// исполняется, если следующее движение касается её (low ≤ лимит для BUY).
	NextLow  float64
	NextHigh float64
	Price    float64
}

// Stat — статистика выборки точек по одному горизонту.
type Stat struct {
	N      int     `json:"n"`
	Mean   float64 `json:"mean"` // средний форвард, %
	Median float64 `json:"median"`
	Wins   int     `json:"wins"` // доля положительных в Pct
	Pct    float64 `json:"pct"`
	T      float64 `json:"t"` // t-статистика среднего
	Sum    float64 `json:"sum"`
}

// statOf — статистика по значениям (уже с направлением и без фильтров).
func statOf(vals []float64) Stat {
	if len(vals) == 0 {
		return Stat{}
	}
	var sum, sumSq float64
	wins := 0
	sorted := append([]float64(nil), vals...)
	sort.Float64s(sorted)
	for _, v := range vals {
		sum += v
		sumSq += v * v
		if v > 0 {
			wins++
		}
	}
	st := Stat{N: len(vals), Mean: sum / float64(len(vals)), Wins: wins, Sum: sum}
	st.Median = sorted[len(sorted)/2]
	st.Pct = float64(wins) / float64(len(vals)) * 100
	if len(vals) > 1 {
		variance := (sumSq - sum*sum/float64(len(vals))) / float64(len(vals)-1)
		if variance > 0 {
			st.T = st.Mean / math.Sqrt(variance/float64(len(vals)))
		}
	}
	return st
}

// StratRow — строка таблицы EDGE.md: стратегия × горизонт.
type StratRow struct {
	Strat    string  `json:"strat"`
	Horizon  string  `json:"horizon"` // 1ч | 6ч | EOD
	Stat     Stat    `json:"stat"`
	CostAggr float64 `json:"costAggr"` // издержки круга (агрессивно), %
	CostPass float64 `json:"costPass"` // пассивный вход, %
	NetAggr  float64 `json:"netAggr"`  // expectancy − издержки
	NetPass  float64 `json:"netPass"`
	Verdict  string  `json:"verdict"` // мёртв | на грани | живой
}

// Breakdown — срез expectancy по ячейке разбивки.
type Breakdown struct {
	Key  string  `json:"key"`
	N    int     `json:"n"`
	Mean float64 `json:"mean"`
	T    float64 `json:"t"`
	Pct  float64 `json:"pct"`
}

// Report — отчёт диагностики эджа.
type Report struct {
	GeneratedAt string  `json:"generatedAt"`
	From        string  `json:"from"`
	To          string  `json:"to"`
	Signals     int     `json:"signals"`
	Trades      int     `json:"trades"` // закрытых сделок в отчёте
	Costs       Costs   `json:"costs"`
	CostAggr    float64 `json:"costAggr"`
	CostPass    float64 `json:"costPass"`
	// Rows — стратегии × горизонты (по всем точкам срабатывания).
	Rows []StratRow `json:"rows"`
	// ByTicker / ByHour / ByCell — разбивки на горизонте EOD (или заданном).
	ByTicker []Breakdown `json:"byTicker"`
	ByHour   []Breakdown `json:"byHour"`
	ByCell   []Breakdown `json:"byCell"`
	// Verdict — общий вердикт по набору (все мёртвы / есть живые).
	Verdict string   `json:"verdict"`
	Warn    []string `json:"warn,omitempty"`
	// Exec — сравнение агрессивного/пассивного входа (фаза 4), если данных
	// достаточно (следующие бары зафиксированы).
	Exec *ExecReport `json:"exec,omitempty"`
	// Gates — ревизия защит по данным эджа (фаза 5).
	Gates []GateRow `json:"gates,omitempty"`
}

// horizonLabel — подпись горизонта.
func horizonLabel(i int) string {
	switch i {
	case 0:
		return "1ч"
	case 1:
		return "6ч"
	default:
		return "EOD"
	}
}

// fwdAt — форвард точки по индексу горизонта (0=1ч, 1=6ч, 2=EOD).
func fwdAt(p Point, h int) float64 {
	switch h {
	case 0:
		return p.Fwd1h
	case 1:
		return p.Fwd6h
	default:
		return p.FwdEOD
	}
}

// buildRows — таблица «стратегия × горизонт» с издержками и вердиктами.
func buildRows(pts []Point, costs Costs) []StratRow {
	byStrat := map[string][]Point{}
	var order []string
	for _, p := range pts {
		if _, ok := byStrat[p.Strat]; !ok {
			order = append(order, p.Strat)
		}
		byStrat[p.Strat] = append(byStrat[p.Strat], p)
	}
	sort.Strings(order)
	costA := costs.AggressiveRoundTripPct()
	costP := costs.PassiveEntryRoundTripPct()
	var rows []StratRow
	for _, s := range order {
		for h := 0; h < 3; h++ {
			var vals []float64
			for _, p := range byStrat[s] {
				v := fwdAt(p, h)
				if !math.IsNaN(v) {
					vals = append(vals, v)
				}
			}
			if len(vals) == 0 {
				continue
			}
			st := statOf(vals)
			row := StratRow{Strat: s, Horizon: horizonLabel(h), Stat: st,
				CostAggr: costA, CostPass: costP,
				NetAggr: st.Mean - costA, NetPass: st.Mean - costP}
			// Вердикт по брутто-эджу (ТЗ фазы 1): пороги осмыслены только при
			// положительном брутто; нетто — финальная проверка.
			switch {
			case st.Mean < VerdictDead:
				row.Verdict = "мёртв"
			case st.Mean < VerdictLiving:
				row.Verdict = "на грани (только пассивный вход)"
			default:
				row.Verdict = "живой"
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// breakdown — срез ожидания по ключу (EOD-горизонт по умолчанию, h = 2).
func breakdown(pts []Point, h int, key func(Point) string, skip func(Point) bool) []Breakdown {
	agg := map[string][]float64{}
	for _, p := range pts {
		if skip != nil && skip(p) {
			continue
		}
		v := fwdAt(p, h)
		if math.IsNaN(v) {
			continue
		}
		agg[key(p)] = append(agg[key(p)], v)
	}
	var out []Breakdown
	for k, vals := range agg {
		st := statOf(vals)
		out = append(out, Breakdown{Key: k, N: st.N, Mean: st.Mean, T: st.T, Pct: st.Pct})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mean > out[j].Mean })
	return out
}

// overallVerdict — общий вердикт по набору стратегий (по EOD-горизонту).
func overallVerdict(rows []StratRow) string {
	live, border, dead := 0, 0, 0
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Horizon != horizonLabel(2) {
			continue
		}
		seen[r.Strat] = true
		switch r.Verdict {
		case "живой":
			live++
		case "на грани (только пассивный вход)":
			border++
		default:
			dead++
		}
	}
	switch {
	case len(seen) == 0:
		return "недостаточно данных"
	case live > 0:
		return "живых стратегий: " + itoa(live) + ", на грани: " + itoa(border) + ", мёртвых: " + itoa(dead)
	case border > 0:
		return "живых нет; на грани: " + itoa(border) + ", мёртвых: " + itoa(dead)
	default:
		return "ВСЕ стратегии мёртвы на этом ТФ (эдж < 0.15%/сделку у всех)"
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// mean — среднее (для брутто-колонок сделок).
func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

// DayMin — минуты суток МСК из времени (единый пояс пакета).
func DayMin(t time.Time) int {
	msk := time.FixedZone("MSK", 3*60*60)
	lt := t.In(msk)
	return lt.Hour()*60 + lt.Minute()
}
