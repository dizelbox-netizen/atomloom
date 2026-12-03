package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

const stockPortfolioRuns = 9

type stockPortfolioBudget struct {
	MaxRuns  int
	Deadline time.Time
}
type stockPortfolioArm struct {
	Scenario, Arm string
	Policy        *backtest.BasketEntryPolicy `json:",omitempty"`
	Measurement   *gridWindowResult
}
type stockPortfolioReport struct {
	Scope, Error, Decision                  string
	SelectionID, DataID                     string
	From, Until                             time.Time
	Initial                                 float64
	Budget                                  stockPortfolioBudget
	Attempt, SelectionReceipt, CacheReceipt *backtest.BasketAttempt
	Runs                                    []stockPortfolioArm
	ValidatedOOS, LiveAuthorized            bool
}
type stockPortfolioRunner func(*researchstore.Store, []byte, interface{}, []backtest.BasketStock, backtest.BasketParams) *backtest.BasketResult

type stockPortfolioSource struct {
	parts     map[string][]byte
	selection *tune.StockResearchSelection
	plan      *stockResearchPlan
	stocks    []backtest.BasketStock
	params    backtest.BasketParams
	origin    backtest.BasketPolicyOrigin
}

func stockRecordedReceipt(store *researchstore.Store, ref *backtest.BasketAttempt, kind string) (researchstore.Inspection, error) {
	if store == nil || ref == nil || !ref.Recorded || ref.State != "TESTED" || ref.CodeID != store.CodeID() {
		return researchstore.Inspection{}, fmt.Errorf("recorded same-code %s receipt required", kind)
	}
	state, e := store.Inspect(ref.ID)
	if e != nil || state.State != "TESTED" || state.Start.Kind != kind || state.Terminal == nil || state.Inputs == nil {
		return state, fmt.Errorf("%s evidence unavailable", kind)
	}
	raw, _ := json.Marshal(state.Terminal)
	if researchstore.Hash(raw) != ref.TerminalHash {
		return state, fmt.Errorf("%s terminal receipt changed", kind)
	}
	return state, nil
}

func loadStockPortfolioSource(store *researchstore.Store, ref *backtest.BasketAttempt) (*stockPortfolioSource, error) {
	state, e := stockRecordedReceipt(store, ref, "STOCK_SELECTION")
	if e != nil {
		return nil, e
	}
	parts := map[string][]byte{}
	for name, h := range state.Inputs.Objects {
		raw, e := store.Object(h)
		if e != nil {
			return nil, e
		}
		parts[name] = raw
	}
	saved, e := store.Object(state.Terminal.ResultHash)
	if e != nil || !bytes.Equal(saved, parts["selection"]) {
		return nil, fmt.Errorf("selection result differs from captured choice")
	}
	var selected tune.StockResearchSelection
	if json.Unmarshal(saved, &selected) != nil {
		return nil, fmt.Errorf("selection snapshot invalid")
	}
	if _, e := tune.AssessStockHypotheses(&selected, nil, 1); e != nil {
		return nil, e
	} // seal only, no outcome access
	var declaredPlan stockResearchPlan
	if json.Unmarshal(parts["plan"], &declaredPlan) != nil {
		return nil, fmt.Errorf("selection plan unavailable")
	}
	request := map[string][]byte{"observations": parts["observations"], "parameters": parts["parameters"], "signals": []byte("null")}
	stocks, p, e := frozenBasketAttempt(request)
	if e != nil {
		return nil, e
	}
	if p.EntryPolicy != nil {
		return nil, fmt.Errorf("selection baseline already contains an entry policy")
	}
	plan, e := newStockResearchPlan(parts["declaration"], stocks, declaredPlan.Settings)
	if e != nil {
		return nil, e
	}
	planRaw, _ := json.Marshal(plan)
	w, pw := selected.Windows, plan.Windows
	if !bytes.Equal(planRaw, parts["plan"]) || !w.Start.Equal(pw.Start) || !w.DevelopmentEnd.Equal(pw.DevelopmentEnd) || !w.ValidationMid.Equal(pw.ValidationMid) || !w.End.Equal(pw.End) || selected.Base != (tune.StockResearchBase{MinScore: p.MinScore, RVOL: p.RVOLMin, CompositeGate: p.CompositeGate}) {
		return nil, fmt.Errorf("selection data/windows/base differ from captured inputs")
	}
	var dev backtest.DiagReport
	if json.Unmarshal(parts["development_diagnostic"], &dev) != nil {
		return nil, fmt.Errorf("development provenance unavailable")
	}
	devState, e := stockRecordedReceipt(store, dev.Attempt, "BASKET_DIAGNOSTIC")
	if e != nil {
		return nil, e
	}
	definition, e := store.Object(devState.Inputs.Objects["definition"])
	if e != nil {
		return nil, e
	}
	parts["definition"] = definition
	from := selected.Windows.DevelopmentEnd.In(optMSK).Format("2006-01-02")
	until := selected.Windows.End.AddDate(0, 0, -1).In(optMSK).Format("2006-01-02")
	forward, e := optWindowSlice(plan.grid.full, from, until, plan.grid.ValidationWarmup)
	if e != nil {
		return nil, e
	}
	return &stockPortfolioSource{parts: parts, selection: &selected, plan: plan, stocks: forward, params: p, origin: backtest.BasketPolicyOrigin{SelectionID: selected.ID, AttemptID: ref.ID, CodeID: ref.CodeID, TerminalHash: ref.TerminalHash, SelectedThrough: selected.Windows.DevelopmentEnd}}, nil
}

func stockPortfolioRules(selection *tune.StockResearchSelection) []backtest.BasketEntryRule {
	var out []backtest.BasketEntryRule
	round := func(v float64) float64 { return math.Round(v*100) / 100 }
	for _, h := range selection.Candidates {
		r := h.Rule
		out = append(out, backtest.BasketEntryRule{Ticker: r.Ticker, Forbid: r.Forbid, MinScoreAdd: round(float64(r.MinScoreSteps) * tune.StepMinScore), RVOLAdd: round(float64(r.RVOLSteps) * tune.StepRVOL), CompositeGateSub: round(float64(r.CompGateSteps) * tune.StepMinScore)})
	}
	return out
}

func stockPortfolioResultRecorded(store *researchstore.Store, r *backtest.BasketResult) bool {
	if r == nil {
		return false
	}
	state, e := stockRecordedReceipt(store, r.Attempt, "BASKET")
	if e != nil {
		return false
	}
	saved, e := store.Object(state.Terminal.ResultHash)
	if e != nil {
		return false
	}
	copy := *r
	copy.Attempt = nil
	raw, e := json.Marshal(&copy)
	return e == nil && bytes.Equal(raw, saved)
}

func stockPortfolioForwardDays(m *gridWindowResult, from, until time.Time) {
	if m == nil || m.Error != "" {
		return
	}
	var days []string
	var pnl []float64
	for i, day := range m.DailyDays {
		at, e := time.ParseInLocation("2006-01-02", day, optMSK)
		if e != nil || i >= len(m.DailyClosedPnL) {
			m.Error = "portfolio outcome dates unavailable"
			m.Metrics = nil
			return
		}
		if at.Before(from) || !at.Before(until) {
			if m.DailyClosedPnL[i] != 0 {
				m.Error = "closed outcome outside frozen forward window"
				m.Metrics = nil
				return
			}
			continue // zero warmup rows are not evaluation sessions
		}
		days = append(days, day)
		pnl = append(pnl, m.DailyClosedPnL[i])
	}
	m.DailyDays, m.DailyClosedPnL = days, pnl
	m.DailyScope = "closed_lifecycle_outcome_day_forward_only_not_daily_equity"
}

func runStockPortfolioReplay(store *researchstore.Store, ref *backtest.BasketAttempt, budget stockPortfolioBudget, newSet func() *strategy.Set, run stockPortfolioRunner) (report *stockPortfolioReport) {
	if ref != nil {
		copy := *ref
		ref = &copy
	}
	report = &stockPortfolioReport{Scope: "frozen_policy_continuous_forward_portfolio_after_costs_before_tax_not_final_oos", Budget: budget, SelectionReceipt: ref}
	if store == nil || newSet == nil || run == nil {
		report.Error = "isolated recorded portfolio replay required"
		return report
	}
	attempt, e := store.Begin("STOCK_POLICY_REPLAY")
	if e != nil {
		report.Error = "portfolio STARTED persistence failed"
		return report
	}
	finish := func(status, reason string) *stockPortfolioReport {
		report.Error = reason
		raw, e := json.Marshal(report)
		if e != nil {
			raw = nil
			status = "FAILED"
			reason = "portfolio result serialization failed"
			report.Error = reason
		}
		h, e := attempt.Finish(status, raw, reason)
		report.Attempt = &backtest.BasketAttempt{ID: attempt.ID(), CodeID: store.CodeID(), State: status, TerminalHash: h, Recorded: e == nil}
		if e != nil {
			report.Error = "portfolio terminal persistence failed"
			report.Attempt.State = "INCOMPLETE"
		}
		return report
	}
	defer func() {
		if recover() != nil {
			report = finish("FAILED", "portfolio replay exception; no result admitted")
		}
	}()
	source, e := loadStockPortfolioSource(store, ref)
	if e != nil {
		return finish("REJECTED", e.Error())
	}
	parts := map[string][]byte{}
	for name, raw := range source.parts {
		parts[name] = raw
	}
	parts["replay_budget"], _ = json.Marshal(budget)
	parts["selection_receipt"], _ = json.Marshal(ref)
	parts["scenario_plan"] = []byte(`[{"name":"base","costMultiplier":1,"extraDelayBars":0},{"name":"double_cost","costMultiplier":2,"extraDelayBars":0},{"name":"delay_1_bar","costMultiplier":1,"extraDelayBars":1}]`)
	if e = attempt.Capture(parts); e != nil {
		return finish("FAILED", "portfolio inputs persistence failed")
	}
	if budget.MaxRuns < stockPortfolioRuns || budget.Deadline.IsZero() || !time.Now().Before(budget.Deadline) {
		return finish("REJECTED", "complete declared portfolio replay budget required")
	}
	makeSet := func() (*strategy.Set, error) {
		ind := newSet()
		if ind == nil {
			return nil, fmt.Errorf("portfolio strategy unavailable")
		}
		definition, e := ind.ResearchDefinition()
		if e != nil || !bytes.Equal(definition, source.parts["definition"]) {
			return nil, fmt.Errorf("portfolio strategy differs from frozen development definition")
		}
		return ind, nil
	}
	ind, e := makeSet()
	if e != nil {
		return finish("REJECTED", e.Error())
	}
	stocks, p, e := prepareBasketExperiment(source.parts["declaration"], ind, source.stocks, source.params)
	if e != nil {
		return finish("REJECTED", e.Error())
	}
	p.ResearchProfile = nil
	p.RequireResearchProfile = false
	report.SelectionID = source.selection.ID
	report.From = source.selection.Windows.DevelopmentEnd
	report.Until = source.selection.Windows.End
	report.Initial = p.Initial
	cache := precomputeDeclaredBasketSignals(store, source.parts["declaration"], ind, stocks, p)
	if cache == nil || cache.InputError != "" {
		return finish("REJECTED", "recorded common portfolio signal cache required")
	}
	report.CacheReceipt = cache.Attempt
	report.DataID = cache.Binding.DataID
	p.Signals = cache
	failed := false
	for _, scenario := range []string{"base", "double_cost", "delay_1_bar"} {
		declaration := source.parts["declaration"]
		if scenario == "delay_1_bar" {
			d, e := parseBasketResearchDeclaration(declaration)
			if e != nil {
				return finish("REJECTED", e.Error())
			}
			liquidity := *d.Liquidity
			liquidity.ExtraSignalDelayBars++
			d.Liquidity = &liquidity
			declaration, e = json.Marshal(d)
			if e != nil {
				return finish("REJECTED", e.Error())
			}
		}
		for _, arm := range []string{"baseline", "candidate", "cash"} {
			if !time.Now().Before(budget.Deadline) {
				return finish("REJECTED", "portfolio admission deadline exhausted; unrun arms are not zero results")
			}
			params := p
			liquidity := *p.Liquidity
			params.Liquidity = &liquidity
			params.Risk.Blackouts = append(params.Risk.Blackouts[:0:0], p.Risk.Blackouts...)
			if scenario == "double_cost" {
				params.Cost.CommissionPct *= 2
				params.Cost.SpreadPct *= 2
				params.Cost.SlippagePct *= 2
			}
			if scenario == "delay_1_bar" {
				params.Liquidity.ExtraSignalDelayBars++
			}
			var policy *backtest.BasketEntryPolicy
			if arm != "baseline" {
				rules := stockPortfolioRules(source.selection)
				if arm == "cash" {
					rules = nil
				}
				policy, e = backtest.RegisterBasketEntryPolicy(stocks, params, source.origin, report.From, report.Until, arm == "cash", rules)
				if e != nil {
					return finish("REJECTED", e.Error())
				}
				params.EntryPolicy = policy
			}
			ind, e := makeSet()
			if e != nil {
				return finish("REJECTED", e.Error())
			}
			_, expected, e := prepareBasketExperiment(declaration, ind, stocks, params)
			if e != nil {
				return finish("REJECTED", e.Error())
			}
			result := run(store, declaration, ind, stocks, params)
			measured := measureGridWindow(stocks, params, result)
			stockPortfolioForwardDays(measured, report.From, report.Until)
			if !stockPortfolioResultRecorded(store, result) || result.Full.Research == nil || result.Full.Research.ID != expected.ResearchProfile.Info().ID {
				measured.Error = "portfolio output differs from frozen arm or recorded result"
				measured.Metrics = nil
			}
			if measured.Error != "" {
				failed = true
			}
			report.Runs = append(report.Runs, stockPortfolioArm{Scenario: scenario, Arm: arm, Policy: policy, Measurement: measured})
		}
	}
	if failed {
		return finish("REJECTED", "one or more declared portfolio arms rejected; all measured attempts retained")
	}
	report.Decision = "TESTED_COMPARISON_REQUIRES_INDEPENDENT_EVALUATION"
	for _, r := range report.Runs {
		if r.Arm == "candidate" {
			m := r.Measurement
			if len(m.Positions) > 0 || len(m.Pending) > 0 {
				report.Decision = "INCOMPLETE_CANDIDATE_LIFECYCLE"
				break
			}
			if m.Metrics.Trades == 0 {
				report.Decision = "NO_TRADE_OR_NO_COMPLETED_CANDIDATE_TRADES_NOT_PROFIT_EVIDENCE"
			}
		}
	}
	return finish("TESTED", "")
}
