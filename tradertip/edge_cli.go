package main

// Фаза 1 переработки (07.10.2026): CLI edge-отчёта (--edge-report).
// Диагностика предсказательной силы сигналов вне торговли: все точки
// срабатывания стратегий на истории raw-баров (резэмплинг в ТФ --edge-tf) +
// закрытые сделки аккаунта «как торговались». Артефакты: EDGE.md (корень
// репозитория) и data/edge/edge-report.json.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/edge"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

// runEdgeReportCLI — сборка и запись edge-отчёта; после записи программа завершается.
func runEdgeReportCLI(days, top int, tf int) {
	if days <= 0 {
		days = 30
	}
	if top <= 0 {
		top = 20
	}
	if tf != 5 && tf != 60 && tf != 1440 {
		log.Fatalf("[edge] --edge-tf поддерживает 5/60/1440 минут, получено %d", tf)
	}
	// Рабочий список — встроенные 112; отбор по обороту ₽ за окно.
	list := defaultStocks
	type loaded struct {
		ticker  string
		candles []moex.Candle
		turn    float64
	}
	var uni []loaded
	for _, st := range list {
		minutes := parseRawMinutes(st.Ticker, days+3)
		if len(minutes) < 200 {
			continue
		}
		cs := edge.ResampleMinutes(minutesToCandles(minutes), tf)
		if len(cs) < 30 {
			continue
		}
		turn := 0.0
		for _, c := range cs {
			turn += float64(c.Volume) * c.Close
		}
		uni = append(uni, loaded{st.Ticker, cs, turn})
	}
	if len(uni) == 0 {
		log.Fatalf("[edge] нет данных raw за %d дней (ai_strategy_data/raw)", days)
	}
	sort.Slice(uni, func(i, j int) bool { return uni[i].turn > uni[j].turn })
	if len(uni) > top {
		uni = uni[:top]
	}
	// Точки срабатываний стратегий.
	var pts []edge.Point
	from, to := "", ""
	for _, u := range uni {
		pts = append(pts, edge.CollectStock(edge.StockInput{Ticker: u.ticker, Candles: u.candles}, tf, 400)...)
		for _, c := range u.candles {
			d := c.Begin.Format("2006-01-02")
			if from == "" || d < from {
				from = d
			}
			if d > to {
				to = d
			}
		}
	}
	costs := edge.Costs(execution.Default())
	rep := edge.BuildFromSignals(pts, costs)
	rep.From, rep.To = from, to
	// Закрытые сделки аккаунта (последний активный аккаунт с данными).
	acc := newestAccountDir()
	if acc != "" {
		trades, _ := edge.LoadTrades(acc, days)
		tp, twarn := edge.TradePointsOf(trades)
		tr := edge.BuildFromTrades(tp, costs)
		tr.From, tr.To = rep.From, rep.To
		rep.Trades = tr.Trades
		rep.Warn = append(rep.Warn, twarn...)
		rep.Rows = append(rep.Rows, tr.Rows...)
		if tr.Trades == 0 {
			rep.Warn = append(rep.Warn, "закрытых сделок за окно нет — раздел «как торговались» отсутствует")
		}
	} else {
		rep.Warn = append(rep.Warn, "каталог аккаунта с закрытыми сделками не найден")
	}
	md := edge.RenderMarkdown(rep)
	if err := edge.Save("data/edge", rep, md); err != nil {
		log.Fatalf("[edge] отчёт не сохранён: %v", err)
	}
	// EDGE.md — в корень (артефакт уровня AUDIT.md).
	_ = os.WriteFile("EDGE.md", []byte(md), 0o644)
	fmt.Println(md)
	log.Printf("[edge] готово: EDGE.md + data/edge/edge-report.json (ТФ %dм, топ %d бумаг по обороту)", tf, len(uni))
}

// minutesToCandles — 1-минутные бары в moex.Candle (для резэмплинга).
func minutesToCandles(minutes []aistrat.Bar) []moex.Candle {
	out := make([]moex.Candle, 0, len(minutes))
	for _, m := range minutes {
		out = append(out, moex.Candle{Begin: m.Time, Open: m.Open, High: m.High, Low: m.Low, Close: m.Close, Volume: int(m.Volume)})
	}
	return out
}

// newestAccountDir — каталог data/<аккаунт> с самой свежей закрытой сделкой.
func newestAccountDir() string {
	entries, err := os.ReadDir("data")
	if err != nil {
		return ""
	}
	var best string
	var bestTime time.Time
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		days, _ := filepath.Glob(filepath.Join("data", e.Name(), "2*", "*", "*.json"))
		sort.Strings(days)
		if len(days) == 0 {
			continue
		}
		last := days[len(days)-1]
		if fi, err := os.Stat(last); err == nil && fi.ModTime().After(bestTime) {
			bestTime = fi.ModTime()
			best = filepath.Join("data", e.Name())
		}
	}
	return best
}
