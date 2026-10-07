package main

// Основной цикл слоёного оптимизатора (06.10.2026, шаги ТЗ 3–4): диагностика →
// слои (чанки осей, TPE/ГА, дедупликация) → чувствительность/плато →
// walk-forward топ-K → финализация (голосование/лучший) → стратификация → отчёт.
// Ядро эмуляции (backtest.RunBasket) не меняется.

import (
	"context"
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

// ─── Контекст оценки ─────────────────────────────────────────────────────────

type evalCtx struct {
	stocks   []backtest.BasketStock
	sigCache *backtest.SignalCache
	dayTimes map[string][]string
	valStart string
	fit      FitCfg
}

func (ec *evalCtx) dayOf(tr backtest.Trade) string {
	if ts, ok := ec.dayTimes[tr.Ticker]; ok && tr.EntryTime >= 0 && tr.EntryTime < len(ts) {
		return ts[tr.EntryTime]
	}
	return "9999-12-31"
}

// optEvalOne — прогон комбинации на срезе фолда; фитнес — по ОКНУ ОПТИМИЗАЦИИ
// (сделки до valStart). Просадка — по всему срезу (включая val-хвост): слегка
// пессимистично, будущее в отбор не утекает. PnL/TestPnL — суммы по окнам.
func optEvalOne(ec *evalCtx, c gridCombo) optRes {
	p := gridParamsOf(c)
	p.Signals = ec.sigCache
	ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
	r := backtest.RunBasket(ind, ec.stocks, p)
	out := fitToOptRes(r, gridPortfolio, ec.dayOf, ec.valStart, ec.fit)
	out.Cfg, out.Desc = c, describeCfg(c)
	return out
}

func fitToOptRes(r *backtest.BasketResult, initial float64, dayOf func(backtest.Trade) string, testCutDay string, cfg FitCfg) optRes {
	f := fitnessOf(r, initial, dayOf, testCutDay, cfg)
	out := optRes{Fitness: f.Fitness, Valid: f.Valid, Reason: f.Reason,
		Expect: f.Expect, TStat: f.TStat, DD: f.DD, N: f.N, NTest: f.NTest,
		PF: f.PF, WinPct: f.WinPct,
		GrossExpect: f.GrossExpect, NetExpect: f.NetExpect, NoSignal: f.NoSignal}
	for _, tr := range r.Trades {
		pnl := tr.ReturnPct * tr.Margin / 100
		out.PnL += pnl
		if dayOf(tr) >= testCutDay {
			out.TestPnL += pnl
		}
	}
	return out
}

// ─── Пул оценки (2 воркера + паузы: щадяще против торгового цикла) ──────────

type evalReq struct {
	c   gridCombo
	res chan optRes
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
					it.res <- optRes{Fitness: math.Inf(-1), Reason: "отменено"}
					continue
				}
				it.res <- optEvalOne(ec, it.c)
				time.Sleep(2 * time.Millisecond)
			}
		}()
	}
	return p
}

func (p *evalPool) submit(c gridCombo) optRes {
	ch := make(chan optRes, 1)
	p.jobs <- evalReq{c: c, res: ch}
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

// ─── Чувствительность и плато (анти-переобучение, п.7 ТЗ) ───────────────────

// optSensitivity — для каждой активной оси сдвиг лучшего значения на ±1 ступень
// с пересчётом фитнеса. Падение > sensPct% → ось переобучена: ищем плато
// (отрезок домена с фитнесом ≥ plateauPct% от максимума) и берём его середину.
func optSensitivity(pool *evalPool, best *optRes, chunk optChunk, budgetLeft *int32, cfg optCfg) (gridCombo, []string) {
	out := best.Cfg
	var flagged []string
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
		drop := 0.0
		for _, dir := range []int{-1, 1} {
			j := idx + dir
			if j < 0 || j >= len(vals) || atomic.LoadInt32(budgetLeft) <= 0 {
				continue
			}
			nc := out
			optSetAxis(&nc, d, vals[j])
			r := pool.submit(nc)
			atomic.AddInt32(budgetLeft, -1)
			if best.Fitness > 0 && r.Fitness > math.Inf(-1) {
				if dp := (best.Fitness - r.Fitness) / best.Fitness * 100; dp > drop {
					drop = dp
				}
			}
		}
		if drop <= cfg.SensPct {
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
			r := pool.submit(nc)
			atomic.AddInt32(budgetLeft, -1)
			fitByVal[v] = r.Fitness
		}
		thr := best.Fitness * cfg.PlateauPct / 100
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

// optWalkForward — фолды 1..F-1 (фолд 0 — окно поиска): для каждого кандидата —
// прогон и test P/L фолда. Устойчив: положителен в ≥ MinTestFrac фолдов и
// суммарно. Возвращает (устойчивые, проверенные), обе — по убыванию суммы.
func optWalkForward(cfg optCfg, bsp []backtest.BasketStock, folds []wfFold, cands []optRes, sigInd *strategy.Set) (stable, tested []optRes) {
	type acc struct {
		res    optRes
		pos    int
		total  int
		foldN  []int // сделок на окно (фаза 2: минимум для валидного вердикта)
		shortN bool  // хоть на одном окне сделок < WFMinTrades
	}
	accs := make([]*acc, len(cands))
	for i := range cands {
		accs[i] = &acc{res: cands[i]}
	}
	for k := 1; k < len(folds); k++ {
		slice := optFoldSlice(bsp, folds[k], 240)
		if len(slice) == 0 {
			continue
		}
		cache := backtest.PrecomputeSignals(sigInd, slice, gridParamsOf(gridBaseCombo()))
		if cache == nil {
			continue
		}
		dayTimes := optDayOfTimes(slice)
		for _, a := range accs {
			p := gridParamsOf(a.res.Cfg)
			p.Signals = cache
			ind := strategy.NewSet(strategy.SetConfig{Enabled: nil})
			r := backtest.RunBasket(ind, slice, p)
			testPnL := 0.0
			foldTrades := 0
			for _, tr := range r.Trades {
				day := "9999-12-31"
				if ts, ok := dayTimes[tr.Ticker]; ok && tr.EntryTime >= 0 && tr.EntryTime < len(ts) {
					day = ts[tr.EntryTime]
				}
				if day >= folds[k].ValStart {
					testPnL += tr.ReturnPct * tr.Margin / 100
					foldTrades++
				}
			}
			a.total++
			a.foldN = append(a.foldN, foldTrades)
			if cfg.WFMinTrades > 0 && foldTrades < cfg.WFMinTrades {
				a.shortN = true // «недостаточно данных», а не «пройдено»
			}
			if testPnL > 0 {
				a.pos++
			}
			a.res.TestPnL += testPnL
		}
	}
	for _, a := range accs {
		a.res.FoldsOK = a.pos
		a.res.WFFoldN = a.foldN
		a.res.WFInsufficient = a.shortN
		tested = append(tested, a.res)
		need := int(math.Ceil(cfg.MinTestFrac * float64(a.total)))
		// Фаза 2: стабильность засчитывается только при достаточной частоте
		// на КАЖДОМ окне; иначе честный статус «недостаточно данных».
		if a.total > 0 && a.pos >= need && a.res.TestPnL > 0 && !a.shortN {
			stable = append(stable, a.res)
		} else if a.shortN {
			a.res.WFNote = fmt.Sprintf("недостаточно данных: на окне walk-forward меньше %d сделок", cfg.WFMinTrades)
			tested[len(tested)-1] = a.res
		}
	}
	sort.SliceStable(stable, func(i, j int) bool { return stable[i].TestPnL > stable[j].TestPnL })
	sort.SliceStable(tested, func(i, j int) bool { return tested[i].TestPnL > tested[j].TestPnL })
	return stable, tested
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
// выходы — общие (final). Оптимизация TPE от финальной базы, бюджет 60 прогонов.
func optStratify(cfg optCfg, uni []optLoaded, folds []wfFold, final gridCombo, sigInd *strategy.Set) []optProfile {
	assign := optProfiles(uni)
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
		tks := groups[name]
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
			full[i] = backtest.BasketStock{Ticker: u.ticker, Lot: u.lot, Candles: u.candles, AI: u.aiArr, WarmupBars: 240}
		}
		slice := optFoldSlice(full, folds[0], 240)
		if len(slice) < 2 {
			continue
		}
		cache := backtest.PrecomputeSignals(sigInd, slice, gridParamsOf(final))
		if cache == nil {
			continue
		}
		ec := &evalCtx{stocks: slice, sigCache: cache, dayTimes: optDayOfTimes(slice),
			valStart: folds[0].ValStart, fit: cfg.Fit}
		pool := startEvalPool(context.Background(), ec)
		rnd := rand.New(rand.NewSource(1))
		chunk := optChunk{Layer: 1, Defs: coreDefs}
		bestFit := math.Inf(-1)
		bestC := final
		var hist []optHistItem
		for i := 0; i < 60; i++ {
			var vals map[string]float64
			if i < 12 {
				vals = optRandomCombo(chunk, rnd)
			} else {
				vals = tpeSample(chunk, hist, 0.2, rnd)
			}
			c := applyVals(final, chunk, vals)
			r := pool.submit(c)
			hist = append(hist, optHistItem{vals: vals, fitness: r.Fitness, valid: r.Valid})
			if r.Valid && r.Fitness > bestFit {
				bestFit, bestC = r.Fitness, c
			}
		}
		pool.close()
		th := map[string]float64{}
		for _, d := range coreDefs {
			th[d.Name] = optGet(bestC, d)
		}
		out = append(out, optProfile{Name: name, Tickers: tks, Th: th})
		log.Printf("[opt] профиль «%s»: тикеров %d, фитнес %.0f", name, len(tks), bestFit)
	}
	return out
}
