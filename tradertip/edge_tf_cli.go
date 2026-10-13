package main

// Файл edge_tf_cli.go — Фаза 8.2 аудита: CLI-замер сигнального слоя на старших
// таймфреймах (60м/1440м) на ДЛИННОЙ истории (НЕ raw: raw живёт ~30 дней).
// Данные качаются из публичного API MOEX ISS (пагинация в internal/moex),
// кэшируются на диск (data/cache/edge-tf/<ТФ>/<тикер>.json) и догружаются
// инкрементально от последнего кэшированного бара. Замер каузален (точки по
// прошлым барам, форварды — по закрытию последнего бара торгового дня-цели),
// статистическая дисциплина (n<30, Bonferroni |t|≥3.2, сюррогат) — в пакете
// edge. Артефакты: EDGE-TF.md (корень) + data/edge/edge-tf.json.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"time"

	"tradertip/internal/datacenter"
	"tradertip/internal/edge"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

// edgeTFCacheDir — каталог кэша загруженных свечей по (тикер, ТФ).
const edgeTFCacheDir = "data/cache/edge-tf"

// runEdgeTFHistCLI — запуск замера старшего ТФ; программа завершается.
// days — сколько ТОРГОВЫХ дней истории на тикер (60м ≈ 250+, 1440м ≈ 750+);
// top — сколько самых ликвидных бумаг по обороту ₽ (0 — все из списка);
// stocks — рабочий список бумаг (встроенные 112, --config или --all-shares).
func runEdgeTFHistCLI(days, top, tf int, stocks []Stock) {
	if days <= 0 {
		days = 250
	}
	if top <= 0 {
		top = len(stocks)
	}
	if tf != 60 && tf != 1440 {
		log.Fatalf("[edge-tf] --edge-tf-hist поддерживает --edge-tf=60|1440, получено %d", tf)
	}
	horiz := edge.TFLongHorizons(tf)
	msk := time.FixedZone("MSK", 3*60*60)
	today := time.Now().In(msk)
	// Календарное окно с запасом на праздники: N торговых дней ≈ N×7/5 будних + 60.
	fromCal := today.AddDate(0, 0, -(days*7/5 + 60))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	client := moex.NewResilient(30*time.Second,
		datacenter.RetryOpts{Attempts: 6, BaseDelay: 400 * time.Millisecond, MaxDelay: 3 * time.Second}, 4)

	type loaded struct {
		ticker  string
		candles []moex.Candle
		turn    float64
	}
	var uni []loaded
	any := 0
	for _, st := range stocks {
		cs, err := loadTFCached(ctx, client, st.Ticker, tf, fromCal, today, days)
		if err != nil {
			log.Printf("[edge-tf] %s: %v", st.Ticker, err)
			continue
		}
		if len(cs) < 200 {
			continue
		}
		any++
		turn := 0.0
		for _, c := range cs {
			turn += float64(c.Volume) * c.Close
		}
		uni = append(uni, loaded{st.Ticker, cs, turn})
	}
	if len(uni) == 0 {
		log.Fatalf("[edge-tf] не загружено ни одной бумаги (проверьте сеть к MOEX ISS и что %d дней укладываются в лимит API)", days)
	}
	log.Printf("[edge-tf] загружено бумаг: %d из %d (окно: %s … %s)", any, len(stocks), fromCal.Format("2006-01-02"), today.Format("2006-01-02"))
	sort.Slice(uni, func(i, j int) bool { return uni[i].turn > uni[j].turn })
	if len(uni) > top {
		uni = uni[:top]
	}

	// Точки срабатываний стратегий на скользящем окне (как корзина и фаза 1).
	var pts []edge.TFLongPoint
	const evalWindow = 400
	for _, u := range uni {
		pts = append(pts, edge.CollectTFLong(edge.StockInput{Ticker: u.ticker, Candles: u.candles}, tf, evalWindow, horiz)...)
	}
	if len(pts) == 0 {
		log.Fatalf("[edge-tf] точек срабатываний нет — данные не представительны")
	}
	costs := edge.Costs(execution.Default())

	// Сюррогат-контроль методики (рандомизированные входы той же частоты/
	// направлений) считаем ПЕРВЫМ: это рыночная база по горизонтам, которую
	// вердикты строк вычитают из брутто-форварда (см. BuildTFLong).
	cm := map[string][]moex.Candle{}
	for _, u := range uni {
		cm[u.ticker] = u.candles
	}
	rep := &edge.TFLongReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		TF:          tf,
		From:        fromCal.Format("2006-01-02"),
		To:          today.Format("2006-01-02"),
		Tickers:     len(uni),
		Horizons:    horiz,
		BonfT:       edge.TFLongTThr,
		MinN:        edge.MinTFLongN,
		CostAggr:    costs.AggressiveRoundTripPct(),
		CostPass:    costs.PassiveEntryRoundTripPct(),
		Signals:     len(pts),
	}
	rep.Surrogate = edge.SurrogateFor(rand.New(rand.NewSource(42)), cm, pts, horiz)
	rep.Rows = edge.BuildTFLong(pts, tf, horiz, costs, rep.Surrogate)
	edge.SortRows(rep.Rows)
	rep.LiveN, rep.Verdict = edge.TFLongVerdict(rep.Rows)

	// Целостность по топ-тикерам.
	for _, u := range uni {
		rep.Integrity = append(rep.Integrity, edge.IntegrityOf(u.ticker, u.candles, time.Time{}, time.Time{}))
	}

	// Разбивка по тикерам (вкладу бумаг) на самом длинном горизонте.
	lastH := len(horiz) - 1
	for _, x := range edge.BreakdownTFLong(pts, lastH, func(p edge.TFLongPoint) string { return p.Ticker }) {
		rep.ByTicker = append(rep.ByTicker, x)
	}
	// Устойчивость по календарным годам (для 1440м — критерий 2/3 лет).
	if tf == 1440 {
		for _, x := range edge.BreakdownTFLong(pts, lastH, func(p edge.TFLongPoint) string {
			if len(p.Day) >= 4 {
				return p.Day[:4]
			}
			return p.Day
		}) {
			rep.ByYear = append(rep.ByYear, x)
		}
		positive, total := 0, 0
		for _, x := range rep.ByYear {
			if x.Stat.N >= edge.MinTFLongN {
				total++
				if x.Stat.Mean > 0 {
					positive++
				}
			}
		}
		if total > 0 {
			rep.YearFrac = float64(positive) / float64(total)
			rep.YearStable = rep.YearFrac >= 2.0/3.0
		}
	}

	md := edge.RenderTFLongMarkdown(rep)
	if err := edge.TFLongSave("data/edge", rep, md); err != nil {
		log.Fatalf("[edge-tf] отчёт не сохранён: %v", err)
	}
	fmt.Println(md)
	log.Printf("[edge-tf] готово: EDGE-TF.md + data/edge/edge-tf.json (ТФ %dм, топ %d, %d точек, живых пар %d)", tf, len(uni), len(pts), rep.LiveN)
}

// loadTFCached — свечи тикера за окно с дисковым кэшем: читает кэш целевого ТФ,
// докачивает недостающий хвост (от последнего кэшированного бара до today),
// мержит без дублей и обрезает до последних days торговых дней.
func loadTFCached(ctx context.Context, client *moex.Client, ticker string, tf int, from, till time.Time, days int) ([]moex.Candle, error) {
	dir := filepath.Join(edgeTFCacheDir, fmt.Sprintf("%d", tf))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, ticker+".json")
	cached, _ := readCandlesCache(path)
	if len(cached) == 0 {
		cs, err := client.Candles(ctx, ticker, tf, from, till)
		if err != nil {
			return nil, fmt.Errorf("загрузка %s: %w", ticker, err)
		}
		log.Printf("[edge-tf] %s (%dм): скачано с нуля %d баров (%s … %s)", ticker, tf, len(cs),
			timeOfCandle(cs, 0), timeOfCandle(cs, len(cs)-1))
		return trimLastDays(cs, days), writeCandlesCache(path, trimLastDays(cs, days))
	}
	last := cached[len(cached)-1].Begin
	fresh, err := client.Candles(ctx, ticker, tf, last.AddDate(0, 0, 1), till)
	if err != nil {
		// Офлайн-режим: работаем по кэшу (запись о причине — в лог, не в вердикт).
		log.Printf("[edge-tf] %s: докачка не удалась (%v) — по кэшу %d баров", ticker, err, len(cached))
		return trimLastDays(cached, days), nil
	}
	merged := mergeCandles(cached, fresh)
	out := trimLastDays(merged, days)
	if len(fresh) > 0 {
		_ = writeCandlesCache(path, merged)
	}
	return out, nil
}

func readCandlesCache(path string) ([]moex.Candle, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cs []moex.Candle
	if json.Unmarshal(b, &cs) != nil {
		return nil, fmt.Errorf("кэш %s битый", path)
	}
	return cs, nil
}

func writeCandlesCache(path string, cs []moex.Candle) error {
	b, err := json.Marshal(cs)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// mergeCandles — хронологический мёдж двух списков с дедупликацией по Begin.
func mergeCandles(a, b []moex.Candle) []moex.Candle {
	out := append(append([]moex.Candle{}, a...), b...)
	sort.Slice(out, func(i, j int) bool { return out[i].Begin.Before(out[j].Begin) })
	var uniq []moex.Candle
	for _, c := range out {
		if len(uniq) > 0 && uniq[len(uniq)-1].Begin.Equal(c.Begin) {
			continue
		}
		uniq = append(uniq, c)
	}
	return uniq
}

// trimLastDays — оставляет последние days уникальных торговых дней (МСК).
func trimLastDays(cs []moex.Candle, days int) []moex.Candle {
	if len(cs) == 0 {
		return cs
	}
	seen := map[string]bool{}
	trimLeft := 0
	for i := len(cs) - 1; i >= 0; i-- {
		k := cs[i].Begin.Format("2006-01-02")
		if !seen[k] {
			seen[k] = true
			if len(seen) > days {
				trimLeft = i + 1
				break
			}
		}
	}
	return cs[trimLeft:]
}

func timeOfCandle(cs []moex.Candle, i int) string {
	if i < 0 || i >= len(cs) {
		return "-"
	}
	return cs[i].Begin.Format("2006-01-02")
}
