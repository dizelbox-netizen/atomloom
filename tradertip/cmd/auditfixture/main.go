// Команда auditfixture генерирует фикс-файлы исторических данных MOEX из
// локального raw-хранилища (ai_strategy_data/raw, 1-минутные бары) для офлайн-тестов
// аудита (Фаза 1): индикаторы и ресемпл сверяются с эталоном на РЕАЛЬНЫХ барах,
// а не на синтетике. Тесты не ходят в сеть — им достаточно этих фикстур.
//
// Выход:
//
//	internal/moex/testdata/ohlcv_1m/<ТИКЕР>.csv     — 1-минутные OHLCV (ресемпл-проверки)
//	internal/strategy/testdata/ohlcv_5m/<ТИКЕР>.csv — 5-минутные OHLCV (эталонные тесты
//	     индикаторов, RVOL/DropPct/TrendOK/HTF)
//
// Формат строки CSV: unix_seconds,open,high,low,close,volume (6 колонок, без заголовка).
// Время — начало свечи в поясе МСК (как в raw и как возвращает moex.Candles).
//
// Запуск: cd tradertip && go run ./cmd/auditfixture [-raw <путь к raw>]
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// tickers5m — бумаги для 5-минутных фикстур (эталонные тесты индикаторов).
// 6 самых ликвидных имён, доступных за весь период 2025-2026.
var tickers5m = []string{"SBER", "GAZP", "LKOH", "GMKN", "MTSS", "VTBR"}

// tickers1m — подмножество для 1-минутных фикстур (проверка ресемпла/календаря).
var tickers1m = []string{"SBER", "GAZP", "LKOH"}

// период 5-мин фикстур: «6+ месяцев» по ТЗ (5 месяцев 2025 + 2026 до мая).
var from5m = time.Date(2025, 10, 1, 0, 0, 0, 0, msk)
var to5m = time.Date(2026, 4, 1, 0, 0, 0, 0, msk)

// период 1-мин фикстур: 3 месяца 2026 (для ресемпла и календарных проверок).
var from1m = time.Date(2026, 2, 1, 0, 0, 0, 0, msk)
var to1m = time.Date(2026, 5, 1, 0, 0, 0, 0, msk)

var msk = time.FixedZone("MSK", 3*60*60)

// rawDay — путь к файлу дня в raw-хранилище.
func rawDay(rawDir string, d time.Time, ticker string) string {
	return filepath.Join(rawDir, fmt.Sprintf("%04d/%02d/%02d/%s.txt", d.Year(), int(d.Month()), d.Day(), ticker))
}

// readDayMinuted читает 1-минутные (open, high, low, close, volume) файла дня.
// Строка raw: ts\topen\thigh\tlow\tclose\tvolume\t<индикаторы>\t<стратегии>
func readDayMinuted(path string) ([]row, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []row
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 6 {
			continue
		}
		ts, err := time.ParseInLocation("2006-01-02T15:04:05-07:00", cols[0], msk)
		if err != nil {
			return nil, fmt.Errorf("%s: время %q: %w", path, cols[0], err)
		}
		open, err1 := strconv.ParseFloat(cols[1], 64)
		high, err2 := strconv.ParseFloat(cols[2], 64)
		low, err3 := strconv.ParseFloat(cols[3], 64)
		closeP, err4 := strconv.ParseFloat(cols[4], 64)
		vol, err5 := strconv.ParseFloat(cols[5], 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil {
			return nil, fmt.Errorf("%s: OHLCV: %v %v %v %v %v", path, err1, err2, err3, err4, err5)
		}
		out = append(out, row{Begin: ts, Open: open, High: high, Low: low, Close: closeP, Volume: int(vol)})
	}
	return out, sc.Err()
}

type row struct {
	Begin      time.Time
	Open, High float64
	Low, Close float64
	Volume     int
}

// resample5 агрегирует 1-минутные бары в 5-минутные с теми же границами бакетов,
// что moex.resampleMinutes: bucket = Unix/300, Open первого, High/Low макс/мин,
// Close последнего, Volume суммой, Begin — начало бакета в МСК.
func resample5(in []row) []row {
	var out []row
	var cur *row
	var curBucket int64 = -1
	for i := range in {
		c := in[i]
		b := c.Begin.Unix() / 300
		if cur != nil && b == curBucket {
			if c.High > cur.High {
				cur.High = c.High
			}
			if c.Low < cur.Low {
				cur.Low = c.Low
			}
			cur.Close = c.Close
			cur.Volume += c.Volume
			continue
		}
		nc := c
		nc.Begin = time.Unix(b*300, 0).In(msk)
		out = append(out, nc)
		cur = &out[len(out)-1]
		curBucket = b
	}
	return out
}

// scanAllBars собирает бары за [from, to) по дням (пропуская отсутствующие файлы).
func scanAllBars(rawDir, ticker string, from, to time.Time, step time.Duration) ([]row, error) {
	var all []row
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		path := rawDay(rawDir, d, ticker)
		rows, err := readDayMinuted(path)
		if err != nil {
			// Файла дня нет (выходной/перерыв) — это ожидаемо для календарных проверок.
			if os.IsNotExist(err) {
				continue
			}
			// Битый файл дня — пропускаем с предупреждением (данные пишутся фоном).
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
			continue
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].Begin.Before(rows[j].Begin) })
		// Фильтр по границам периода (иначе файл дня может содержать ночные бары).
		for _, r := range rows {
			if r.Begin.Before(from) || !r.Begin.Before(to) {
				continue
			}
			all = append(all, r)
		}
	}
	return all, nil
}

// writeCSV пишет OHLCV-фикстуру.
func writeCSV(path string, rows []row) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for _, r := range rows {
		fmt.Fprintf(w, "%d,%s,%s,%s,%s,%d\n",
			r.Begin.Unix(), formatPrice(r.Open), formatPrice(r.High), formatPrice(r.Low), formatPrice(r.Close), r.Volume)
	}
	return w.Flush()
}

func formatPrice(v float64) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', 6, 64), "0"), ".")
}

func main() {
	rawDir := flag.String("raw", "ai_strategy_data/raw", "каталог raw 1-минутных баров (tradertip)")
	flag.Parse()

	var total int
	for _, tk := range tickers5m {
		rows, err := scanAllBars(*rawDir, tk, from5m, to5m, 24*time.Hour)
		if err != nil {
			fmt.Fprintf(os.Stderr, "scan %s: %v\n", tk, err)
			os.Exit(1)
		}
		r5 := resample5(rows)
		path := filepath.Join("internal/strategy/testdata/ohlcv_5m", tk+".csv")
		if err := writeCSV(path, r5); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", path, err)
			os.Exit(1)
		}
		fmt.Printf("5m %-5s 1m=%6d 5m=%6d -> %s\n", tk, len(rows), len(r5), path)
		total += len(r5)
	}
	for _, tk := range tickers1m {
		rows, err := scanAllBars(*rawDir, tk, from1m, to1m, 24*time.Hour)
		if err != nil {
			fmt.Fprintf(os.Stderr, "scan %s: %v\n", tk, err)
			os.Exit(1)
		}
		path := filepath.Join("internal/moex/testdata/ohlcv_1m", tk+".csv")
		if err := writeCSV(path, rows); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", path, err)
			os.Exit(1)
		}
		fmt.Printf("1m %-5s 1m=%6d -> %s\n", tk, len(rows), path)
		total += len(rows)
	}
	fmt.Printf("итого баров в фикстурах: %d\n", total)
}
