package edge

// Файл tflong_report.go — Фаза 8.2 аудита: сборка и рендер отчёта EDGE-TF.md.
// Отчёт несёт численную дисциплину фазы: (1) вердикты «недостаточно данных» при
// n < MinTFLongN; (2) порог значимости |t| ≥ TFLongTThr (Bonferroni на 36
// проверок); (3) сюррогат-контроль методики; (4) сводка живых пар, разбивка по
// тикерам и устойчивость по календарным годам (для 1440м — минимум 2/3 лет
// положительных); (5) целостность данных (пропуски/нулевые объёмы/гэпы —
// фиксируются, не «латаются»).

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// TFIntegrity — целостность сырых данных по тикеру: что зафиксировано, а не
// поправлено.
type TFIntegrity struct {
	Ticker       string  `json:"ticker"`
	Days         int     `json:"days"`         // торговых дней с барами
	Bars         int     `json:"bars"`         // всего баров
	ZeroVol      int     `json:"zeroVol"`      // баров с нулевым объёмом (для дневного — неторговые)
	WideGaps     int     `json:"wideGaps"`     // |ret| от prev close > 10% (кандидаты дивиденд/сплит)
	MaxGapPct    float64 `json:"maxGapPct"`    // крупнейший разрыв, %
	MissingBdays int     `json:"missingBdays"` // будних календарных дней без баров (праздники — ожидаемы)
	FirstDate    string  `json:"first"`
	LastDate     string  `json:"last"`
}

// TFLongReport — полный отчёт фазы 8.2.
type TFLongReport struct {
	GeneratedAt string          `json:"generatedAt"`
	TF          int             `json:"tf"` // 60 или 1440
	From        string          `json:"from,omitempty"`
	To          string          `json:"to,omitempty"`
	Tickers     int             `json:"tickers"`
	Horizons    []TFLongHorizon `json:"horizons"`
	BonfT       float64         `json:"bonferroniT"` // объявленный порог |t|
	MinN        int             `json:"minN"`
	CostAggr    float64         `json:"costAggr"` // % на круг
	CostPass    float64         `json:"costPass"`
	Rows        []TFLongRow     `json:"rows"`
	Signals     int             `json:"signals"`   // точек срабатываний всего
	Surrogate   []TFLongStat    `json:"surrogate"` // сюррогат по горизонтам
	Integrity   []TFIntegrity   `json:"integrity"`
	LiveN       int             `json:"liveN"` // живых пар (mean≥0.30 ∧ |t|≥порог ∧ net≥0)
	Verdict     string          `json:"verdict"`
	ByTicker    []TFLongByKey   `json:"byTicker"` // вклад бумаг (самый длинный горизонт)
	ByYear      []TFLongByKey   `json:"byYear"`   // устойчивость по годам (1440м)
	YearFrac    float64         `json:"yearFrac"` // доля лет с положительным Mean (среди лет с n≥MinN)
	YearStable  bool            `json:"yearStable"`
}

// IntegrityOf — сводка целостности по одному тикеру (только наблюдение).
func IntegrityOf(ticker string, cs []moex.Candle, from, to time.Time) TFIntegrity {
	it := TFIntegrity{Ticker: ticker, Bars: len(cs)}
	if len(cs) == 0 {
		return it
	}
	msk := time.FixedZone("MSK", 3*60*60)
	days := map[string]bool{}
	prevClose := 0.0
	for _, c := range cs {
		days[c.Begin.In(msk).Format("2006-01-02")] = true
		if c.Volume == 0 {
			it.ZeroVol++
		}
		if prevClose > 0 {
			g := (c.Close/prevClose - 1) * 100
			if g > it.MaxGapPct {
				it.MaxGapPct = g
			}
			if g < -it.MaxGapPct {
				it.MaxGapPct = g
			}
			if g > 10 || g < -10 {
				it.WideGaps++
			}
		}
		prevClose = c.Close
	}
	it.Days = len(days)
	it.FirstDate = cs[0].Begin.In(msk).Format("2006-01-02")
	it.LastDate = cs[len(cs)-1].Begin.In(msk).Format("2006-01-02")
	// Пропуски будней от первого до последнего торгового дня.
	for d := cs[0].Begin.In(msk); !d.After(cs[len(cs)-1].Begin.In(msk)); d = d.AddDate(0, 0, 1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		if !days[d.Format("2006-01-02")] {
			it.MissingBdays++
		}
	}
	return it
}

// liveRow — считается ли пара «живой»: значимый положительный ЧИСТЫЙ эдж
// (относительно рыночной базы) после издержек.
func liveRow(r TFLongRow) bool {
	return r.Close.N >= MinTFLongN && math_abs(r.Close.T) >= TFLongTThr &&
		r.Close.Mean-r.Bench >= VerdictLiving && r.NetAggr >= 0
}

func math_abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// TFLongVerdict — сводная строка вердикта по таблице.
func TFLongVerdict(rows []TFLongRow) (int, string) {
	live, border, dead, nd := 0, 0, 0, 0
	var liveNames []string
	for _, r := range rows {
		switch {
		case liveRow(r):
			live++
			liveNames = append(liveNames, fmt.Sprintf("%s/%s/%s", r.Strat, rtfName(r.TF), r.Horizon))
		case r.Verdict == "недостаточно данных":
			nd++
		case r.Verdict == "мёртв":
			dead++
		default:
			border++
		}
	}
	switch {
	case live == 0 && len(rows) == 0:
		return 0, "нет данных"
	case live > 0:
		return live, "живых пар: " + fmt.Sprintf("%d", live) + " — " + strings.Join(liveNames, ", ")
	case border > 0:
		return 0, "живых нет; на грани: " + fmt.Sprintf("%d", border) + ", мёртвых: " + fmt.Sprintf("%d", dead)
	default:
		return 0, "живых нет; мёртвых: " + fmt.Sprintf("%d", dead) + ", недостаточно данных: " + fmt.Sprintf("%d", nd)
	}
}

func rtfName(tf int) string {
	if tf == 60 {
		return "60м"
	}
	return "1440м"
}

// RenderTFLongMarkdown — текст EDGE-TF.md.
func RenderTFLongMarkdown(rep *TFLongReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# EDGE-TF — эдж сигнального слоя на старших ТФ (60м/1440м)\n\n")
	fmt.Fprintf(&b, "Сгенерирован: %s · ТФ %dм · бумаг %d · период %s … %s\n",
		rep.GeneratedAt, rep.TF, rep.Tickers, rep.From, rep.To)
	fmt.Fprintf(&b, "Горизонты: %s\n", horizStr(rep.Horizons))
	fmt.Fprintf(&b, "Стат. дисциплина: минимум срабатываний %d (меньше — «недостаточно данных»);\n"+
		"порог значимости |t| ≥ %.2f (Bonferroni p < 0.05/36 ≈ 0.0014; 12 стратегий × 2 ТФ × 3 горизонта).\n",
		rep.MinN, rep.BonfT)
	fmt.Fprintf(&b, "Издержки (execution.Default): агрессивный круг %.2f%%, пассивный вход %.2f%%.\n",
		rep.CostAggr, rep.CostPass)
	fmt.Fprintf(&b, "Вердикт, %s\n\n", rep.Verdict)

	// Таблица.
	fmt.Fprintf(&b, "| Стратегия | Горизонт | n | Среднее, %% | База, %% | Медиана, %% | t | Доля+, %% | Худший путь, %% | Чистый (ср.−база) − изд. агр., %% | Вердикт |\n")
	fmt.Fprintf(&b, "|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|\n")
	for _, r := range rep.Rows {
		sig := ""
		if r.Signif {
			sig = "*"
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %+.3f | %+.3f | %+.3f | %+.2f%s | %.1f | %+.3f | %+.2f | %s |\n",
			r.Strat, r.Horizon, r.Close.N, r.Close.Mean, r.Bench, r.Close.Median, r.Close.T, sig, r.Close.Pct,
			r.Worst.Mean, r.NetAggr, r.Verdict)
	}
	fmt.Fprintf(&b, "\n* — значимо при |t| ≥ %.2f. Среднее — брутто; База — средний форвард СЛУЧАЙНОГО входа той же частоты/направлений на том же горизонте (рыночный дрейф, сюррогат); Чистый = (Среднее − База) − издержки. Худший путь — форвард по экстремальной точке внутри горизонта (информационно).\n", rep.BonfT)

	// Сюррогат (рыночная база по горизонтам).
	if len(rep.Surrogate) > 0 {
		fmt.Fprintf(&b, "\n## Сюррогат-контроль — рыночная база (рандомизированные входы той же частоты/направлений)\n\n")
		for h, s := range rep.Surrogate {
			fmt.Fprintf(&b, "Горизонт %s: n=%d, среднее %+.3f%%, t=%+.2f — %s\n",
				rep.Horizons[h].Name, s.N, s.Mean, s.T,
				map[bool]string{true: "база ≈ 0 (дрейфа рынка на горизонте нет)", false: "база ненулевая: дрейф рынка на горизонте учтён в колонке «База» и вычтен из эджа"}[math_abs(s.T) >= rep.BonfT])
		}
		fmt.Fprintf(&b, "\nЭдж стратегий считается ОТНОСИТЕЛЬНО базы (колонка «Чистый»): ненулевая база — рыночный дрейф, а не методический эдж.\n")
	}

	// Вклад бумаг (самый длинный горизонт).
	if len(rep.ByTicker) > 0 {
		fmt.Fprintf(&b, "\n## Вклад бумаг (горизонт %s)\n\n", rep.Horizons[len(rep.Horizons)-1].Name)
		fmt.Fprintf(&b, "| Тикер | n | Среднее, %% | t | Доля+, %% |\n|---|---:|---:|---:|---:|\n")
		for _, x := range rep.ByTicker {
			if x.Stat.N < MinTFLongN {
				continue
			}
			fmt.Fprintf(&b, "| %s | %d | %+.3f | %+.2f | %.1f |\n", x.Key, x.Stat.N, x.Stat.Mean, x.Stat.T, x.Stat.Pct)
		}
	}

	// Устойчивость по годам (дневной ТФ).
	if len(rep.ByYear) > 0 {
		fmt.Fprintf(&b, "\n## Устойчивость по календарным годам (горизонт %s)\n\n", rep.Horizons[len(rep.Horizons)-1].Name)
		fmt.Fprintf(&b, "| Год | n | Среднее, %% | t | Доля+, %% |\n|---|---:|---:|---:|---:|\n")
		for _, x := range rep.ByYear {
			fmt.Fprintf(&b, "| %s | %d | %+.3f | %+.2f | %.1f |\n", x.Key, x.Stat.N, x.Stat.Mean, x.Stat.T, x.Stat.Pct)
		}
		fmt.Fprintf(&b, "\nДоля лет с положительным средним (среди лет с n≥%d): %.0f%% — критерий «эдж в минимум 2/3 лет»: %s\n",
			rep.MinN, rep.YearFrac*100, map[bool]string{true: "ВЫПОЛНЕН", false: "НЕ выполнен"}[rep.YearStable])
	}

	// Целостность данных.
	if len(rep.Integrity) > 0 {
		fmt.Fprintf(&b, "\n## Целостность данных (фиксация, без «латания»)\n\n")
		fmt.Fprintf(&b, "| Тикер | Дней | Баров | Нулевых объёмов | Разрывов >10%% | Макс. разрыв, %% | Пропусков будней |\n|---|---:|---:|---:|---:|---:|---:|\n")
		for _, it := range rep.Integrity {
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %+.1f | %d |\n",
				it.Ticker, it.Days, it.Bars, it.ZeroVol, it.WideGaps, it.MaxGapPct, it.MissingBdays)
		}
		fmt.Fprintf(&b, "\nПропуски будней — праздничные/неторговые дни MOEX (ожидаемы); разрывы >10%% — кандидаты на дивидендные гэпы (не корректировались).\n")
	}

	return b.String()
}

func horizStr(hs []TFLongHorizon) string {
	var parts []string
	for _, h := range hs {
		parts = append(parts, fmt.Sprintf("%s (%d дн)", h.Name, h.Days))
	}
	return strings.Join(parts, ", ")
}

// TFLongSave — запись EDGE-TF.md (корень) + data/edge/edge-tf-<ТФ>.json.
// Секции по каждому ТФ хранятся отдельно (edge-tf-<tf>.md) и собираются в
// ЕДИНЫЙ EDGE-TF.md: прогон 1440м не теряет результаты 60м и наоборот
// (повторный заголовок второй секции понижается до H2).
func TFLongSave(dir string, rep *TFLongReport, md string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	secPath := fmt.Sprintf("%s/edge-tf-%d.md", dir, rep.TF)
	if err := os.WriteFile(secPath, []byte(md), 0o644); err != nil {
		return err
	}
	var b strings.Builder
	for _, tf := range []int{60, 1440} {
		b2, err := os.ReadFile(fmt.Sprintf("%s/edge-tf-%d.md", dir, tf))
		if err != nil {
			continue
		}
		s := string(b2)
		if b.Len() > 0 {
			if i := strings.IndexByte(s, '\n'); i >= 0 && strings.HasPrefix(s, "# ") {
				s = "## " + s[2:] // повторный H1 → H2
			}
			s = "\n---\n\n" + s
		}
		b.WriteString(s)
	}
	if b.Len() == 0 {
		b.WriteString(md)
	}
	if err := os.WriteFile("EDGE-TF.md", []byte(b.String()), 0o644); err != nil {
		return err
	}
	j, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	// Один JSON на ТФ — прогон 60м не затирает данные 1440м и наоборот.
	return os.WriteFile(fmt.Sprintf("%s/edge-tf-%d.json", dir, rep.TF), j, 0o644)
}

// SortRows — строки таблицы: живые/на грани/мёртвые, внутри по чистому эджу
// (относительно рыночной базы).
func SortRows(rows []TFLongRow) {
	sort.Slice(rows, func(i, j int) bool {
		lv := liveRow(rows[i])
		lj := liveRow(rows[j])
		if lv != lj {
			return lv
		}
		return rows[i].Close.Mean-rows[i].Bench > rows[j].Close.Mean-rows[j].Bench
	})
}
