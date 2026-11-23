package main

// datasource_raw.go — офлайн-источник свечей из локального хранилища ИИ-модуля
// (`--data-source raw`): ai_strategy_data/raw/ГГГГ/ММ/ДД/{ТИКЕР}.txt — 1-минутные
// бары (TSV: время RFC3339, open, high, low, close, volume, индикаторы…). Хранилище
// пишется aistrat-рекордером в живых режимах, поэтому бэктесты/свитчи можно гонять
// без сети (MOEX ISS недоступен/задержан): источник агрегирует минуты в рабочий
// интервал (5/10/60) или в дневные свечи (1440) и отдаёт moex.Candle.
// Лоты бумаг офлайн берутся из кэша FIGI аккаунта (loadLotsFromFigiCache).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"tradertip/internal/moex"
)

// rawSource читает 1-минутные бары из хранилища raw и агрегирует их в интервал.
type rawSource struct {
	root      string            // каталог хранилища (…/ai_strategy_data/raw)
	checksums map[string]string // optional registered ticker/day receipts
}

// rawMSK — торговое время хранилища — фикс. пояс МСК (как mskZone у aistrat).
var rawMSK = time.FixedZone("MSK", 3*60*60)

// Candles отдаёт свечи тикера за [from, till] в запрошенном интервале.
func (r *rawSource) Candles(ctx context.Context, ticker string, intervalMinutes int, from, till time.Time) ([]moex.Candle, error) {
	if ctx == nil || r.root == "" || !simulationRawTicker(ticker) || intervalMinutes <= 0 || intervalMinutes > 1440 || 1440%intervalMinutes != 0 || from.IsZero() || till.IsZero() || till.Before(from) {
		return nil, fmt.Errorf("raw: invalid root, ticker, interval or period")
	}
	var mins []moex.Candle
	f := from.In(rawMSK)
	t := till.In(rawMSK)
	for day := time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, rawMSK); !day.After(t); day = day.AddDate(0, 0, 1) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		path := filepath.Join(r.root,
			strconv.Itoa(day.Year()),
			fmt.Sprintf("%02d", int(day.Month())),
			fmt.Sprintf("%02d", day.Day()),
			ticker+".txt")
		checksum := r.checksums[ticker+"/"+day.Format(time.DateOnly)]
		if r.checksums != nil && checksum == "" {
			continue
		}
		part, err := readSimulationRawDay(ctx, path, ticker, day, intervalMinutes, checksum)
		if err != nil {
			if os.IsNotExist(err) && r.checksums == nil {
				continue // A missing file is a gap, not a fabricated candle.
			}
			return nil, fmt.Errorf("raw %s %s: %w", ticker, day.Format("2006-01-02"), err)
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
	return resampleSimulationRaw(mins, intervalMinutes)
}

// readRawDay читает один дневной файл 1-минутных баров.
func readRawDay(path, ticker string) ([]moex.Candle, error) {
	return readSimulationRawDay(context.Background(), path, ticker, time.Time{}, 1440, "")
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
			cur.AddVolume(c)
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
			cur.AddVolume(c)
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
