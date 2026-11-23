package ai2

// Тесты инкрементального экспорта: повторный проход читает пропущенные или
// новые raw-дни и пересобирает хвостовой бакет. Прежде
// каждый проход перечитывал всё окно (400 дней × 112 бумаг ≈ 22 ГБ) каждые
// 30 минут — сотни гигабайт дисковых чтений в сутки.

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/moex"
)

var msk = time.FixedZone("MSK", 3*60*60)

// writeRawDay — дневной raw-файл (TSV-формат ИИ-модуля) с минутными барами
// 10:00..10:(n-1) МСК, цены от base.
func writeRawDay(t *testing.T, rawDir string, day time.Time, n int, base float64) string {
	t.Helper()
	dir := rawDir + "/" + day.Format("2006/01/02")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := dir + "/TEST.txt"
	var b []byte
	for i := 0; i < n; i++ {
		ts := time.Date(day.Year(), day.Month(), day.Day(), 10, i, 0, 0, msk)
		b = append(b, []byte(fmt.Sprintf("%s\t%.2f\t%.2f\t%.2f\t%.2f\t100\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n",
			ts.Format(time.RFC3339), base+float64(i), base+float64(i)+0.5, base+float64(i)-0.5, base+float64(i)))...)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readBars(t *testing.T, csvDir string) []moex.Candle {
	t.Helper()
	bars, err := ReadCSV(csvDir + "/TEST.csv")
	if err != nil {
		t.Fatalf("чтение CSV: %v", err)
	}
	return bars
}

func TestExportCompleteM15DoesNotUseMissingOrFormingMinutes(t *testing.T) {
	root := t.TempDir()
	rawDir, csvDir := root+"/raw", root+"/csv"
	start := time.Date(2026, 11, 16, 10, 0, 0, 0, msk)
	rawPath := writeRawDay(t, rawDir, start, 45, 100)
	raw, err := os.ReadFile(rawPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	lines = append(lines[:16], lines[17:]...)
	if err := os.WriteFile(rawPath, []byte(strings.Join(lines, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
	if n := exportOnce(rawDir, csvDir, 1, nil, 1, true, start.Add(44*time.Minute)); n != 1 {
		t.Fatalf("expected the first closed complete bucket, got %d exports", n)
	}
	if bars := readBars(t, csvDir); len(bars) != 1 || !bars[0].Begin.Equal(start) || bars[0].Volume != 1500 || bars[0].Close != 114 {
		t.Fatalf("unexpected fully observed candle: %+v", bars)
	}
	// The final minute was already present on disk. Advancing the clock alone
	// makes that bucket eligible without resurrecting the earlier gap.
	if n := exportOnce(rawDir, csvDir, 1, nil, 1, true, start.Add(45*time.Minute)); n != 1 {
		t.Fatalf("closure without a file change did not update CSV: %d", n)
	}
	if bars := readBars(t, csvDir); len(bars) != 2 || !bars[1].Begin.Equal(start.Add(30*time.Minute)) || bars[1].Volume != 1500 {
		t.Fatalf("missing interval was bridged or closed interval lost: %+v", bars)
	}
}

// openCounter подменяет osOpen, считая открытия путей с фильтром.
type openCounter struct {
	mu    sync.Mutex
	opens map[string]int
	orig  func(string) (*os.File, error)
}

func newOpenCounter() *openCounter {
	c := &openCounter{opens: map[string]int{}, orig: osOpen}
	osOpen = func(path string) (*os.File, error) {
		c.mu.Lock()
		c.opens[path]++
		c.mu.Unlock()
		return c.orig(path)
	}
	return c
}

func (c *openCounter) restore() { osOpen = c.orig }

func (c *openCounter) countRaw() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]int{}
	for k, v := range c.opens {
		if strings.Contains(k, "/raw/") {
			out[k] = v
		}
	}
	return out
}

// TestExportOnceIncremental — второй проход читает только НОВЫЕ raw-дни:
// старые файлы не открываются вовсе, историческая часть ряда не меняется.
func TestExportOnceIncremental(t *testing.T) {
	root := t.TempDir()
	rawDir, csvDir := root+"/raw", root+"/csv"
	now := time.Now().In(msk)
	d1, d2, d3 := now.AddDate(0, 0, -2), now.AddDate(0, 0, -1), now
	writeRawDay(t, rawDir, d1, 10, 100)
	writeRawDay(t, rawDir, d2, 14, 110)

	if n := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); n != 1 {
		t.Fatalf("первый экспорт: ожидали 1 тикер, got %d", n)
	}
	old := readBars(t, csvDir)
	if len(old) != 2 {
		t.Fatalf("после первого прохода ожидали 2 бара, got %d", len(old))
	}

	c := newOpenCounter()
	t.Cleanup(c.restore)
	writeRawDay(t, rawDir, d3, 15, 120)
	if n := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); n != 1 {
		t.Fatalf("второй экспорт: ожидали 1 обновлённый тикер, got %d", n)
	}
	for path := range c.countRaw() {
		// Разрешены только НОВЫЙ день и ПОСЛЕДНИЙ день CSV (хвостовой бакет
		// последнего дня пересобирается — он мог быть неполным).
		if strings.Contains(path, d3.Format("2006/01/02")) ||
			strings.Contains(path, d2.Format("2006/01/02")) {
			continue
		}
		t.Fatalf("второй проход перечитал СТАРЫЙ raw-файл %s", path)
	}
	bars := readBars(t, csvDir)
	if len(bars) != 3 {
		t.Fatalf("после добавления дня ожидали 3 бара, got %d", len(bars))
	}
	for i := range old {
		if bars[i].Begin != old[i].Begin || bars[i].Close != old[i].Close {
			t.Fatalf("исторический бар %d изменился: было %v, стало %v", i, old[i], bars[i])
		}
	}

	// Проход без новых данных: обновлений нет (CSV не переписывается зря).
	c.restore()
	c2 := newOpenCounter()
	defer c2.restore()
	if n := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); n != 0 {
		t.Fatalf("без новых дней обновлений быть не должно, got %d", n)
	}
}

func TestExportOnceMergesLateHistoryAndKeepsPreviouslyPublishedDays(t *testing.T) {
	root := t.TempDir()
	rawDir, csvDir := root+"/raw", root+"/csv"
	end := time.Now().In(msk).AddDate(0, 0, -1)
	first := end.AddDate(0, 0, -2)
	gap := end.AddDate(0, 0, -1)
	writeRawDay(t, rawDir, first, 15, 100)
	writeRawDay(t, rawDir, end, 15, 300)
	if got := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); got != 1 {
		t.Fatal("initial export count", got)
	}
	previous := readBars(t, csvDir)
	gapPath := writeRawDay(t, rawDir, gap, 15, 200)
	if got := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); got != 1 {
		t.Fatal("history import wasn't exported", got)
	}
	got := readBars(t, csvDir)
	if len(got) != 3 || got[0] != previous[0] || got[2] != previous[1] ||
		got[1].Open != 200 || got[1].Close != 214 || got[1].Volume != 1500 {
		t.Fatal("late day altered the surrounding CSV", got)
	}
	c := newOpenCounter()
	t.Cleanup(c.restore)
	if got := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); got != 0 || c.countRaw()[gapPath] != 0 {
		t.Fatal("imported day read again", got, c.countRaw())
	}
}

// TestExportOnceRebuildsTailBucket — минутки, дописанные в УЖЕ экспортированный
// день, пересобирают хвостовой 15-мин бакет (закрытие/объём добираются),
// а не плодят дубль-бар.
func TestExportOnceRebuildsTailBucket(t *testing.T) {
	root := t.TempDir()
	rawDir, csvDir := root+"/raw", root+"/csv"
	now := time.Now().In(msk)
	day := now.AddDate(0, 0, -1)
	writeRawDay(t, rawDir, day, 10, 100) // 10 минут из 15 — бакет неполный
	if n := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); n != 1 {
		t.Fatalf("первый экспорт: got %d", n)
	}
	before := readBars(t, csvDir)
	if len(before) != 1 || before[0].Volume != 1000 {
		t.Fatalf("ожидали 1 бар с объёмом 10×100, got %+v", before)
	}
	writeRawDay(t, rawDir, day, 14, 100) // +4 минуты в тот же день
	if n := ExportOnce(rawDir, csvDir, 30, []string{"TEST"}, 0); n != 1 {
		t.Fatalf("второй экспорт: got %d", n)
	}
	after := readBars(t, csvDir)
	if len(after) != 1 {
		t.Fatalf("хвостовой бакет должен пересобраться, а не дублироваться: %d баров", len(after))
	}
	if after[0].Volume != 1400 || after[0].Close != 113 {
		t.Fatalf("бакет не добран: volume=%d close=%.2f", after[0].Volume, after[0].Close)
	}
}

// TestWriteCSVAtomic — запись не оставляет .tmp-файла (tmp + rename).
func TestWriteCSVAtomic(t *testing.T) {
	root := t.TempDir()
	path := root + "/X.csv"
	if err := WriteCSV(path, []moex.Candle{{Begin: time.Now().UTC().Truncate(time.Minute), Open: 1, High: 1, Low: 1, Close: 1, Volume: 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("после записи не должно оставаться .tmp")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("CSV не записан: %v", err)
	}
}

// TestMergeBars — склейка рядов: пересечение по хвостовому бакету срезается.
func TestMergeBars(t *testing.T) {
	mk := func(min int, close float64) moex.Candle {
		return moex.Candle{Begin: time.Date(2026, 10, 1, 10, min, 0, 0, msk), Close: close}
	}
	old := []moex.Candle{mk(0, 100), mk(15, 110), mk(30, 120)}
	add := []moex.Candle{mk(30, 121), mk(45, 130)} // бакет 30:00 пересобирается
	got := mergeBars(old, add)
	if len(got) != 4 || got[1].Close != 110 || got[2].Close != 121 || got[3].Close != 130 {
		t.Fatalf("слияние неверное: %+v", got)
	}
	if old[2].Close != 120 {
		t.Fatal("mergeBars не должен мутировать вход")
	}
}
