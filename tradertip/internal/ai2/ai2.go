// Package ai2 — экспорт собранных ИИ-модулем баров в CSV для python-ансамбля.
// Используется движком (main_ai2.go, фоновый экспорт) и командой cmd/ai2export
// (разовый экспорт/бэктинг).
package ai2

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// Тонкие обёртки для тестируемости (в тестах подменяются на in-memory FS при необходимости).
var (
	osOpen      = os.Open
	osWriteFile = os.WriteFile
	osReadDir   = os.ReadDir
	osMkdirAll  = os.MkdirAll
)

// ReadRawDay читает один дневной файл 1-минутных баров (TSV raw-формата ИИ-модуля):
// time \t open \t high \t low \t close \t volume \t ind \t |strats| \t knifeLows.
func ReadRawDay(path, ticker string) ([]moex.Candle, error) {
	f, err := osOpen(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []moex.Candle
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 6 {
			continue
		}
		ts, err := time.Parse(time.RFC3339, parts[0])
		if err != nil {
			continue
		}
		close_, err := strconv.ParseFloat(parts[4], 64)
		if err != nil || close_ <= 0 {
			continue
		}
		open, _ := strconv.ParseFloat(parts[1], 64)
		high, _ := strconv.ParseFloat(parts[2], 64)
		low, _ := strconv.ParseFloat(parts[3], 64)
		vol, _ := strconv.ParseFloat(parts[5], 64)
		out = append(out, moex.Candle{
			Open: open, High: high, Low: low, Close: close_, Volume: int(vol),
			Begin: ts.In(time.FixedZone("MSK", 3*60*60)).Truncate(time.Minute),
		})
	}
	return out, sc.Err()
}

// Resample агрегирует минутные бары в бары minutes минут (выравнивание по UTC-бакету).
func Resample(mins []moex.Candle, minutes int) []moex.Candle {
	if minutes <= 1 || len(mins) == 0 {
		return mins
	}
	step := int64(minutes * 60)
	out := make([]moex.Candle, 0, len(mins)/minutes+1)
	var cur *moex.Candle
	var curBucket int64 = -1
	for i := range mins {
		c := mins[i]
		bucket := c.Begin.Unix() / step
		if cur != nil && bucket == curBucket {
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
		b := c
		b.Begin = time.Unix(bucket*step, 0)
		out = append(out, b)
		cur = &out[len(out)-1]
		curBucket = bucket
	}
	return out
}

// WriteCSV пишет бары в CSV (date,open,high,low,close,volume).
func WriteCSV(path string, bars []moex.Candle) error {
	var b strings.Builder
	b.WriteString("date,open,high,low,close,volume\n")
	for _, c := range bars {
		fmt.Fprintf(&b, "%s,%.6f,%.6f,%.6f,%.6f,%d\n",
			c.Begin.Format(time.RFC3339), c.Open, c.High, c.Low, c.Close, c.Volume)
	}
	return osWriteFile(path, []byte(b.String()), 0o644)
}

// ExportOnce — один проход экспорта raw→CSV; возвращает число записанных тикеров.
// minBars — минимум 15-мин баров на тикер (прод-порог 120 ≈ неделя; тесты — 0).
func ExportOnce(rawDir, csvDir string, days int, tickers []string, minBars int) int {
	if err := osMkdirAll(csvDir, 0o755); err != nil {
		log.Printf("[ai2] csv-каталог: %v", err)
		return 0
	}
	tickersSet := map[string]bool{}
	for _, t := range tickers {
		tickersSet[strings.ToUpper(t)] = true
	}
	msk := time.FixedZone("MSK", 3*60*60)
	from := time.Now().In(msk).AddDate(0, 0, -days)
	type dayPath struct{ y, m, d string }
	var daysList []dayPath
	for cur := from; !cur.After(time.Now()); cur = cur.AddDate(0, 0, 1) {
		daysList = append(daysList, dayPath{fmt.Sprintf("%04d", cur.Year()),
			fmt.Sprintf("%02d", int(cur.Month())), fmt.Sprintf("%02d", cur.Day())})
	}
	perTicker := map[string][]moex.Candle{}
	for _, dp := range daysList {
		dir := filepath.Join(rawDir, dp.y, dp.m, dp.d)
		ents, err := osReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			name := e.Name()
			if !strings.HasSuffix(name, ".txt") {
				continue
			}
			ticker := strings.TrimSuffix(name, ".txt")
			if len(tickersSet) > 0 && !tickersSet[ticker] {
				continue
			}
			mins, err := ReadRawDay(filepath.Join(dir, name), ticker)
			if err != nil || len(mins) == 0 {
				continue
			}
			perTicker[ticker] = append(perTicker[ticker], mins...)
		}
	}
	written := 0
	for ticker, mins := range perTicker {
		sort.Slice(mins, func(i, j int) bool { return mins[i].Begin.Before(mins[j].Begin) })
		bars := Resample(mins, 15)
		if len(bars) < minBars {
			continue
		}
		if err := WriteCSV(filepath.Join(csvDir, ticker+".csv"), bars); err != nil {
			log.Printf("[ai2] csv %s: %v", ticker, err)
			continue
		}
		written++
	}
	return written
}
