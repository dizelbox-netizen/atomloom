// Package console — консольные примитивы в стиле OpenCode: палитра «приглушённые
// серые + тёплый бронзовый акцент», карточки со скруглёнными углами, таблицы с
// фоновым заголовком, статусы ●/✓/✗, вердикт-баннеры с фоном, семантическая
// раскраска строк лога. Единый «язык вывода» для приложения (main) и утилиты
// cmd/aibackfill — консоль программы выглядит как консоль opencode.
//
// Режим раскраски: только TTY (пайп/redirect, TERM=dumb, NO_COLOR — плоский
// текст: таблицы остаются выровненными, ANSI-коды убираются, вывод остаётся
// машинно-читаемым). Печатные примитивы проверяют режим сами; константы — сырые
// ANSI-коды (для склейки в fmt.Printf), Paint/обёртки — с проверкой режима.
package console

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode/utf8"
)

// ── палитра OpenCode: 256 цветов ─────────────────────────────────────────────
const (
	Accent = "\033[38;5;179m" // бронза/тёплый — бренд, заголовки секций, спиннер
	Text   = "\033[38;5;250m" // основной текст — светлый серый
	Muted  = "\033[38;5;244m" // приглушённый серый — вторичный текст, время
	Faint  = "\033[38;5;239m" // едва заметный — разделители, линии
	White  = "\033[38;5;255m" // ключевые значения
	Green  = "\033[38;5;108m" // покупки/прибыль/успех
	Red    = "\033[38;5;174m" // продажи/убытки/ошибки
	Cyan   = "\033[38;5;109m" // ИИ-события/информация
	Yellow = "\033[38;5;180m" // предупреждения
	Bold   = "\033[1m"
	Reset  = "\033[0m"

	// Фоновые заливки (48;5;…) — строка заголовка таблицы и вердикт-баннеры:
	// тёмная нейтральная подложка, поверх неё светлый текст.
	BgHeader = "\033[48;5;236m"
	BgGood   = "\033[48;5;235m"
	BgBad    = "\033[48;5;235m"
	BgWarn   = "\033[48;5;235m"
)

var (
	once  sync.Once
	plain bool // true — без цветов (пайп/redirect/TERM=dumb/NO_COLOR)
)

// Init фиксирует режим раскраски по stdout. Вызывается один раз из main
// (приложения/утилиты); до вызова примитивы определяют режим той же проверкой.
func Init() { once.Do(detect) }

func detect() {
	st, err := os.Stdout.Stat()
	plain = err != nil || st.Mode()&os.ModeCharDevice == 0 ||
		os.Getenv("TERM") == "dumb" || os.Getenv("NO_COLOR") != ""
}

// Colors — включена ли раскраска (TTY). Печатные примитивы проверяют сами;
// обёртки Paint — тоже; флаг нужен, чтобы не собирать раскрашенные строки
// впустую (например, в файловый лог).
func Colors() bool {
	once.Do(detect)
	return !plain
}

// Paint — окрасить s кодом ANSI; вне TTY возвращает s без изменений.
func Paint(code, s string) string {
	if !Colors() || s == "" || code == "" {
		return s
	}
	return code + s + Reset
}

// Good/Bad/Warn/Mut/Ac/Wh — семантические обёртки Paint.
func Good(s string) string { return Paint(Green, s) }
func Bad(s string) string  { return Paint(Red, s) }
func Warn(s string) string { return Paint(Yellow, s) }
func Mut(s string) string  { return Paint(Muted, s) }
func Ac(s string) string   { return Paint(Accent, s) }
func Wh(s string) string   { return Paint(White, s) }

// NumPct — процент со знаком, окрашенный по смыслу: плюс — зелёный, минус —
// красный, ноль — приглушённый. v задан ДОЛЕЙ (0.01 → «+1.00%»).
func NumPct(v float64, prec int) string {
	s := fmt.Sprintf("%+.*f%%", prec, v*100)
	if v > 0 {
		return Good(s)
	}
	if v < 0 {
		return Bad(s)
	}
	return Mut(s)
}

// ── ширина/выравнивание ──────────────────────────────────────────────────────

// Visible — видимая ширина строки (ANSI-последовательности не считаются).
func Visible(s string) int {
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
	return w
}

// Pad дополняет строку пробелами справа до n видимых колонок.
func Pad(s string, n int) string {
	pad := n - Visible(s)
	if pad < 0 {
		pad = 0
	}
	return s + strings.Repeat(" ", pad)
}

// PadL дополняет пробелами слева (прижать вправо — числа).
func PadL(s string, n int) string {
	pad := n - Visible(s)
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + s
}

// ── печатные примитивы ───────────────────────────────────────────────────────

// Banner — стартовый заголовок: бренд-бар `▌`, жирное имя и приглушённая строка
// параметров (как `▌ tradertip — онлайн-советник`).
func Banner(title, subtitle string) {
	fmt.Printf("%s %s\n", Ac("▌"), Paint(Bold, title))
	if subtitle != "" {
		fmt.Printf("  %s\n", Mut(subtitle))
	}
}

// Section — заголовок секции: бронзовое жирное название, под ним faint-линия
// (секционные разделители opencode).
func Section(title string) {
	fmt.Printf("\n  %s\n", Paint(Bold+Accent, title))
	fmt.Printf("  %s\n", Paint(Faint, strings.Repeat("─", 72)))
}

// Hint — приглушённая строка-пояснение с отступом карточки.
func Hint(format string, a ...interface{}) {
	fmt.Printf("  %s\n", Mut(fmt.Sprintf(format, a...)))
}

// Status — строка-статус со смысловым маркером: "ok" ✓ (зелёный), "err" ✗
// (красный), "warn" ▲ (жёлтый), "run" ◆ (голубой), прочее ● (бронза).
func Status(kind, text string) {
	mark, col := "●", Accent
	switch kind {
	case "ok":
		mark, col = "✓", Green
	case "err":
		mark, col = "✗", Red
	case "warn":
		mark, col = "▲", Yellow
	case "run":
		mark, col = "◆", Cyan
	}
	fmt.Printf("  %s %s\n", Paint(col, mark), Paint(Text, text))
}

// Rule — тонкая линия из faint-символов «─» на n колонок (0 — 72).
func Rule(n int) {
	if n <= 0 {
		n = 72
	}
	fmt.Printf("%s\n", Paint(Faint, strings.Repeat("─", n)))
}

// KVRow — строка карточки Card: ключ, значение, ANSI-цвет значения ("" — обычный).
type KVRow struct {
	Key, Val string
	Color    string
}

// Card — карточка со скруглёнными углами (как карточки конфигурации opencode):
// заголовок секции и строки «ключ … значение» с выравниванием значений в колонку.
func Card(title string, rows []KVRow) {
	w := 0
	for _, r := range rows {
		if l := Visible(r.Key); l > w {
			w = l
		}
	}
	fmt.Printf("  %s %s\n", Paint(Faint, "╭"), Paint(Accent, title))
	for _, r := range rows {
		val := Paint(r.Color, r.Val)
		fmt.Printf("  %s  %s  %s\n", Paint(Faint, "│"), Paint(Bold, Pad(r.Key, w)), val)
	}
	fmt.Printf("  %s\n", Paint(Faint, "╰"))
}

// ColorizeLog — семантическая раскраска строки лога движка: покупки/прибыль —
// зелёным, продажи/убытки — красным, предупреждения — жёлтым, ИИ — голубым,
// отладка — приглушённым. Всегда раскрашивает (вызывается только для TTY-
// потребителей: полноэкранная консоль и oaiWriter при включённых цветах).
func ColorizeLog(line string) string {
	tag, body := "", line
	if strings.HasPrefix(line, "[") {
		if i := strings.IndexByte(line, ']'); i > 0 && i <= 16 {
			tag, body = line[:i+1], strings.TrimLeft(line[i+1:], " ")
		}
	}
	var col, mark string
	switch {
	case strings.Contains(body, "ПОКУПАЮ"):
		col, mark = Green, "●"
	case strings.Contains(body, "ПРОДАЮ") || strings.Contains(body, "стоп-лосс") || strings.Contains(body, "ЭСКАЛАЦИЯ"):
		col, mark = Red, "●"
	case strings.Contains(body, "P/L -"):
		col, mark = Red, "▪"
	case strings.Contains(body, "P/L "):
		col, mark = Green, "▪"
	case strings.Contains(body, "ВНИМАНИЕ") || strings.Contains(body, "WARN") || strings.Contains(body, "CRITICAL") || strings.Contains(body, "фантом"):
		col, mark = Yellow, "▲"
	case tag == "[debug]":
		col, mark = Muted, "·"
	case strings.Contains(body, "ИИ"):
		col, mark = Cyan, "◆"
	default:
		col, mark = Text, "·"
	}
	if tag != "" {
		return Muted + tag + Reset + " " + col + mark + " " + body + Reset
	}
	return col + mark + " " + body + Reset
}

// Verdict — итоговый баннер с фоном: "ok" ✓ (зелёный), "err" ✗ (красный),
// прочее ▲ (жёлтый). Вне TTY — плоская строка с маркером.
func Verdict(kind, text string) {
	mark := "▲"
	switch kind {
	case "ok":
		mark = "✓"
	case "err":
		mark = "✗"
	}
	bg := BgWarn
	if kind == "ok" {
		bg = BgGood
	}
	if kind == "err" {
		bg = BgBad
	}
	s := " " + mark + " " + text + " "
	if !Colors() {
		fmt.Println(s)
		return
	}
	fmt.Printf("%s%s%s\n", bg, s, Reset)
}

// ── таблица ──────────────────────────────────────────────────────────────────

// Cell — ячейка таблицы: текст и цвет ANSI ("" — обычный).
type Cell struct {
	S string
	C string
}

// Str — ячейка без цвета.
func Str(s string) Cell { return Cell{S: s} }

// Table собирает таблицу и печатает её в stdout (см. TableS).
func Table(headers []string, right []bool, rows [][]Cell) {
	fmt.Print(TableS(headers, right, rows))
}

// TableS — таблица в стиле opencode строкой: строка заголовка на тёмном фоне
// (BgHeader, светлый жирный текст), под ней faint-линия, далее строки данных
// с faint-вертикалями между колонками. right — колонки, прижатые вправо (числа;
// длина right может быть меньше числа колонок — остаток влево). Ширины колонок —
// по видимой ширине заголовков и ячеек. Вне TTY — плоский текст (без ANSI).
func TableS(headers []string, right []bool, rows [][]Cell) string {
	nc := len(headers)
	isRight := func(j int) bool { return j < len(right) && right[j] }
	w := make([]int, nc)
	for j, h := range headers {
		w[j] = Visible(h)
	}
	for _, row := range rows {
		for j := 0; j < nc && j < len(row); j++ {
			if l := Visible(row[j].S); l > w[j] {
				w[j] = l
			}
		}
	}
	var out strings.Builder
	// строка заголовка: фон целиком на строку
	var h strings.Builder
	for j, hd := range headers {
		if j > 0 {
			h.WriteString("│")
		}
		if isRight(j) {
			h.WriteString(PadL(hd, w[j]))
		} else {
			h.WriteString(Pad(hd, w[j]))
		}
	}
	head := h.String()
	if Colors() {
		head = BgHeader + Bold + White + head + Reset
	}
	out.WriteString("  " + head + "\n")
	// линия под заголовком
	out.WriteString(Paint(Faint, "  "+strings.Repeat("─", sumW(w)+(nc-1)*3)) + "\n")
	// строки данных
	sep := "│"
	if Colors() {
		sep = Faint + "│" + Reset
	}
	for _, row := range rows {
		var b strings.Builder
		for j := 0; j < nc; j++ {
			if j > 0 {
				b.WriteString(sep)
			}
			raw := ""
			if j < len(row) {
				raw = row[j].S
			}
			p := Pad(raw, w[j])
			if isRight(j) {
				p = PadL(raw, w[j])
			}
			if j < len(row) && row[j].C != "" {
				p = Paint(row[j].C, p)
			}
			b.WriteString(p)
		}
		out.WriteString("  " + strings.TrimRight(b.String(), " ") + "\n")
	}
	return out.String()
}

func sumW(w []int) int {
	s := 0
	for _, v := range w {
		s += v
	}
	return s
}
