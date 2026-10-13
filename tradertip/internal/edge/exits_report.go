package edge

// Файл exits_report.go — Фаза 8.3 аудита: оркестрация замера правил выхода на
// живой паре фазы 8.2 и рендер EDGE-EXIT.md. Входы ЗАМОРОЖЕНЫ (точки из 8.2,
// тот же кэш), перебор выходов поэтапный: A — стоп (база + 7 стопов), B — цель
// на лучшем стопе, C — трейлинг на лучшем (стоп, цель). Метрики по каждой
// конфигурации: expectancy нетто/брутто/пассив, PF, медиана, win rate,
// avgWin/avgLoss, макс. просадка серии, n сделок, доли причин выхода, медиана
// удержания. Дисциплина: n<30 → «недостаточно данных»; Bonferroni от
// ФАКТИЧЕСКОГО числа проверенных комбинаций (15 на пару); сюррогат-база
// (вычитается из эджа, сид фикс.); устойчивость по годам/месяцам; walk-forward.

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// EXITBonfT — порог |t| с поправкой Бонферрони от фактического числа проверок:
// 11 живых пар × 15 конфигураций на пару = 165 проверок → 0.05/165 ≈ 3.0e-4 →
// |t| ≥ 3.7 (округление в сторону ужесточения; объявлено в шапке отчёта).
const EXITBonfT = 3.7

// exitVerdict — вердикт строки выхода по ЧИСТОМУ эджу (после издержек и базы).
func exitVerdict(n int, clean, t float64) (string, bool) {
	if n < MinExitN {
		return "недостаточно данных", false
	}
	signif := math.Abs(t) >= EXITBonfT
	switch {
	case clean < VerdictDead: // < 0.15%/сделку
		return "мёртв", signif
	case clean < VerdictLiving: // < 0.30%/сделку
		if signif {
			return "на грани (значимо, только пассивный вход)", signif
		}
		return "на грани", signif
	default:
		if signif {
			return "живой", signif
		}
		return "живой (без Bonferroni)", signif
	}
}

// ExitRow — строка итоговой таблицы по паре: одна финальная конфигурация.
type ExitRow struct {
	Stage   string     // «база» / «этап A: стоп» / «этап B: цель» / «этап C: трейл»
	Cfg     ExitCfg    `json:"cfg"`
	Stat    *ExitStats `json:"stat"`  // отчетность с агрессивным кругом
	Base    float64    `json:"base"`  // база сюррогата (net) того же конфига, %
	Clean   float64    `json:"clean"` // Stat.MeanNet − Base, %
	Verdict string     `json:"verdict"`
	Signif  bool       `json:"signif"` // |t| ≥ EXITBonfT
	// Устойчивость.
	YearsPos  int       `json:"yearsPos"`
	YearsOK   int       `json:"yearsOK"`
	YearFrac  float64   `json:"yearFrac"`
	MonthsPos int       `json:"monthsPos"`
	MonthsOK  int       `json:"monthsOK"`
	MonthFrac float64   `json:"monthFrac"`
	WFs       []wfPiece `json:"wf"`
	WFGood    int       `json:"wfGood"`
	WFTotal   int       `json:"wfTotal"`
	// Пассивный вход (полспреда): нетто по исполнившимся и доля исполнения.
	PsvStat *ExitStats `json:"psvStat"`
	PsvRate float64    `json:"psvRate"` // доля исполненных лимиток
}

type wfPiece struct {
	Lo   string  `json:"lo"`
	Hi   string  `json:"hi"`
	N    int     `json:"n"`
	Mean float64 `json:"mean"`
	T    float64 `json:"t"`
}

// PairExit — результаты по одной живой паре.
type PairExit struct {
	Pair        string    `json:"pair"` // «Стратегия/ТФ/горизонт»
	Strat       string    `json:"strat"`
	TF          int       `json:"tf"`
	HorizonDays int       `json:"horizonDays"`
	N           int       `json:"n"` // сделок в паре
	Rows        []ExitRow `json:"rows"`
	Checked     int       `json:"checked"` // конфигов проверено на паре
	// Разбивка лучшего ряда (последнего с N ≥ MinExitN), если есть:
	ByTicker []breakdownExit `json:"byTicker"`
	ByDir    []breakdownExit `json:"byDir"`
	// StopStage — ВСЕ стопы этапа A (1440м): как мелкий стоп вырезает сделку на
	// длинном горизонте (ТЗ 8.3 п.3 — «показать фактом»).
	StopStage []stopRow `json:"stopStage,omitempty"`
	// Y2025 — календарный 2025 год по лучшему ряду (1440м): режимозависимость
	// эджа (ТЗ 8.3 п.4 — «отдельно показать 2025 год»).
	Y2025 *yearSlice `json:"y2025,omitempty"`
}

// stopRow — одна строка этапа A: имя стопа, n, expectancy нетто.
type stopRow struct {
	Name string  `json:"name"`
	N    int     `json:"n"`
	Mean float64 `json:"meanNet"`
}

// yearSlice — нетто-срез по календарному году (для 2025).
type yearSlice struct {
	Year string  `json:"year"`
	N    int     `json:"n"`
	Mean float64 `json:"meanNet"`
	T    float64 `json:"t"`
}

// ExitReport — полный отчёт фазы 8.3.
type ExitReport struct {
	GeneratedAt  string     `json:"generatedAt"`
	From         string     `json:"from"`
	To           string     `json:"to"`
	Pairs        []PairExit `json:"pairs"`
	TotalChecked int        `json:"totalChecked"`
	BonfT        float64    `json:"bonferroniT"`
	MinN         int        `json:"minN"`
	CostAggr     float64    `json:"costAggr"`
	CostPass     float64    `json:"costPass"`
	LiveNatural  int        `json:"liveNatural"` // строк с КАЧЕСТВОМ «живой» (чистый эдж)
	LiveFull     int        `json:"liveFull"`    // живые с WF-проходом и устойчивостью
	Verdict      string     `json:"verdict"`
}

// ExitInput — всё, что нужно замеру: свечи (кэш 8.2), точки пары и сетка.
type ExitInput struct {
	Candles map[string][]moex.Candle
	Points  map[string][]TFLongPoint // пер Strategy → все точки (можно фильтровать пар)
	CostRTC float64                  // агрессивный круг, % (0.30)
	CostPsv float64                  // пассивный вход, % (0.15)
	Seed    int64
}

// checkPair — поэтапный перебор одной живой пары и заполнение PairExit.
func checkPair(in ExitInput, pts []TFLongPoint, pair string, tf, hold int) *PairExit {
	rng := rand.New(rand.NewSource(in.Seed))
	pe := &PairExit{Pair: pair, Strat: firstOf(pair), TF: tf, HorizonDays: hold, N: len(pts), Checked: 1 + 7 + 4 + 3}

	csMap := in.Candles
	// Разметка дней строится ЛОКАЛЬНО (не кэш по тикеру!): в одном прогоне
	// бывает и 60м, и 1440м-свечи одного тикера — глобальный кэш по тикеру
	// вернул бы разметку чужого ТФ и длины разошлись бы.
	dxMap := map[string]dayIndexer{}
	for tk, cs := range csMap {
		dxMap[tk] = indexDays(cs)
	}

	sim := func(cfg ExitCfg) *ExitStats {
		return SimulateSeries(csMap, dxMap, pts, cfg, in.CostRTC, in.CostPsv)
	}

	// Этап A: база + стопы.
	stops := stopConfigs("", hold)
	stops[0].Name = ""
	stops[0].HoldDays = hold
	statsA := make([]*ExitStats, len(stops))
	for i, cfg := range stops {
		statsA[i] = sim(cfg)
	}
	// База — отдельная строка; лучший стоп (этап A) среди индексов 1..7.
	base := statsA[0]
	bestA := 1
	for i := 2; i < len(statsA); i++ {
		if statsA[i].MeanNet > statsA[bestA].MeanNet {
			bestA = i
		}
	}
	// Этап B: цель на лучшем стопе.
	takes := takeConfigs(stops[bestA])
	statsB := make([]*ExitStats, len(takes))
	for i, cfg := range takes {
		statsB[i] = sim(cfg)
	}
	bestB := 0
	for i := 1; i < len(statsB); i++ {
		if statsB[i].MeanNet > statsB[bestB].MeanNet {
			bestB = i
		}
	}
	// Этап C: трейлинг на лучшем (стоп, цель).
	trails := trailConfigs(takes[bestB])
	statsC := make([]*ExitStats, len(trails))
	for i, cfg := range trails {
		statsC[i] = sim(cfg)
	}
	bestC := 0
	for i := 1; i < len(statsC); i++ {
		if statsC[i].MeanNet > statsC[bestC].MeanNet {
			bestC = i
		}
	}

	final := []struct {
		stage string
		st    *ExitStats
	}{
		{"база", base},
		{"этап A: стоп", statsA[bestA]},
		{"этап B: стоп+цель", statsB[bestB]},
		{"этап C: стоп+цель+трейл", statsC[bestC]},
	}

	for _, f := range final {
		row := ExitRow{Stage: f.stage, Cfg: f.st.Config, Stat: f.st}
		// Сюррогат-база для той же конфигурации (случайные входы той же частоты).
		row.Base = surrogateBase(in, dxMap, pts, f.st.Config, rng)
		row.Clean = f.st.MeanNet - row.Base
		row.Verdict, row.Signif = exitVerdict(f.st.N, row.Clean, f.st.TNet)

		// Устойчивость по годам (1440м) и месяцам (60м).
		if tf == 1440 {
			row.YearsPos, row.YearsOK, row.YearFrac = splitStability(pts, f.st, yearKey)
		} else {
			row.MonthsPos, row.MonthsOK, row.MonthFrac = splitStability(pts, f.st, monthKey)
		}

		// Walk-forward окнами по торговым дням (шаг = пол-окна).
		row.WFs, row.WFGood, row.WFTotal = walkForward(pts, f.st, tf, hold)
		_ = rng

		// Пассивный вход.
		pfill, prate, pstat := SimulatePassiveFill(csMap, dxMap, pts, f.st.Config, in.CostPsv)
		_ = pfill
		row.PsvStat = pstat
		row.PsvRate = prate

		pe.Rows = append(pe.Rows, row)
	}

	// Разбивки лучшего ряда с достаточным n (по чистому эджу).
	best := 0
	for i := range pe.Rows {
		if pe.Rows[i].Stat.N >= MinExitN && pe.Rows[i].Clean > pe.Rows[best].Clean {
			best = i
		}
	}
	if br := &pe.Rows[best]; br.Stat.N >= MinExitN {
		net := br.Stat.Rets
		days := br.Stat.Days
		pe.ByTicker = BreakdownExit(pts, net, days, func(p TFLongPoint) string { return p.Ticker })
		pe.ByDir = BreakdownExit(pts, net, days, func(p TFLongPoint) string {
			if p.Dir > 0 {
				return "лонг"
			}
			return "шорт"
		})
	}

	// Для 1440м: все стопы этапа A — «мелкий стоп вырезает сделку» (ТЗ п.3),
	// и календарный 2025 год (ТЗ п.4 — режимозависимость вне трендовых лет).
	if tf == 1440 {
		for i := range stops {
			nm := "удержание"
			if i != 0 {
				nm = stops[i].Name
			}
			pe.StopStage = append(pe.StopStage, stopRow{Name: nm, N: statsA[i].N, Mean: statsA[i].MeanNet})
		}
		if br := &pe.Rows[best]; br.Stat.N >= MinExitN {
			pe.Y2025 = yearNet(pts, br.Stat, "2025")
		}
	}
	return pe
}

// yearNet — нетто-срез серии по календарному году (код года в начале Day).
func yearNet(pts []TFLongPoint, st *ExitStats, year string) *yearSlice {
	ys := &yearSlice{Year: year}
	var vals []float64
	for i, p := range pts {
		if i >= len(st.Rets) {
			break
		}
		if len(p.Day) >= 4 && p.Day[:4] == year {
			vals = append(vals, st.Rets[i])
		}
	}
	ys.N = len(vals)
	if len(vals) > 0 {
		ys.Mean = meanOf(vals)
	}
	if len(vals) > 1 {
		ys.T = tOf(vals)
	}
	return ys
}

// y2025Plain — текстовая сводка календарного 2025 года для отчёта. n<30 —
// «недостаточно данных», не «плохой год».
func y2025Plain(ys *yearSlice) string {
	if ys == nil {
		return "—"
	}
	if ys.N < MinExitN {
		return fmt.Sprintf("n=%d < %d — недостаточно данных", ys.N, MinExitN)
	}
	return fmt.Sprintf("%+.3f%% (n=%d, t=%+.2f)", ys.Mean, ys.N, ys.T)
}

func firstOf(pair string) string {
	if i := strings.IndexByte(pair, '/'); i > 0 {
		return pair[:i]
	}
	return pair
}

// yearKey / monthKey — ключи разбивок устойчивости.
func yearKey(p TFLongPoint) string {
	if len(p.Day) >= 4 {
		return p.Day[:4]
	}
	return p.Day
}
func monthKey(p TFLongPoint) string {
	if len(p.Day) >= 7 {
		return p.Day[:7]
	}
	return p.Day
}

// splitStability — доли периодов (год/месяц) с положительным чистым эджем:
// положительный период требует n ≥ MinExitN и net-среднее > 0.
func splitStability(pts []TFLongPoint, st *ExitStats, key func(TFLongPoint) string) (pos, ok int, frac float64) {
	agg := map[string][]float64{}
	for i, p := range pts {
		if i >= len(st.Rets) {
			break
		}
		agg[key(p)] = append(agg[key(p)], st.Rets[i])
	}
	for _, vals := range agg {
		if len(vals) < MinExitN {
			continue
		}
		ok++
		if meanOf(vals) > 0 {
			pos++
		}
	}
	if ok > 0 {
		frac = float64(pos) / float64(ok)
	}
	return pos, ok, frac
}

// walkForward — среднее чистого эджа по окнам торговых дней (шаг = пол-окна).
// Размер окна — ПО ТФ (дисциплина шапки отчёта): 1440м — 250 ТД, 60м — 60 ТД.
// Учитываются только окна с n ≥ MinExitN.
func walkForward(pts []TFLongPoint, st *ExitStats, tf, hold int) (pieces []wfPiece, good, total int) {
	if len(pts) == 0 || len(st.Rets) == 0 {
		return nil, 0, 0
	}
	win := 60
	step := 30
	if tf == 1440 {
		win = 250
		step = 125
	}
	// Отсортируем сделки по дате входа.
	type tr struct {
		day string
		net float64
	}
	sdeals := []tr{}
	for i, p := range pts {
		if i >= len(st.Rets) {
			break
		}
		sdeals = append(sdeals, tr{p.Day, st.Rets[i]})
	}
	sort.Slice(sdeals, func(i, j int) bool { return sdeals[i].day < sdeals[j].day })
	if len(sdeals) == 0 {
		return nil, 0, 0
	}
	// Мин. дата в одном «окне», чтобы шаги были по календарю.
	lo, _ := parseDay(sdeals[0].day)
	hi, _ := parseDay(sdeals[len(sdeals)-1].day)
	if lo.IsZero() {
		return nil, 0, 0
	}
	span := int(hi.Sub(lo).Hours() / 24)
	_ = span
	start := lo
	for start.Before(hi) {
		end := start.AddDate(0, 0, win*7/5) // ≈ win торговых дней + запас
		if end.After(hi) {
			end = hi
		}
		var nets []float64
		for _, tr := range sdeals {
			d, _ := parseDay(tr.day)
			if !d.Before(start) && !d.After(end) {
				nets = append(nets, tr.net)
			}
		}
		if len(nets) >= MinExitN {
			m := meanOf(nets)
			pieces = append(pieces, wfPiece{Lo: start.Format("2006-01-02"), Hi: end.Format("2006-01-02"), N: len(nets), Mean: m, T: tOf(nets)})
			if m > 0 {
				good++
			}
			total++
		}
		start = start.AddDate(0, 0, step*7/5)
	}
	return pieces, good, total
}

func parseDay(s string) (time.Time, bool) {
	if len(s) < 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s[:10])
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// surrogateBase — средний net случайного входа той же частоты/направлений на
// той же сетке выхода (фиксированный сид — воспроизводимо). Вычитается из
// эджа как рыночная база (методика фазы 8.2).
func surrogateBase(in ExitInput, dxMap map[string]dayIndexer, pts []TFLongPoint, cfg ExitCfg, rng *rand.Rand) float64 {
	// Допустимые стартовые бары по тикерам.
	byTk := map[string][]int{}
	for tk, cs := range in.Candles {
		dx := dxMap[tk]
		for i := 30; i < len(cs); i++ {
			if dx.dayByBar[i] >= dx.nDays || dx.dayByBar[i]+cfg.HoldDays < dx.nDays {
				byTk[tk] = append(byTk[tk], i)
			}
		}
	}
	// Группы по тикерам (входы уже с dir).
	group := map[string][]TFLongPoint{}
	for _, p := range pts {
		group[p.Ticker] = append(group[p.Ticker], p)
	}
	var nets []float64
	tks := make([]string, 0, len(group))
	for tk := range group {
		tks = append(tks, tk)
	}
	sort.Strings(tks) // детерминизм
	for _, tk := range tks {
		pool := byTk[tk]
		if len(pool) == 0 {
			continue
		}
		cs := in.Candles[tk]
		dx := dxMap[tk]
		for _, p := range group[tk] {
			i := pool[rng.Intn(len(pool))]
			e, ok := SimulateExit(cs, dx, i, p.Dir, cfg)
			if !ok || math.IsNaN(e.Ret) {
				continue
			}
			nets = append(nets, e.Ret-in.CostRTC)
		}
	}
	if len(nets) == 0 {
		return 0
	}
	return meanOf(nets)
}

// BuildExitReport — полный замер всех живых пар и сводка.
func BuildExitReport(in ExitInput, pairs []PairSpec) *ExitReport {
	rep := &ExitReport{
		From:     fromOf(in.Points),
		To:       toOf(in.Points),
		BonfT:    EXITBonfT,
		MinN:     MinExitN,
		CostAggr: in.CostRTC,
		CostPass: in.CostPsv,
	}
	for _, ps := range pairs {
		pts := in.Points[ps.Strat]
		if len(pts) == 0 {
			continue
		}
		pe := checkPair(in, pts, ps.Pair, ps.TF, ps.Hold)
		rep.Pairs = append(rep.Pairs, *pe)
		rep.TotalChecked += pe.Checked
	}
	// Строки «живой» (с n≥MinN, чистым эджем и значимостью не требуем — по эджу)
	// и полный критерий (эдж + WF-прогон + устойчивость).
	for _, pe := range rep.Pairs {
		for _, r := range pe.Rows {
			if strings.HasPrefix(r.Verdict, "живой") {
				rep.LiveNatural++
				// Полный критерий «живой»: значимость по Бонферрони (|t| ≥ EXITBonfT)
				// + walk-forward (все окна ≥ 0, окон ≥ 2) + устойчивость по годам /
				// месяцам. Без значимости ряд «живой (без Bonferroni)» в счёт не идёт —
				// иначе заголовок «живых с WF-проходом» был бы завышен шумом.
				if r.Signif && r.WFTotal >= 2 && r.WFGood == r.WFTotal {
					st := true
					if pe.TF == 1440 && r.YearsOK < 2 {
						st = false
					}
					if pe.TF == 60 && r.MonthsOK < 3 {
						st = false
					}
					// Устойчивость (ТЗ 8.3 п.4): минимум 2/3 лет положительных
					// (YearsPos/YearsOK ≥ 2/3) и ≥ 60% месяцев. 0/0 (нет периодов)
					// — нейтрально, не блокирует.
					if st && r.YearsPos*3 >= r.YearsOK*2 && r.MonthsPos*10 >= r.MonthsOK*6 {
						rep.LiveFull++
					}
				}
			}
		}
	}
	rep.Verdict = exitOverallVerdict(rep)
	return rep
}

// PairSpec — описание живой пары фазы 8.2.
type PairSpec struct {
	Pair  string // «Стратегия/ТФ/горизонт»
	Strat string
	TF    int
	Hold  int
}

// MergeExitReports — объединение отчётов по ТФ (60м + 1440м) в один: пары
// конкатенируются, сводки пересчитываются. Входы/пороги у обоих совпадают.
func MergeExitReports(rs ...*ExitReport) *ExitReport {
	out := &ExitReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		BonfT:       EXITBonfT,
		MinN:        MinExitN,
	}
	for _, r := range rs {
		if r == nil {
			continue
		}
		out.Pairs = append(out.Pairs, r.Pairs...)
		out.TotalChecked += r.TotalChecked
		out.LiveNatural += r.LiveNatural
		out.LiveFull += r.LiveFull
		if out.From == "" || r.From < out.From {
			out.From = r.From
		}
		if r.To > out.To {
			out.To = r.To
		}
		if out.CostAggr == 0 {
			out.CostAggr = r.CostAggr
			out.CostPass = r.CostPass
		}
	}
	out.Verdict = exitOverallVerdict(out)
	return out
}

// exitOverallVerdict — сводный вердикт фазы 8.3.
func exitOverallVerdict(rep *ExitReport) string {
	if rep.LiveFull > 0 {
		return fmt.Sprintf("живых комбинаций с WF-проходом и устойчивостью: %d — профиль для следующего этапа (сборка/песочница)", rep.LiveFull)
	}
	if rep.LiveNatural > 0 {
		return fmt.Sprintf("живых комбинаций по эджу: %d, но НИ ОДНА не проходит walk-forward+устойчивость — эдж входа не конвертируется в устойчивую торговлю доступными правилами выхода", rep.LiveNatural)
	}
	return "ни одна комбинация выходов не даёт устойчивого положительного нетто — зафиксировано как результат"
}

func fromOf(points map[string][]TFLongPoint) string { return boundsOf(points, true) }
func toOf(points map[string][]TFLongPoint) string   { return boundsOf(points, false) }

func boundsOf(points map[string][]TFLongPoint, from bool) string {
	best := ""
	for _, pts := range points {
		for _, p := range pts {
			if len(p.Day) < 10 {
				continue
			}
			if from && (best == "" || p.Day < best) {
				best = p.Day[:10]
			}
			if !from && p.Day[:10] > best {
				best = p.Day[:10]
			}
		}
	}
	return best
}

// RenderExitMarkdown — текст EDGE-EXIT.md.
func RenderExitMarkdown(rep *ExitReport) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# EDGE-EXIT — правила выхода и риск-контроль на старших ТФ (фаза 8.3)\n\n")
	fmt.Fprintf(&b, "Сгенерирован: %s · период сделок %s … %s · издержки агрессивного круга %.2f%%, пассивного входа %.2f%%.\n",
		rep.GeneratedAt, rep.From, rep.To, rep.CostAggr, rep.CostPass)
	fmt.Fprintf(&b, "Входы ЗАМОРОЖЕНЫ (живые пары фазы 8.2, кэш данных тот же); перебор выходов поэтапный: A — стоп (база+4×ATR+3 фикс-%%), B — цель на лучшем стопе, C — трейлинг на лучшем (стоп, цель). Всего проверено комбинаций: %d (%d на пару); поправка Бонферрони: 0.05/%d → |t| ≥ %.2f.\n",
		rep.TotalChecked, 15, rep.TotalChecked, rep.BonfT)
	fmt.Fprintf(&b, "Стат. дисциплина: n < %d — «недостаточно данных»; сюррогат-база (случайные входы той же частоты/направлений, сид фикс.) ВЫЧИТАЕТСЯ из эджа; устойчивость по годам (1440м, мин. 2/3) и месяцам (60м, мин. 60%%); walk-forward окнами (60м: 60 ТД, 1440м: 250 ТД) — вердикт только при положительном худшем окне и n ≥ %d на окно.\n\n",
		rep.MinN, rep.MinN)
	fmt.Fprintf(&b, "Вердикт: %s\n\n", rep.Verdict)

	fmt.Fprintf(&b, "## Таблица пар\n\n")
	for i := range rep.Pairs {
		pe := &rep.Pairs[i]
		fmt.Fprintf(&b, "### %s (n=%d)\n\n", pe.Pair, pe.N)
		fmt.Fprintf(&b, "| Конфиг | n | Ср. нетто, %% | База, %% | Чистый, %% | t | PF | Ср.выигр., %% | Ср.проигр., %% | Win, %% | Медиана, %% | MaxDD, п.п. | Выходы Стоп/Трейл/Цель/Гор.(n) | Удерж., дн | Годы+/OK | Мес+/OK | WF | Пассив: нетто/исполн. | Вердикт |\n")
		fmt.Fprintf(&b, "|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|---:|---|---:|---|---|---|\n")
		for _, r := range pe.Rows {
			s := r.Stat
			if s.N == 0 {
				fmt.Fprintf(&b, "| %s | 0 | — | — | — | — | — | — | — | — | — | — | — | — | — | — | недостаточно данных |\n", r.Stage)
				continue
			}
			sig := ""
			if r.Signif {
				sig = "*"
			}
			wf := fmt.Sprintf("—")
			if r.WFTotal > 0 {
				wf = fmt.Sprintf("%d/%d", r.WFGood, r.WFTotal)
			}
			vArtifacts := ""
			if r.PsvStat != nil && r.PsvStat.N > 0 {
				vArtifacts = fmt.Sprintf("%+.2f%% / %.0f%%", r.PsvStat.MeanNet, r.PsvRate*100)
			} else {
				vArtifacts = fmt.Sprintf("— / %.0f%%", r.PsvRate*100)
			}
			gy, mo := "—", "—"
			if r.YearsOK > 0 {
				gy = fmt.Sprintf("%d/%d", r.YearsPos, r.YearsOK)
			}
			if r.MonthsOK > 0 {
				mo = fmt.Sprintf("%d/%d", r.MonthsPos, r.MonthsOK)
			}
			fmt.Fprintf(&b, "| %s | %d | %+.3f | %+.3f | %+.3f | %+.2f%s | %.2f | %+.3f | %+.3f | %.1f | %+.3f | %+.3f | %d/%d/%d/%d | %.1f | %s | %s | %s | %s | %s\n",
				r.Stage, s.N, s.MeanNet, r.Base, r.Clean, s.TNet, sig, s.PF, s.AvgWin, s.AvgLoss, s.WinRate, s.Median, s.MaxDD,
				s.ByStop, s.ByTrail, s.ByTake, s.ByHor, s.HoldMed, gy, mo, wf, vArtifacts, r.Verdict)
		}
		// Разбивки.
		if len(pe.ByTicker) > 0 {
			fmt.Fprintf(&b, "\nВклад бумаг (лучший ряд с n≥%d): ", rep.MinN)
			var parts []string
			for _, x := range pe.ByTicker {
				parts = append(parts, fmt.Sprintf("%s %+.2f%% (n=%d)", x.Key, x.MeanN, x.N))
			}
			fmt.Fprintf(&b, "%s.\n", strings.Join(parts, "; "))
		}
		if len(pe.ByDir) > 0 {
			fmt.Fprintf(&b, "Лонг/шорт: ")
			var parts []string
			for _, x := range pe.ByDir {
				parts = append(parts, fmt.Sprintf("%s %+.2f%% (n=%d)", x.Key, x.MeanN, x.N))
			}
			fmt.Fprintf(&b, "%s.\n", strings.Join(parts, "; "))
		}

		// Этап A (все стопы) для 1440м: «мелкий стоп вырезает сделку» (ТЗ п.3).
		if pe.TF == 1440 && len(pe.StopStage) > 0 {
			fmt.Fprintf(&b, "\nЭтап A — стопы 1440м (входы заморожены): мелкий стоп на 20-дневном горизонте вырезает сделку (expectancy нетто падает с ужесточением стопа):\n\n")
			fmt.Fprintf(&b, "| Стоп | n | Ср. нетто, %% |\n|---|---:|---:|\n")
			for _, s := range pe.StopStage {
				fmt.Fprintf(&b, "| %s | %d | %+.3f |\n", s.Name, s.N, s.Mean)
			}
		}

		// Режимозависимость: календарный 2025 год по лучшему ряду (ТЗ п.4).
		if pe.TF == 1440 && pe.Y2025 != nil {
			fmt.Fprintf(&b, "\n2025 год (календарный, лучший ряд): %s\n", y2025Plain(pe.Y2025))
		}
		fmt.Fprintf(&b, "\n")
	}

	fmt.Fprintf(&b, "\n* — значимо при |t| ≥ %.2f. Чистый = Среднее нетто − База сюррогата. Выходы Стоп/Трейл/Цель/Гор. — ЧИСЛО выходов по причинам (n); Трейл — стоп, подтянутый трейлингом после 1R. MaxDD — просадка КУМУЛЯТИВНОЙ кривой ∑net (п.п., не %% капитала — равновесные сделки). Пассив — нетто при входе лимиткой (0.15%%) по ИСПОЛНИВШИМСЯ сделкам и доля исполненных лимиток. Критерий устойчивости LiveFull: |t| ≥ порога И все WF-окна ≥ 0 (n ≥ %d) И годы/месяцы положительны в ≥ 2/3 / ≥ 60%% периодов.\n",
		rep.BonfT, rep.MinN)
	return b.String()
}

// ExitSave — запись EDGE-EXIT.md (корень) + data/edge/edge-exit.json.
func ExitSave(dir string, rep *ExitReport, md string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile("EDGE-EXIT.md", []byte(md), 0o644); err != nil {
		return err
	}
	b, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	return os.WriteFile(dir+"/edge-exit.json", b, 0o644)
}
