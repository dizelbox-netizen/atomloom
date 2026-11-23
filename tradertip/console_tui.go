package main

// console_tui.go — полноэкранная консоль в стиле OpenCode (1.18.x): альтернативный
// экран с чёрным фоном, слева поток событий (лог движка), справа — сайдбар с
// агрегированной информацией: счёт, живые позиции с P/L, итоги дня, риски и
// кривая капитала. Палитра — приглушённые серые + тёплый бронзовый акцент.
//
// Как устроено: вывод пакета log перехватывается кольцевым буфером (tuiWriter),
// рендер-горутина ~4 раза в секунду перерисовывает альтернативный буфер терминала
// (…1049h). При выходе экран восстанавливается. Вне TTY или с --tui=false TUI не
// включается — лог идёт прежним маршрутом (oaiWriter, console_openai.go).

import (
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"tradertip/internal/console"
	"tradertip/internal/risk"
)

// ── палитра OpenCode: серые тексты + тёплый бронзовый акцент + мягкие статусы ──
// Коды живут в пакете internal/console (единая палитра для TUI, обычной консоли
// и утилит); здесь — локальные псевдонимы для читаемости рендера.
const (
	tuiAccent = console.Accent // бронза/тёплый (бренд, заголовки секций, спиннер)
	tuiText   = console.Text   // основной текст — светлый серый
	tuiMuted  = console.Muted  // приглушённый серый — вторичный текст, время
	tuiFaint  = console.Faint  // разделитель между панелями
	tuiWhite  = console.White  // ключевые значения
	tuiGreen  = console.Green  // покупки/прибыль
	tuiRed    = console.Red    // продажи/убытки/ошибки
	tuiCyan   = console.Cyan   // ИИ-события
	tuiYellow = console.Yellow // предупреждения
	tuiReset  = console.Reset
)

const (
	tuiSideW  = 34 // ширина сайдбара в колонках
	tuiFPS    = 250 * time.Millisecond
	tuiRingN  = 800 // ёмкость кольцевого буфера лога
	tuiEqN    = 48  // длина кривой капитала (сэмплов)
	tuiMaxPos = 8   // позиций в сайдбаре
)

// ── перехват лога: кольцевой буфер ───────────────────────────────────────────

type tuiLine struct{ text string }

type tuiWriter struct {
	mu   sync.Mutex
	ring []tuiLine
	head int // индекс следующей записи
	n    int // сколько занято
	tail string
}

func (w *tuiWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.tail + string(p)
	w.tail = ""
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			w.tail = s
			break
		}
		w.push(s[:i])
		s = s[i+1:]
	}
	return len(p), nil
}

func (w *tuiWriter) push(line string) {
	if w.ring == nil {
		w.ring = make([]tuiLine, tuiRingN)
	}
	w.ring[w.head] = tuiLine{colorizeLog(line)}
	w.head = (w.head + 1) % tuiRingN
	if w.n < tuiRingN {
		w.n++
	}
}

// last отдаёт до n последних строк лога в хронологическом порядке.
func (w *tuiWriter) last(n int) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n > w.n {
		n = w.n
	}
	out := make([]string, 0, n)
	for i := w.n - n; i < w.n; i++ {
		out = append(out, w.ring[(w.head+i)%w.n].text)
	}
	return out
}

// colorizeLog раскрашивает строку лога по смыслу: покупки/прибыль — зелёным,
// продажи/убытки — красным, предупреждения — жёлтым, ИИ — голубым, прочее — серым.
// Логика живёт в internal/console (общая с обычной консолью); здесь — обёртка.
func colorizeLog(line string) string {
	return console.ColorizeLog(line)
}

// ── снимок состояния для сайдбара ────────────────────────────────────────────

// ConPos — позиция для сайдбара консоли (тикер, знак, средняя, последняя цена).
type ConPos struct {
	Ticker string
	Qty    int // + лонг, − шорт
	Avg    float64
	Price  float64 // последняя валидная котировка (0 — нет)
}

// tuiInfo — агрегированная информация, которую сайдбар получает от провайдера.
type tuiInfo struct {
	Mode    string
	Broker  string
	Account string

	Free     float64
	Invested float64
	Total    float64

	Positions []ConPos

	DayPnL    float64
	DayTrades int
	DayWins   int
	Entries   int
	MaxEnries int

	ErrStreak    int
	SanityBlocks int
	Phantoms     int
	CycleDur     time.Duration
	LastCycle    time.Time
	TrendShare   float64

	Refresh time.Duration

	Eq     []float64 // кривая капитала (сэмплы, кольцо)
	EqHead int       // индекс следующей записи в кольце
}

// ── TUI ──────────────────────────────────────────────────────────────────────

type oaiTUI struct {
	mu       sync.Mutex
	out      *os.File
	w        *tuiWriter
	info     func() tuiInfo
	stop     chan struct{}
	done     chan struct{}
	log2file io.Writer // зеркальный писатель (debug.log), может быть nil
	eq       []float64 // кривая капитала (сэмплы, кольцо)
	eqHead   int
	lastEq   time.Time
}

// tuiStart включает полноэкранную консоль. info — провайдер снимка (из main);
// mirror — дополнительный писатель для log (debug.log), может быть nil.
// Возвращает nil вне TTY — вызывающий просто остаётся на обычном логе.
func tuiStart(info func() tuiInfo, mirror io.Writer) *oaiTUI {
	if !oaiIsTTY() {
		return nil
	}
	t := &oaiTUI{
		out:      os.Stdout,
		w:        &tuiWriter{},
		info:     info,
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		log2file: mirror,
	}
	if mirror != nil {
		log.SetOutput(io.MultiWriter(t.w, mirror))
	} else {
		log.SetOutput(t.w)
	}
	fmt.Fprint(t.out, "\033[?1049h\033[H\033[2J\033[?25l")
	go t.loop()
	return t
}

// Stop выключает TUI: восстанавливает экран и маршрут вывода log.
func (t *oaiTUI) Stop() {
	if t == nil {
		return
	}
	t.mu.Lock()
	select {
	case <-t.stop:
		t.mu.Unlock()
		return
	default:
		close(t.stop)
	}
	t.mu.Unlock()
	<-t.done
	fmt.Fprint(t.out, "\033[?25h\033[?1049l")
	if t.log2file != nil {
		log.SetOutput(io.MultiWriter(oaiConsole, t.log2file))
	} else {
		log.SetOutput(oaiConsole)
	}
}

func (t *oaiTUI) loop() {
	defer close(t.done)
	tk := time.NewTicker(tuiFPS)
	defer tk.Stop()
	for {
		select {
		case <-t.stop:
			return
		case <-tk.C:
			t.draw()
		}
	}
}

// draw — полный кадр в терминал (вызывается рендер-горутиной).
func (t *oaiTUI) draw() {
	t.mu.Lock()
	defer t.mu.Unlock()
	rows, cols := termSize(t.out)
	if rows < 12 || cols < 90 {
		return // слишком узко/низко — не ломаем вывод
	}
	info := t.info()
	// кривая капитала: сэмпл не чаще раза в 2с
	if info.Total > 0 && time.Since(t.lastEq) >= 2*time.Second {
		t.lastEq = time.Now()
		if t.eq == nil {
			t.eq = make([]float64, 0, tuiEqN)
		}
		if len(t.eq) < tuiEqN {
			t.eq = append(t.eq, info.Total)
		} else {
			t.eq[t.eqHead] = info.Total
			t.eqHead = (t.eqHead + 1) % tuiEqN
		}
	}
	info.Eq, info.EqHead = t.eq, t.eqHead
	fmt.Fprint(t.out, t.render(info, rows, cols))
}

// render собирает кадр строкой (отдельно от вывода — так тестируется без TTY).
func (t *oaiTUI) render(info tuiInfo, rows, cols int) string {
	side := tuiSideW
	if cols < 110 {
		side = 28
	}
	mainW := cols - side - 3
	body := rows - 2 // между шапкой и футером

	var b strings.Builder
	b.WriteString("\033[H\033[2J")
	b.WriteString(tuiHeader(info, cols))
	logLines := t.w.last(body - 1)
	sideLines := tuiSidebar(info, body-1, side)
	for r := 0; r < body-1; r++ {
		l, s := "", ""
		if r < len(logLines) {
			l = clipANSI(logLines[r], mainW)
		}
		if r < len(sideLines) {
			s = sideLines[r]
		}
		b.WriteString(l + strings.Repeat(" ", maxInt(0, mainW-widthOf(l))) +
			tuiFaint + " │ " + tuiReset + s + "\033[K\n")
	}
	b.WriteString(tuiFooter(info, cols))
	return b.String()
}

// tuiHeader — верхняя полоса: бренд-бар `▌`, режим, время МСК справа.
func tuiHeader(info tuiInfo, cols int) string {
	left := tuiAccent + "▌" + tuiReset + " " + tuiWhite + "tradertip" + tuiReset +
		tuiMuted + "  " + info.Mode + tuiReset
	right := tuiMuted + time.Now().In(risk.MSK).Format("15:04:05 МСК") + tuiReset
	pad := cols - widthOf(left) - widthOf(right)
	if pad < 1 {
		pad = 1
	}
	return left + strings.Repeat(" ", pad) + right + "\033[K\n"
}

// tuiSidebar — правый сайдбар с агрегированной информацией.
func tuiSidebar(info tuiInfo, rows, side int) []string {
	out := make([]string, 0, rows)
	add := func(s string) {
		if len(out) < rows {
			out = append(out, s)
		}
	}
	sec := func(title string) {
		add("")
		add(tuiAccent + "── " + title + tuiReset)
	}
	row := func(k, v, vcol string) {
		pad := side - 4 - widthOf(k) - widthOf(v)
		if pad < 1 {
			pad = 1
		}
		add("  " + tuiMuted + k + tuiReset + strings.Repeat(" ", pad) + vcol + v + tuiReset)
	}
	pnlCol := func(v float64) string {
		if v >= 0 {
			return tuiGreen
		}
		return tuiRed
	}
	rub := func(v float64) string { return tuiNum(v, 0) + "₽" }

	sec("СЧЁТ")
	row("брокер", info.Broker, tuiText)
	row("счёт", info.Account, tuiMuted)
	row("капитал", rub(info.Total), tuiWhite)
	row("свободно", rub(info.Free), tuiText)
	row("вложено", rub(info.Invested), tuiText)

	sec("ПОЗИЦИИ · " + strconv.Itoa(len(info.Positions)))
	if len(info.Positions) == 0 {
		add("  " + tuiMuted + "нет открытых" + tuiReset)
	}
	for i, p := range info.Positions {
		if i >= tuiMaxPos {
			add("  " + tuiMuted + "… ещё " + strconv.Itoa(len(info.Positions)-tuiMaxPos) + tuiReset)
			break
		}
		dir, q, col := "  лонг ", p.Qty, tuiGreen
		if p.Qty < 0 {
			dir, q, col = "  шорт ", -p.Qty, tuiRed
		}
		pl, pct := 0.0, 0.0
		known := p.Price > 0 && p.Avg > 0 && !math.IsNaN(p.Price) && !math.IsInf(p.Price, 0) && !math.IsNaN(p.Avg) && !math.IsInf(p.Avg, 0)
		if known {
			if p.Qty >= 0 {
				pl = (p.Price - p.Avg) * float64(p.Qty)
				pct = p.Price/p.Avg - 1
			} else {
				pl = (p.Avg - p.Price) * float64(-p.Qty)
				pct = p.Avg/p.Price - 1
			}
		}
		result := pnlCol(pl) + rub(pl) + " " + fmtPct(pct)
		if !known {
			result = tuiMuted + "P/L неизвестен"
		}
		add("  " + clipANSI(col+p.Ticker+tuiMuted+dir+tuiText+strconv.Itoa(q)+
			" @ "+tuiNum(p.Avg, 2)+tuiReset+" "+result+tuiReset, side-3))
	}

	sec("СЕССИЯ")
	row("сделок", strconv.Itoa(info.DayTrades), tuiText)
	row("win/loss", strconv.Itoa(info.DayWins)+"/"+strconv.Itoa(info.DayTrades-info.DayWins), tuiText)
	row("P/L дня", rub(info.DayPnL), pnlCol(info.DayPnL))
	if info.MaxEnries > 0 {
		row("входы", strconv.Itoa(info.Entries)+"/"+strconv.Itoa(info.MaxEnries), tuiText)
	}
	add("  " + tuiMuted + "кривая капитала" + tuiReset)
	add("  " + tuiAccent + sparkline(info.Eq, info.EqHead) + tuiReset)

	sec("РИСКИ")
	row("широта рынка", fmtPct(info.TrendShare), tuiIf(info.TrendShare < 0.45, tuiYellow, tuiText))
	if info.ErrStreak > 0 {
		row("ошибки заявок", strconv.Itoa(info.ErrStreak)+" подряд", tuiYellow)
	} else {
		row("ошибки заявок", "нет", tuiMuted)
	}
	row("гард котировок", strconv.Itoa(info.SanityBlocks), tuiIf(info.SanityBlocks > 0, tuiYellow, tuiMuted))
	row("фантомы", strconv.Itoa(info.Phantoms), tuiIf(info.Phantoms > 0, tuiYellow, tuiMuted))
	if !info.LastCycle.IsZero() {
		row("цикл", info.CycleDur.Round(10*time.Millisecond).String()+" · "+agoTxt(time.Since(info.LastCycle))+" назад", tuiMuted)
	}
	return out
}

// tuiFooter — нижняя полоса: спиннер цикла + подсказки (как keybinding-бар OpenCode).
func tuiFooter(info tuiInfo, cols int) string {
	spin := tuiSpin(time.Now())
	left := tuiAccent + spin + tuiReset + tuiMuted + " цикл " + info.Refresh.String() +
		" · выход Ctrl+C · дашборд --web" + tuiReset
	right := tuiMuted + strconv.Itoa(info.DayTrades) + " сделок · P/L " + tuiNum(info.DayPnL, 0) + "₽" + tuiReset
	pad := cols - widthOf(left) - widthOf(right)
	if pad < 1 {
		pad = 1
	}
	return left + strings.Repeat(" ", pad) + right + "\033[K"
}

// tuiSpin — кадр брейл-спиннера по времени (крутится, пока жив рендер).
func tuiSpin(now time.Time) string {
	const frames = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	return string(frames[int(now.UnixMilli()/100)%len(frames)])
}

// spark — строка-спарклайн из кольца equity (Unicode-блоки).
func sparkline(eq []float64, eqHead int) string {
	n := len(eq)
	if n == 0 {
		return strings.Repeat("·", 24)
	}
	ordered := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		ordered = append(ordered, eq[(eqHead+i)%n])
	}
	const blocks = "▁▂▃▄▅▆▇█"
	runes := []rune(blocks)
	lo, hi := ordered[0], ordered[0]
	for _, v := range ordered {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	span := hi - lo
	if span <= 0 {
		span = 1
	}
	var b strings.Builder
	for _, v := range ordered {
		idx := int((v - lo) / span * float64(len(runes)-1))
		if idx < 0 {
			idx = 0
		}
		b.WriteRune(runes[idx])
	}
	return b.String()
}

// ── утилиты ширины/форматирования ────────────────────────────────────────────

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// widthOf — видимая ширина строки (ANSI-коды не считаются).
func widthOf(s string) int {
	w, _ := ansiWalk(s)
	return w
}

// ansiWalk возвращает видимую ширину строки, пропуская ANSI-последовательности.
func ansiWalk(s string) (int, int) {
	w, i := 0, 0
	for i < len(s) {
		if s[i] == 0x1b {
			j := i + 2
			for j < len(s) && (s[j] < '@' || s[j] > '~') {
				j++
			}
			if j < len(s) {
				j++
			}
			i = j
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		w++
		i += sz
	}
	return w, i
}

// clipANSI обрезает строку до n видимых колонок, сохраняя ANSI-коды цветов.
func clipANSI(s string, n int) string {
	var b strings.Builder
	w, i := 0, 0
	for i < len(s) && w < n {
		if s[i] == 0x1b {
			j := i + 2
			for j < len(s) && (s[j] < '@' || s[j] > '~') {
				j++
			}
			if j < len(s) {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		b.WriteByte(s[i])
		w++
		i++
	}
	return b.String() + tuiReset
}

func tuiNum(v float64, prec int) string {
	s := strconv.FormatFloat(v, 'f', prec, 64)
	if prec > 0 {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	return s
}

func fmtPct(v float64) string {
	s := strconv.FormatFloat(v*100, 'f', 1, 64)
	if v >= 0 {
		return "+" + s + "%"
	}
	return s + "%"
}

func agoTxt(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "с"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "м"
	default:
		return strconv.Itoa(int(d.Hours())) + "ч"
	}
}

func tuiIf(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
