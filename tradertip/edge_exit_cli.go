package main

// Файл edge_exit_cli.go — Фаза 8.3 аудита: CLI-замер ПРАВИЛ ВЫХОДА на живой паре
// фазы 8.2. Входы ЗАМОРОЖЕНЫ: загружаем ТОЛЬКО из дискового кэша 8.2
// (data/cache/edge-tf/60|1440), точки считаем тем же CollectTFLong (окно 400,
// горизонты 8.2); сеть не используется (иначе данные могли бы сдвинуться, а
// входы 8.3 обязаны совпасть с 8.2). Перебор выходов поэтапный (A — стоп,
// B — цель на лучшем стопе, C — трейлинг на лучшем стопе+цели), дисциплина и
// сюррогат — в пакете edge. Артефакты: EDGE-EXIT.md (корень) +
// data/edge/edge-exit.json.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"tradertip/internal/edge"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

// exitLivePairs — живые пары фазы 8.2 (входы 8.3 заморожены): ТФ, стратегия,
// горизонт (торговых дней). Источник: вердикты EDGE-TF.md от 2026-10-08.
var exitLivePairs = []edge.PairSpec{
	{Strat: "пробой-ретест", TF: 60, Hold: 1, Pair: "пробой-ретест/60м/1д"},
	{Strat: "моментум", TF: 60, Hold: 3, Pair: "моментум/60м/3д"},
	{Strat: "пробой-ретест", TF: 60, Hold: 3, Pair: "пробой-ретест/60м/3д"},
	{Strat: "моментум", TF: 60, Hold: 5, Pair: "моментум/60м/5д"},
	{Strat: "моментум", TF: 1440, Hold: 20, Pair: "моментум/1440м/20д"},
	{Strat: "отскок-тренд", TF: 1440, Hold: 20, Pair: "отскок-тренд/1440м/20д"},
	{Strat: "объёмы", TF: 1440, Hold: 20, Pair: "объёмы/1440м/20д"},
	{Strat: "композит", TF: 1440, Hold: 20, Pair: "композит/1440м/20д"},
	{Strat: "моментум", TF: 1440, Hold: 10, Pair: "моментум/1440м/10д"},
	{Strat: "отскок-тренд", TF: 1440, Hold: 10, Pair: "отскок-тренд/1440м/10д"},
	{Strat: "моментум", TF: 1440, Hold: 5, Pair: "моментум/1440м/5д"},
}

// runEdgeExitCLI — запуск фазы 8.3; программа завершается. Читает кэш 8.2,
// считает точки, симулирует выходы и пишет EDGE-EXIT.md + data/edge/edge-exit.json.
func runEdgeExitCLI() {
	const evalWindow = 400
	costs := edge.Costs(execution.Default())
	costAggr := costs.AggressiveRoundTripPct() // 0.30
	const costPsv = 0.15                       // полспреда, вход лимиткой (ТЗ 8.3 п.6)

	// Окна 8.2 (см. EDGE-TF.md): 60м — 250 ТД, 1440м — 750 ТД; топ-20 по обороту.
	daysByTF := map[int]int{60: 250, 1440: 750}
	topByTF := map[int]int{60: 20, 1440: 20}

	var reports []*edge.ExitReport
	for _, tf := range []int{60, 1440} {
		cm, tks, err := readEdgeTFCache(tf, daysByTF[tf], topByTF[tf])
		if err != nil {
			log.Fatalf("[edge-exit] кэш ТФ %dм: %v", tf, err)
		}
		if len(cm) == 0 {
			log.Fatalf("[edge-exit] пустой кэш %dм — сначала фаза 8.2 (--edge-tf-hist)", tf)
		}
		log.Printf("[edge-exit] %dм: бумаг после окна 8.2 (top-%d по обороту) %d", tf, topByTF[tf], len(cm))

		// Точки срабатываний — тем же CollectTFLong, что 8.2 (окно 400).
		pts := map[string][]edge.TFLongPoint{}
		horiz := edge.TFLongHorizons(tf)
		for _, tk := range tks {
			for _, p := range edge.CollectTFLong(edge.StockInput{Ticker: tk, Candles: cm[tk]}, tf, evalWindow, horiz) {
				pts[p.Strat] = append(pts[p.Strat], p)
			}
		}
		// Только пары этого ТФ.
		var pairs []edge.PairSpec
		valid := 0
		for _, ps := range exitLivePairs {
			if ps.TF != tf {
				continue
			}
			if n := len(pts[ps.Strat]); n == 0 {
				log.Fatalf("[edge-exit] пара %s: точек нет — входы 8.2 не воспроизведены", ps.Pair)
			}
			pairs = append(pairs, ps)
			valid++
		}
		if valid == 0 {
			continue
		}
		log.Printf("[edge-exit] %dм: живых пар %d — симуляция выходов (A/B/C)", tf, valid)
		in := edge.ExitInput{
			Candles: cm,
			Points:  pts,
			CostRTC: costAggr,
			CostPsv: costPsv,
			Seed:    42,
		}
		reports = append(reports, edge.BuildExitReport(in, pairs))
	}
	if len(reports) == 0 {
		log.Fatalf("[edge-exit] нет ни одного отчёта по ТФ")
	}
	rep := edge.MergeExitReports(reports...)

	md := edge.RenderExitMarkdown(rep)
	if err := edge.ExitSave("data/edge", rep, md); err != nil {
		log.Fatalf("[edge-exit] отчёт не сохранён: %v", err)
	}
	fmt.Println(md)
	log.Printf("[edge-exit] готово: EDGE-EXIT.md + data/edge/edge-exit.json (пар %d, комбинаций %d, живых %d, полных критериев %d)",
		len(rep.Pairs), rep.TotalChecked, rep.LiveNatural, rep.LiveFull)
}

// readEdgeTFCache — кэш свечей 8.2 одного ТФ: (тикер → свечи) за то же
// торговое окно (trimLastDays, как 8.2) и топ-N по обороту ₽ за окно.
// Сеть не используется — входы 8.3 обязаны совпасть с 8.2.
func readEdgeTFCache(tf, days, topN int) (map[string][]moex.Candle, []string, error) {
	dir := filepath.Join(edgeTFCacheDir, fmt.Sprintf("%d", tf))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	type c struct {
		tk   string
		cs   []moex.Candle
		turn float64
	}
	var all []c
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		tk := strings.TrimSuffix(e.Name(), ".json")
		full, err := readCandlesCache(filepath.Join(dir, e.Name()))
		if err != nil || len(full) < 30 {
			continue
		}
		cs := trimLastDays(full, days) // окно 8.2
		if len(cs) < 200 {
			continue // как в 8.2 runEdgeTFHistCLI
		}
		turn := 0.0
		for _, x := range cs {
			turn += float64(x.Volume) * x.Close
		}
		all = append(all, c{tk, cs, turn})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].turn > all[j].turn })
	if len(all) > topN {
		all = all[:topN]
	}
	out := map[string][]moex.Candle{}
	tks := make([]string, 0, len(all))
	for _, x := range all {
		out[x.tk] = x.cs
		tks = append(tks, x.tk)
	}
	sort.Strings(tks) // детерминизм путей к свечам
	return out, tks, nil
}
