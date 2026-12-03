package main

import (
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

type stockResearchSettings struct {
	Top, Horizon, MaxTrials, MaxMinutes int
	PortfolioReplay                     bool `json:",omitempty"`
}
type stockResearchPlan struct {
	Windows  tune.StockResearchWindows
	Universe []string
	Excluded map[string]string
	Settings stockResearchSettings
	grid     *gridResearchPlan
}
type stockResearchReport struct {
	Portfolio                 *stockPortfolioReport `json:",omitempty"`
	Scope                     string
	Error                     string `json:",omitempty"`
	Attempt, SelectionReceipt *backtest.BasketAttempt
	Plan                      *stockResearchPlan
	Selection                 *tune.StockResearchSelection
	Profiles                  map[string]tune.StockProfile
	Development               *backtest.DiagReport
	Validation                []*backtest.DiagReport
	Diagnostics               map[string]tune.StockRuleDiagnostic
	Rules                     []tune.StockRule
	InputHash                 string
}
type stockDiagnosticRunner func(*researchstore.Store, []byte, interface{}, []backtest.BasketStock, backtest.BasketParams, int) (*backtest.DiagReport, []backtest.DiagPoint)

func stockRuleDiagnosticText(r tune.StockRule) string {
	if r.Diagnostic == nil {
		return "forward labels: проверяемая диагностика отсутствует"
	}
	label := func(v *float64) string {
		if v == nil {
			return "—"
		}
		return fmt.Sprintf("%+.4f%%", *v)
	}
	text := r.Diagnostic.Status
	for i, w := range r.Diagnostic.Windows {
		text += fmt.Sprintf("; окно%d: %s → %s, n=%d/%d", i+1, label(w.Baseline.Mean), label(w.Selected.Mean), w.Baseline.N, w.Selected.N)
	}
	return text + "; не доходность портфеля"
}

func runStockDiagnostic(store *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams, horizon int) (*backtest.DiagReport, []backtest.DiagPoint) {
	return diagnoseDeclaredBasketResearch(store, raw, ind, stocks, p, horizon)
}

// Resolve source units only from declared metadata covering development bars.
// Future lot changes are checked by the later diagnostic; they cannot re-rank
// the development universe. Variable source lots remain explicitly unsupported.
func stockResearchUnits(raw []byte, stocks []backtest.BasketStock, end time.Time) ([]backtest.BasketStock, map[string]string, error) {
	d, e := parseBasketResearchDeclaration(raw)
	if e != nil {
		return nil, nil, e
	}
	var out []backtest.BasketStock
	excluded := map[string]string{}
	seen := map[string]bool{}
	for _, s := range stocks {
		if seen[s.Ticker] {
			return nil, nil, fmt.Errorf("duplicate stock research ticker")
		}
		seen[s.Ticker] = true
		prepared, e := prepareBasketSources(d, []backtest.BasketStock{s})
		if e != nil {
			excluded[s.Ticker] = e.Error()
			continue
		}
		st := prepared[0]
		lot, covered := 0, 0
		failure := ""
		if st.IntervalMinutes <= 0 || st.IntervalMinutes > 1440 {
			failure = "unknown source candle interval"
		}
		for _, c := range st.Candles {
			if !c.Begin.Before(end) {
				continue
			}
			matches, barLot := 0, 0
			for _, m := range st.Metadata {
				info, reason := m.Coverage(st.Ticker, c.Begin, c.Begin.Add(time.Duration(st.IntervalMinutes)*time.Minute))
				if reason == "" {
					matches++
					barLot = info.Lot
				}
			}
			if matches != 1 || barLot <= 0 {
				failure = "development source units unavailable or ambiguous"
				break
			}
			if (lot > 0 && barLot != lot) || (st.Lot > 0 && barLot != st.Lot) || st.Lot < 0 {
				failure = "conflicting or variable development source lot"
				break
			}
			lot = barLot
			covered++
		}
		if failure == "" && covered == 0 {
			failure = "no development source history"
		}
		if failure != "" {
			excluded[s.Ticker] = failure
			continue
		}
		st.Lot = lot
		out = append(out, st)
	}
	return out, excluded, nil
}

func newStockResearchPlan(raw []byte, stocks []backtest.BasketStock, settings stockResearchSettings) (*stockResearchPlan, error) {
	if settings.Top < 0 || settings.Horizon <= 0 || settings.MaxTrials <= 0 || settings.MaxMinutes <= 0 {
		return nil, fmt.Errorf("valid explicit stock research settings required")
	}
	days, _ := optTimeline(stocks)
	w, e := tune.StockWindowsFromDays(days)
	if e != nil {
		return nil, e
	}
	units, excluded, e := stockResearchUnits(raw, stocks, w.DevelopmentEnd)
	if e != nil {
		return nil, e
	}
	cut := len(days) * 7 / 10
	g, e := newGridResearchPlan(units, len(days)-cut, settings.Top)
	if e != nil {
		return nil, e
	}
	if g.Window.OptStart != w.Start.In(optMSK).Format("2006-01-02") || g.Window.ValStart != w.DevelopmentEnd.In(optMSK).Format("2006-01-02") || g.Window.ValEnd != w.End.AddDate(0, 0, -1).In(optMSK).Format("2006-01-02") {
		return nil, fmt.Errorf("stock universe coverage would change declared research windows")
	}
	for tk, reason := range excluded {
		g.Excluded[tk] = reason
	}
	available := settings.MaxTrials
	if settings.PortfolioReplay {
		available -= stockPortfolioRuns
	}
	if available <= 0 || len(g.Universe) > available/tune.StockTrialsPerTicker {
		return nil, fmt.Errorf("declared stock search exceeds trial budget before diagnostics")
	}
	return &stockResearchPlan{Windows: w, Universe: g.Universe, Excluded: g.Excluded, Settings: settings, grid: g}, nil
}

func stockResearchPoints(points []backtest.DiagPoint) map[string][]tune.StockPoint {
	out := map[string][]tune.StockPoint{}
	for _, p := range points {
		out[p.Ticker] = append(out[p.Ticker], tune.StockPoint{Day: p.SignalAt.In(optMSK).Format("2006-01-02"), SignalAt: p.SignalAt, LabelAt: p.LabelAt, Score: p.EntryScore, Composite: p.Score, RVOL: p.RVOL, Fwd: p.Fwd})
	}
	return out
}

func stockDiagnosticRecorded(store *researchstore.Store, r *backtest.DiagReport, points []backtest.DiagPoint, definitionHash string) bool {
	if r == nil || r.InputError != "" || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" || r.Attempt.CodeID != store.CodeID() {
		return false
	}
	st, e := store.Inspect(r.Attempt.ID)
	if e != nil || st.State != "TESTED" || st.Start.Kind != "BASKET_DIAGNOSTIC" || st.Terminal == nil || st.Inputs == nil || st.Inputs.Objects["definition"] != definitionHash {
		return false
	}
	raw, _ := json.Marshal(st.Terminal)
	if researchstore.Hash(raw) != r.Attempt.TerminalHash {
		return false
	}
	saved, e := store.Object(st.Terminal.ResultHash)
	if e != nil {
		return false
	}
	copy := *r
	copy.Attempt = nil
	measured, e := json.Marshal(struct {
		Report *backtest.DiagReport
		Points []backtest.DiagPoint
	}{&copy, points})
	return e == nil && string(saved) == string(measured)
}

func runStockResearch(store *researchstore.Store, raw []byte, stocks []backtest.BasketStock, p backtest.BasketParams, settings stockResearchSettings, newSet func() *strategy.Set, run stockDiagnosticRunner) (report *stockResearchReport) {
	started := time.Now()
	report = &stockResearchReport{Scope: "stock_forward_label_research_not_portfolio_oos"}
	if store == nil || run == nil || newSet == nil {
		report.Error = "recorded isolated stock research session required"
		return report
	}
	attempt, e := store.Begin("STOCK_RESEARCH")
	if e != nil {
		report.Error = "stock research STARTED persistence failed"
		return report
	}
	finish := func(status, reason string) *stockResearchReport {
		report.Error = reason
		encoded, e := json.Marshal(report)
		if e != nil {
			status = "FAILED"
			reason = "stock research serialization failed"
			encoded = nil
			report.Error = reason
		}
		h, e := attempt.Finish(status, encoded, reason)
		report.Attempt = &backtest.BasketAttempt{ID: attempt.ID(), CodeID: store.CodeID(), State: status, TerminalHash: h, Recorded: e == nil}
		if e != nil {
			report.Error = "stock research terminal persistence failed"
			report.Attempt.State = "INCOMPLETE"
		}
		return report
	}
	defer func() {
		if recover() != nil {
			report = finish("FAILED", "stock research exception; no rule admitted")
		}
	}()
	parts, e := basketAttemptParts(raw, newSet(), stocks, p)
	if e != nil {
		return finish("FAILED", e.Error())
	}
	parts["stock_settings"], e = json.Marshal(settings)
	if e != nil {
		return finish("FAILED", e.Error())
	}
	if e = attempt.Capture(parts); e != nil {
		return finish("FAILED", "stock research input persistence failed")
	}
	report.InputHash = researchstore.Hash(parts["observations"])
	frozen, p, e := frozenBasketAttempt(parts)
	if e != nil {
		return finish("REJECTED", e.Error())
	}
	plan, e := newStockResearchPlan(parts["declaration"], frozen, settings)
	if e != nil {
		return finish("REJECTED", e.Error())
	}
	report.Plan = plan
	inTime := func() bool { return time.Since(started) < time.Duration(settings.MaxMinutes)*time.Minute }
	if !inTime() {
		return finish("REJECTED", "stock research admission deadline exhausted")
	}
	dev, points := run(store, parts["declaration"], newSet(), plan.grid.Train, p, settings.Horizon)
	report.Development = dev
	if !stockDiagnosticRecorded(store, dev, points, researchstore.Hash(parts["definition"])) {
		return finish("REJECTED", "recorded development diagnostic required")
	}
	byTicker := stockResearchPoints(points)
	for _, tk := range plan.Universe {
		if _, ok := byTicker[tk]; !ok {
			byTicker[tk] = nil
		}
	}
	selected, e := tune.SelectStockHypotheses(byTicker, plan.Windows, tune.StockResearchBase{MinScore: p.MinScore, RVOL: p.RVOLMin, CompositeGate: p.CompositeGate}, tune.StockSearchBudget{MaxTrials: settings.MaxTrials})
	if e != nil {
		return finish("REJECTED", e.Error())
	}
	report.Selection = selected
	report.Profiles = map[string]tune.StockProfile{}
	for _, s := range plan.grid.Train {
		report.Profiles[s.Ticker] = tune.ProfileOf(s.Ticker, s.Candles[s.WarmupBars:])
	}
	selection, e := store.Begin("STOCK_SELECTION")
	if e != nil {
		return finish("FAILED", "stock selection STARTED persistence failed")
	}
	selectedRaw, _ := json.Marshal(selected)
	planRaw, _ := json.Marshal(plan)
	profilesRaw, _ := json.Marshal(report.Profiles)
	devRaw, _ := json.Marshal(dev)
	selectionParts := map[string][]byte{"selection": selectedRaw, "plan": planRaw, "profiles": profilesRaw, "development_diagnostic": devRaw, "observations": parts["observations"], "parameters": parts["parameters"], "declaration": parts["declaration"]}
	if e = selection.Capture(selectionParts); e != nil {
		_, _ = selection.Finish("FAILED", nil, "selection capture failed")
		return finish("FAILED", "stock selection capture failed")
	}
	terminal, e := selection.Finish("TESTED", selectedRaw, "")
	if e != nil {
		return finish("FAILED", "stock selection terminal persistence failed")
	}
	report.SelectionReceipt = &backtest.BasketAttempt{ID: selection.ID(), CodeID: store.CodeID(), State: "TESTED", TerminalHash: terminal, Recorded: true}
	// The persisted selection, not the mutable in-memory candidate, feeds the
	// subsequent diagnostic. No outcome-dependent re-ranking is performed.
	state, e := store.Inspect(selection.ID())
	if e != nil || state.Terminal == nil {
		return finish("FAILED", "stock selection receipt unavailable")
	}
	saved, e := store.Object(state.Terminal.ResultHash)
	if e != nil || researchstore.Hash(saved) != researchstore.Hash(selectedRaw) {
		return finish("FAILED", "stock selection receipt changed")
	}
	var sealed tune.StockResearchSelection
	if json.Unmarshal(saved, &sealed) != nil {
		return finish("FAILED", "stock selection snapshot invalid")
	}
	forward := map[string][]tune.StockPoint{}
	bounds := []time.Time{plan.Windows.DevelopmentEnd, plan.Windows.ValidationMid, plan.Windows.End}
	for window := 0; window < 2; window++ {
		if !inTime() {
			return finish("REJECTED", "stock research admission deadline exhausted before forward diagnostic")
		}
		from := bounds[window].In(optMSK).Format("2006-01-02")
		through := bounds[window+1].AddDate(0, 0, -1).In(optMSK).Format("2006-01-02")
		segment, e := optWindowSlice(plan.grid.full, from, through, plan.grid.ValidationWarmup)
		if e != nil {
			return finish("REJECTED", e.Error())
		}
		r, pts := run(store, parts["declaration"], newSet(), segment, p, settings.Horizon)
		report.Validation = append(report.Validation, r)
		if !stockDiagnosticRecorded(store, r, pts, researchstore.Hash(parts["definition"])) {
			return finish("REJECTED", "recorded forward diagnostic required")
		}
		for tk, pts := range stockResearchPoints(pts) {
			forward[tk] = append(forward[tk], pts...)
		}
	}
	diagnostics, e := tune.AssessStockHypotheses(&sealed, forward, 60)
	if e != nil {
		return finish("REJECTED", e.Error())
	}
	report.Diagnostics = diagnostics
	report.Rules = tune.StockHypothesisRules(&sealed, diagnostics)
	if settings.PortfolioReplay {
		report.Portfolio = runStockPortfolioReplay(store, report.SelectionReceipt, stockPortfolioBudget{MaxRuns: stockPortfolioRuns, Deadline: started.Add(time.Duration(settings.MaxMinutes) * time.Minute)}, newSet, runBasketRecordedExperiment)
		if report.Portfolio.Error != "" {
			return finish("REJECTED", report.Portfolio.Error)
		}
	}
	for i := range report.Rules {
		report.Rules[i].ResearchAttempt = attempt.ID()
		report.Rules[i].Character = report.Profiles[report.Rules[i].Ticker].Character()
		if report.Portfolio != nil {
			report.Rules[i].PortfolioAttempt = report.Portfolio.Attempt.ID
		}
	}
	return finish("TESTED", "")
}
