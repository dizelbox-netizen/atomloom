package aistrat

import (
	"fmt"
	"math"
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
		if lb.Mode != "pivot" {
			// Прежний путь (режим "clean"): независимые точки без анализа пар.
			for i := range bars {
				trg, gain := a.labelAt(bars, i, lb)
				if trg == TargetHold {
					continue
				}
				if trg == TargetBuy && !knifeBuyOK(bars, i, a.cfg.Reversal) {
					continue
				}
				out = append(out, LabeledBar{BarRecord: bars[i], Target: trg, GainPct: gain})
			}
			continue
		}
		// Пары «покупка→продажа» (pivot): собираем кандидатов — покупки во впадинах,
		// продажи в вершинах, — затем строим ОПТИМАЛЬНУЮ чередующуюся цепочку пар:
		// BUY→SELL→BUY→SELL… начиная с BUY, следующая пара строго после предыдущей
		// (время buy_i < sell_i < buy_{i+1}). Не больше MaxPointsPerDay пар — это и есть
		// потолок «не более N каждого»: N покупок и N продаж.
		buys, sells := a.pairCandidates(bars, lb)
		out = append(out, optimalPairs(buys, sells, lb.MaxPointsPerDay, lb.MinPairProfitPct)...)
	}
	return out
}

// pairCandidates собирает кандидатов пары «купил→продал» за день (покупки и продажи в
// хронологическом порядке):
//   - BUY: бар — ЛОКАЛЬНАЯ ВПАДИНА (новый минимум за окно pivot_window баров в обе стороны)
//     и впереди апсайд ≥ MinProfitPct (есть куда расти); на покупки действует правило
//     трёх минимумов (падающий нож — только после MinMinima впадин, см. knifeBuyOK);
//   - SELL: бар — ЛОКАЛЬНАЯ ВЕРШИНА (новый максимум за окно в обе стороны) — точка продажи/
//     выхода из лонга. Будущего падения для кандидата НЕ требуем: выгодность пары (сколько
//     заработали на разнице покупка-продажа) решает связка с покупкой в optimalPairs.
func (a *DayAnalyzer) pairCandidates(bars []BarRecord, lb Labeling) (buys, sells []LabeledBar) {
	w := lb.PivotWindow
	if w <= 0 {
		w = 2
	}
	lo := lb.LookaheadBars
	if lo <= 0 {
		lo = 12
	}
	n := len(bars)
	for i := 0; i < n; i++ {
		close := bars[i].Bar.Close
		if close <= 0 {
			continue
		}
		loI := i - w
		if loI < 0 {
			loI = 0
		}
		hiI := i + w
		if hiI >= n {
			hiI = n - 1
		}
		minLo, maxHi := bars[i].Bar.Low, bars[i].Bar.High
		for j := loI; j <= hiI; j++ {
			if bars[j].Bar.Low < minLo {
				minLo = bars[j].Bar.Low
			}
			if bars[j].Bar.High > maxHi {
				maxHi = bars[j].Bar.High
			}
		}
		// Будущий максимум и минимум за горизонт (для апсайда покупки и отдачи продажи).
		futMax, futMin := close, close
		last := i + lo + 1
		if last > n {
			last = n
		}
		for j := i + 1; j < last; j++ {
			if bars[j].Bar.High > futMax {
				futMax = bars[j].Bar.High
			}
			if bars[j].Bar.Low < futMin {
				futMin = bars[j].Bar.Low
			}
		}
		isLow := bars[i].Bar.Low <= minLo+1e-9
		isHigh := bars[i].Bar.High >= maxHi-1e-9
		if isLow && futMax >= close*(1+lb.MinProfitPct/100) {
			gain := (futMax/close - 1) * 100
			if knifeBuyOK(bars, i, a.cfg.Reversal) {
				buys = append(buys, LabeledBar{BarRecord: bars[i], Target: TargetBuy, GainPct: gain})
			}
		}
		if isHigh {
			// Отдача продажи (для отчёта) — потенциал снижения после вершины.
			gain := 0.0
			if futMin > 0 {
				gain = (close/futMin - 1) * 100
			}
			sells = append(sells, LabeledBar{BarRecord: bars[i], Target: TargetSell, GainPct: gain})
		}
	}
	return buys, sells
}

// optimalPairs — из кандидатов дня (buys/sells уже в хронологическом порядке) строит
// оптимальную чередующуюся цепочку пар «купил→продал» (стратегия разметки):
//
//	BUY_1 → SELL_1 → BUY_2 → SELL_2 → … ,  t(BUY_i) < t(SELL_i) < t(BUY_{i+1})
//
// Цель — максимизировать суммарную ПРИБЫЛЬ Σ(HighПродажи - LowПокупки) по парам (вход
// по лоу, выход по хаю — реально достижимый свинг), при потолке не больше maxPairs пар.
// Пара допускается только если её прибыль ≥ minPairPct % от цены покупки — микро/шумовые
// пары (которые даже до издержек не приносят прибыли) не размечаем. Такой выбор убирает
// «несколько покупок подряд, потом продажа» и оставляет самые прибыльные строго
// чередующиеся пары. Динамическое программирование по продажам (последней закрытой паре)
// с восстановлением цепочки.
func optimalPairs(buys, sells []LabeledBar, maxPairs int, minPairPct float64) []LabeledBar {
	if len(buys) == 0 || len(sells) == 0 {
		return nil
	}
	B, S := len(buys), len(sells)
	if maxPairs <= 0 {
		maxPairs = B
		if S < maxPairs {
			maxPairs = S
		}
	}
	// pairProfit — прибыль пары «купил в Low бара покупки, продал в High бара продажи»
	// и допуск по минимальному порогу. Порог в % от цены покупки.
	pairProfit := func(b, s int) (bool, float64) {
		bp := buys[b].Bar.Low
		if bp <= 0 {
			return false, 0
		}
		p := sells[s].Bar.High - bp
		if minPairPct > 0 && p < bp*minPairPct/100 {
			return false, 0
		}
		return true, p
	}
	neg := math.Inf(-1)
	// dp[i][k] — макс. прибыль цепочки, чьё последнее событие — продажа i (k-я пара).
	// prevBuy[i][k] — индекс покупки k-й пары, prevSell[i][k] — индекс продажи (k-1)-й пары.
	dp := make([][]float64, S)
	prevBuy := make([][]int, S)
	prevSell := make([][]int, S)
	for i := 0; i < S; i++ {
		dp[i] = make([]float64, maxPairs+1)
		prevBuy[i] = make([]int, maxPairs+1)
		prevSell[i] = make([]int, maxPairs+1)
		for k := 0; k <= maxPairs; k++ {
			dp[i][k] = neg
			prevBuy[i][k] = -1
			prevSell[i][k] = -1
		}
	}
	sellT := func(i int) time.Time { return sells[i].Bar.Time }
	for i := 0; i < S; i++ {
		// k=1: покупка до этой продажи, прибыль макс (High - Low) => самая дешёвая покупка
		// с ценой не выше предела по базе (допускается пара через pairProfit).
		bestP, bestB := neg, -1
		for b := 0; b < B; b++ {
			if !buys[b].Bar.Time.Before(sellT(i)) {
				break // buys в хронологическом порядке
			}
			if ok, p := pairProfit(b, i); ok && p > bestP {
				bestP, bestB = p, b
			}
		}
		if bestB >= 0 {
			dp[i][1] = bestP
			prevBuy[i][1] = bestB
		}
		// k>1: предыдущая пара закрылась продажей j (j<i), покупка k-й пары — между ними.
		for k := 2; k <= maxPairs; k++ {
			bestP, bBuy, bSell := neg, -1, -1
			for j := 0; j < i; j++ {
				if dp[j][k-1] <= neg/2 {
					continue
				}
				for b := 0; b < B; b++ {
					if !buys[b].Bar.Time.After(sells[j].Bar.Time) {
						continue
					}
					if !buys[b].Bar.Time.Before(sellT(i)) {
						break
					}
					if ok, p := pairProfit(b, i); ok {
						if tot := dp[j][k-1] + p; tot > bestP {
							bestP, bBuy, bSell = tot, b, j
						}
					}
				}
			}
			if bBuy >= 0 {
				dp[i][k] = bestP
				prevBuy[i][k] = bBuy
				prevSell[i][k] = bSell
			}
		}
	}
	// Лучшая цепочка — макс dp[i][k] по всем продажам i и числу пар k.
	bestI, bestK, best := -1, -1, neg
	for i := 0; i < S; i++ {
		for k := 1; k <= maxPairs; k++ {
			if dp[i][k] > best {
				best, bestI, bestK = dp[i][k], i, k
			}
		}
	}
	if bestI < 0 {
		return nil
	}
	// Реконструкция цепочки с конца: идём по prevSell/prevBuy, пары копим в обратном порядке.
	type pk struct{ b, s int }
	var rev []pk
	i, k := bestI, bestK
	for {
		rev = append(rev, pk{b: prevBuy[i][k], s: i})
		if k == 1 {
			break
		}
		i, k = prevSell[i][k], k-1
	}
	var out []LabeledBar
	for p := len(rev) - 1; p >= 0; p-- {
		out = append(out, buys[rev[p].b], sells[rev[p].s])
	}
	return out
}

// knifeBuyOK — правило «трёх минимумов» разметки ПОКУПОК (согласовано с реверс-фильтром
// «ИИ-прогноз», ReversalCfg.MinMinima). Точка BUY на свежем минимуме бара i валидна, если:
//   - за прошедший участок дня [0..i] цена заметно снизилась (decline ≥ DeclinePct) —
//     иначе это обычный свинг-минимум без падающего ножа, и правило не применяем;
//   - падающий нож успел сделать не меньше MinMinima нисходящих минимумов (descendingMinima);
//   - дно «свежее»: в ближайшие LowWindowBars баров НЕ пробит новый (более низкий) минимум —
//     иначе вход «поймал нож в полёте», до истинного дна.
//
// Разметка ex-post (весь день известен), поэтому опора на будущие бары здесь допустима:
// мы ищем ОПТИМАЛЬНЫЕ точки входа, а не реально-временной сигнал.
func knifeBuyOK(bars []BarRecord, i int, rev ReversalCfg) bool {
	if !rev.Enabled || i <= 0 {
		return true
	}
	// Падение по всему прошедшему участку дня: «нож» — когда цена заметно упала.
	winLo, winHi := math.Inf(1), math.Inf(-1)
	lows := make([]float64, 0, i+1)
	for j := 0; j <= i; j++ {
		l := bars[j].Bar.Low
		if l < winLo {
			winLo = l
		}
		if bars[j].Bar.High > winHi {
			winHi = bars[j].Bar.High
		}
		lows = append(lows, l)
	}
	if !(winHi > winLo && winLo > 0) || (winHi-winLo)/winHi < rev.DeclinePct {
		return true // ножа нет — обычный минимум, фильтровать нечего
	}
	if rev.MinMinima > 0 && descendingMinima(lows) < rev.MinMinima {
		return false // не дождались MinMinima минимумов — это первое/второе падение
	}
	if rev.LowWindowBars > 0 {
		for j := i + 1; j < len(bars) && j <= i+rev.LowWindowBars; j++ {
			if bars[j].Bar.Low < winLo*(1-1e-6) {
				return false // ниже будет ещё один минимум — дно не сформировано
			}
		}
	}
	return true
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
						// Ключ — по моменту в UTC: бары файла после decodeLine теперь в МСК,
						// а входящие — в любой локации; RFC3339-строка смещения различала бы
						// один и тот же бар (см. getDayData) и повторно дублировала бы его.
						st.seen[ticker+"\x00"+rec.Bar.Time.UTC().Format(time.RFC3339Nano)] = true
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
		key := lb.Ticker + "\x00" + lb.Bar.Time.UTC().Format(time.RFC3339Nano)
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
