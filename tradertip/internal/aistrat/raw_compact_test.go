package aistrat

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Дубли баров в raw (накопленные перезаписями окна при рестартах) должны убираться
// чистильщиком: по одному бару на момент, из повторов — последняя запись; строки без
// даты/неразбираемые не теряются. dry-run не изменяет файлы.
func TestCompactRawDirRemovesDups(t *testing.T) {
	root := t.TempDir()
	day := time.Date(2026, 9, 29, 0, 0, 0, 0, mskZone)
	dir := filepath.Join(root, "2026", "09", "29")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "SBER.txt")
	base := day.Add(10 * time.Hour)
	// 7 таб-полей (мин для decodeLine): время|o|h|l|c|v|инд — для barTimeKey хватает первого.
	line := func(bars int, vol float64) string {
		b := base.Add(time.Duration(bars) * time.Minute)
		return fmt.Sprintf("%s\t100\t101\t99\t100\t%.0f\t0\n", b.Format(time.RFC3339), vol)
	}
	// Четыре «времени», каждое записано 3 раза (как после трёх рестартов).
	var sb strings.Builder
	for bars := 1; bars <= 4; bars++ {
		for rep := 1; rep <= 3; rep++ {
			sb.WriteString(line(bars, float64(bars*100)))
		}
	}
	// одна неразбираемая строка (без времени) — должна сохраниться как есть
	sb.WriteString("мусорная строка без таба\n")
	if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	// dry-run: файл не меняется.
	st := CompactRawDir(root, func(string) {}, true)
	if st.Removed != 8 {
		t.Fatalf("dry-run: ожидали 8 дублей (12−4), получили %d", st.Removed)
	}
	orig, _ := os.ReadFile(p)
	if string(orig) != sb.String() {
		t.Fatal("dry-run не должен менять файл")
	}

	// Реальная чистка.
	st = CompactRawDir(root, func(string) {}, false)
	// Unique считает сохранённые строки: 4 бара + 1 неразбираемая (мусорная) строка = 5.
	if st.Files != 1 || st.Unique != 5 || st.Removed != 8 {
		t.Fatalf("ожидали 1 файл, 5 строк, 8 дублей; получили %+v", st)
	}
	got, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimRight(string(got), "\n"), "\n")
	if len(lines) != 5 { // 4 бара + 1 мусорная строка
		t.Fatalf("ожидали 5 строк, получили %d: %q", len(lines), got)
	}
	// из повторов остался последний (макс. объём: у bars=4 последний rep → vol=400)
	if !strings.HasSuffix(lines[3], "\t400\t0") {
		t.Fatalf("должна остаться последняя запись бара 4: %q", lines[3])
	}
	if !strings.Contains(string(got), "мусорная строка без таба") {
		t.Fatal("неразбираемая строка не должна теряться")
	}

	// Повторная чистка ничего не удаляет (файл уже чистый).
	st2 := CompactRawDir(root, func(string) {}, false)
	if st2.Removed != 0 {
		t.Fatalf("повторная чистка не должна удалять: %+v", st2)
	}
}
