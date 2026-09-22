package aistrat

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TakeProfit — одна точка фиксации прибыли (тейк-профит) по открытому лонгу:
// свинг-хай в пределах горизонта после точки входа, где можно выгодно продать.
type TakeProfit struct {
	Time  time.Time `json:"time"`
	Price float64   `json:"price"`
}

// LabeledBar — размеченный бар (Блок 2): сырые данные + целевая метка + максим. выигрыш.
type LabeledBar struct {
	BarRecord
	Target      int          // 1=покупка, -1=продажа(шорт), 0=hold
	GainPct     float64      // гипотетическая максимальная прибыль бар-точки (для отчёта/топ-10)
	ExitTime    time.Time    `json:"exit_time,omitempty"`    // у покупки: время наилучшего свинг-хая (точка фиксации прибыли)
	ExitPrice   float64      `json:"exit_price,omitempty"`   // у покупки: цена лучшего хая, где фиксируем прибыль
	TakeProfits []TakeProfit `json:"take_profits,omitempty"` // у покупки: ВСЕ выгодные свинг-хаи (кандидаты в тейк-профит)
}

// DayAnalyzer — Блок 2. Пост-анализ прошедшего дня и разметка целевых точек:
//   - загружает сырые бары за день (из DataRecorder),
//   - для каждого бара определяет была ли это оптимальная точка покупки/продажи
//     по правилам ТЗ (рост/падение ≥ X% за N баров без промежуточного отката > Y%),
//   - копит размеченные данные в накопительный датасет,
//   - формирует текстовый отчёт по дню и топ-10 гипотетических сделок.
type DayAnalyzer struct {
	cfg  Config
	rec  *DataRecorder
	log  func(string)
	sect map[string]string // тикер → сектор (для отчёта; nil — "неизвестно")
}

// NewDayAnalyzer создаёт анализатор дня.
func NewDayAnalyzer(cfg Config, rec *DataRecorder, log func(string)) *DayAnalyzer {
	if log == nil {
		log = func(string) {}
	}
	return &DayAnalyzer{cfg: cfg, rec: rec, log: log}
}

// SetSectors передаёт карту тикер→сектор для распределения в отчёте (необязательно).
func (a *DayAnalyzer) SetSectors(m map[string]string) { a.sect = m }

// AnalyzeDay (analyze_day) — полный анализ одного дня: разметка, датасет, отчёт.
// Возвращает сводку (кол-во точек покупки/продажи).
func (a *DayAnalyzer) AnalyzeDay(day time.Time) (DaySummary, error) {
	data, err := a.rec.getDayData(day)
	if err != nil {
		return DaySummary{}, err
	}
	labeled := a.LabelBars(data)
	if err := a.AppendToDataset(labeled); err != nil {
		a.log(fmt.Sprintf("[aistrat] WARN датасет %s: %v", day.Format("2006-01-02"), err))
	}
	rep := a.generateReport(day, labeled)
	dir, derr := a.cfg.Dir("reports")
	if derr == nil {
		path := filepath.Join(dir, day.Format("2006-01-02")+".txt")
		_ = os.WriteFile(path, []byte(rep), 0o644)
	}
	a.log(fmt.Sprintf("[aistrat] анализ дня %s: %d точек покупки / %d продажи по %d тикерам",
		day.Format("2006-01-02"), countTarget(labeled, TargetBuy), countTarget(labeled, TargetSell), distinctTickers(labeled)))

	var s DaySummary
	s.Date = day.Format("2006-01-02")
	seen := map[string]bool{}
	for _, lb := range labeled {
		seen[lb.Ticker] = true
		if lb.Target == TargetBuy {
			s.BuyPoints++
		} else if lb.Target == TargetSell {
			s.SellPoints++
		}
	}
	s.Tickers = len(seen)
	s.Bars = len(labeled)
	return s, nil
}

// LabelBars (label_bars) — разметка целевых точек по всем тикерам дня.
func (a *DayAnalyzer) LabelBars(data []BarRecord) []LabeledBar {
	lb := a.cfg.Labeling
	// Группируем бары по тикеру (getDayData уже сортирует по времени внутри тикера).
	byTicker := map[string][]BarRecord{}
	order := []string{}
	for _, r := range data {
		if _, ok := byTicker[r.Ticker]; !ok {
			order = append(order, r.Ticker)
		}
		byTicker[r.Ticker] = append(byTicker[r.Ticker], r)
	}
	var out []LabeledBar
	for _, t := range order {
		bars := byTicker[t]
		for i := range bars {
			trg, gain := a.labelAt(bars, i, lb)
			if trg == TargetHold {
				continue // hold-бары пропускаем из обучающей выборки (борьба с дисбалансом
				// отложена на уровень модели — здесь не раздуваем датасет нейтральными точками)
			}
			out = append(out, LabeledBar{BarRecord: bars[i], Target: trg, GainPct: gain})
		}
	}
	return out
}

// labelAt — разметка одного бара в зависимости от режима cfg.Labeling.Mode:
//   - "pivot" (по умолчанию): свинг-разметка — покупаем в локальных минимумах,
//     продаём в локальных максимумах (много точек покупки/продажи, ловим разницу
//     между свингами);
//   - "clean": прежний детектор «чистого хода» — точка оптимального входа, когда
//     за горизонт цена прошла X% без промежуточной просадки >Y%.
func (a *DayAnalyzer) labelAt(bars []BarRecord, i int, lb Labeling) (target int, gain float64) {
	if lb.Mode == "pivot" {
		// Горизонт оценки входа — ВЕСЬ остаток дня (а не только LookaheadBars≈1 час):
		// захватываем «медленные, но большие» развороты (напр. свежий минимум 13:51,
		// который дотянул до +0.5% лишь к 18:00). Согласовано с поиском выходов
		// (attachExits), который тоже смотрит до конца дня.
		return pivotLabel(bars, i, lb.MinProfitPct, len(bars), lb.PivotWindow)
	}
	return labelBar(bars, i, lb.MinProfitPct, lb.MaxDrawdownPct, lb.LookaheadBars)
}

// pivotLabel — свинг-разметка. Точка BUY, если бар делает НОВЫЙ минимум за
// предыдущие w баров («свежий» лоу) и цена после этого выросла ≥x% в пределах
// горизонта n; точка SELL — зеркально для нового максимума. Даёт много покупок
// и продаж, захватывающих колебания цены между свингами (купил в лоу → продал в хай).
func pivotLabel(bars []BarRecord, i int, x float64, n, w int) (target int, gain float64) {
	if len(bars) == 0 {
		return TargetHold, 0
	}
	if w <= 0 {
		w = 2
	}
	cur := bars[i].Bar.Close
	if cur <= 0 {
		return TargetHold, 0
	}
	// «Свежий» экстремум: Low бара — новый минимум за предыдущие окна w баров (то же для High).
	lo := i - w
	if lo < 0 {
		lo = 0
	}
	prevLo, prevHi := bars[i].Bar.Low, bars[i].Bar.High
	for j := lo; j <= i; j++ {
		if bars[j].Bar.Low < prevLo {
			prevLo = bars[j].Bar.Low
		}
		if bars[j].Bar.High > prevHi {
			prevHi = bars[j].Bar.High
		}
	}
	freshLow := bars[i].Bar.Low <= prevLo+1e-9
	freshHigh := bars[i].Bar.High >= prevHi-1e-9
	// Будущий экстремум в пределах горизонта n.
	last := i + n
	if last > len(bars) {
		last = len(bars)
	}
	futHi, futLo := -1e18, 1e18
	for j := i + 1; j < last; j++ {
		if bars[j].Bar.High > futHi {
			futHi = bars[j].Bar.High
		}
		if bars[j].Bar.Low < futLo {
			futLo = bars[j].Bar.Low
		}
	}
	if freshLow && futHi >= cur*(1+x/100) {
		return TargetBuy, (futHi/cur - 1) * 100
	}
	if freshHigh && futLo <= cur*(1-x/100) {
		return TargetSell, (cur/futLo - 1) * 100
	}
	return TargetHold, 0
}

// labelBar решает, была ли точка i оптимальной для покупки/продажи по правилам ТЗ.
func labelBar(bars []BarRecord, i int, x, y float64, n int) (target int, gain float64) {
	if n <= 0 {
		n = 12
	}
	last := i + n
	if last > len(bars) {
		last = len(bars)
	}
	if last <= i {
		return TargetHold, 0
	}
	cur := bars[i].Bar.Close
	if cur <= 0 {
		return TargetHold, 0
	}
	// Ищем максимум и минимум будущих баров (по High/Low) до горизонта last.
	var hi, lo float64
	hi, lo = -1e18, 1e18
	for j := i + 1; j < last; j++ {
		if bars[j].Bar.High > hi {
			hi = bars[j].Bar.High
		}
		if bars[j].Bar.Low > 0 && bars[j].Bar.Low < lo {
			lo = bars[j].Bar.Low
		}
	}
	// Покупка: рост ≥ X% без промежуточного падения > Y%.
	upTh := cur * (1 + x/100)
	downTh := cur * (1 - y/100)
	if hi >= upTh && lo >= downTh {
		gain = (hi/cur - 1) * 100
		return TargetBuy, gain
	}
	// Продажа: падение ≥ X% без промежуточного роста > Y%.
	downT := cur * (1 - x/100)
	upT := cur * (1 + y/100)
	if lo <= downT && hi <= upT {
		gain = (cur/lo - 1) * 100
		return TargetSell, gain
	}
	return TargetHold, 0
}

// AppendToDataset (append_to_dataset) — добавляет размеченные бары в накопительный датасет.
// Формат строки: <encodeLine бара> + TAB + target. Точки раскладываются по подкаталогам
// как у raw: labeled/<год>/<мес>/<день>/<ticker>.txt (тикер следует из имени файла).
func (a *DayAnalyzer) AppendToDataset(labeled []LabeledBar) error {
	type fs struct {
		f    *os.File
		seen map[string]bool // тикер+"\x00"+время — уже записанные бары файла (анти-дубликаты)
	}
	bufs := map[string]*fs{}
	var order []string
	getF := func(p, ticker string) (*fs, error) {
		if st, ok := bufs[p]; ok {
			return st, nil
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, err
		}
		st := &fs{f: f, seen: map[string]bool{}}
		// Собираем уже записанные бары файла, чтобы повторная разметка того же дня
		// (CloseDay после рестарта/повторного запуска) НЕ задваивала строки на диске.
		if b, rerr := os.ReadFile(p); rerr == nil {
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimRight(line, "\n")
				if strings.TrimSpace(line) == "" {
					continue
				}
				if tab := strings.LastIndexByte(line, '\t'); tab >= 0 {
					if rec, ok := decodeLine(ticker, line[:tab]); ok {
						st.seen[ticker+"\x00"+rec.Bar.Time.Format(time.RFC3339Nano)] = true
					}
				}
			}
		}
		bufs[p] = st
		order = append(order, p)
		return st, nil
	}
	for _, lb := range labeled {
		if lb.Ticker == "" {
			continue // точка без тикера неразличима по файловой структуре — пропускаем
		}
		p, err := a.labeledPath(lb.BarRecord)
		if err != nil {
			return err
		}
		st, err := getF(p, lb.Ticker)
		if err != nil {
			return err
		}
		key := lb.Ticker + "\x00" + lb.Bar.Time.Format(time.RFC3339Nano)
		if st.seen[key] {
			continue // бар уже размечен в этом файле — не добавляем повторно
		}
		st.seen[key] = true
		line := encodeLine(lb.BarRecord)
		line = strings.TrimRight(line, "\n") + fmt.Sprintf("\t%d\n", lb.Target)
		if _, err := st.f.WriteString(line); err != nil {
			return err
		}
	}
	for _, p := range order {
		_ = bufs[p].f.Close()
	}
	return nil
}

// WriteAllToDataset — пересоздаёт размеченный датасет с нуля из заданных точек:
// чистит все подкаталоги labeled/ и записывает точки заново по
// labeled/<год>/<мес>/<день>/<ticker>.txt (без дубликатов). Используется принудительной
// переразметкой всех сырых данных.
func (a *DayAnalyzer) WriteAllToDataset(labeled []LabeledBar) error {
	dir, err := a.cfg.Dir("labeled")
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return a.AppendToDataset(labeled)
}

// labeledPath возвращает файл точки в labeled/<год>/<мес>/<день>/<ticker>.txt —
// та же структура подкаталогов, что и у сырых баров в raw/.
func (a *DayAnalyzer) labeledPath(rec BarRecord) (string, error) {
	dir, err := a.cfg.Dir("labeled")
	if err != nil {
		return "", err
	}
	t := rec.Bar.Time
	return filepath.Join(dir, t.Format("2006"), t.Format("01"), t.Format("02"), rec.Ticker+".txt"), nil
}

// DaySummary — сводка анализа дня (для UI/log).
type DaySummary struct {
	Date       string
	Tickers    int
	Bars       int
	BuyPoints  int
	SellPoints int
}

// generateReport (generate_report) — текстовый отчёт по дню (Блок 2.4).
func (a *DayAnalyzer) generateReport(day time.Time, labeled []LabeledBar) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "AI-модуль: отчёт за %s\n", day.Format("2006-01-02"))
	fmt.Fprintf(&sb, "Настройки разметки: min_profit=%.1f%%, max_drawdown=%.1f%%, lookahead=%d баров\n",
		a.cfg.Labeling.MinProfitPct, a.cfg.Labeling.MaxDrawdownPct, a.cfg.Labeling.LookaheadBars)
	fmt.Fprintf(&sb, "%s\n", strings.Repeat("=", 60))

	buy := map[string]int{}
	sell := map[string]int{}
	sectBuy := map[string]int{}
	var top []LabeledBar
	for _, lb := range labeled {
		if lb.Target == TargetBuy {
			buy[lb.Ticker]++
			if a.sect != nil {
				sectBuy[a.sect[lb.Ticker]]++
			}
		} else if lb.Target == TargetSell {
			sell[lb.Ticker]++
		}
		top = append(top, lb)
	}
	fmt.Fprintf(&sb, "Тикеров обработано: %d\n", distinctTickers(labeled))
	// Распределение по тикерам.
	fmt.Fprintf(&sb, "\nТочки покупки по тикерам:\n")
	for t, n := range buy {
		fmt.Fprintf(&sb, "  %s: %d\n", t, n)
	}
	fmt.Fprintf(&sb, "Точки продажи по тикерам:\n")
	for t, n := range sell {
		fmt.Fprintf(&sb, "  %s: %d\n", t, n)
	}
	if len(sectBuy) > 0 {
		fmt.Fprintf(&sb, "\nРаспределение покупок по секторам:\n")
		for s, n := range sectBuy {
			fmt.Fprintf(&sb, "  %s: %d\n", s, n)
		}
	}
	// Топ-10 наиболее прибыльных гипотетических сделок.
	sort.Slice(top, func(i, j int) bool { return top[i].GainPct > top[j].GainPct })
	fmt.Fprintf(&sb, "\nТоп-10 гипотетических сделок (по достигнутой прибыли):\n")
	for i, lb := range top {
		if i >= 10 {
			break
		}
		side := "покупка"
		if lb.Target == TargetSell {
			side = "продажа"
		}
		fmt.Fprintf(&sb, "  %2d. %s %-6s %s  gain≈%+.2f%%\n", i+1, side, lb.Ticker,
			lb.Bar.Time.Format("15:04"), lb.GainPct)
	}
	return sb.String()
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// countTarget считает бары с заданной целевой меткой.
func countTarget(ls []LabeledBar, tgt int) int {
	n := 0
	for _, l := range ls {
		if l.Target == tgt {
			n++
		}
	}
	return n
}

// distinctTickers считает число уникальных тикеров в списке.
func distinctTickers(ls []LabeledBar) int {
	m := map[string]bool{}
	for _, l := range ls {
		m[l.Ticker] = true
	}
	return len(m)
}
