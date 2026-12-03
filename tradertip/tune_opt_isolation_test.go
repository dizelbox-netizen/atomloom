package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/strategy"
)

func TestOptimizerLoadsSelectedClosedHistory(t *testing.T) {
	root := t.TempDir()
	raw := filepath.Join(root, "selected-raw")
	cache := filepath.Join(root, "selected-lots.json")
	if err := os.WriteFile(cache, []byte(`{"FESH":{"lot":10},"ROSN":{"lot":20}}`), 0600); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2025, 4, 16, 10, 0, 0, 0, optMSK)
	writeDay := func(ticker string, at time.Time, price, minutes int) {
		t.Helper()
		dir := filepath.Join(raw, at.Format("2006/01/02"))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		var data strings.Builder
		for i := 0; i < minutes; i++ {
			fmt.Fprintf(&data, "%s\t%d\t%d\t%d\t%d\t100\t@raw:{\"schema\":\"raw_ohlcv_shares_v2\",\"intervalMinutes\":1}\n",
				at.Add(time.Duration(i)*time.Minute).Format(time.RFC3339), price, price, price, price)
		}
		if err := os.WriteFile(filepath.Join(dir, ticker+".txt"), []byte(data.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeDay("FESH", day.AddDate(0, 0, -2), 111, 5)
	writeDay("FESH", day.AddDate(0, 0, -1), 112, 7)
	writeDay("FESH", day, 999, 5)
	writeDay("ROSN", day.AddDate(0, 0, -1), 333, 5)
	d := &dashboard{stocks: []Stock{{Ticker: "FESH"}, {Ticker: "MOEX"}},
		optMarket: optimizerMarketInputs{rawDir: raw, lotCache: cache, asOf: day}}
	got, warnings := optLoadData(context.Background(), d, 2, nil, nil)
	if len(got) != 1 || got[0].ticker != "FESH" || got[0].lot != 10 || len(got[0].candles) != 2 ||
		got[0].candles[0].Close != 111 || got[0].candles[1].Close != 112 || got[0].candles[1].Volume != 500 {
		t.Fatal("optimizer did not use the chosen closed history or lot cache", got)
	}
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "MOEX:") {
		t.Fatal("missing selected ticker was not explained", warnings)
	}
}

// A declared engineering clock, not a market hypothesis or profitable strategy.
type optIsolationControl struct{}

func (optIsolationControl) Signal(p []float64) (strategy.Signal, string) {
	switch len(p) % 36 {
	case 30:
		return strategy.Buy, "engineering"
	case 31:
		return strategy.Sell, "engineering"
	}
	return strategy.Hold, ""
}
func (optIsolationControl) ResearchDefinition() ([]byte, error) {
	return []byte(`{"schema":"oi1-engineering-clock-v1","buyModulo36":30,"sellModulo36":31}`), nil
}

func optIsolationFixture(t *testing.T) ([]byte, []backtest.BasketStock, gridCombo, FitCfg, []wfFold) {
	t.Helper()
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, optMSK)
	var cs []moex.Candle
	for d := 0; d < 3; d++ {
		for i := 0; i < 36; i++ {
			p := 100.
			if i >= 31 {
				p = 102
			}
			cs = append(cs, moex.Candle{Begin: at.AddDate(0, 0, d).Add(time.Duration(i) * 5 * time.Minute), Open: p, High: p, Low: p, Close: p, Volume: 2000000})
		}
	}
	declared := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 1, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at.Add(-time.Hour), EffectiveUntil: at.AddDate(0, 0, 4)}
	raw, err := json.Marshal(declared)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := marketmeta.Declared(raw, at.AddDate(0, 0, 5))
	if err != nil {
		t.Fatal(err)
	}
	declaration := basketResearchDeclaration{Schema: basketResearchRequestSchema, Mode: "BACKTEST", MaxDrawdown: .1, Liquidity: &backtest.BasketLiquidity{Participation: .001, Availability: .5, EntryPriceBoundPct: .002}, Metadata: map[string][]json.RawMessage{"A": {meta.Artifact()}}}
	raw, err = json.Marshal(declaration)
	if err != nil {
		t.Fatal(err)
	}
	testBasketResearchSession(t, raw)

	c := gridCombo{MinStopPct: .1, PerTradeRisk: .01, MaxDailyLoss: .02, MaxPosShare: .1, MaxPositions: 1}
	fit := FitCfg{NMin: 1, NMinTest: 99, DDMax: .1, DDSoft: .05, DailyLossMax: .02}
	folds := []wfFold{{OptStart: "2026-01-12", OptEnd: "2026-01-12", ValStart: "2026-01-13", ValEnd: "2026-01-13"}, {OptStart: "2026-01-12", OptEnd: "2026-01-12", ValStart: "2026-01-14", ValEnd: "2026-01-14"}}
	return raw, []backtest.BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 5, Candles: cs}}, c, fit, folds
}
func optIsolationRunner(raw []byte) optBasketRunner {
	return func(_ interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		p.Signals = nil
		return runBasketDeclaredExperiment(raw, optIsolationControl{}, s, p)
	}
}
func optIsolationContext(t *testing.T, s []backtest.BasketStock, f wfFold, fit FitCfg) *evalCtx {
	t.Helper()
	slice, err := optWindowSlice(s, f.OptStart, f.OptEnd, 240)
	if err != nil {
		t.Fatal(err)
	}
	return &evalCtx{stocks: slice, dayTimes: optDayOfTimes(slice), window: f, fit: fit}
}

func TestOptimizerSearchRanksNetCapitalAfterCosts(t *testing.T) {
	raw, stocks, combo, fit, folds := optIsolationFixture(t)
	fit.CostRoundTripPct, fit.DDSoft, fit.Lambda = 1, .01, .002
	ec := optIsolationContext(t, stocks, folds[0], fit)
	ec.initialCapital = 1_000_000
	replay := optIsolationRunner(raw)
	measure := func(objective string, margin, pnl, drawdown float64) optRes {
		t.Helper()
		ec.searchObjective = objective
		result := optEvalWith(ec, combo, func(ind interface{}, slice []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
			r := replay(ind, slice, p)
			if len(r.Trades) != 1 {
				t.Fatalf("expected one closed trade in the fixture, got %d", len(r.Trades))
			}
			r.Trades[0].Margin, r.Trades[0].ReturnPct = margin, pnl/margin*100
			r.Full.Capital, r.Full.MaxDrawdown = p.Initial+pnl, drawdown
			return r
		})
		if !result.Valid || result.CapitalPnL != pnl {
			t.Fatalf("fixture not measured: %+v", result)
		}
		return result
	}
	legacyWinner := measure("", 10_000, -20, 0)
	legacyLoser := measure(optSearchGrossEdge, 1_000, 8, 0)
	if legacyWinner.Fitness <= legacyLoser.Fitness {
		t.Fatal("fixture did not expose the gross-to-net ranking reversal")
	}
	netLoser := measure(optSearchNetCapital, 10_000, -20, 0)
	netWinner := measure(optSearchNetCapital, 1_000, 8, 0)
	if netLoser.Fitness != -20 || netWinner.Fitness != 8 {
		t.Fatalf("search ranked a result other than after-cost portfolio capital: %+v %+v", netLoser, netWinner)
	}
	withDrawdown := measure(optSearchNetCapital, 1_000, 8, .02)
	if math.Abs(withDrawdown.Fitness-(-12)) > 1e-9 {
		t.Fatal("net search lost the existing drawdown penalty", withDrawdown.Fitness)
	}
}

func TestOptimizerSensitivityFindsPlateauWithNegativeNetResult(t *testing.T) {
	cfg := defaultOptCfg()
	cfg.PlateauPct = 95
	cfg.SensPct = 20
	axis := gridAxisDef{Name: gridHardExitAxis, Ints: []int{5, 10, 20, 25},
		SetI: func(c *gridCombo, minutes int) { c.IntradayExitMin = minutes }}
	chunk := optChunk{Defs: []gridAxisDef{axis}}
	pool := &evalPool{jobs: make(chan evalReq)}
	pool.wg.Add(1)
	go func() {
		defer pool.wg.Done()
		score := map[int]float64{5: -150, 10: -100, 20: -104, 25: -150}
		for req := range pool.jobs {
			req.res <- optRes{Valid: true, Fitness: score[req.c.IntradayExitMin]}
		}
	}()
	defer pool.close()
	best := optRes{Cfg: gridBaseCombo(), Valid: true, Fitness: -100}
	best.Cfg.IntradayExitMin = 10
	left := int32(6)
	got, flagged := optSensitivity(pool, &best, chunk, &left, cfg)
	if got.IntradayExitMin != 20 || !reflect.DeepEqual(flagged, []string{axis.Name}) || left != 0 {
		t.Fatalf("expected the center of the two retained exit settings, got %d, %v, budget %d",
			got.IntradayExitMin, flagged, left)
	}
}

func TestOptIsolationUsesFrozenTechnicalStrategies(t *testing.T) {
	raw, stocks, combo, fit, folds := optIsolationFixture(t)
	cfg := defaultOptCfg()
	cfg.Strategies = []string{"моментум"}
	cfg.Fit, cfg.Fit.NMinTest, cfg.WFMinTrades = fit, 1, 1
	copy := cloneOptimizerCfg(cfg)
	cfg.Strategies[0] = "канал"
	ctx := optIsolationContext(t, stocks, folds[0], fit)
	ctx.strategies = copy.Strategies
	replay := optIsolationRunner(raw)
	var calls int
	run := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		names := ind.(*strategy.Set).Names()
		if len(names) != 1 || names[0] != "моментум" {
			t.Fatalf("requested strategy replaced during evaluation: %v", names)
		}
		return replay(ind, s, p)
	}
	development := optEvalWith(ctx, combo, run)
	if !development.Valid {
		t.Fatalf("development fixture failed: %+v", development)
	}
	_, _ = optForwardValidation(copy, stocks, folds, []optRes{development}, optimizerStrategySet(copy.Strategies), run)
	if calls != 1+len(folds) {
		t.Fatalf("expected a development run and all validation runs, got %d", calls)
	}
}

func TestOptIsolationValidationMutationCannotChangeTrainingRanking(t *testing.T) {
	raw, s, c, fit, f := optIsolationFixture(t)
	run := optIsolationRunner(raw)
	c2 := c
	c2.PerTradeRisk = .00002
	first := optIsolationContext(t, s, f[0], fit)
	a, b := optEvalWith(first, c, run), optEvalWith(first, c2, run)
	if !a.Valid || !b.Valid || a.N != 1 || a.PnL <= 0 || a.NTest != 0 {
		t.Fatalf("nontrivial training control failed: %+v %+v", a, b)
	}
	changed := append([]backtest.BasketStock(nil), s...)
	changed[0].Candles = append([]moex.Candle(nil), s[0].Candles...)
	for i := 36; i < len(changed[0].Candles); i++ {
		v := 1000. + float64(i)
		cc := &changed[0].Candles[i]
		cc.Open = v
		cc.High = v
		cc.Low = v
		cc.Close = v
		cc.Volume = 17
	}
	second := optIsolationContext(t, changed, f[0], fit)
	aa, bb := optEvalWith(second, c, run), optEvalWith(second, c2, run)
	if !reflect.DeepEqual(a, aa) || !reflect.DeepEqual(b, bb) || (a.Fitness > b.Fitness) != (aa.Fitness > bb.Fitness) {
		t.Fatal("future validation changed development result/ranking")
	}
	// The evaluation boundary also slices a mistakenly broad caller context.
	second.stocks = changed
	if wide := optEvalWith(second, c, run); !reflect.DeepEqual(a, wide) {
		t.Fatal("broad context bypassed the development boundary")
	}
	if a.Research == nil || a.Research.LiveAuthorized || a.Research.EconomicsValidated {
		t.Fatal("engineering control acquired authority")
	}
}

func TestOptIsolationForwardWindowsAreChronologicalAndComplete(t *testing.T) {
	days := []string{"2026-01-12", "2026-01-13", "2026-01-14", "2026-01-15", "2026-01-16", "2026-01-19", "2026-01-20"}
	f, err := optForwardWindows(days, 3, 2, 2, 2)
	if err != nil || len(f) != 2 || f[0].OptEnd != "2026-01-14" || f[0].ValStart != "2026-01-15" || f[1].ValStart != "2026-01-19" || optCheckForwardWindows(f) != nil {
		t.Fatalf("forward dates: %+v %v", f, err)
	}
	for _, args := range [][4]int{{3, 2, 1, 2}, {4, 2, 2, 2}, {3, 2, 2, 3}, {0, 2, 2, 2}, {3, 2, 2, 0}} {
		if _, e := optForwardWindows(days, args[0], args[1], args[2], args[3]); e == nil {
			t.Fatalf("invalid/short windows accepted: %v", args)
		}
	}
	f[1].ValStart = f[0].ValEnd
	if optCheckForwardWindows(f) == nil {
		t.Fatal("overlap accepted")
	}
}

func TestOptIsolationWindowRejectsUnavailableOrIncompleteObservations(t *testing.T) {
	_, s, _, _, f := optIsolationFixture(t)
	boundary := s[0].Candles[35]
	boundary.Begin = time.Date(2026, 1, 12, 23, 55, 0, 0, optMSK)
	s[0].Candles = append(append([]moex.Candle(nil), s[0].Candles[:35]...), boundary)
	if _, e := optWindowSlice(s, f[0].OptStart, f[0].OptEnd, 240); e == nil {
		t.Fatal("outcome first available in validation included in train")
	}
	s[0].IntervalMinutes = 0
	if _, e := optWindowSlice(s, f[0].OptStart, f[0].OptEnd, 240); e == nil {
		t.Fatal("unknown interval accepted")
	}
	_, s, _, _, _ = optIsolationFixture(t)
	s[0].AI = []float64{1}
	if _, e := optWindowSlice(s, f[0].OptStart, f[0].OptEnd, 240); e == nil {
		t.Fatal("short AI tape accepted")
	}
	if _, e := optWindowSlice(nil, f[0].OptStart, f[0].OptEnd, 240); e == nil {
		t.Fatal("empty tape accepted")
	}
}

func TestOptIsolationOutcomeClockAndDailyLossFailClosed(t *testing.T) {
	at := time.Date(2026, 1, 12, 23, 59, 0, 0, optMSK)
	s := []backtest.BasketStock{{Ticker: "A", IntervalMinutes: 1, Candles: []moex.Candle{{Begin: at}, {Begin: at.Add(time.Minute)}}}, {Ticker: "B", IntervalMinutes: 1, Candles: []moex.Candle{{Begin: at}}}}
	ec := &evalCtx{dayTimes: optDayOfTimes(s)}
	if ec.dayOf(backtest.Trade{Ticker: "A", EntryTime: 0, ExitTime: 2}) != "2026-01-13" || ec.dayOf(backtest.Trade{Ticker: "A", EntryTime: 1, ExitTime: 2}) != "" {
		t.Fatal("wrong availability/ticker clock")
	}
	cfg := FitCfg{NMin: 1, DDMax: .1, DailyLossMax: .005}
	r := &backtest.BasketResult{Trades: []backtest.Trade{{Ticker: "A", EntryTime: 0, ExitTime: 2, Margin: 1000, ReturnPct: -1}}}
	out := fitnessOf(r, 1000, ec.dayOf, "", cfg)
	if out.Valid || math.Abs(out.MaxDayLoss-.01) > 1e-10 {
		t.Fatalf("loss not on settlement day: %+v", out)
	}
	r.Trades[0].ExitTime = 99
	out = fitnessOf(r, 1000, ec.dayOf, "", cfg)
	if out.Valid || !strings.Contains(out.Reason, "clock") {
		t.Fatal("unknown date scored")
	}
}

func TestOptIsolationForwardStartsFlatAndDoesNotAccumulate(t *testing.T) {
	raw, s, c, fit, f := optIsolationFixture(t)
	fit.NMinTest = 1
	cfg := defaultOptCfg()
	cfg.Fit = fit
	cfg.WFMinTrades = 1
	run := optIsolationRunner(raw)
	train := optEvalWith(optIsolationContext(t, s, f[0], fit), c, run)
	stable, done := optForwardValidation(cfg, s, f, []optRes{train}, strategy.NewSet(strategy.SetConfig{}), run)
	if len(stable) != 1 || len(done) != 1 || done[0].NTest != 2 || len(done[0].Validation) != 2 || !done[0].Stable {
		t.Fatalf("forward control failed: %+v", done)
	}
	for _, e := range done[0].Validation {
		if e.Status != "TESTED" || e.Metrics == nil || e.Metrics.Trades != 1 || e.Metrics.Initial != gridPortfolio || len(e.Positions) != 0 || e.Research == nil {
			t.Fatalf("not a separate flat forward lifecycle: %+v", e)
		}
	}
	_, again := optForwardValidation(cfg, s, f, done, strategy.NewSet(strategy.SetConfig{}), run)
	if !reflect.DeepEqual(done, again) {
		t.Fatal("revalidation accumulated counts/PnL")
	}
}

func TestOptIsolationForwardShortlistRanksCapitalBeforeFitness(t *testing.T) {
	valids := []optRes{
		{Valid: true, CapitalPnL: -100, Fitness: 300},
		{Valid: true, CapitalPnL: 200, Fitness: 100},
		{Valid: true, CapitalPnL: 200, Fitness: 150},
		{Valid: true, CapitalPnL: 0, Fitness: 250},
	}
	shortlist := optForwardCandidates(valids, 2, "")
	if len(shortlist) != 2 || shortlist[0].Fitness != 150 || shortlist[1].Fitness != 100 {
		t.Fatalf("shortlist omitted the best capital results: %+v", shortlist)
	}
}

func TestOptimizerForwardShortlistPrefersDistinctProfitablePaths(t *testing.T) {
	candidates := []optRes{
		{Desc: "same history, second", CapitalPnL: 130, Fitness: 169, DevelopmentPathSHA256: "one"},
		{Desc: "diagnostic", CapitalPnL: -5, Fitness: 390, DevelopmentPathSHA256: "three"},
		{Desc: "distinct history", CapitalPnL: 100, Fitness: 151, DevelopmentPathSHA256: "two"},
		{Desc: "same history, first", CapitalPnL: 130, Fitness: 170, DevelopmentPathSHA256: "one"},
		{Desc: "missing evidence", CapitalPnL: 50, Fitness: 290},
		{Desc: "another missing", CapitalPnL: 48, Fitness: 91},
	}
	for _, tc := range []struct {
		name, version string
		top           int
		want          []string
	}{
		{"new", optDistinctTradePaths, 2, []string{"same history, first", "distinct history"}},
		{"reuse profitable repeats before diagnostics", optDistinctTradePaths, 5, []string{"same history, first", "distinct history", "missing evidence", "another missing", "same history, second"}},
		{"old run", "", 2, []string{"same history, first", "same history, second"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chosen := optForwardCandidates(append([]optRes(nil), candidates...), tc.top, tc.version)
			got := make([]string, len(chosen))
			for i, candidate := range chosen {
				got[i] = candidate.Desc
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("shortlist %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOptimizerDevelopmentPathUsesSettlementsAndSessionEquity(t *testing.T) {
	run := backtest.BasketResult{
		Trades: []backtest.Trade{{Ticker: "BSPB", EntryTime: 1, ExitTime: 5, Score: .25,
			Financials: &backtest.TradeFinancials{Shares: 10, EntryNotional: 2000, GrossPnL: 10, Commission: 2, NetPnL: 8}}},
		SessionEquity: []backtest.BasketSessionEquity{{Date: "2026-07-20", Open: 1_000_000, Close: 1_000_008}},
	}
	base := optimizerDevelopmentPath(&run)
	if !decisionValidHash(base) {
		t.Fatalf("missing path hash: %q", base)
	}
	run.Trades[0].Score = .9
	if optimizerDevelopmentPath(&run) != base {
		t.Fatal("entry score changed the same funded history")
	}
	run.Trades[0].ExitTime++
	if optimizerDevelopmentPath(&run) == base {
		t.Fatal("different exit clock shared the same history")
	}
	run.Trades[0].ExitTime--
	run.SessionEquity[0].Close--
	if optimizerDevelopmentPath(&run) == base {
		t.Fatal("different equity shared the same history")
	}
	run.Trades[0].Financials = nil
	if optimizerDevelopmentPath(&run) != "" {
		t.Fatal("unreconciled history grouped with funded outcomes")
	}
}

func TestOptIsolationSelectsDistinctSimulatedDevelopmentSettlements(t *testing.T) {
	raw, stocks, combo, fit, folds := optIsolationFixture(t)
	ec := optIsolationContext(t, stocks, folds[0], fit)
	ec.validationShortlist = optDistinctTradePaths
	ec.initialCapital = 1_000_000
	ec.searchObjective = optSearchNetCapital
	runner := optIsolationRunner(raw)
	base := optEvalWith(ec, combo, runner)
	combo.StopVetoComp = .7 // Deprecated setting does not affect execution.
	same := optEvalWith(ec, combo, runner)
	combo.MaxPosShare = .03
	different := optEvalWith(ec, combo, runner)
	if !base.Valid || !same.Valid || !different.Valid || different.CapitalPnL <= 0 ||
		base.DevelopmentPathSHA256 == "" || different.DevelopmentPathSHA256 == "" {
		t.Fatalf("expected three reconciled runs, got %v/%v/%v and path identities %q/%q/%q", base.Valid, same.Valid, different.Valid,
			base.DevelopmentPathSHA256, same.DevelopmentPathSHA256, different.DevelopmentPathSHA256)
	}
	if base.DevelopmentPathSHA256 != same.DevelopmentPathSHA256 || base.DevelopmentPathSHA256 == different.DevelopmentPathSHA256 {
		t.Fatal("shortlist path does not follow the simulated closed trade and capital")
	}
	chosen := optForwardCandidates([]optRes{base, same, different}, 2, ec.validationShortlist)
	if len(chosen) != 2 || chosen[0].Cfg != base.Cfg || chosen[1].Cfg != different.Cfg {
		t.Fatal("shortlist spent the second validation slot on the repeated simulation")
	}
}

func TestOptIsolationDevelopmentLossStaysDiagnosticAfterProfitableForwardWindows(t *testing.T) {
	raw, stocks, candidate, fit, folds := optIsolationFixture(t)
	fit.NMinTest = 1
	cfg := defaultOptCfg()
	cfg.Fit, cfg.WFMinTrades = fit, 1
	run := optIsolationRunner(raw)
	train := optEvalWith(optIsolationContext(t, stocks, folds[0], fit), candidate, run)
	train.CapitalPnL = -100
	stable, tested := optForwardValidation(cfg, stocks, folds, []optRes{train}, strategy.NewSet(strategy.SetConfig{}), run)
	if len(stable) != 0 || len(tested) != 1 || tested[0].Stable || tested[0].WFInsufficient ||
		tested[0].FoldsOK != len(folds) || tested[0].TestPnL <= 0 {
		t.Fatalf("profitable forward windows must retain the development loss: %+v", tested)
	}
	final, _ := optChooseFinal("vote", stable, tested, func(gridCombo) optRes {
		t.Fatal("diagnostic candidates must never vote")
		return optRes{}
	})
	if !reflect.DeepEqual(tested[0], final) || !strings.Contains(optFinancialVerdict(final), "деньги без сделок") {
		t.Fatalf("measured diagnostic result lost: %+v", final)
	}
}

func TestOptIsolationRejectedVoteKeepsVerifiedCandidate(t *testing.T) {
	best := optRes{Cfg: gridBaseCombo(), Desc: "best", CapitalPnL: 100, TestPnL: 200, Stable: true}
	second := best
	second.Cfg.PerTradeRisk = .00002
	second.TestPnL = 100
	stable := []optRes{best, second}
	votes := 0
	vote := optRes{Desc: "vote", CapitalPnL: -100, TestPnL: 200}
	evaluate := func(c gridCombo) optRes {
		votes++
		vote.Cfg = c
		return vote
	}
	final, _ := optChooseFinal("vote", stable, stable, evaluate)
	if votes != 1 || !reflect.DeepEqual(best, final) {
		t.Fatalf("rejected vote replaced verified candidate: %+v", final)
	}
	vote.Stable, vote.CapitalPnL = true, 150
	vote.TestPnL = 150
	final, note := optChooseFinal("vote", stable, stable, evaluate)
	if votes != 2 || !reflect.DeepEqual(best, final) || !strings.Contains(note, "уступило") {
		t.Fatalf("a weaker profitable vote replaced the best checked result: %+v, %q", final, note)
	}
	vote.TestPnL = best.TestPnL
	final, _ = optChooseFinal("vote", stable, stable, evaluate)
	if votes != 3 || !reflect.DeepEqual(vote, final) {
		t.Fatalf("passing vote lost its own result: %+v", final)
	}
	vote.TestPnL++
	final, _ = optChooseFinal("vote", stable, stable, evaluate)
	if votes != 4 || !reflect.DeepEqual(vote, final) {
		t.Fatalf("better vote lost its own result: %+v", final)
	}
	final, _ = optChooseFinal("best", stable, stable, evaluate)
	if votes != 4 || !reflect.DeepEqual(best, final) {
		t.Fatalf("best mode unexpectedly voted: %+v", final)
	}
}

func TestOptIsolationUsesSameDeclaredCapitalInDevelopmentAndValidation(t *testing.T) {
	raw, stocks, candidate, fit, folds := optIsolationFixture(t)
	fit.NMinTest = 1
	cfg := defaultOptCfg()
	cfg.Fit, cfg.WFMinTrades, cfg.InitialCapital = fit, 1, 1_000_000
	ec := optIsolationContext(t, stocks, folds[0], fit)
	ec.initialCapital = cfg.InitialCapital
	model := optIsolationRunner(raw)
	var capital []float64
	run := func(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		capital = append(capital, p.Initial)
		return model(ind, stocks, p)
	}
	train := optEvalWith(ec, candidate, run)
	_, tested := optForwardValidation(cfg, stocks, folds, []optRes{train}, strategy.NewSet(strategy.SetConfig{}), run)
	if !train.Valid || len(capital) != 3 || len(tested) != 1 || len(tested[0].Validation) != 2 {
		t.Fatalf("capital was not tested in all three windows: %+v, %+v", capital, tested)
	}
	for _, amount := range capital {
		if amount != cfg.InitialCapital {
			t.Fatal("optimizer silently replaced the declared capital", capital)
		}
	}
	if math.Abs(train.CapitalPnL-train.PnL) > 1e-6 {
		t.Fatal("training evaluated the result against a different account balance", train.CapitalPnL, train.PnL)
	}
}

func TestOptIsolationIncompleteFoldCannotBecomeStable(t *testing.T) {
	raw, s, c, fit, f := optIsolationFixture(t)
	fit.NMinTest = 1
	cfg := defaultOptCfg()
	cfg.Fit = fit
	cfg.WFMinTrades = 1
	run := optIsolationRunner(raw)
	train := optEvalWith(optIsolationContext(t, s, f[0], fit), c, run)
	s[0].Candles = s[0].Candles[:72]
	stable, done := optForwardValidation(cfg, s, f, []optRes{train}, strategy.NewSet(strategy.SetConfig{}), run)
	if len(stable) != 0 || len(done) != 1 || !done[0].WFInsufficient || len(done[0].Validation) != 2 || done[0].Validation[1].Status != "REJECTED" {
		t.Fatalf("missing fold reduced denominator: %+v", done)
	}
	f[1].ValStart = f[0].ValStart
	calls := 0
	blocked := func(i interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		return run(i, s, p)
	}
	stable, done = optForwardValidation(cfg, s, f, []optRes{train}, strategy.NewSet(strategy.SetConfig{}), blocked)
	if len(stable) != 0 || calls != 0 || !done[0].WFInsufficient {
		t.Fatal("overlapping windows simulated")
	}
}

func TestOptIsolationIncompleteLifecycleRetainsMarksAndProvenance(t *testing.T) {
	raw, s, c, fit, f := optIsolationFixture(t)
	train := optIsolationContext(t, s, f[0], fit)
	train.stocks[0].Candles = train.stocks[0].Candles[:31]
	train.dayTimes = optDayOfTimes(train.stocks)
	result := optEvalWith(train, c, optIsolationRunner(raw))
	if result.Valid || len(result.OpenPositions) != 1 || result.Research == nil || !strings.Contains(result.Reason, "incomplete lifecycle") || result.CapitalPnL == 0 {
		t.Fatalf("unsettled entry lost or selected: %+v", result)
	}
	r := &backtest.BasketResult{Full: backtest.Report{Capital: 10010}, Trades: []backtest.Trade{{ReturnPct: 1, Margin: 1000}}}
	if fitToOptRes(r, 10000, nil, "", FitCfg{NMin: 1, DDMax: .1}).Valid {
		t.Fatal("unbound diagnostic selected")
	}
}

func TestOptIsolationRejectsIntradayCarrySettledBeforeWindowEnd(t *testing.T) {
	raw, stocks, candidate, fit, folds := optIsolationFixture(t)
	candidate.Intraday = true
	declaration, err := parseBasketResearchDeclaration(raw)
	if err != nil {
		t.Fatal(err)
	}
	calendar := sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR"}
	for day := 0; day < 3; day++ {
		at := stocks[0].Candles[0].Begin.AddDate(0, 0, day)
		calendar.Records = append(calendar.Records, sessioncalendar.Record{Day: at.Format(time.DateOnly), KnownAt: at, PublishedAt: at,
			SourceURL: "https://www.moex.com/", SourceSHA256: strings.Repeat("a", 64),
			Phases: []sessioncalendar.Phase{{From: at, Until: at.Add(8 * time.Hour), Mode: sessioncalendar.Continuous}}})
	}
	declaration.Calendar, err = json.Marshal(calendar)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(declaration)
	if err != nil {
		t.Fatal(err)
	}
	fit.NMinTest = 1
	cfg := defaultOptCfg()
	cfg.Fit, cfg.WFMinTrades = fit, 1
	ec := optIsolationContext(t, stocks, folds[0], fit)
	clean := optIsolationRunner(raw)
	carried := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		res := clean(ind, s, p)
		if len(res.Positions) != 0 || len(res.ExitExecution.Pending) != 0 || res.Full.Capital <= p.Initial {
			t.Fatalf("fixture did not settle at a profit: %+v", res)
		}
		res.ExitExecution.OvernightCarryViolations = 1
		return res
	}
	control := optEvalWith(ec, candidate, clean)
	development := optEvalWith(ec, candidate, carried)
	if !control.Valid || development.Valid || development.Fitness != FitInvalid || development.CapitalPnL != control.CapitalPnL || development.OvernightCarryViolations != 1 ||
		!strings.Contains(development.Reason, "следующую сессию") {
		t.Fatalf("unplanned carry passed development or lost its financial result: %+v", development)
	}
	var calls int
	carryInSecondFold := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		if calls == 2 {
			return carried(ind, s, p)
		}
		return clean(ind, s, p)
	}
	stable, tested := optForwardValidation(cfg, stocks, folds, []optRes{control}, strategy.NewSet(strategy.SetConfig{}), carryInSecondFold)
	if len(stable) != 0 || len(tested) != 1 || tested[0].Stable || !tested[0].WFInsufficient || tested[0].TestPnL <= 0 {
		t.Fatalf("unplanned carry passed profitable forward windows: %+v", tested)
	}
	if tested[0].Validation[0].Status != "TESTED" {
		t.Fatal("unaffected forward window was rejected")
	}
	fold := tested[0].Validation[1]
	if fold.Status != "REJECTED" || fold.OvernightCarryViolations != 1 || !strings.Contains(fold.Reason, "следующую сессию") || fold.Metrics == nil || fold.Metrics.EquityPnL <= 0 {
		t.Fatalf("forward carry lost its reason or financial result: %+v", fold)
	}
	report := optState{Best: &tested[0], Folds: folds, Configuration: &cfg,
		RunID: "0c59b245-5953-4207-8c83-aef579549ba3", ReportSHA256: strings.Repeat("a", 64)}
	if review := optimizerCandidateReview(report); review.Status != "declined" || !strings.Contains(review.Reason, optUnplannedCarryReason) {
		t.Fatalf("forward carry was not explained in the candidate review: %+v", review)
	}
}

func TestOptIsolationUniverseUsesDevelopmentOnly(t *testing.T) {
	_, s, _, _, f := optIsolationFixture(t)
	a := optLoaded{ticker: "A", lot: 1, candles: s[0].Candles}
	b := a
	b.ticker = "B"
	b.candles = append([]moex.Candle(nil), a.candles...)
	for i := 36; i < len(b.candles); i++ {
		b.candles[i].Volume *= 1000
	}
	selected, err := optSelectUniverse([]optLoaded{b, a}, f[0], 1)
	if err != nil || len(selected) != 1 || selected[0].ticker != "A" {
		t.Fatalf("future volume selected universe: %+v %v", selected, err)
	}
}

func TestOptIsolationFinalCandidateHasOwnMetrics(t *testing.T) {
	raw, s, c, fit, f := optIsolationFixture(t)
	fit.NMinTest = 1
	cfg := defaultOptCfg()
	cfg.Fit = fit
	cfg.WFMinTrades = 1
	ec := optIsolationContext(t, s, f[0], fit)
	run := optIsolationRunner(raw)
	previous := optEvalWith(ec, c, run)
	c.PerTradeRisk = .00002
	final := optFinalizeResult(ec, c, cfg, s, f, strategy.NewSet(strategy.SetConfig{}), run)
	if !final.Valid || final.Cfg != c || final.Research == nil || previous.Research.ID == final.Research.ID || final.PnL == previous.PnL || final.Fitness == previous.Fitness || len(final.Validation) != 2 {
		t.Fatalf("final inherited foreign metrics/provenance: %+v", final)
	}
}

func TestOptIsolationRetainsRejectedFoldLosses(t *testing.T) {
	raw, s, c, fit, f := optIsolationFixture(t)
	fit.NMinTest = 1
	fit.PFGate = 1
	cfg := defaultOptCfg()
	cfg.Fit = fit
	cfg.WFMinTrades = 1
	run := optIsolationRunner(raw)
	train := optEvalWith(optIsolationContext(t, s, f[0], fit), c, run)
	for i := 72 + 31; i < len(s[0].Candles); i++ {
		cs := &s[0].Candles[i]
		cs.Open = 99
		cs.Close = 99
		cs.High = 99
		cs.Low = 99
	}
	stable, done := optForwardValidation(cfg, s, f, []optRes{train}, strategy.NewSet(strategy.SetConfig{}), run)
	if len(stable) != 0 || len(done) != 1 || !done[0].WFInsufficient {
		t.Fatal("negative validation admitted")
	}
	a, b := done[0].Validation[0], done[0].Validation[1]
	if a.Metrics == nil || b.Metrics == nil || b.Metrics.EquityPnL >= 0 || b.Status != "REJECTED" || math.Abs(done[0].TestPnL-a.Metrics.EquityPnL-b.Metrics.EquityPnL) > 1e-7 {
		t.Fatal("rejected loss vanished from diagnostic sum")
	}
}

func TestOptIsolationEngineeringEvidence(t *testing.T) {
	if os.Getenv("OI1_EXPORT") != "1" {
		t.Skip("explicit isolated engineering artifact only")
	}
	raw, s, c, fit, f := optIsolationFixture(t)
	fit.NMinTest = 1
	run := optIsolationRunner(raw)
	ec := optIsolationContext(t, s, f[0], fit)
	var runs []map[string]interface{}
	recording := func(i interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		r := run(i, stocks, p)
		runs = append(runs, map[string]interface{}{"stocks": stocks, "result": r})
		return r
	}
	train := optEvalWith(ec, c, recording)
	cfg := defaultOptCfg()
	cfg.Fit = fit
	cfg.WFMinTrades = 1
	_, validation := optForwardValidation(cfg, s, f, []optRes{train}, strategy.NewSet(strategy.SetConfig{}), recording)
	decl, err := parseBasketResearchDeclaration(raw)
	if err != nil {
		t.Fatal(err)
	}
	metadataArtifacts := map[string][]string{}
	for ticker, records := range decl.Metadata {
		for _, record := range records {
			metadataArtifacts[ticker] = append(metadataArtifacts[ticker], string(record))
		}
	}
	artifact := map[string]interface{}{"schema": "oi1-engineering-controls-v1", "synthetic": true, "financial_results": nil, "live_authorized": false, "economics_validated": false, "declaration": json.RawMessage(raw), "metadataArtifacts": metadataArtifacts, "source": s, "config": c, "fitness": fit, "folds": f, "train": train, "validation": validation, "runs": runs}
	encoded, err := json.Marshal(artifact)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("OI1_EVIDENCE=%s\n", encoded)
}
