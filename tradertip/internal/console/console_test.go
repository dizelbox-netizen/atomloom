package console

import (
	"io"
	"os"
	"strings"
	"testing"
)

// console_test.go — тесты консольных примитивов в стиле OpenCode: видимая ширина
// с ANSI-кодами, дополнение колонок, режим без раскраски (пайп), таблица и
// семантическая раскраска лога.

// captureStdout перехватывает стандартный вывод на время f (примитивы печатают
// в os.Stdout напрямую).
func captureStdout(f func()) string {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// withColors принудительно задаёт режим раскраски (тесты идут не с TTY — без
// этого примитивы печатали бы плоский текст) и возвращает прежний режим.
func withColors(t *testing.T, on bool) {
	t.Helper()
	once.Do(func() {}) // потребить sync.Once, чтобы detect не перезатёр режим
	prev := plain
	plain = !on
	t.Cleanup(func() { plain = prev })
}

// Visible считает видимую ширину: ANSI-коды не считаются, кириллица — колонка.
func TestVisible(t *testing.T) {
	cases := []struct {
		s    string
		want int
	}{
		{"", 0},
		{"abc", 3},
		{"привет", 6},
		{Green + "привет" + Reset, 6},
		{"\033[38;5;179m" + "x" + Reset, 1},
	}
	for _, c := range cases {
		if got := Visible(c.s); got != c.want {
			t.Fatalf("Visible(%q) = %d, ожидали %d", c.s, got, c.want)
		}
	}
}

// Pad/PadL дополняют до видимой ширины независимо от ANSI-кодов в строке.
func TestPad(t *testing.T) {
	if got := Visible(Pad(Green+"x"+Reset, 5)); got != 5 {
		t.Fatalf("Pad не добил до 5 видимых колонок: %d", got)
	}
	if got := Visible(PadL("12", 6)); got != 6 {
		t.Fatalf("PadL не добил до 6 видимых колонок: %d", got)
	}
}

// Table выравнивает колонки по самой широкой ячейке; фон заголовка присутствует,
// числа прижаты вправо (добивочный пробел перед более коротким значением).
func TestTableLayout(t *testing.T) {
	withColors(t, true)
	rows := [][]Cell{
		{{S: "SBER"}, {S: "+10.5%", C: Green}},
		{{S: "GAZP"}, {S: "-0.5%", C: Red}},
	}
	out := captureStdout(func() {
		Table([]string{"ТИКЕР", "ДЕНЬ"}, []bool{false, true}, rows)
	})
	for _, want := range []string{"ТИКЕР", "ДЕНЬ", "SBER", "GAZP", BgHeader, Green, Red} {
		if !strings.Contains(out, want) {
			t.Fatalf("в таблице нет %q:\n%s", want, out)
		}
	}
	line := ""
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "GAZP") {
			line = ln
		}
	}
	if !strings.Contains(line, " -0.5%") {
		t.Fatalf("колонка чисел не выровнена вправо: %q", line)
	}
}

// Вне TTY примитивы печатают плоский текст: ANSI-коды отсутствуют, разметка
// (колонки, маркеры) сохраняется — вывод остаётся машинно-читаемым.
func TestPlainModeStripsColors(t *testing.T) {
	withColors(t, false)
	out := captureStdout(func() {
		Table([]string{"A", "B"}, nil, [][]Cell{{{S: "x"}, {S: "y", C: Green}}})
		Verdict("ok", "тест")
	})
	if strings.Contains(out, "\033[") {
		t.Fatalf("вне TTY не должно быть ANSI-кодов:\n%s", out)
	}
	if !strings.Contains(out, "x") || !strings.Contains(out, "✓ тест") {
		t.Fatalf("плоский вывод потерял содержимое:\n%s", out)
	}
}

// ColorizeLog красит по смыслу и сохраняет текст строки.
func TestColorizeLogMarks(t *testing.T) {
	cases := []struct {
		line string
		col  string
		mark string
	}{
		{"[engine] ПОКУПАЮ SBER 10 шт → исполнена", Green, "●"},
		{"[engine] ПРОДАЮ SBER 5 шт → исполнена", Red, "●"},
		{"[engine] закрыта сделка SBER: P/L -200.00", Red, "▪"},
		{"[engine] закрыта сделка SBER: P/L 450.00", Green, "▪"},
		{"[engine] ВНИМАНИЕ: N ошибок заявок подряд", Yellow, "▲"},
		{"[debug] отладочная строка", Muted, "·"},
		{"[engine] обычное событие", Text, "·"},
	}
	for _, c := range cases {
		got := ColorizeLog(c.line)
		if !strings.Contains(got, c.col) || !strings.Contains(got, c.mark) {
			t.Fatalf("ColorizeLog(%q) = %q — нет цвета/маркера", c.line, got)
		}
	}
}

// NumPct со знаком и цветом по смыслу.
func TestNumPct(t *testing.T) {
	withColors(t, true)
	if got := NumPct(0.015, 2); !strings.Contains(got, "+1.50%") || !strings.Contains(got, Green) {
		t.Fatalf("NumPct(+0.015) = %q — ожидали зелёный «+1.50%%»", got)
	}
	if got := NumPct(-0.01, 2); !strings.Contains(got, "-1.00%") || !strings.Contains(got, Red) {
		t.Fatalf("NumPct(-0.01) = %q — ожидали красный «-1.00%%»", got)
	}
}
