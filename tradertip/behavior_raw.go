package main

// behavior_raw.go — дневные бары из RAW-архива поминутных данных
// (ai_strategy_data/raw/<ГГГГ>/<ММ>/<ДД>/<тикер>.txt): дневные OHLCV
// агрегируются из минуток (только первые 6 колонок строки — быстрый разбор,
// полный decodeLine с индикаторами не нужен). Сегодняшний (неполный) день
// исключается. Результат кэшируется в data/behavior/cache/<тикер>.json, чтобы
// повторные исследования не перечитывали 80+ ГБ.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/risk"
)

// rawYears — доступные годы RAW-архива (отсортированы).
func rawYears(root string) []int {
	ents, err := osReadDirLocal(root)
	if err != nil {
		return nil
	}
	var years []int
	for _, e := range ents {
		if y, err := strconv.Atoi(e); err == nil && y >= 2010 && y <= time.Now().Year() {
			years = append(years, y)
		}
	}
	sort.Ints(years)
	return years
}

// rawDailyBars — дневные бары тикера из RAW-архива (сегодня исключён).
func rawDailyBars(root, ticker string) []behavior.Bar {
	today := time.Now().In(risk.MSK).Format("2006-01-02")
	var bars []behavior.Bar
	cur := behavior.Bar{}
	curDay := ""
	flush := func() {
		if curDay != "" && curDay != today && curBarValid(cur) {
			bars = append(bars, cur)
		}
		cur = behavior.Bar{}
		curDay = ""
	}
	for _, y := range rawYears(root) {
		for m := 1; m <= 12; m++ {
			dir := filepath.Join(root, pad2(y), pad2(m))
			days, err := osReadDirLocal(dir)
			if err != nil {
				continue
			}
			sort.Strings(days)
			for _, d := range days {
				day := fmt.Sprintf("%04d-%02d-%s", y, m, d) // полный день из структуры каталогов
				if day == today {                           // неполный день — не историческое поведение
					continue
				}
				p := filepath.Join(dir, d, ticker+".txt")
				f, err := osOpenLocal(p)
				if err != nil {
					continue
				}
				sc := bufio.NewScanner(f)
				sc.Buffer(make([]byte, 0, 64*1024), 256*1024)
				had := false
				for sc.Scan() {
					line := sc.Text()
					if line == "" {
						continue
					}
					f1 := strings.SplitN(line, "\t", 7)
					if len(f1) < 6 {
						continue
					}
					// f[0] — время (RFC3339 MSK); O H L C V — f[1..5]
					o, err1 := strconv.ParseFloat(f1[1], 64)
					h, err2 := strconv.ParseFloat(f1[2], 64)
					l, err3 := strconv.ParseFloat(f1[3], 64)
					c, err4 := strconv.ParseFloat(f1[4], 64)
					v, err5 := strconv.ParseFloat(f1[5], 64)
					if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil {
						continue
					}
					if o <= 0 || c <= 0 || v <= 0 {
						continue
					}
					if !had {
						flush()
						curDay = day
						cur = behavior.Bar{Open: o, High: h, Low: l, Close: c, Volume: int(v)}
						if t, err := time.ParseInLocation("2006-01-02", day, risk.MSK); err == nil {
							cur.Date = t
						}
						had = true
						continue
					}
					if h > cur.High {
						cur.High = h
					}
					if l < cur.Low {
						cur.Low = l
					}
					cur.Close = c
					cur.Volume += int(v)
				}
				_ = fCloseLocal(f)
			}
		}
	}
	flush()
	return bars
}

func curBarValid(b behavior.Bar) bool {
	return b.Open > 0 && b.Close > 0 && b.Volume > 0 && !b.Date.IsZero()
}

func pad2(v int) string {
	if v < 10 {
		return "0" + strconv.Itoa(v)
	}
	return strconv.Itoa(v)
}

// Локальные обёртки файловых операций (для тестов с подменой корня не нужны —
// просто читаем диск напрямую).
func osReadDirLocal(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		names = append(names, e.Name())
	}
	return names, nil
}

func osOpenLocal(p string) (*os.File, error) { return os.Open(p) }

func fCloseLocal(f *os.File) error { return f.Close() }
