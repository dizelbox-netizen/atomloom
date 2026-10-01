package main

// datasource_raw.go — офлайн-источник свечей из локального хранилища ИИ-модуля
// (`--data-source raw`): ai_strategy_data/raw/ГГГГ/ММ/ДД/{ТИКЕР}.txt — 1-минутные
// бары (TSV: время RFC3339, open, high, low, close, volume, индикаторы…). Хранилище
// пишется aistrat-рекордером в живых режимах, поэтому бэктесты/свитчи можно гонять
// без сети (MOEX ISS недоступен/задержан): источник агрегирует минуты в рабочий
// интервал (5/10/60) или в дневные свечи (1440) и отдаёт moex.Candle.
// Лоты бумаг офлайн берутся из кэша FIGI аккаунта (loadLotsFromFigiCache).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"tradertip/internal/moex"
)

// rawSource читает 1-минутные бары из хранилища raw и агрегирует их в интервал.
type rawSource struct {
	root string // каталог хранилища (…/ai_strategy_data/raw)
}

// rawMSK — торговое время хранилища — фикс. пояс МСК (как mskZone у aistrat).
var rawMSK = time.FixedZone("MSK", 3*60*60)

// Candles отдаёт свечи тикера за [from, till] в запрошенном интервале.
func (r *rawSource) Candles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]moex.Candle, error) {
	if r.root == "" {
		return nil, fmt.Errorf("raw: не задан каталог хранилища")
	}
	var mins []moex.Candle
	f := from.In(rawMSK)
	t := till.In(rawMSK)
	for day := time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, rawMSK); !day.After(t); day = day.AddDate(0, 0, 1) {
		select {
		case <-ctx.Done():
			return mins, ctx.Err()
		default:
		}
		path := filepath.Join(r.root,
			strconv.Itoa(day.Year()),
			fmt.Sprintf("%02d", int(day.Month())),
			fmt.Sprintf("%02d", day.Day()),
			ticker+".txt")
		part, err := readRawDay(path, ticker)
		if err != nil {
			continue // нет файла за день — рабочий/выходной/нет данных: не ошибка
		}
		mins = append(mins, part...)
	}
	if len(mins) == 0 {
		return nil, fmt.Errorf("raw: нет данных по %s за период", ticker)
	}
	// Фильтр границ [from, till] после сборки (файл дня может содержать бары всего дня).
	out := mins[:0]
	for i := range mins {
		if !mins[i].Begin.Before(from) && !mins[i].Begin.After(till) {
			out = append(out, mins[i])
		}
	}
	mins = out
	if intervalMinutes >= 1440 {
		return resampleRawDaily(mins), nil
	}
	return resampleRaw(mins, intervalMinutes), nil
}

// readRawDay читает один дневной файл 1-минутных баров.
func readRawDay(path, ticker string) ([]moex.Candle, error) {
	f, err := os.Open(path)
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
		// Формат: время \t open \t high \t low \t close \t volume \t …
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
		// Свеча начала минуты: время бара = начало минуты (как у MOEX).
		out = append(out, moex.Candle{
			Open: open, High: high, Low: low, Close: close_,
			Volume: int(vol),
			Begin:  ts.In(rawMSK).Truncate(time.Minute),
		})
	}
	return out, sc.Err()
}

// resampleRaw агрегирует 1-минутные свечи в интервал minutes (бакет по целочисленной
// границе unix/step — как resampleMinutes у moex.Client). Хронологический вход.
func resampleRaw(mins []moex.Candle, minutes int) []moex.Candle {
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
		b.Begin = time.Unix(bucket*step, 0).In(rawMSK)
		out = append(out, b)
		cur = &out[len(out)-1]
		curBucket = bucket
	}
	return out
}

// resampleRawDaily агрегирует в дневные свечи по календарному дню МСК.
func resampleRawDaily(mins []moex.Candle) []moex.Candle {
	if len(mins) == 0 {
		return mins
	}
	out := make([]moex.Candle, 0, len(mins)/500+1)
	var cur *moex.Candle
	var curDay string
	for i := range mins {
		c := mins[i]
		day := c.Begin.In(rawMSK).Format("2006-01-02")
		if cur != nil && day == curDay {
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
		out = append(out, b)
		cur = &out[len(out)-1]
		curDay = day
	}
	return out
}

// figiCacheEntry — запись кэша FIGI (internal/broker держит формат приватным).
type figiCacheEntry struct {
	Figi string `json:"figi"`
	Lot  int    `json:"lot"`
}

// loadLotsFromFigiCache читает карту тикер→лот из кэша FIGI аккаунта — офлайн
// замена MOEX-справочника LotSizes для бэктестов (--data-source raw).
func loadLotsFromFigiCache(path string) map[string]int {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc map[string]figiCacheEntry
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil
	}
	lots := make(map[string]int, len(doc))
	for t, e := range doc {
		if e.Lot > 0 {
			lots[t] = e.Lot
		}
	}
	return lots
}

// sortRawCandles — стабильная сортировка по времени (страховка порядка файлов).
func sortRawCandles(c []moex.Candle) {
	sort.Slice(c, func(i, j int) bool { return c[i].Begin.Before(c[j].Begin) })
}
