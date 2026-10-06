package main

// Запуск фонового задания слоёного оптимизатора (06.10.2026).

import (
	"context"
	"fmt"
	"log"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

func (g *optJob) run(ctx context.Context, d *dashboard, days, top int) {
	defer func() {
		if r := recover(); r != nil {
			g.fail(fmt.Sprintf("паника оптимизатора: %v", r))
		}
	}()
	started := time.Now()
	cfg := loadOptCfg()
	ai := d.ai
	if ai == nil && d.eng != nil {
		ai = d.eng.ai
	}

	// Данные: opt + val + сдвиги фолдов + прогрев.
	needDays := cfg.OptDays + cfg.ValDays + (cfg.Folds-1)*cfg.ShiftDays + 3
	if days > 0 && days < needDays {
		needDays = days
	}
	g.setPhase("загрузка данных", fmt.Sprintf("%d дней, топ %d", needDays, top))
	uni, warn := optLoadData(ctx, d, needDays, top, ai, func(note string) { g.setPhase("нейросеть: реплей", note) })
	if ctx.Err() != nil {
		g.mu.Lock()
		g.st.Running, g.st.Cancelled, g.st.Phase = false, true, "отменено"
		g.mu.Unlock()
		return
	}
	if len(uni) == 0 {
		g.fail(strings.Join(warn, "; "))
		return
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, AI: u.aiArr, WarmupBars: 240})
	}
	dayList, _ := optTimeline(bsp)
	g.mu.Lock()
	g.st.Warn = warn
	if len(dayList) < cfg.MinDays {
		g.st.Warn = append(g.st.Warn, fmt.Sprintf("торговых дней %d < MIN_DAYS %d — результат НЕ production, только наблюдение", len(dayList), cfg.MinDays))
	}
	g.mu.Unlock()

	folds := wfWindows(dayList, cfg.OptDays, cfg.ValDays, cfg.ShiftDays, cfg.Folds)
	if len(folds) == 0 {
		g.fail("данных недостаточно даже для одного фолда (нужно opt+val торговых дней)")
		return
	}
	g.mu.Lock()
	g.st.Folds = folds
	g.mu.Unlock()

	// Диагностика (п.2 ТЗ): пороги, не оставляющие N_MIN сигналов, — стоп.
	g.setPhase("диагностика сигналов", fmt.Sprintf("фолд %s…%s", folds[0].OptStart, folds[0].OptEnd))
	sigInd := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	fold0 := optFoldSlice(bsp, folds[0], 240)
	if len(fold0) == 0 {
		g.fail("фолд 0 пуст — данных мало")
		return
	}
	diag := backtest.Diagnose(sigInd, fold0, gridParamsOf(gridBaseCombo()), 30)
	if diag.Signals < cfg.Fit.NMin {
		g.fail(fmt.Sprintf("НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ: кандидатов входа %d < N_MIN %d — сигнал не проходит фильтры/выборка мала", diag.Signals, cfg.Fit.NMin))
		return
	}
	anyTh := false
	for _, f := range diag.Filters {
		for _, lv := range f.Levels {
			if lv.Passed >= cfg.Fit.NMin {
				anyTh = true
			}
		}
	}
	if !anyTh {
		g.fail("НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ: ни один порог не оставляет ≥ N_MIN сигналов")
		return
	}
	g.setPhase("кэш сигналов", "")

	// Ключ дедупликации: уже прогоны конфигурации не гоняем повторно.
	seen := optRegistrySeen()
	budgetLeft := int32(cfg.MaxRuns)
	deadline := started.Add(time.Duration(cfg.MaxMinutes) * time.Minute)

	ec := &evalCtx{stocks: fold0, sigCache: backtest.PrecomputeSignals(sigInd, fold0, gridParamsOf(gridBaseCombo())),
		dayTimes: optDayOfTimes(fold0), valStart: folds[0].ValStart, fit: cfg.Fit}
	pool := startEvalPool(ctx, ec)
	defer pool.close()

	var bestPtr atomic.Pointer[optRes]
	var valids []optRes
	var histMu histLock
	hist := map[string][]optHistItem{}
	best := gridBaseCombo()
	baseRes := pool.submit(best)
	if baseRes.Valid {
		bestRes := baseRes
		bestPtr.Store(&bestRes)
		valids = append(valids, baseRes)
	}
	bestFit := baseRes.Fitness
	bestCfg := best
	g.mu.Lock()
	g.st.Best = &baseRes
	g.mu.Unlock()
	log.Printf("[opt] база: фитнес %.0f, сделок %d, валид %v (%s)", baseRes.Fitness, baseRes.N, baseRes.Valid, baseRes.Reason)

	chunks := optChunks(optApplyATRRanges(gridAxesAll(false), cfg), cfg.ChunkSize)
	g.mu.Lock()
	g.st.Total, g.st.Done = len(chunks), 0
	g.mu.Unlock()
	chunkRuns := cfg.MaxRuns / maxInt(len(chunks), 1)
	if chunkRuns < 12 {
		chunkRuns = 12
	}
	tops := optSeedTop(cfg.SeedTop)
	rnd := rand.New(rand.NewSource(time.Now().UnixNano()))
	skipped := int32(0)
	sensByCombo := map[string][]string{}

	evalC := func(ch optChunk, c gridCombo) optRes {
		layer, chunkIdx := ch.Layer, ch.Idx
		key := optComboKey(c)
		if seen[key] {
			atomic.AddInt32(&skipped, 1)
			return optRes{Fitness: math.Inf(-1), Reason: "дубль"}
		}
		seen[key] = true
		r := pool.submit(c)
		atomic.AddInt32(&budgetLeft, -1)
		vals := map[string]float64{}
		for _, d := range ch.Defs {
			vals[d.Name] = optGet(c, d)
		}
		histMu.Lock()
		hist[chKey(layer, chunkIdx)] = append(hist[chKey(layer, chunkIdx)], optHistItem{vals: vals, fitness: r.Fitness, valid: r.Valid})
		histMu.Unlock()
		optRegistryAppend(map[string]any{"ts": time.Now().Format(time.RFC3339), "layer": layer, "chunk": chunkIdx,
			"key": key, "fitness": r.Fitness, "valid": r.Valid, "reason": r.Reason,
			"n": r.N, "expect": r.Expect, "tStat": r.TStat, "dd": r.DD, "testPnl": r.TestPnL})
		if r.Valid {
			valids = append(valids, r)
			if r.Fitness > bestFit {
				bestFit, bestCfg = r.Fitness, c
				br := r
				bestPtr.Store(&br)
				g.mu.Lock()
				g.st.Best = &br
				g.mu.Unlock()
			}
		}
		return r
	}

layers:
	for _, ch := range chunks {
		if ctx.Err() != nil {
			break
		}
		if time.Now().After(deadline) || atomic.LoadInt32(&budgetLeft) <= 0 {
			break
		}
		names := make([]string, 0, len(ch.Defs))
		for _, dd := range ch.Defs {
			names = append(names, dd.Name)
		}
		g.setPhase(fmt.Sprintf("слой %d, набор %d", ch.Layer, ch.Idx+1), strings.Join(names, ", "))
		layerLog := optLayerLog{Layer: ch.Layer, Chunk: ch.Idx + 1, Names: strings.Join(names, ", ")}
		runs, stop := 0, ""
		if cfg.Engine == "ga" {
			// ГА: сиды (случайные + из ТОПа) → поколения с элитизмом.
			var pop []map[string]float64
			var fits []float64
			seedN := cfg.SeedRandom + cfg.SeedTop
			if seedN > chunkRuns {
				seedN = chunkRuns
			}
			for i := 0; i < seedN; i++ {
				var vals map[string]float64
				if i < cfg.SeedRandom {
					vals = optRandomCombo(ch, rnd)
				} else {
					vals = optSeedTopVals(ch, tops, rnd)
				}
				r := evalC(ch, applyVals(bestCfg, ch, vals))
				pop = append(pop, vals)
				fits = append(fits, r.Fitness)
				runs++
				if ctx.Err() != nil || atomic.LoadInt32(&budgetLeft) <= 0 {
					break
				}
			}
			for gen := 0; gen < cfg.Generations && runs < chunkRuns; gen++ {
				if ctx.Err() != nil || time.Now().After(deadline) || atomic.LoadInt32(&budgetLeft) <= 0 {
					stop = "лимит бюджета"
					break
				}
				pop = gaEvolve(ch, pop, fits, cfg.Elitism, rnd)
				fits = fits[:0]
				for _, vals := range pop {
					if runs >= chunkRuns {
						break
					}
					r := evalC(ch, applyVals(bestCfg, ch, vals))
					fits = append(fits, r.Fitness)
					runs++
				}
			}
		} else {
			// TPE: сиды, далее сэмплы суррогата по независимым осям.
			for runs < chunkRuns {
				if ctx.Err() != nil {
					stop = "отменено"
					break
				}
				if time.Now().After(deadline) || atomic.LoadInt32(&budgetLeft) <= 0 {
					stop = "лимит бюджета"
					break
				}
				var vals map[string]float64
				switch {
				case runs < cfg.SeedRandom:
					vals = optRandomCombo(ch, rnd)
				case runs < cfg.SeedRandom+cfg.SeedTop:
					vals = optSeedTopVals(ch, tops, rnd)
				default:
					vals = tpeSample(ch, hist[chKey(ch.Layer, ch.Idx)], 0.15, rnd)
				}
				evalC(ch, applyVals(bestCfg, ch, vals))
				runs++
			}
		}
		layerLog.Runs = runs
		layerLog.Stop = stop
		if b := bestPtr.Load(); b != nil {
			layerLog.Best = b.Desc
			layerLog.Detail = fmt.Sprintf("фитнес %.0f, сделок %d, ожидание %.0f ₽/сделку, t=%.2f", b.Fitness, b.N, b.Expect, b.TStat)
		}
		// Чувствительность/плато по активным осям (п.7 ТЗ).
		if b := bestPtr.Load(); b != nil && b.Valid && ctx.Err() == nil && atomic.LoadInt32(&budgetLeft) > 0 {
			newCfg, flagged := optSensitivity(pool, b, ch, &budgetLeft, cfg)
			if len(flagged) > 0 {
				layerLog.Detail += fmt.Sprintf("; переобученные оси (сдвиг ±1 роняет фитнес >%.0f%%): %s — сужено к плато", cfg.SensPct, strings.Join(flagged, ", "))
				sensByCombo[optComboKey(newCfg)] = append(sensByCombo[optComboKey(newCfg)], flagged...)
			}
			bestCfg = newCfg
			r := evalC(ch, bestCfg)
			if r.Valid && r.Fitness > bestFit {
				bestFit = r.Fitness
			}
		}
		g.mu.Lock()
		g.st.Layers = append(g.st.Layers, layerLog)
		g.st.Done++
		g.st.Pct = 100 * float64(g.st.Done) / float64(len(chunks))
		g.mu.Unlock()
		log.Printf("[opt] слой %d набор %d: прогонов %d (%s)", ch.Layer, ch.Idx+1, runs, layerLog.Detail)
		if stop != "" {
			break layers
		}
	}

	bestRes := bestPtr.Load()
	if bestRes == nil || !bestRes.Valid {
		reason := "все прогоны невалидны"
		if bestRes != nil && bestRes.Reason != "" {
			reason = bestRes.Reason
		}
		g.mu.Lock()
		g.st.Verdict = fmt.Sprintf("НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ: %s (сигнал не проходит фильтры / выборка мала / просадка превышена)", reason)
		g.st.Phase, g.st.Running = "готово", false
		g.mu.Unlock()
		optSaveReport(g.snapshot())
		return
	}

	// Walk-forward топ-K валидных (пп.5 ТЗ).
	sort.SliceStable(valids, func(i, j int) bool { return valids[i].Fitness > valids[j].Fitness })
	if len(valids) > cfg.TopK {
		valids = valids[:cfg.TopK]
	}
	g.setPhase("walk-forward", fmt.Sprintf("кандидатов %d, фолдов %d", len(valids), len(folds)-1))
	stable, tested := optWalkForward(cfg, bsp, folds, valids, sigInd)
	log.Printf("[opt] walk-forward: устойчивых %d из %d проверенных", len(stable), len(tested))
	g.mu.Lock()
	g.st.Done++
	g.mu.Unlock()

	// Финальная конфигурация: голосование (дефолт) или лучший по сумме test P/L.
	final := bestRes.Cfg
	finalNote := "лучший по фитнесу окна оптимизации"
	switch {
	case cfg.Finalize == "best" && len(stable) > 0:
		final = stable[0].Cfg
		finalNote = "лучший по сумме test P/L"
	case len(stable) > 0:
		final = optVoteCombo(stable)
		finalNote = fmt.Sprintf("голосование %d устойчивых", len(stable))
	case len(valids) > 1:
		final = optVoteCombo(valids)
		finalNote = fmt.Sprintf("голосование %d валидных (нет устойчивых)", len(valids))
	}

	// Стратификация (пп.6 ТЗ).
	var profiles []optProfile
	if cfg.Stratify && ctx.Err() == nil {
		g.setPhase("профили акций", "")
		profiles = optStratify(cfg, uni, folds, final, sigInd)
	}

	g.mu.Lock()
	st := &g.st
	finalRes := *bestRes
	finalRes.Cfg = final
	finalRes.Desc = describeCfg(final)
	finalRes.Sens = dedupStr(sensByCombo[optComboKey(finalRes.Cfg)])
	st.Best = &finalRes
	if len(stable) > 0 {
		st.Verdict = fmt.Sprintf("ЛУЧШИЙ ВАЛИДНЫЙ (устойчивый в %d/%d фолдах): фитнес %.0f, expectancy %.0f ₽/сделку, t=%.2f, сделок %d, DD %.1f%%; финал: %s",
			stable[0].FoldsOK, len(folds)-1, bestRes.Fitness, bestRes.Expect, bestRes.TStat, bestRes.N, bestRes.DD*100, finalNote)
	} else {
		st.Verdict = fmt.Sprintf("ЛУЧШИЙ ВАЛИДНЫЙ: фитнес %.0f, expectancy %.0f ₽/сделку, t=%.2f, сделок %d; walk-forward НЕ подтверждён — только наблюдение; финал: %s",
			bestRes.Fitness, bestRes.Expect, bestRes.TStat, bestRes.N, finalNote)
	}
	st.Top = topN(valids, 20)
	for i := range st.Top {
		st.Top[i].Sens = dedupStr(sensByCombo[optComboKey(st.Top[i].Cfg)])
	}
	st.Profiles = profiles
	st.Skipped = int(skipped)
	st.Phase, st.Running = "готово", false
	st.BuiltAt = time.Now().Format("02.01.2006 15:04")
	g.mu.Unlock()
	optSaveReport(g.snapshot())
	log.Printf("[opt] готово за %.0f мин: %s", time.Since(started).Minutes(), st.Verdict)
}

func topN(valids []optRes, n int) []optRes {
	if len(valids) > n {
		return valids[:n]
	}
	return valids
}

// ─── Хелперы истории суррогата ───────────────────────────────────────────────

type histLock struct{ mu sync.Mutex }

func (h *histLock) Lock()   { h.mu.Lock() }
func (h *histLock) Unlock() { h.mu.Unlock() }

func chKey(layer, chunk int) string { return fmt.Sprintf("%d:%d", layer, chunk) }

// ─── CLI-режим: --tune-opt=N ─────────────────────────────────────────────────

// runTuneOptCLI — синхронный прогон слоёного оптимизатора из консоли
// (без web-дашборда): отчёт в stdout, программа завершается.
func runTuneOptCLI(days, top int, ai *aistrat.AIStrategy) {
	if loadOptCfg().Mode == "legacy" {
		fmt.Println("mode=legacy в data/tune/optimizer.json — прежний картезианский грид доступен карточкой «Подобрать сейчас» на /auto-tune или флагами грида")
		return
	}
	d := &dashboard{tuneDataDir: "data"}
	if ai != nil {
		d.ai = ai
	}
	j := d.optJobP()
	j.run(context.Background(), d, days, top)
	st := j.snapshot()
	fmt.Println("════════ СЛОЁНЫЙ ОПТИМИЗАТОР ════════")
	if st.Error != "" {
		fmt.Println("ОШИБКА: " + st.Error)
	}
	if st.Verdict != "" {
		fmt.Println(st.Verdict)
	}
	if st.Best != nil {
		fmt.Printf("конфиг: %s\n", st.Best.Desc)
		fmt.Printf("фитнес %.0f | expectancy %.0f ₽/сделку | t=%.2f | сделок %d (test %d) | P/L %.0f ₽ | PF %.2f | DD %.1f%%\n",
			st.Best.Fitness, st.Best.Expect, st.Best.TStat, st.Best.N, st.Best.NTest, st.Best.PnL, st.Best.PF, st.Best.DD*100)
	}
	if len(st.Layers) > 0 {
		fmt.Println("── Слои ──")
		for _, l := range st.Layers {
			fmt.Printf("  слой %d.%d [%d прогонов] %s%s\n", l.Layer, l.Chunk, l.Runs, l.Detail, stopMark(l.Stop))
		}
	}
	if len(st.Profiles) > 0 {
		fmt.Println("── Профили ──")
		for _, p := range st.Profiles {
			fmt.Printf("  «%s»: %s\n", p.Name, strings.Join(p.Tickers, ", "))
			for k, v := range p.Th {
				fmt.Printf("    %s = %.3g\n", k, v)
			}
		}
	}
	if st.Skipped > 0 {
		fmt.Printf("дедупликация: пропущено повторов %d\n", st.Skipped)
	}
	for _, w := range st.Warn {
		fmt.Println("⚠ " + w)
	}
	fmt.Println("═══════════════════════════════════════")
}

func stopMark(s string) string {
	if s == "" {
		return ""
	}
	return " [" + s + "]"
}

// dedupStr — уникальные значения списка.
func dedupStr(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
