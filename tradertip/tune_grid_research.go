package main

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

const gridResearchScope = "development_choice_frozen_before_separate_validation"

type gridResearchPlan struct {
	Schema           string                 `json:"schema"`
	Window           wfFold                 `json:"window"`
	Universe         []string               `json:"universe"`
	Excluded         map[string]string      `json:"excluded,omitempty"`
	Budget           *gridBudgetSpec        `json:"budget,omitempty"`
	ValidationWarmup int                    `json:"validationWarmup"`
	Train            []backtest.BasketStock `json:"-"`
	full             []backtest.BasketStock
}

// Universe coverage/turnover use development only. Validation prices cannot
// change either the selected symbols or the development execution state.
func newGridResearchPlan(stocks []backtest.BasketStock, testDays, top int) (*gridResearchPlan, error) {
	days, _ := optTimeline(stocks)
	if testDays <= 0 || len(days) <= testDays {
		return nil, fmt.Errorf("separate nonempty development and validation windows required")
	}
	cut := len(days) - testDays
	plan := &gridResearchPlan{Schema: "grid-development-validation-plan-v1", Window: wfFold{OptStart: days[0], OptEnd: days[cut-1], ValStart: days[cut], ValEnd: days[len(days)-1]}, ValidationWarmup: 240, Excluded: map[string]string{}}
	type eligible struct {
		full, train backtest.BasketStock
		turnover    float64
	}
	var pool []eligible
	seen := map[string]bool{}
	for _, s := range stocks {
		if seen[s.Ticker] {
			return nil, fmt.Errorf("duplicate grid instrument")
		}
		seen[s.Ticker] = true
		if s.Lot <= 0 {
			plan.Excluded[s.Ticker] = "unknown declared source lot"
			continue
		}
		train, e := optWindowSlice([]backtest.BasketStock{s}, plan.Window.OptStart, plan.Window.OptEnd, 0)
		if e != nil {
			plan.Excluded[s.Ticker] = "development coverage unavailable"
			continue
		}
		tr := train[0]
		tr.WarmupBars = s.WarmupBars
		if tr.WarmupBars < 0 || len(tr.Candles) <= tr.WarmupBars {
			plan.Excluded[s.Ticker] = "development history shorter than warmup"
			continue
		}
		turnover := 0.
		for _, c := range tr.Candles[tr.WarmupBars:] {
			turnover += float64(c.Volume) * c.Close
		}
		if !finiteGridNumber(turnover) || turnover <= 0 {
			plan.Excluded[s.Ticker] = "development turnover invalid or absent"
			continue
		}
		full := s
		full.Candles = append(full.Candles[:0:0], s.Candles...)
		full.AI = append(full.AI[:0:0], s.AI...)
		full.Metadata = append(full.Metadata[:0:0], s.Metadata...)
		pool = append(pool, eligible{full: full, train: tr, turnover: turnover})
	}
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].turnover != pool[j].turnover {
			return pool[i].turnover > pool[j].turnover
		}
		return pool[i].full.Ticker < pool[j].full.Ticker
	})
	if top > 0 && len(pool) > top {
		for _, s := range pool[top:] {
			plan.Excluded[s.full.Ticker] = "outside development turnover top"
		}
		pool = pool[:top]
	}
	for _, s := range pool {
		plan.Universe = append(plan.Universe, s.full.Ticker)
		plan.Train = append(plan.Train, s.train)
		plan.full = append(plan.full, s.full)
	}
	if len(pool) == 0 {
		return nil, fmt.Errorf("no instruments pass declared development data rules")
	}
	return plan, nil
}
func finiteGridNumber(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type gridWindowMetrics struct {
	Initial, Capital, Cash, EquityPnL, ClosedPnL, OpenMarkedPnL, Turnover, PaidCommission, Drawdown float64
	Trades, Wins, Breakeven                                                                         int
	ProfitFactor                                                                                    *float64
	ProfitFactorState                                                                               string
}
type gridWindowResult struct {
	Scope            string                       `json:"scope"`
	Error            string                       `json:"error,omitempty"`
	Metrics          *gridWindowMetrics           `json:"metrics"`
	Research         *backtest.BasketResearchInfo `json:"research,omitempty"`
	ResearchArtifact json.RawMessage              `json:"researchArtifact,omitempty"`
	Attempt          *backtest.BasketAttempt      `json:"attempt,omitempty"`
	Positions        []backtest.BasketPosition    `json:"positions,omitempty"`
	Pending          []backtest.BasketPendingExit `json:"pending,omitempty"`
	DailyDays        []string                     `json:"dailyDays,omitempty"`
	DailyClosedPnL   []float64                    `json:"dailyClosedPnl,omitempty"`
	DailyScope       string                       `json:"dailyScope"`
	trades           []backtest.Trade
}

func (r *gridWindowResult) eligible() bool {
	return r != nil && r.Error == "" && r.Metrics != nil && r.Metrics.Trades > 0 && len(r.Positions) == 0 && len(r.Pending) == 0
}

func measureGridWindow(stocks []backtest.BasketStock, p backtest.BasketParams, r *backtest.BasketResult) *gridWindowResult {
	out := &gridWindowResult{Scope: "isolated_window_after_model_costs_before_tax", DailyScope: "closed_lifecycle_outcome_day_not_daily_equity"}
	if r == nil {
		out.Error = "no measured result"
		return out
	}
	out.Research, out.ResearchArtifact, out.Attempt = r.Full.Research, r.Full.ResearchArtifact, r.Attempt
	if !basketResearchReportUsable(r.Full) {
		out.Error = r.Full.InputError
		if out.Error == "" {
			out.Error = "unbound window result"
		}
		return out
	}
	if !finiteGridNumber(p.Initial) || p.Initial <= 0 || !finiteGridNumber(r.Full.Capital) || !finiteGridNumber(r.Cash) || !finiteGridNumber(r.Full.MaxDrawdown) {
		out.Error = "invalid window capital or drawdown"
		return out
	}
	clock := &evalCtx{dayTimes: optDayOfTimes(stocks)}
	byDay := map[string]float64{}
	closed := 0.
	wins, breakeven := 0, 0
	for _, tr := range r.Trades {
		day := clock.dayOf(tr)
		if day == "" {
			out.Error = "unavailable closed outcome clock"
			return out
		}
		if tr.Financials == nil || !finiteGridNumber(tr.Financials.NetPnL) {
			out.Error = "closed lifecycle financials unavailable"
			return out
		}
		pnl := tr.Financials.NetPnL
		closed += pnl
		byDay[day] += pnl
		if pnl > 0 {
			wins++
		}
		if pnl == 0 {
			breakeven++
		}
	}
	// This checks float64 consistency; it is not a fixed-point money ledger.
	tolerance := 1e-7*float64(1+len(r.Trades)+len(r.Positions)) + math.Abs(p.Initial)*1e-12
	equal := func(a, b float64) bool {
		return finiteGridNumber(a) && finiteGridNumber(b) && math.Abs(a-b) <= tolerance
	}
	a := r.Accounting
	marked := r.Cash
	for _, pos := range r.Positions {
		if !finiteGridNumber(pos.Mark) || pos.Mark <= 0 || pos.Shares == 0 {
			out.Error = "invalid marked position"
			return out
		}
		marked += float64(pos.Shares) * pos.Mark
	}
	if a.Unattributed != 0 || a.Completed != len(r.Trades) || a.Wins != wins || a.Breakeven != breakeven || !equal(closed, a.ClosedNetPnL) || !equal(r.Full.Capital-p.Initial, a.EquityChange) || !equal(marked, r.Full.Capital) || !equal(closed+a.OpenMarkedNetPnL, a.EquityChange) || !equal(a.ReconciliationResidual, 0) || !finiteGridNumber(a.Turnover) || a.Turnover < 0 || !finiteGridNumber(a.PaidCommission) || a.PaidCommission < 0 || (a.ProfitFactor != nil && (!finiteGridNumber(*a.ProfitFactor) || *a.ProfitFactor < 0)) {
		out.Error = "window accounting does not reconcile"
		return out
	}
	out.Metrics = &gridWindowMetrics{Initial: p.Initial, Capital: r.Full.Capital, Cash: r.Cash, EquityPnL: r.Full.Capital - p.Initial, ClosedPnL: closed, OpenMarkedPnL: r.Accounting.OpenMarkedNetPnL, Turnover: r.Accounting.Turnover, PaidCommission: r.Accounting.PaidCommission, Drawdown: r.Full.MaxDrawdown, Trades: len(r.Trades), Wins: wins, Breakeven: breakeven, ProfitFactor: r.Accounting.ProfitFactor, ProfitFactorState: r.Accounting.ProfitFactorState}
	out.Positions = append([]backtest.BasketPosition(nil), r.Positions...)
	out.Pending = append([]backtest.BasketPendingExit(nil), r.ExitExecution.Pending...)
	out.trades = append([]backtest.Trade(nil), r.Trades...)
	out.DailyDays, _ = optTimeline(stocks)
	for _, day := range out.DailyDays {
		out.DailyClosedPnL = append(out.DailyClosedPnL, byDay[day])
	}
	return out
}

func evaluateGridDevelopment(plan *gridResearchPlan, c gridCombo, cache *backtest.SignalCache, run optBasketRunner) gridComboRes {
	return evaluateGridDevelopmentParams(plan, c, gridParamsOf(c), cache, run)
}
func evaluateGridDevelopmentParams(plan *gridResearchPlan, c gridCombo, p backtest.BasketParams, cache *backtest.SignalCache, run optBasketRunner) gridComboRes {
	out := gridComboRes{Cfg: c, Desc: describeCfg(c), MeasurementScope: gridResearchScope}
	if plan == nil || run == nil {
		out.Error = "development plan or runner unavailable"
		return out
	}
	p.Signals = cache
	r := run(strategy.NewSet(strategy.SetConfig{}), plan.Train, p)
	m := measureGridWindow(plan.Train, p, r)
	out.Development = m
	if m.Error != "" {
		out.Error = m.Error
		return out
	}
	out.Research, out.ResearchArtifact = m.Research, m.ResearchArtifact
	v := m.Metrics
	out.N, out.TrainN = v.Trades, v.Trades
	out.PnL, out.TrainPnL = v.EquityPnL, v.EquityPnL
	out.PFState = v.ProfitFactorState
	out.PF, out.TrainPF = ratioGridPF(v.ProfitFactor, v.ProfitFactorState), ratioGridPF(v.ProfitFactor, v.ProfitFactorState)
	if v.Trades > 0 {
		out.WinPct = 100 * float64(v.Wins) / float64(v.Trades)
	}
	out.MaxDD, out.FinalEq = v.Drawdown*v.Initial, v.Capital
	out.DailyDays, out.Daily = m.DailyDays, m.DailyClosedPnL
	out.Trades = m.trades
	_, out.barT = optTimeline(plan.Train)
	for _, tr := range m.trades {
		if tr.AIStrat {
			out.AIEntries++
		}
	}
	if len(m.Positions) > 0 || len(m.Pending) > 0 {
		out.Error = "development lifecycle incomplete; marked positions retained"
	}
	if v.Trades == 0 {
		out.Error = "no completed development lifecycles; cash baseline is separate"
	}
	return out
}
func ratioGridPF(v *float64, state string) float64 {
	if v != nil {
		return *v
	}
	if state == "no_losses" {
		return math.Inf(1)
	}
	return 0
}

type gridFrozenChoice struct {
	Plan          json.RawMessage         `json:"plan"`
	Candidate     json.RawMessage         `json:"candidate"`
	CandidateHash string                  `json:"candidateHash"`
	Parameters    json.RawMessage         `json:"parameters"`
	Declaration   json.RawMessage         `json:"declaration"`
	InputHash     string                  `json:"inputHash"`
	Attempt       *backtest.BasketAttempt `json:"attempt"`
}

func gridPlanInputHash(plan *gridResearchPlan) (string, error) {
	raw, err := json.Marshal(struct{ Development, Full []backtest.BasketStock }{plan.Train, plan.full})
	if err != nil {
		return "", err
	}
	return researchstore.Hash(raw), nil
}

func freezeGridChoice(store *researchstore.Store, plan *gridResearchPlan, best *gridComboRes) (*gridFrozenChoice, error) {
	if store == nil || plan == nil || !gridCandidateUsable(best) || best.Development == nil || best.Validation != nil || best.FrozenChoice != nil {
		return nil, fmt.Errorf("eligible development choice and recorded session required")
	}
	if best.Development.Research == nil || best.Research.ID != best.Development.Research.ID || string(best.ResearchArtifact) != string(best.Development.ResearchArtifact) {
		return nil, fmt.Errorf("choice profile differs from recorded development profile")
	}
	var profile struct{ Parameters json.RawMessage }
	if json.Unmarshal(best.ResearchArtifact, &profile) != nil || len(profile.Parameters) == 0 {
		return nil, fmt.Errorf("selection profile parameters required")
	}
	ref := best.Development.Attempt
	if ref == nil || !ref.Recorded || ref.State != "TESTED" || ref.CodeID != store.CodeID() {
		return nil, fmt.Errorf("recorded development result required")
	}
	state, e := store.Inspect(ref.ID)
	if e != nil || state.Terminal == nil || state.Inputs == nil || state.State != "TESTED" || state.Start.Kind != "BASKET" {
		return nil, fmt.Errorf("development receipt unavailable")
	}
	developmentTerminal, _ := json.Marshal(state.Terminal)
	saved, e := store.Object(state.Terminal.ResultHash)
	var result backtest.BasketResult
	var p backtest.BasketParams
	if e != nil || researchstore.Hash(developmentTerminal) != ref.TerminalHash || json.Unmarshal(saved, &result) != nil || json.Unmarshal(profile.Parameters, &p) != nil {
		return nil, fmt.Errorf("development receipt or parameters changed")
	}
	result.Attempt = ref
	measured := measureGridWindow(plan.Train, p, &result)
	mraw, _ := json.Marshal(measured)
	want, _ := json.Marshal(best.Development)
	if measured.Error != "" || string(mraw) != string(want) || best.PnL != measured.Metrics.EquityPnL || best.N != measured.Metrics.Trades || best.FinalEq != measured.Metrics.Capital || best.MaxDD != measured.Metrics.Drawdown*measured.Metrics.Initial || best.PFState != measured.Metrics.ProfitFactorState || best.PF != ratioGridPF(measured.Metrics.ProfitFactor, measured.Metrics.ProfitFactorState) {
		return nil, fmt.Errorf("choice differs from recorded development measurement")
	}
	declaration, e := store.Object(state.Inputs.Objects["declaration"])
	if e != nil {
		return nil, fmt.Errorf("development declaration unavailable")
	}
	raw, e := json.Marshal(best)
	if e != nil {
		return nil, e
	}
	planRaw, e := json.Marshal(plan)
	if e != nil {
		return nil, e
	}
	attempt, e := store.Begin("GRID_SELECTION")
	if e != nil {
		return nil, e
	}
	if e = attempt.Capture(map[string][]byte{"plan": planRaw, "development_choice": raw}); e != nil {
		_, _ = attempt.Finish("FAILED", nil, "selection capture failed")
		return nil, e
	}
	inputHash, e := gridPlanInputHash(plan)
	if e != nil {
		_, _ = attempt.Finish("FAILED", nil, "selection inputs unavailable")
		return nil, e
	}
	frozen := &gridFrozenChoice{Plan: planRaw, Candidate: raw, CandidateHash: researchstore.Hash(raw), Parameters: profile.Parameters, Declaration: declaration, InputHash: inputHash}
	output, e := json.Marshal(frozen)
	if e != nil {
		return nil, e
	}
	terminal, e := attempt.Finish("TESTED", output, "")
	if e != nil {
		return nil, e
	}
	frozen.Attempt = &backtest.BasketAttempt{ID: attempt.ID(), CodeID: store.CodeID(), State: "TESTED", TerminalHash: terminal, Recorded: true}
	return frozen, nil
}
func validateGridChoice(store *researchstore.Store, plan *gridResearchPlan, frozen *gridFrozenChoice, run optBasketRunner) *gridWindowResult {
	reject := func(s string) *gridWindowResult {
		return &gridWindowResult{Scope: "separate_frozen_choice_validation_not_untouched_final_test", Error: s}
	}
	if store == nil || plan == nil || frozen == nil || frozen.Attempt == nil || run == nil {
		return reject("recorded frozen choice required")
	}
	ref := frozen.Attempt
	state, e := store.Inspect(ref.ID)
	if e != nil || state.State != "TESTED" || state.Start.Kind != "GRID_SELECTION" || state.Terminal == nil || ref.CodeID != store.CodeID() || !ref.Recorded || ref.State != "TESTED" {
		return reject("frozen choice evidence unavailable")
	}
	terminal, _ := json.Marshal(state.Terminal)
	if researchstore.Hash(terminal) != ref.TerminalHash {
		return reject("frozen choice receipt changed")
	}
	saved, e := store.Object(state.Terminal.ResultHash)
	if e != nil {
		return reject("frozen choice result unavailable")
	}
	copyChoice := *frozen
	copyChoice.Attempt = nil
	raw, _ := json.Marshal(copyChoice)
	planRaw, _ := json.Marshal(plan)
	if string(saved) != string(raw) || string(planRaw) != string(frozen.Plan) || researchstore.Hash(frozen.Candidate) != frozen.CandidateHash {
		return reject("frozen plan or candidate changed")
	}
	inputHash, e := gridPlanInputHash(plan)
	if e != nil || inputHash != frozen.InputHash {
		return reject("frozen development or validation inputs changed")
	}
	var best gridComboRes
	if json.Unmarshal(frozen.Candidate, &best) != nil || !gridCandidateUsable(&best) {
		return reject("frozen candidate invalid")
	}
	stocks, e := optWindowSlice(plan.full, plan.Window.ValStart, plan.Window.ValEnd, plan.ValidationWarmup)
	if e != nil {
		return reject(e.Error())
	}
	var p backtest.BasketParams
	if json.Unmarshal(frozen.Parameters, &p) != nil {
		return reject("frozen parameters invalid")
	}
	ind := strategy.NewSet(strategy.SetConfig{})
	p.Signals = precomputeDeclaredBasketSignals(store, frozen.Declaration, ind, stocks, p)
	result := run(ind, stocks, p)
	measured := measureGridWindow(stocks, p, result)
	measured.Scope = "separate_frozen_choice_validation_not_untouched_final_test"
	return measured
}

func gridCandidateUsable(r *gridComboRes) bool {
	if r == nil || r.Error != "" || r.N <= 0 || !finiteGridNumber(r.PnL) || !finiteGridNumber(r.FinalEq) || !finiteGridNumber(r.MaxDD) || math.IsNaN(r.PF) || math.IsInf(r.PF, -1) || (math.IsInf(r.PF, 1) && r.PFState != "no_losses") {
		return false
	}
	if !basketResearchReportUsable(backtest.Report{Research: r.Research, ResearchArtifact: r.ResearchArtifact}) {
		return false
	}
	return r.Development == nil || r.Development.eligible()
}

func attachGridValidation(out *gridComboRes, frozen *gridFrozenChoice, result *gridWindowResult) {
	out.FrozenChoice = frozen
	out.Validation = result
	if result != nil && result.Metrics != nil {
		out.TestN = result.Metrics.Trades
		out.TestPnL = result.Metrics.EquityPnL
		out.TestPF = ratioGridPF(result.Metrics.ProfitFactor, result.Metrics.ProfitFactorState)
	}
}

// Undefined ratios and unmeasured validation cannot masquerade as known zero.
func (r gridComboRes) MarshalJSON() ([]byte, error) {
	type alias gridComboRes
	pf := func(v float64) *float64 {
		if !finiteGridNumber(v) {
			return nil
		}
		return &v
	}
	var testN *int
	var testPnL, testPF *float64
	if r.Validation != nil && r.Validation.Metrics != nil {
		testN = &r.TestN
		testPnL = &r.TestPnL
		testPF = pf(r.TestPF)
	}
	return json.Marshal(struct {
		*alias
		PF      *float64 `json:"pf"`
		TrainPF *float64 `json:"trainPf"`
		TestN   *int     `json:"testN"`
		TestPnL *float64 `json:"testPnl"`
		TestPF  *float64 `json:"testPf"`
	}{(*alias)(&r), pf(r.PF), pf(r.TrainPF), testN, testPnL, testPF})
}

func (r gridRes) MarshalJSON() ([]byte, error) {
	type alias gridRes
	var test *gridWin
	if r.Validation != nil && r.Validation.Metrics != nil {
		test = &r.Test
	}
	return json.Marshal(struct {
		*alias
		Train interface{} `json:"train"`
		Test  interface{} `json:"test"`
	}{(*alias)(&r), nullableGridWin(r.Train), func() interface{} {
		if test == nil {
			return nil
		}
		return nullableGridWin(*test)
	}()})
}
func nullableGridWin(w gridWin) interface{} {
	var pf *float64
	if finiteGridNumber(w.PF) {
		pf = &w.PF
	}
	return struct {
		N      int      `json:"n"`
		PnL    float64  `json:"pnl"`
		PF     *float64 `json:"pf"`
		WinPct float64  `json:"winPct"`
	}{w.N, w.PnL, pf, w.WinPct}
}

func attachCheckCfgMeasurement(report *checkCfgReport, r *gridWindowResult) {
	report.MeasurementScope = "historical_current_configuration_diagnostic_not_independent_validation"
	report.Measurement = r
	if r == nil || r.Metrics == nil {
		return
	}
	m := r.Metrics
	report.PnL = m.EquityPnL
	report.ClosedPnL = m.ClosedPnL
	report.OpenMarkedPnL = m.OpenMarkedPnL
	report.Trades = m.Trades
	report.PF = ratioGridPF(m.ProfitFactor, m.ProfitFactorState)
	report.PFState = m.ProfitFactorState
	if m.Trades > 0 {
		report.WinPct = 100 * float64(m.Wins) / float64(m.Trades)
		report.Expect = m.ClosedPnL / float64(m.Trades)
	}
	report.MaxDD = m.Drawdown * m.Initial
	report.DailyDays = r.DailyDays
	report.Daily = r.DailyClosedPnL
	for _, tr := range r.trades {
		if tr.AIStrat {
			report.AITrade++
		}
	}
}
func comparableGridDiagnostic(current *gridWindowResult, best *gridComboRes) bool {
	return current != nil && current.Metrics != nil && current.Research != nil && best != nil && best.Development != nil && best.Development.Metrics != nil && best.Research != nil && current.Research.DataID == best.Research.DataID && current.Metrics.Initial == best.Development.Metrics.Initial
}

// A descriptive price benchmark, not an executable strategy or return on the
// shared trading capital. Excludes causal warmup and does not claim costs.
func gridPriceBenchmark(stocks []backtest.BasketStock) (*float64, string) {
	const scope = "equal_weight_price_change_after_warmup_before_costs_not_portfolio_return"
	sum, n := 0., 0
	for _, s := range stocks {
		if s.WarmupBars < 0 || len(s.Candles) <= s.WarmupBars {
			return nil, scope
		}
		first, last := s.Candles[s.WarmupBars].Open, s.Candles[len(s.Candles)-1].Close
		if !finiteGridNumber(first) || !finiteGridNumber(last) || first <= 0 || last <= 0 {
			return nil, scope
		}
		sum += (last/first - 1) * 100
		n++
	}
	if n == 0 {
		return nil, scope
	}
	v := sum / float64(n)
	return &v, scope
}
func (r checkCfgReport) MarshalJSON() ([]byte, error) {
	type alias checkCfgReport
	var pf *float64
	if finiteGridNumber(r.PF) {
		pf = &r.PF
	}
	return json.Marshal(struct {
		*alias
		PF *float64 `json:"pf"`
	}{(*alias)(&r), pf})
}
