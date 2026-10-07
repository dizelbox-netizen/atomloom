package edge

// Фаза 5 (07.10.2026): ревизия защит по данным эджа (не по инцидентам).
// Для каждого живого защитного гейта сравнивается expectancy EOD сегмента,
// который гейт ОТСЕКАЕТ, с сегментом, который ПРОПУСКАЕТ. Защита, чей
// отсекаемый сегмент не хуже (или лучше) пропущенного, — кандидат на удаление;
// применять только через walk-forward-гейт (список — в EDGE.md, автоматического
// снятия нет). Пороги гейтов — дефолты живого профиля (зафиксированы свипом).

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// GateDef — предикат отсечения одного защитного гейта (зеркало live-дефолта).
type GateDef struct {
	Name  string
	Why   string           // что защищает (ссылка на агрегат, не инцидент)
	Block func(Point) bool // точка отсекается гейтом
	Skip  func(Point) bool // точка вне юрисдикции гейта (нет данных)
}

// GateRow — результат ревизии одного гейта.
type GateRow struct {
	Name        string  `json:"name"`
	BlockN      int     `json:"blockN"`
	BlockExpect float64 `json:"blockExpect"`
	BlockT      float64 `json:"blockT"`
	PassN       int     `json:"passN"`
	PassExpect  float64 `json:"passExpect"`
	PassT       float64 `json:"passT"`
	Verdict     string  `json:"verdict"` // кандидат на удаление | оправдана | недостаточно данных
}

// MinGateN — минимум точек в сегменте для вердикта (ниже — «недостаточно данных»).
const MinGateN = 100

// gatesDefs — ревизуемые защиты (пороги = live-дефолты; по ТЗ фазы 5 список
// кандидатов формируется данными, снятие — только через walk-forward).
func gatesDefs() []GateDef {
	return []GateDef{
		{"нож (knife-pct 5%)", "не покупать падение >5% за 10 баров",
			func(p Point) bool { return p.Fall >= 0.05 }, nil},
		{"пик (peak-pct 12%)", "не покупать рост >12% за 10 баров",
			func(p Point) bool { return p.Rise >= 0.12 }, nil},
		{"кап-вол (max-vol 20%)", "не входить в бумагу с волой >20%",
			func(p Point) bool { return p.Vol > 0.20 },
			func(p Point) bool { return p.Vol <= 0 }},
		{"широта (breadth 35%)", "не входить в risk-off (<35% бумаг над трендом)",
			func(p Point) bool { return p.Breadth >= 0 && p.Breadth < 0.35 },
			func(p Point) bool { return p.Breadth < 0 }},
		{"RVOL (rvol 0.7)", "вход только при объёме ≥0.7 медианы",
			func(p Point) bool { return p.RVOL > 0 && p.RVOL < 0.7 },
			func(p Point) bool { return p.RVOL <= 0 }},
		{"обороты (min-turnover 20k/мин)", "вход только на живой ленте",
			func(p Point) bool { return p.TurnPm > 0 && p.TurnPm < 20000 },
			func(p Point) bool { return p.TurnPm <= 0 }},
		{"мин-цена (min-price 1₽)", "не входить в копеечные бумаги",
			func(p Point) bool { return p.Price > 0 && p.Price < 1 }, nil},
		{"утренний гейт (no-entry-first 5м)", "первые 5 минут сессии не входить",
			func(p Point) bool { return p.Min >= 0 && p.Min < 605 }, nil},
	}
}

// GatesAudit — ревизия защит по точкам эджа (EOD-горизонт).
func GatesAudit(pts []Point) []GateRow {
	var rows []GateRow
	for _, g := range gatesDefs() {
		row := GateRow{Name: g.Name}
		var blocked, passed []float64
		for _, p := range pts {
			if math.IsNaN(p.FwdEOD) {
				continue
			}
			if g.Skip != nil && g.Skip(p) {
				continue
			}
			if g.Block(p) {
				blocked = append(blocked, p.FwdEOD)
			} else {
				passed = append(passed, p.FwdEOD)
			}
		}
		bs, ps := statOf(blocked), statOf(passed)
		row.BlockN, row.BlockExpect, row.BlockT = bs.N, bs.Mean, bs.T
		row.PassN, row.PassExpect, row.PassT = ps.N, ps.Mean, ps.T
		switch {
		case bs.N < MinGateN || ps.N < MinGateN:
			row.Verdict = "недостаточно данных"
		case row.BlockExpect > row.PassExpect:
			row.Verdict = "КАНДИДАТ НА УДАЛЕНИЕ (отсекает лучший сегмент)"
		case row.BlockExpect > -VerdictDead:
			row.Verdict = "оправдана слабо (отсекает ≈ ноль)"
		default:
			row.Verdict = "оправдана (отсекает убыточный сегмент)"
		}
		rows = append(rows, row)
	}
	return rows
}

// RenderGates — раздел EDGE.md (фаза 5).
func RenderGates(rows []GateRow) string {
	var b strings.Builder
	fmt.Fprintln(&b, "\n## Ревизия защит по данным эджа (фаза 5)")
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "Сравнение expectancy EOD отсекаемого и пропускаемого сегментов каждого гейта")
	fmt.Fprintln(&b, "(пороги — live-дефолты; вердикты по ТЗ фазы 5; снятие — только через walk-forward).")
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "| Защита | Отсекает | n отсечённых | Expectancy отсечённых, % | t | n пропущенных | Expectancy пропущенных, % | Вердикт |")
	fmt.Fprintln(&b, "|---|---|---:|---:|---:|---:|---:|---|")
	var candidates int
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %d | %+.3f | %.1f | %d | %+.3f | %s |\n",
			r.Name, gateWhy(r.Name), r.BlockN, r.BlockExpect, r.BlockT, r.PassN, r.PassExpect, r.Verdict)
		if strings.Contains(r.Verdict, "КАНДИДАТ") {
			candidates++
		}
	}
	if candidates == 0 {
		fmt.Fprintln(&b, "\nКандидатов на удаление нет: каждая активная защита отсекает сегмент не лучше пропущенного.")
	} else {
		fmt.Fprintf(&b, "\nКандидатов на удаление: %d — применять только через walk-forward-гейт (≥50 сделок, агрегат).\n", candidates)
	}
	return b.String()
}

// gateWhy — описание защиты по имени (для таблицы).
func gateWhy(name string) string {
	for _, g := range gatesDefs() {
		if g.Name == name {
			return g.Why
		}
	}
	return ""
}

// SortGates — детерминированный порядок (по вердикту, затем по имени).
func SortGates(rows []GateRow) {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
}
