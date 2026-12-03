package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
)

func gridIsolationFixture(t *testing.T) (*researchstore.Store, []byte, []backtest.BasketStock, gridCombo, *gridResearchPlan, optBasketRunner) {
	t.Helper()
	raw, stocks, c, _, _ := optIsolationFixture(t)
	store := basketResearchSession.Snapshot()
	plan, e := newGridResearchPlan(stocks, 1, 1)
	if e != nil {
		t.Fatal(e)
	}
	run := func(_ interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		p.Signals = nil
		return runBasketRecordedExperiment(store, raw, optIsolationControl{}, s, p)
	}
	return store, raw, stocks, c, plan, run
}
func TestGridIsolationTrainingAndUniverseIgnoreValidationPrices(t *testing.T) {
	_, _, stocks, c, plan, run := gridIsolationFixture(t)
	a := evaluateGridDevelopment(plan, c, nil, run)
	small := c
	small.PerTradeRisk = .00002
	b := evaluateGridDevelopment(plan, small, nil, run)
	if !gridCandidateUsable(&a) || !gridCandidateUsable(&b) || a.N != 2 || a.PnL <= 0 {
		t.Fatalf("nontrivial development control failed: %+v", a.Development)
	}
	for i := 72; i < len(stocks[0].Candles); i++ {
		bar := &stocks[0].Candles[i]
		v := float64(1000 + i)
		bar.Open = v
		bar.High = v
		bar.Low = v
		bar.Close = v
		bar.Volume = 17
	}
	changed, e := newGridResearchPlan(stocks, 1, 1)
	if e != nil {
		t.Fatal(e)
	}
	aa := evaluateGridDevelopment(changed, c, nil, run)
	bb := evaluateGridDevelopment(changed, small, nil, run)
	if !reflect.DeepEqual(plan.Universe, changed.Universe) || a.PnL != aa.PnL || b.PnL != bb.PnL || a.MaxDD != aa.MaxDD || a.Research.DataID != aa.Research.DataID || better(&a, &b) != better(&aa, &bb) {
		t.Fatal("future changed development measurement/ranking")
	}
	if a.Validation != nil || a.TestN != 0 {
		t.Fatal("future evaluated before selection")
	}
}
func TestGridIsolationChoiceFrozenBeforeForwardAndCapitalReset(t *testing.T) {
	store, _, _, c, plan, run := gridIsolationFixture(t)
	dev := evaluateGridDevelopment(plan, c, nil, run)
	frozen, e := freezeGridChoice(store, plan, &dev)
	if e != nil {
		t.Fatal(e)
	}
	immutable := append([]byte(nil), frozen.Candidate...)
	calls := 0
	checked := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		state, e := store.Inspect(frozen.Attempt.ID)
		if e != nil || state.State != "TESTED" || state.Start.Kind != "GRID_SELECTION" {
			t.Fatal("forward preceded durable freeze")
		}
		if p.Initial != dev.Development.Metrics.Initial {
			t.Fatal("training proceeds changed validation initial capital")
		}
		if s[0].WarmupBars != 72 {
			t.Fatalf("causal warmup=%d", s[0].WarmupBars)
		}
		calls++
		return run(ind, s, p)
	}
	val := validateGridChoice(store, plan, frozen, checked)
	if calls != 1 || val.Error != "" || val.Metrics == nil || val.Metrics.Trades != 1 || val.Metrics.Initial != 10000000 {
		t.Fatalf("forward failure: %+v", val)
	}
	if string(immutable) != string(frozen.Candidate) || dev.Validation != nil {
		t.Fatal("validation modified frozen development choice")
	}
}
func TestGridIsolationChangedChoiceAndIncompleteWindowFailClosed(t *testing.T) {
	store, _, _, c, plan, run := gridIsolationFixture(t)
	dev := evaluateGridDevelopment(plan, c, nil, run)
	frozen, e := freezeGridChoice(store, plan, &dev)
	if e != nil {
		t.Fatal(e)
	}
	changed := *frozen
	changed.Candidate = append([]byte(nil), frozen.Candidate...)
	changed.Candidate[0] = '['
	calls := 0
	blocked := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		return run(ind, s, p)
	}
	if val := validateGridChoice(store, plan, &changed, blocked); val.Error == "" || calls != 0 {
		t.Fatal("changed frozen candidate used")
	}
	plan.full[0].Candles = plan.full[0].Candles[:72]
	if val := validateGridChoice(store, plan, frozen, blocked); val.Error == "" || calls != 0 {
		t.Fatal("missing validation reported as zero")
	}
}
func TestGridIsolationIncompleteLifecyclePreservesMarkedLoss(t *testing.T) {
	_, _, _, c, plan, run := gridIsolationFixture(t)
	plan.Train[0].Candles = plan.Train[0].Candles[:31]
	r := evaluateGridDevelopment(plan, c, nil, run)
	if r.Error == "" || gridCandidateUsable(&r) || r.Development == nil || r.Development.Metrics == nil || len(r.Development.Positions) == 0 || r.Development.Metrics.EquityPnL == r.Development.Metrics.ClosedPnL {
		t.Fatal("unfinished marks discarded or selected")
	}
	report := checkCfgReport{}
	attachCheckCfgMeasurement(&report, r.Development)
	if report.PnL != r.Development.Metrics.EquityPnL || report.ClosedPnL != 0 || report.OpenMarkedPnL == 0 || !strings.Contains(report.MeasurementScope, "diagnostic") {
		t.Fatal("current-config report replaced total P/L with closed outcomes")
	}
}
func TestGridIsolationMeasurementUsesOutcomeDayAndBreakeven(t *testing.T) {
	_, _, _, c, plan, run := gridIsolationFixture(t)
	p := gridParamsOf(c)
	r := run(nil, plan.Train, p)
	if len(r.Trades) != 2 {
		t.Fatal("unexpected fixture")
	}
	// Attribute the same fully recorded lifecycle to the later observed outcome.
	r.Trades[0].ExitTime = r.Trades[1].ExitTime
	m := measureGridWindow(plan.Train, p, r)
	if m.Error != "" || len(m.DailyClosedPnL) != 2 || m.DailyClosedPnL[0] != 0 || m.DailyClosedPnL[1] != m.Metrics.ClosedPnL {
		t.Fatal("closed outcome attributed by entry day")
	}
	// Change the synthetic accounting scenario consistently, not just a single
	// label: removing this outcome must also remove it from cash and equity.
	removed := r.Trades[0].Financials.NetPnL
	r.Trades[0].Financials.NetPnL = 0
	r.Accounting.ClosedNetPnL -= removed
	r.Accounting.EquityChange -= removed
	r.Accounting.Wins--
	r.Accounting.Breakeven++
	r.Full.Capital -= removed
	r.Cash -= removed
	m = measureGridWindow(plan.Train, p, r)
	if m.Error != "" || m.Metrics.Wins != 1 || m.Metrics.Breakeven != 1 {
		t.Fatal("zero outcome counted as a win")
	}
	r.Trades[0].ExitTime = 9999
	if bad := measureGridWindow(plan.Train, p, r); bad.Error == "" || bad.Metrics != nil {
		t.Fatal("unknown date became a measured zero")
	}
}

func TestGridIsolationBudgetReservesOneValidationUnderConcurrency(t *testing.T) {
	for _, invalid := range [][2]int{{0, 1}, {1, 1}, {2, 0}, {2, -1}} {
		if _, e := newGridSearchBudget(invalid[0], invalid[1]); e == nil {
			t.Fatal("invalid budget accepted")
		}
	}
	b, e := newGridSearchBudget(8, 1)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); b.take() }()
	}
	wg.Wait()
	if b.count() != 7 || b.available() || b.take() || !b.takeValidation() || b.takeValidation() {
		t.Fatal("budget exceeded or validation not reserved")
	}
	expired, _ := newGridSearchBudget(8, 1)
	expired.started = time.Now().Add(-2 * time.Minute)
	if expired.take() || expired.available() || expired.takeValidation() {
		t.Fatal("expired budget admitted a run")
	}
}

func TestGridIsolationAccountingCorruptionCannotBecomeMeasurement(t *testing.T) {
	_, _, _, c, plan, run := gridIsolationFixture(t)
	p := gridParamsOf(c)
	base := run(nil, plan.Train, p)
	encoded, e := json.Marshal(base)
	if e != nil {
		t.Fatal(e)
	}
	for name, change := range map[string]func(*backtest.BasketResult){
		"equity":         func(r *backtest.BasketResult) { r.Full.Capital++ },
		"cash":           func(r *backtest.BasketResult) { r.Cash++ },
		"closed outcome": func(r *backtest.BasketResult) { r.Trades[0].Financials.NetPnL++ },
		"unattributed":   func(r *backtest.BasketResult) { r.Accounting.Unattributed++ },
		"open mark":      func(r *backtest.BasketResult) { r.Accounting.OpenMarkedNetPnL++ },
		"residual":       func(r *backtest.BasketResult) { r.Accounting.ReconciliationResidual++ },
		"commission":     func(r *backtest.BasketResult) { r.Accounting.PaidCommission = math.NaN() },
	} {
		t.Run(name, func(t *testing.T) {
			var changed backtest.BasketResult
			if json.Unmarshal(encoded, &changed) != nil {
				t.Fatal("fixture decode")
			}
			change(&changed)
			m := measureGridWindow(plan.Train, p, &changed)
			if m.Error == "" || m.Metrics != nil {
				t.Fatal("corrupt accounting measured")
			}
		})
	}
}

func TestGridIsolationFreezeRejectsRewrittenAndPreviouslyValidatedChoice(t *testing.T) {
	store, _, _, c, plan, run := gridIsolationFixture(t)
	dev := evaluateGridDevelopment(plan, c, nil, run)
	dev.PnL++
	if _, e := freezeGridChoice(store, plan, &dev); e == nil {
		t.Fatal("rewritten result frozen")
	}
	dev.PnL--
	dev.Validation = &gridWindowResult{}
	if _, e := freezeGridChoice(store, plan, &dev); e == nil {
		t.Fatal("previously inspected validation re-frozen")
	}
	dev.Validation = nil
	frozen, e := freezeGridChoice(store, plan, &dev)
	if e != nil {
		t.Fatal(e)
	}
	plan.full[0].Candles[80].Close++
	calls := 0
	m := validateGridChoice(store, plan, frozen, func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		calls++
		return run(ind, s, p)
	})
	if m.Error == "" || calls != 0 {
		t.Fatal("replaced input bypassed frozen choice")
	}
	dev.PF = math.NaN()
	if gridCandidateUsable(&dev) {
		t.Fatal("NaN candidate admitted")
	}
}

func TestGridIsolationCLIRejectsZeroWorkersBeforeLoading(t *testing.T) {
	gridIsolationFixture(t)
	previous := *tuneGridWorkers
	t.Cleanup(func() { *tuneGridWorkers = previous })
	*tuneGridWorkers = 0
	if e := runTuneGrid(t.TempDir(), 30); e == nil || !strings.Contains(e.Error(), "worker") {
		t.Fatalf("zero workers not rejected: %v", e)
	}
}
func TestGridIsolationUndefinedPFAndUnmeasuredValidationJSON(t *testing.T) {
	_, _, _, c, plan, run := gridIsolationFixture(t)
	r := evaluateGridDevelopment(plan, c, nil, run)
	raw, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	var data map[string]interface{}
	if e = json.Unmarshal(raw, &data); e != nil {
		t.Fatal(e)
	}
	if data["pf"] != nil || data["testN"] != nil || data["testPnl"] != nil || data["pfState"] != "no_losses" {
		t.Fatal("undefined PF or unmeasured validation represented as zero")
	}
}
func TestGridIsolationConcurrentDevelopmentWorkers(t *testing.T) {
	_, _, _, c, plan, run := gridIsolationFixture(t)
	expected := evaluateGridDevelopment(plan, c, nil, run)
	results := make(chan gridComboRes, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- evaluateGridDevelopment(plan, c, nil, run) }()
	}
	wg.Wait()
	close(results)
	for r := range results {
		if r.Error != "" || r.PnL != expected.PnL || r.N != expected.N || r.MaxDD != expected.MaxDD {
			t.Fatal("concurrent evaluation changed development result")
		}
	}
}

func TestGridIsolationUniverseRankingAndBenchmarkExcludeFutureAndWarmup(t *testing.T) {
	_, _, stocks, _, _, _ := gridIsolationFixture(t)
	b := stocks[0]
	b.Ticker = "B"
	b.Candles = append(b.Candles[:0:0], b.Candles...)
	for i := range b.Candles {
		b.Candles[i].Volume *= 2
	}
	stocks = append(stocks, b)
	first, e := newGridResearchPlan(stocks, 1, 1)
	if e != nil || first.Universe[0] != "B" {
		t.Fatalf("initial rank: %v", e)
	}
	for i := 72; i < len(stocks[0].Candles); i++ {
		stocks[0].Candles[i].Volume *= 1000000
	}
	second, e := newGridResearchPlan(stocks, 1, 1)
	if e != nil || !reflect.DeepEqual(first.Universe, second.Universe) {
		t.Fatal("future turnover changed universe")
	}
	stocks[0].WarmupBars = 31
	v, scope := gridPriceBenchmark(stocks[:1])
	if v == nil || *v != 0 || !strings.Contains(scope, "before_costs") {
		t.Fatal("warmup changed descriptive benchmark")
	}
	stocks[0].WarmupBars = len(stocks[0].Candles)
	if v, _ := gridPriceBenchmark(stocks[:1]); v != nil {
		t.Fatal("missing benchmark reported as zero")
	}
}

// This bounded synthetic export checks the research pipeline, not profitability.
func TestGridIsolationEngineeringEvidence(t *testing.T) {
	root := os.Getenv("GI1_EVIDENCE_ROOT")
	if root == "" {
		t.Skip("explicit isolated evidence directory required")
	}
	_, raw, _, c, plan, _ := gridIsolationFixture(t)
	manifest, e := os.ReadFile(filepath.Join(root, "go-source.json"))
	if e != nil {
		t.Fatal(e)
	}
	archive, e := os.ReadFile(filepath.Join(root, "go-source.tar.gz"))
	if e != nil {
		t.Fatal(e)
	}
	store, e := researchstore.Open(filepath.Join(root, "registry"), manifest, archive, researchstore.Hash(manifest))
	if e != nil {
		t.Fatal(e)
	}
	budget, _ := newGridSearchBudget(4, 1)
	plan.Budget = &budget.spec
	run := func(_ interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		p.Signals = nil
		return runBasketRecordedExperiment(store, raw, optIsolationControl{}, s, p)
	}
	if !budget.take() {
		t.Fatal("budget")
	}
	a := evaluateGridDevelopment(plan, c, nil, run)
	small := c
	small.PerTradeRisk = .00002
	if !budget.take() {
		t.Fatal("budget")
	}
	b := evaluateGridDevelopment(plan, small, nil, run)
	short := *plan
	short.Train = append([]backtest.BasketStock(nil), plan.Train...)
	short.Train[0].Candles = short.Train[0].Candles[:31]
	if !budget.take() {
		t.Fatal("budget")
	}
	incomplete := evaluateGridDevelopment(&short, c, nil, run)
	if !gridCandidateUsable(&a) || !gridCandidateUsable(&b) || incomplete.Error == "" || budget.available() {
		t.Fatal("development controls")
	}
	best := &a
	if better(&b, &a) {
		best = &b
	}
	frozen, e := freezeGridChoice(store, plan, best)
	if e != nil {
		t.Fatal(e)
	}
	checked := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		state, e := store.Inspect(frozen.Attempt.ID)
		if e != nil || state.State != "TESTED" {
			t.Fatal("validation before freeze")
		}
		return run(ind, s, p)
	}
	if !budget.takeValidation() {
		t.Fatal("reserved validation unavailable")
	}
	val := validateGridChoice(store, plan, frozen, checked)
	if val.Error != "" || val.Metrics == nil || budget.takeValidation() {
		t.Fatalf("validation: %+v", val)
	}
	ids, e := store.List(20)
	if e != nil {
		t.Fatal(e)
	}
	if len(ids) != 6 {
		t.Fatalf("validation cache escaped the supplied research store: attempts=%d", len(ids))
	}
	inspections := map[string]researchstore.Inspection{}
	for _, id := range ids {
		st, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		inspections[id] = st
	}
	encoded, e := json.Marshal(map[string]interface{}{"schema": "gi1-engineering-controls-v1", "synthetic": true, "financial_results": nil, "live_authorized": false, "declared_go_code_id": store.CodeID(), "development": []gridComboRes{a, b, incomplete}, "choice": frozen, "validation": val, "inspections": inspections})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("GI1_EVIDENCE=" + string(encoded))
}
