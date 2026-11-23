package main

// Запуск фонового задания слоёного оптимизатора (06.10.2026).

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

func (g *optJob) run(ctx context.Context, d *dashboard, days, top int) {
	if err := d.requireOptimizerResearch(); err != nil {
		g.fail(err.Error())
		return
	}
	if d == nil {
		g.fail("optimizer dashboard unavailable")
		return
	}
	cfg, err := readOptCfg(d.optimizerConfigDir())
	if err != nil {
		g.fail("optimizer configuration unavailable: " + err.Error())
		return
	}
	g.runConfigured(ctx, d, days, top, cfg)
}

func (g *optJob) runConfigured(ctx context.Context, d *dashboard, days, top int, cfg optCfg) {
	// An unregistered request must not access dashboard data or write reports.
	if err := d.requireOptimizerResearch(); err != nil {
		g.fail(err.Error())
		if g.runStore != nil {
			_ = g.publishTerminal(ctx, g.runStore.root)
		}
		return
	}
	if d == nil {
		g.fail("optimizer dashboard unavailable")
		if g.runStore != nil {
			_ = g.publishTerminal(ctx, g.runStore.root)
		}
		return
	}
	if !g.beginExecution(cfg) {
		return
	}
	dataDir := d.tuneDataDir
	runID := g.snapshot().RunID
	started := time.Now()
	var resource *optimizerResearchBudget
	defer func() {
		if resource != nil {
			resource.cancel()
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			g.fail(fmt.Sprintf("паника оптимизатора: %v", r))
		}
		if err := g.publishTerminal(ctx, dataDir); err != nil {
			return
		}
		terminal := g.snapshot()
		if !terminal.Cancelled && terminal.Error == "" {
			log.Printf("[opt] задание %s завершено за %.0f мин: %s", terminal.RunID, time.Since(started).Minutes(), terminal.Verdict)
		}
	}()
	if optimizerContextErr(ctx) != nil {
		return
	}
	if d.optArchive != nil {
		ctx = context.WithValue(ctx, optimizerArchiveKey{}, d.optArchive)
	}
	limits := g.snapshot().SandboxLimits
	if limits != nil {
		ctx = context.WithValue(ctx, optimizerSandboxLimitsKey{}, limits)
	}
	controlled, budget, budgetErr := newOptimizerResearchContext(ctx, cfg, top, optimizerBudgetScope{root: dataDir, runID: runID})
	if budgetErr != nil {
		g.fail("optimizer plan rejected: " + budgetErr.Error())
		return
	}
	resource = budget
	ctx = controlled
	cfg = cloneOptimizerCfg(budget.cfg)
	g.mu.Lock()
	g.control = budget
	g.st.Configuration = &cfg
	g.mu.Unlock()
	ai := d.ai
	if ai == nil && d.eng != nil {
		ai = d.eng.ai
	}
	if d.optArchive != nil {
		ai = nil
	}

	// Данные: opt + val + сдвиги фолдов + прогрев.
	historyDays := days
	if historyDays <= 0 {
		historyDays = 90
	}
	g.setPhase("загрузка данных", fmt.Sprintf("%d календарных дней, топ %d", historyDays, top))
	uni, warn := optLoadData(ctx, d, historyDays, ai, func(note string) { g.setPhase("нейросеть: реплей", note) })
	if ctx.Err() != nil {
		return
	}
	if len(uni) == 0 {
		g.fail(strings.Join(warn, "; "))
		return
	}
	bsp := make([]backtest.BasketStock, 0, len(uni))
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: 5, AI: u.aiArr, WarmupBars: 240})
	}
	dayList, _ := optTimeline(bsp)
	g.mu.Lock()
	g.st.Warn = warn
	if len(dayList) < cfg.MinDays {
		g.st.Warn = append(g.st.Warn, fmt.Sprintf("торговых дней %d < MIN_DAYS %d — результат НЕ production, только наблюдение", len(dayList), cfg.MinDays))
	}
	g.mu.Unlock()

	// Do not shorten predeclared windows to obtain a passing selection.
	folds, err := optForwardWindows(dayList, cfg.OptDays, cfg.ValDays, cfg.ShiftDays, cfg.Folds)
	if err != nil {
		needed := cfg.OptDays + cfg.ValDays + (cfg.Folds-1)*cfg.ShiftDays
		g.fail(fmt.Sprintf("За %d календарных дней найдено %d сессий, для заданных окон нужно %d: %v", historyDays, len(dayList), needed, err))
		return
	}
	uni, err = optSelectUniverse(uni, folds[0], top)
	if err != nil {
		g.fail(err.Error())
		return
	}
	bsp = nil
	for _, u := range uni {
		bsp = append(bsp, backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: 5, AI: u.aiArr, WarmupBars: 240})
	}
	g.mu.Lock()
	g.st.Folds = folds
	g.mu.Unlock()

	// Диагностика (п.2 ТЗ): пороги, не оставляющие N_MIN сигналов, — стоп.
	g.setPhase("диагностика сигналов", fmt.Sprintf("фолд %s…%s", folds[0].OptStart, folds[0].OptEnd))
	if ctx.Err() != nil {
		return
	}
	sigInd := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	fold0 := optFoldSlice(bsp, folds[0], 240)
	if len(fold0) == 0 {
		g.fail("фолд 0 пуст — данных мало")
		return
	}
	if err := optimizerPreparation(ctx, "development_diagnostics"); err != nil {
		g.fail(err.Error())
		return
	}
	base := limits.combo(gridBaseCombo())
	baseParams := limits.params(base, cfg.InitialCapital)
	diag, _ := optimizerDiagnostics(ctx, sigInd, fold0, baseParams)
	if diag.InputError != "" {
		g.fail(diag.InputError)
		return
	}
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

	// Майнинг прибыльных ячеек (шаг 0, 07.10.2026): глобальный оптимум при
	// крае ≈ 0 вырождается в «минимум сделок»; прибыль, если есть, живёт в
	// ячейках контекста (бумага × час × диапазоны фильтров). Ищем их на
	// кандидатах фолда 0 с walk-forward-устойчивостью — отчёт идёт в UI и
	// вердикт, правила выразимы в live (оси тикер/час контура 1, запрет ячейки).
	g.setPhase("майнинг ячеек контекста", "кандидаты фолда 0")
	if ctx.Err() != nil {
		return
	}
	if err := optimizerPreparation(ctx, "development_mining"); err != nil {
		g.fail(err.Error())
		return
	}
	mineReport, minePts := optimizerDiagnostics(ctx, sigInd, fold0, baseParams)
	if mineReport.InputError != "" {
		g.fail(mineReport.InputError)
		return
	}
	costPct := 2 * (baseParams.Cost.CommissionPct + baseParams.Cost.SpreadPct + baseParams.Cost.SlippagePct) * 100
	mine := backtest.MineCells(minePts, cfg.Fit.NMin/3, 1.0, costPct)
	mineText := miningTextReport(mine, ai != nil)
	g.mu.Lock()
	g.st.Mining, g.st.MiningText = mine, mineText
	g.mu.Unlock()
	log.Printf("[opt] майнинг: ячеек %d, прибыльных %d, убыточных %d, ансамбль %d канд. (%.0f%%) ожидание %+.3f%% против %+.3f%%",
		len(mine.Cells), len(mine.Positive), len(mine.Negative), mine.Ensemble.AllowedN,
		mine.Ensemble.Coverage*100, mine.Ensemble.AllowedExpect, mine.RawExpect)
	g.setPhase("кэш сигналов", "")
	if ctx.Err() != nil {
		return
	}

	// Ключ дедупликации: уже прогоны конфигурации не гоняем повторно.
	memo := newOptimizerSearchMemo() // Current job only; no historical results.
	budgetLeft := int32(resource.plan.Development)
	deadline := started.Add(time.Duration(cfg.MaxMinutes) * time.Minute)

	ec := &evalCtx{stocks: fold0, sigCache: optimizerSignals(ctx, "development_signals", sigInd, fold0, baseParams), initialCapital: cfg.InitialCapital, limits: limits,
		dayTimes: optDayOfTimes(fold0), fit: cfg.Fit, window: folds[0]}
	pool := startEvalPool(ctx, ec)
	defer pool.close()

	var bestPtr atomic.Pointer[optRes]
	var valids []optRes
	var histMu histLock
	hist := map[string][]optHistItem{}
	best := base
	baseRes := pool.submit(best, "base")
	memo.results[optComboKey(best)] = baseRes
	atomic.AddInt32(&budgetLeft, -1)
	if ctx.Err() != nil {
		return
	}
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

	chunks := optChunks(limits.axes(optApplyATRRanges(gridAxesAll(false), cfg)), cfg.ChunkSize)
	g.mu.Lock()
	g.st.Total, g.st.Done = len(chunks), 0
	g.mu.Unlock()
	chunkRuns := cfg.MaxRuns / maxInt(len(chunks), 1)
	if chunkRuns < 12 {
		chunkRuns = 12
	}
	var tops []gridCombo // historical seeds have no development lineage
	rnd, _, randomErr := optimizerRandom(cfg)
	if randomErr != nil {
		g.fail(randomErr.Error())
		return
	}
	skipped := int32(0)
	sensByCombo := map[string][]string{}

	evalC := func(ch optChunk, c gridCombo) optRes {
		layer, chunkIdx := ch.Layer, ch.Idx
		r, fresh := memo.evaluate(c, func() optRes { return pool.submit(c) })
		if !fresh {
			atomic.AddInt32(&skipped, 1)
			return r
		}
		if ctx.Err() != nil {
			return optRes{Fitness: FitInvalid, Reason: "отменено"}
		}
		atomic.AddInt32(&budgetLeft, -1)
		vals := map[string]float64{}
		for _, d := range ch.Defs {
			vals[d.Name] = optGet(c, d)
		}
		histMu.Lock()
		hist[chKey(layer, chunkIdx)] = append(hist[chKey(layer, chunkIdx)], optHistItem{vals: vals, fitness: r.Fitness, valid: r.Valid})
		histMu.Unlock()
		if resource.error() != "" {
			atomic.StoreInt32(&budgetLeft, 0)
			return optRes{Fitness: FitInvalid, Reason: resource.error()}
		}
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
		startedBefore := resource.snapshot().Started
		runs, stop := 0, ""
		if cfg.Engine == "ga" {
			summary := optimizerSearchGA(ctx, cfg, ch, chunkRuns, rnd, tops, func() bool {
				return !time.Now().After(deadline) && atomic.LoadInt32(&budgetLeft) > 0
			}, func(vals map[string]float64) optRes { return evalC(ch, applyVals(bestCfg, ch, vals)) })
			runs, stop = summary.Proposals, summary.Stop
			layerLog.GA = &summary
			if summary.Error != "" {
				g.fail(summary.Error)
				return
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
		layerLog.Stop = stop
		if b := bestPtr.Load(); b != nil {
			layerLog.Best = b.Desc
			layerLog.Detail = fmt.Sprintf("фитнес %.0f, сделок %d, ожидание %.0f ₽/сделку, t=%.2f", b.Fitness, b.N, b.Expect, b.TStat)
		}
		if layerLog.GA != nil {
			layerLog.Detail += fmt.Sprintf("; GA: целевая популяция %d, размеры поколений %v, предложений %d", layerLog.GA.PopulationTarget, layerLog.GA.PopulationSizes, layerLog.GA.Proposals)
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
		layerLog.Runs = resource.snapshot().Started - startedBefore
		g.mu.Lock()
		g.st.Layers = append(g.st.Layers, layerLog)
		g.st.Done++
		g.st.Pct = 100 * float64(g.st.Done) / float64(len(chunks))
		g.mu.Unlock()
		log.Printf("[opt] слой %d набор %d: расчётов %d (%s)", ch.Layer, ch.Idx+1, layerLog.Runs, layerLog.Detail)
		if stop != "" {
			break layers
		}
	}

	if ctx.Err() != nil {
		return
	}
	if message := resource.error(); message != "" {
		g.fail("optimizer research blocked: " + message)
		return
	}
	bestRes := bestPtr.Load()
	if bestRes == nil || !bestRes.Valid {
		reason := "все прогоны невалидны"
		if bestRes != nil && bestRes.Reason != "" {
			reason = bestRes.Reason
		}
		g.mu.Lock()
		g.st.Verdict = fmt.Sprintf("НЕТ ВАЛИДНОЙ КОНФИГУРАЦИИ: %s (сигнал не проходит фильтры / выборка мала / просадка превышена)", reason)
		g.st.Phase = "готово"
		g.mu.Unlock()
		return
	}

	valids = optForwardCandidates(valids, cfg.TopK)
	g.setPhase("последовательная проверка", fmt.Sprintf("кандидатов %d, фолдов %d", len(valids), len(folds)))
	if ctx.Err() != nil {
		return
	}
	stable, tested := optWalkForward(cfg, bsp, folds, valids, sigInd, ctx)
	if ctx.Err() != nil {
		return
	}
	log.Printf("[opt] walk-forward: устойчивых %d из %d проверенных", len(stable), len(tested))
	g.mu.Lock()
	g.st.Done++
	g.mu.Unlock()

	finalRes, finalNote := optChooseFinal(cfg.Finalize, stable, tested, func(voted gridCombo) optRes {
		return optFinalizeResult(ec, limits.combo(voted), cfg, bsp, folds, sigInd, optimizerBasketRun(ctx), ctx)
	})
	if ctx.Err() != nil {
		return
	}
	if message := resource.error(); message != "" {
		g.fail("optimizer research blocked: " + message)
		return
	}
	finalRes.Sens = dedupStr(sensByCombo[optComboKey(finalRes.Cfg)])

	var profiles []optProfile
	if cfg.Stratify && ctx.Err() == nil && finalRes.Valid {
		g.setPhase("профили акций", "только данные разработки; отдельная проверка не выполнена")
		profiles = optStratify(cfg, uni, folds, finalRes.Cfg, sigInd, ctx)
	}
	if ctx.Err() != nil {
		return
	}
	g.mu.Lock()
	st := &g.st
	st.Best = &finalRes
	edgeV := EdgeVerdict(FitOut{Valid: finalRes.Valid, Reason: finalRes.Reason, NetExpect: finalRes.NetExpect, GrossExpect: finalRes.GrossExpect, NoSignal: finalRes.NoSignal})
	verdict := fmt.Sprintf("ИССЛЕДОВАНИЕ: %s; финал: %s; закрытых сделок %d, net %+.0f ₽/сделку, DD %.1f%%; последовательных окон %d/%d. Проверочные окна использованы для отбора; независимый финальный тест и торговый допуск отсутствуют.", edgeV, finalNote, finalRes.N, finalRes.NetExpect, finalRes.DD*100, finalRes.FoldsOK, len(folds))
	verdict += " " + optFinancialVerdict(finalRes)
	if finalRes.WFInsufficient {
		verdict += " Неполная/отклонённая проверка: " + finalRes.WFNote
	}
	if st.Mining != nil {
		verdict += fmt.Sprintf(" Ячеек с положительной диагностической оценкой: %d; отдельная проверка отсутствует.", len(st.Mining.Positive))
	}
	st.Verdict = verdict
	st.Top = topN(tested, 20)
	for i := range st.Top {
		st.Top[i].Sens = dedupStr(sensByCombo[optComboKey(st.Top[i].Cfg)])
	}
	st.Profiles = profiles
	st.Skipped = int(skipped)
	st.Phase = "готово"
	st.BuiltAt = time.Now().Format("02.01.2006 15:04")
	g.mu.Unlock()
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
func runTuneOptCLI(days, top int, ai *aistrat.AIStrategy, root, config string, market optimizerMarketInputs) error {
	cfg, err := readOptCfg(root)
	if err != nil {
		return fmt.Errorf("optimizer configuration unavailable: %w", err)
	}
	if cfg.Mode == "legacy" {
		fmt.Println("mode=legacy — прежний картезианский грид доступен карточкой «Подобрать сейчас» на /auto-tune или флагами грида")
		return nil
	}
	if err := requireBasketResearchDeclaration(); err != nil {
		return err
	}
	stocks, err := readTuneSimulationStocks(config)
	if err != nil {
		return fmt.Errorf("optimizer: %w", err)
	}
	d := &dashboard{tuneDataDir: root, stocks: stocks, ai: ai, optMarket: market}
	j, ctx, err := d.claimOptimizerJob(days, top, cfg)
	if err != nil {
		return err
	}
	j.runConfigured(ctx, d, days, top, cfg)
	st := j.snapshot()
	fmt.Println("════════ СЛОЁНЫЙ ОПТИМИЗАТОР ════════")
	fmt.Println("Версия отчёта: " + st.RunID)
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
	if st.MiningText != "" {
		fmt.Println("── Майнинг ячеек (шаг 0) ──")
		fmt.Println(st.MiningText)
	}
	if st.Skipped > 0 {
		fmt.Printf("дедупликация: пропущено повторов %d\n", st.Skipped)
	}
	for _, w := range st.Warn {
		fmt.Println("⚠ " + w)
	}
	fmt.Println("═══════════════════════════════════════")
	if st.Error != "" {
		return fmt.Errorf("optimizer failed: %s", st.Error)
	}
	return nil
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
