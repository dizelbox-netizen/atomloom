package main

// Основной цикл слоёного оптимизатора (06.10.2026, шаги ТЗ 3–4): диагностика →
// слои (чанки осей, TPE/ГА, дедупликация) → чувствительность/плато →
// walk-forward топ-K → финализация (голосование/лучший) → стратификация → отчёт.
// Ядро эмуляции (backtest.RunBasket) не меняется.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

const optUnplannedCarryReason = "внутридневная позиция перенесена на следующую сессию"

// ─── Контекст оценки ─────────────────────────────────────────────────────────

type evalCtx struct {
	limits              *optimizerSandboxLimits
	initialCapital      float64
	searchObjective     string
	validationShortlist string
	runner              optBasketRunner
	strategies          []string
	stocks              []backtest.BasketStock
	sigCache            *backtest.SignalCache
	dayTimes            []optOutcomeTime
	fit                 FitCfg
	window              wfFold
}

func (ec *evalCtx) dayOf(tr backtest.Trade) string {
	if tr.EntryTime < 0 || tr.ExitTime < tr.EntryTime || tr.ExitTime >= len(ec.dayTimes) {
		return ""
	}
	entry, exit := ec.dayTimes[tr.EntryTime], ec.dayTimes[tr.ExitTime]
	if entry.Ticker != tr.Ticker || exit.Ticker != tr.Ticker {
		return ""
	}
	return exit.Day
}

// optEvalOne sees development only, including drawdown, cash and feedback.
// Validation counts cannot gate or alter the development objective.
func optEvalOne(ec *evalCtx, c gridCombo) optRes {
	return optEvalWith(ec, c, runBasketExperiment)
}

func optEvalWith(ec *evalCtx, c gridCombo, run optBasketRunner) optRes {
	if ec == nil || run == nil {
		return optRes{Cfg: c, Desc: describeCfg(c), Fitness: FitInvalid, Reason: "development context unavailable"}
	}
	slice, err := optWindowSlice(ec.stocks, ec.window.OptStart, ec.window.OptEnd, 240)
	if err != nil {
		return optRes{Cfg: c, Desc: describeCfg(c), Fitness: FitInvalid, Reason: err.Error()}
	}
	c = ec.limits.combo(c)
	p := ec.limits.params(c, ec.initialCapital)
	p.Signals = ec.sigCache
	p.RecordSessionEquity = true
	ind := optimizerStrategySet(ec.strategies)
	r := run(ind, slice, p)
	out := fitToOptRes(r, p.Initial, (&evalCtx{dayTimes: optDayOfTimes(slice)}).dayOf, "", ec.fit)
	out.CapitalHorizon = optObservedCapitalHorizon(r, ec.window.OptStart, ec.window.OptEnd, p.Initial)
	if ec.validationShortlist == optDistinctTradePaths && out.Execution.matches(out.CapitalPnL) && out.OvernightCarryViolations == 0 {
		out.DevelopmentPathSHA256 = optimizerDevelopmentPath(r)
	}
	if out.Valid && ec.searchObjective == optSearchNetCapital {
		score := out.CapitalPnL - optimizerDrawdownPenalty(ec.fit, p.Initial, out.DD)
		if !fillNumber(score) {
			out.Valid, out.Fitness, out.Reason = false, FitInvalid, "не удалось оценить чистый результат капитала"
		} else {
			out.Fitness = score
		}
	}
	out.Cfg, out.Desc = c, describeCfg(c)
	return out
}

// Per-trade economics and session equity characterize a funded outcome without
// including strategy scores, inactive parameters or run-specific metadata.
func optimizerDevelopmentPath(r *backtest.BasketResult) string {
	if len(r.Trades) == 0 || len(r.SessionEquity) == 0 {
		return ""
	}
	type settlement struct {
		Ticker              string
		EntryTime, ExitTime int
		Short               bool
		Economics           backtest.TradeFinancials
	}
	trades := make([]settlement, 0, len(r.Trades))
	for _, trade := range r.Trades {
		if trade.Ticker == "" || trade.Financials == nil || trade.Financials.Shares <= 0 {
			return ""
		}
		trades = append(trades, settlement{trade.Ticker, trade.EntryTime, trade.ExitTime, trade.Short, *trade.Financials})
	}
	encoded, err := json.Marshal(struct {
		Trades []settlement
		Equity []backtest.BasketSessionEquity
	}{trades, r.SessionEquity})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func fitToOptRes(r *backtest.BasketResult, initial float64, dayOf func(backtest.Trade) string, testCutDay string, cfg FitCfg) optRes {
	f := fitnessOf(r, initial, dayOf, testCutDay, cfg)
	if r != nil && !basketResearchReportUsable(r.Full) {
		f.Valid = false
		f.Fitness = FitInvalid
		if f.Reason == "" {
			f.Reason = "unbound research result"
		}
	}
	if r != nil && (len(r.Positions) > 0 || len(r.ExitExecution.Pending) > 0) {
		f.Valid = false
		f.Fitness = FitInvalid
		f.Reason = "incomplete lifecycle at window boundary; marked positions retained"
	}
	if r != nil && r.ExitExecution.OvernightCarryViolations > 0 {
		f.Valid = false
		f.Fitness = FitInvalid
		f.Reason = optUnplannedCarryReason
	}
	out := optRes{Fitness: f.Fitness, Valid: f.Valid, Reason: f.Reason,
		Expect: f.Expect, TStat: f.TStat, DD: f.DD, N: f.N, NTest: f.NTest,
		PF: f.PF, WinPct: f.WinPct,
		GrossExpect: f.GrossExpect, NetExpect: f.NetExpect, NoSignal: f.NoSignal}
	if r == nil {
		return out
	}
	out.PFState = r.Full.ProfitFactorState
	out.Research, out.ResearchArtifact = r.Full.Research, r.Full.ResearchArtifact
	out.CapitalPnL = r.Full.Capital - initial
	out.Execution = optExecutionTotals(r, out.CapitalPnL)
	out.EntryDecisions = optObservedEntryDecisions(r)
	out.OpenPositions = append([]backtest.BasketPosition(nil), r.Positions...)
	out.PendingExits = append([]backtest.BasketPendingExit(nil), r.ExitExecution.Pending...)
	out.OvernightCarryViolations = r.ExitExecution.OvernightCarryViolations
	for _, tr := range r.Trades {
		pnl := tr.ReturnPct * tr.Margin / 100
		out.PnL += pnl
		if testCutDay != "" && dayOf != nil && dayOf(tr) >= testCutDay {
			out.TestPnL += pnl
		}
	}
	return out
}

// ─── Пул оценки (2 воркера + паузы: щадяще против торгового цикла) ──────────

type evalReq struct {
	stage string
	c     gridCombo
	res   chan optRes
}

type evalPool struct {
	ec   *evalCtx
	jobs chan evalReq
	wg   sync.WaitGroup
}

func startEvalPool(ctx context.Context, ec *evalCtx) *evalPool {
	p := &evalPool{ec: ec, jobs: make(chan evalReq)}
	for w := 0; w < 2; w++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for it := range p.jobs {
				if ctx.Err() != nil {
					it.res <- optRes{Fitness: FitInvalid, Reason: "отменено"}
					continue
				}
				run := optimizerBasketRun(ctx)
				if ec != nil && ec.runner != nil {
					run = ec.runner
				}
				it.res <- optEvalWith(ec, it.c, optimizerBudgetRunner(ctx, it.stage, run))
				time.Sleep(2 * time.Millisecond)
			}
		}()
	}
	return p
}

func (p *evalPool) submit(c gridCombo, stages ...string) optRes {
	stage := "search"
	if len(stages) > 0 {
		stage = stages[0]
	}
	ch := make(chan optRes, 1)
	p.jobs <- evalReq{c: c, res: ch, stage: stage}
	return <-ch
}

func (p *evalPool) close() { close(p.jobs); p.wg.Wait() }

// ─── Кандидаты ───────────────────────────────────────────────────────────────

// optRandomCombo — случайные значения активных осей чанка.
func optRandomCombo(chunk optChunk, rnd *rand.Rand) map[string]float64 {
	out := map[string]float64{}
	for _, d := range chunk.Defs {
		vals := optAxisVals(d)
		if len(vals) > 0 {
			out[d.Name] = vals[rnd.Intn(len(vals))]
		}
	}
	return out
}

// optSeedTop — ТОП прежних живых прогонов (grid-live-report) с ненулевым числом
// сделок: стартовые точки НЕ от вырожденных конфигураций (дефект 05.10).
func optSeedTop(limit int) []gridCombo {
	st := loadGridLiveReport("data")
	if st == nil {
		return nil
	}
	var out []gridCombo
	for _, c := range st.Combos {
		if c.N > 0 {
			out = append(out, c.Cfg)
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

// optSeedTopVals — значения активных осей из случайного сида ТОПа (ближайшие
// к домену оси значения).
func optSeedTopVals(chunk optChunk, tops []gridCombo, rnd *rand.Rand) map[string]float64 {
	if len(tops) == 0 {
		return optRandomCombo(chunk, rnd)
	}
	src := tops[rnd.Intn(len(tops))]
	out := map[string]float64{}
	for _, d := range chunk.Defs {
		vals := optAxisVals(d)
		if len(vals) == 0 {
			continue
		}
		cur := optGet(src, d)
		best := vals[0]
		for _, v := range vals {
			if math.Abs(v-cur) < math.Abs(best-cur) {
				best = v
			}
		}
		out[d.Name] = best
	}
	return out
}

// applyVals — комбинация = база со значениями активных осей чанка.
func applyVals(base gridCombo, chunk optChunk, vals map[string]float64) gridCombo {
	c := base
	for _, d := range chunk.Defs {
		if v, ok := vals[d.Name]; ok {
			optSetAxis(&c, d, v)
		}
	}
	return c
}

type optimizerTPESummary struct {
	Random       int `json:"random"`
	Guided       int `json:"guided"`
	Replacements int `json:"replacements"`
}

// A reconciled run with too few trades can guide parameter proposals. Only
// the ordinary fitness checks decide whether to send it to forward validation.
func optimizerTPEExplorationScore(result optRes, fit FitCfg, initial float64) (float64, bool) {
	if result.Valid || result.N <= 0 || result.N >= fit.NMin ||
		result.Reason != optimizerMinimumTradesReason(result.N, fit.NMin) ||
		result.Research == nil || !result.Research.BindingsConsistent || len(result.ResearchArtifact) == 0 ||
		!result.Execution.matches(result.CapitalPnL) || !fillNumber(result.DD) || result.DD < 0 || result.DD > fit.DDMax {
		return 0, false
	}
	penaltyPerMissingTrade := 15 * (initial / 1_000_000)
	score := result.CapitalPnL - optimizerDrawdownPenalty(fit, initial, result.DD) - penaltyPerMissingTrade*float64(fit.NMin-result.N)
	return score, fillNumber(score)
}

func optimizerTPEWarmup(requested, available int) int {
	return maxInt(3, min(requested, maxInt(4, available/3)))
}

func optimizerObservedTPE(chunk optChunk, history []optHistItem, warmup int, hasValid bool, rnd *rand.Rand) (map[string]float64, bool) {
	if len(history) >= warmup {
		observations := make([]optHistItem, 0, len(history))
		for _, item := range history {
			if item.fitness != FitInvalid && (!hasValid || item.valid) {
				observations = append(observations, item)
			}
		}
		if len(observations) >= warmup {
			return tpeSample(chunk, observations, 0.15, rnd), true
		}
	}
	return optRandomCombo(chunk, rnd), false
}

// ─── Чувствительность и плато (анти-переобучение, п.7 ТЗ) ───────────────────

// optSensitivity — для каждой активной оси сдвиг лучшего значения на ±1 ступень
// с пересчётом фитнеса. При сильном падении ищем плато около лучшей оценки
// и берём середину этого отрезка. Для чистого результата отступ считаем
// от абсолютной величины оценки, чтобы обработать нулевой и убыточный результат.
func optSensitivity(pool *evalPool, best *optRes, chunk optChunk, budgetLeft *int32, cfg optCfg) (gridCombo, []string) {
	out := best.Cfg
	var flagged []string
	netSearch := cfg.SearchObjective == optSearchNetCapital
	fitScale := math.Abs(best.Fitness)
	for _, d := range chunk.Defs {
		if atomic.LoadInt32(budgetLeft) <= 0 {
			break
		}
		vals := optAxisVals(d)
		if len(vals) < 2 {
			continue
		}
		cur := optGet(out, d)
		idx := 0
		for i, v := range vals {
			if math.Abs(v-cur) < math.Abs(vals[idx]-cur) {
				idx = i
			}
		}
		sensitive := false
		for _, dir := range []int{-1, 1} {
			j := idx + dir
			if j < 0 || j >= len(vals) || atomic.LoadInt32(budgetLeft) <= 0 {
				continue
			}
			nc := out
			optSetAxis(&nc, d, vals[j])
			r := pool.submit(nc, "sensitivity")
			atomic.AddInt32(budgetLeft, -1)
			if netSearch {
				sensitive = sensitive || !r.Valid || best.Fitness-r.Fitness > fitScale*cfg.SensPct/100
			} else if best.Fitness > 0 && r.Fitness > math.Inf(-1) {
				sensitive = sensitive || (best.Fitness-r.Fitness)/best.Fitness*100 > cfg.SensPct
			}
		}
		if !sensitive {
			continue
		}
		flagged = append(flagged, d.Name)
		// Плато: фитнес каждого значения домена → максимальный отрезок ≥ порога.
		fitByVal := map[float64]float64{}
		for _, v := range vals {
			if atomic.LoadInt32(budgetLeft) <= 0 {
				fitByVal[v] = math.Inf(-1)
				continue
			}
			nc := out
			optSetAxis(&nc, d, v)
			r := pool.submit(nc, "sensitivity")
			atomic.AddInt32(budgetLeft, -1)
			if netSearch && !r.Valid {
				fitByVal[v] = math.Inf(-1)
			} else {
				fitByVal[v] = r.Fitness
			}
		}
		thr := best.Fitness * cfg.PlateauPct / 100
		if netSearch && best.Fitness < 0 {
			thr = best.Fitness - fitScale*(100-cfg.PlateauPct)/100
		}
		bs, bl, rs, rl := 0, 0, -1, 0
		for i, v := range vals {
			f := fitByVal[v]
			if f >= thr && f > math.Inf(-1) {
				if rs < 0 {
					rs, rl = i, 1
				} else {
					rl++
				}
				if rl > bl {
					bs, bl = rs, rl
				}
			} else {
				rs = -1
			}
		}
		if bl > 0 {
			mid := bs + bl/2
			if mid < len(vals) {
				optSetAxis(&out, d, vals[mid])
			}
		}
	}
	return out, flagged
}

// ─── Walk-forward (пп.5 ТЗ) ──────────────────────────────────────────────────

// Forward diagnostics use separate flat starts and every declared future window.
func optWalkForward(cfg optCfg, bsp []backtest.BasketStock, folds []wfFold, cands []optRes, sigInd *strategy.Set, contexts ...context.Context) (stable, tested []optRes) {
	return optForwardValidation(cfg, bsp, folds, cands, sigInd, optimizerBasketRun(optimizerContext(contexts)), contexts...)
}

// ─── Финализация: голосование (пп.5 ТЗ) ─────────────────────────────────────

// optVoteCombo — медиана числовых, большинство булевых; значения притягиваются
// к ближайшей ступени домена оси.
func optVoteCombo(src []optRes) gridCombo {
	defs := gridAxesAll(false)
	out := gridBaseCombo()
	for _, d := range defs {
		vals := make([]float64, 0, len(src))
		for _, r := range src {
			vals = append(vals, optGet(r.Cfg, d))
		}
		if len(vals) == 0 {
			continue
		}
		var v float64
		if len(d.Bools) > 0 {
			yes := 0
			for _, x := range vals {
				if x >= 0.5 {
					yes++
				}
			}
			v = b2f(2*yes > len(vals))
		} else {
			sort.Float64s(vals)
			v = quantileOf(vals, 0.5)
			if len(d.Ints) > 0 {
				v = float64(int(v + 0.5))
			}
		}
		if dom := optAxisVals(d); len(dom) > 0 {
			best := dom[0]
			for _, x := range dom {
				if math.Abs(x-v) < math.Abs(best-v) {
					best = x
				}
			}
			v = best
		}
		optSetAxis(&out, d, v)
	}
	return out
}

// ─── Стратификация «акция × период» (пп.6 ТЗ) ────────────────────────────────

// optProfileRules — пер-тикерные правила min-score из порогов профилей
// (применяются через оси «тикер X» контура 1 — только ужесточение против базы).
func optProfileRules(profiles []optProfile, baseMinScore float64) []tune.GridCellRule {
	var out []tune.GridCellRule
	for _, p := range profiles {
		th, ok := p.Th["min-score"]
		if !ok || th <= baseMinScore+1e-9 {
			continue
		}
		for _, tk := range p.Tickers {
			out = append(out, tune.GridCellRule{Key: "тикер " + tk, Ticker: tk,
				BestTh: th, KeptN: 1})
		}
	}
	return out
}

// optProfiles — кластеризация бумаг: медианный дневной оборот и средний размах
// дня (ATR% прокси). Терцили распределений; в конфиг вынесены пороги (0 — авто).
func optProfiles(uni []optLoaded) map[string]string {
	type stat struct{ turn, atr float64 }
	st := map[string]stat{}
	for _, u := range uni {
		dayTurn := map[string]float64{}
		dayRangeSum, dayRangeN := map[string]float64{}, map[string]float64{}
		for _, c := range u.candles {
			d := c.Begin.Format("2006-01-02")
			dayTurn[d] += float64(c.Volume) * c.Close
			if c.Close > 0 {
				dayRangeSum[d] += (c.High - c.Low) / c.Close
				dayRangeN[d]++
			}
		}
		var turns, atrs []float64
		for d, v := range dayTurn {
			turns = append(turns, v)
			if n := dayRangeN[d]; n > 0 {
				atrs = append(atrs, dayRangeSum[d]/n)
			}
		}
		if len(turns) == 0 || len(atrs) == 0 {
			continue
		}
		sort.Float64s(turns)
		sort.Float64s(atrs)
		st[u.ticker] = stat{turn: quantileOf(turns, 0.5), atr: quantileOf(atrs, 0.5)}
	}
	if len(st) == 0 {
		return nil
	}
	var turns, atrs []float64
	for _, s := range st {
		turns = append(turns, s.turn)
		atrs = append(atrs, s.atr)
	}
	sort.Float64s(turns)
	sort.Float64s(atrs)
	t33, t66 := quantileOf(turns, 1.0/3), quantileOf(turns, 2.0/3)
	a33, a66 := quantileOf(atrs, 1.0/3), quantileOf(atrs, 2.0/3)
	out := map[string]string{}
	for tk, s := range st {
		switch {
		case s.turn <= t33 && s.atr >= a33 || s.turn <= t33 && s.atr >= a66:
			out[tk] = "волатильный малый кап"
		case s.turn >= t66 && s.atr <= a66:
			out[tk] = "голубые фишки"
		default:
			out[tk] = "средний оборот"
		}
	}
	return out
}

// optStratify — свой набор порогов входа на профиль (5 ключевых осей), риск и
// выходы — общие (final). Бюджет и seed берутся из снимка задания.
func optStratify(cfg optCfg, uni []optLoaded, folds []wfFold, final gridCombo, sigInd *strategy.Set, contexts ...context.Context) []optProfile {
	ctx := optimizerContext(contexts)
	if optimizerContextErr(ctx) != nil {
		return nil
	}
	if len(folds) == 0 {
		return nil
	}
	var development []optLoaded
	for _, u := range uni {
		if optimizerContextErr(ctx) != nil {
			return nil
		}
		sliced, err := optWindowSlice([]backtest.BasketStock{{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: optimizerCandleMinutes}}, folds[0].OptStart, folds[0].OptEnd, 0)
		if err != nil {
			return nil
		}
		v := u
		v.candles = sliced[0].Candles
		development = append(development, v)
	}
	assign := optProfiles(development)
	if assign == nil {
		return nil
	}
	groups := map[string][]string{}
	for tk, p := range assign {
		groups[p] = append(groups[p], tk)
	}
	idxByTk := map[string]int{}
	for i, u := range uni {
		idxByTk[u.ticker] = i
	}
	byName := map[string]gridAxisDef{}
	for _, d := range gridAxesAll(false) {
		byName[d.Name] = d
	}
	var coreDefs []gridAxisDef
	for _, n := range []string{"min-score", "rvol", "композит-гейт", "мин-обороты", "мин-цена"} {
		if d, ok := byName[n]; ok {
			coreDefs = append(coreDefs, d)
		}
	}
	var out []optProfile
	for _, name := range []string{"голубые фишки", "средний оборот", "волатильный малый кап"} {
		if optimizerContextErr(ctx) != nil {
			return out
		}
		tks := optimizerOrderTickers(groups[name])
		if len(tks) < 3 {
			continue
		}
		uniSub := make([]optLoaded, 0, len(tks))
		for _, tk := range tks {
			if i, ok := idxByTk[tk]; ok {
				uniSub = append(uniSub, uni[i])
			}
		}
		full := make([]backtest.BasketStock, len(uniSub))
		for i, u := range uniSub {
			full[i] = backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, IntervalMinutes: optimizerCandleMinutes, AI: u.aiArr, WarmupBars: 240}
		}
		slice := optFoldSlice(full, folds[0], 240)
		if len(slice) < 2 {
			continue
		}
		limits := optimizerLimitsFrom(ctx)
		cache := optimizerSignals(ctx, "profile_signals", sigInd, slice, limits.params(final, cfg.InitialCapital))
		if cache == nil {
			continue
		}
		ec := &evalCtx{stocks: slice, sigCache: cache, dayTimes: optDayOfTimes(slice), fit: cfg.Fit, window: folds[0], initialCapital: cfg.InitialCapital, limits: limits, strategies: cfg.Strategies}
		if optimizerContextErr(ctx) != nil {
			return out
		}
		pool := startEvalPool(ctx, ec)
		rnd, _, err := optimizerRandom(cfg)
		if err != nil {
			pool.close()
			if control := optimizerControl(ctx); control != nil {
				control.fail(err)
			}
			return out
		}
		chunk := optChunk{Layer: 1, Defs: coreDefs}
		bestFit := math.Inf(-1)
		bestC := final
		var hist []optHistItem
		for i := 0; i < cfg.ProfileRuns; i++ {
			if optimizerContextErr(ctx) != nil {
				break
			}
			var vals map[string]float64
			if i < 12 {
				vals = optRandomCombo(chunk, rnd)
			} else {
				vals = tpeSample(chunk, hist, 0.2, rnd)
			}
			c := applyVals(final, chunk, vals)
			r := pool.submit(c, "profile")
			hist = append(hist, optHistItem{vals: vals, fitness: r.Fitness, valid: r.Valid})
			if r.Valid && r.Fitness > bestFit {
				bestFit, bestC = r.Fitness, c
			}
		}
		pool.close()
		if math.IsInf(bestFit, -1) {
			continue
		} // no valid group candidate, no profile
		th := map[string]float64{}
		for _, d := range coreDefs {
			th[d.Name] = optGet(bestC, d)
		}
		out = append(out, optProfile{Name: name, Tickers: tks, Th: th})
		log.Printf("[opt] профиль «%s»: тикеров %d, фитнес %.0f", name, len(tks), bestFit)
	}
	return out
}
