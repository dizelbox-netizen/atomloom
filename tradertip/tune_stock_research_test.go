package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

func stockIsolationFixture(t *testing.T) (*researchstore.Store, []byte, []backtest.BasketStock, backtest.BasketParams, stockResearchSettings) {
	t.Helper()
	at := time.Date(2026, 1, 1, 10, 0, 0, 0, optMSK)
	declaration := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 10, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at.Add(-time.Hour), EffectiveUntil: at.AddDate(0, 0, 21)}
	raw, e := json.Marshal(declaration)
	if e != nil {
		t.Fatal(e)
	}
	metadata, e := marketmeta.Declared(raw, at.AddDate(0, 0, 22))
	if e != nil {
		t.Fatal(e)
	}
	// Synthetic sessions are declared independently of the candle tape, including
	// weekends. Their scheduled close must never be inferred from the last bar.
	calendarDoc := sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR"}
	calendarSource := fmt.Sprintf("%x", sha256.Sum256([]byte("stock isolation synthetic sessions v1")))
	for day := 0; day < 20; day++ {
		begin := at.AddDate(0, 0, day)
		calendarDoc.Records = append(calendarDoc.Records, sessioncalendar.Record{
			Day: begin.Format("2006-01-02"), PublishedAt: at.Add(-3 * time.Hour), KnownAt: at.Add(-2 * time.Hour),
			SourceURL: "https://example.test/stock-isolation-calendar", SourceSHA256: calendarSource,
			Phases: []sessioncalendar.Phase{{From: begin, Until: begin.Add(8 * time.Hour), Mode: sessioncalendar.Continuous}},
		})
	}
	calendarRaw, e := json.Marshal(calendarDoc)
	if e != nil {
		t.Fatal(e)
	}
	calendar, e := sessioncalendar.Parse(calendarRaw)
	if e != nil {
		t.Fatal(e)
	}
	d := basketResearchDeclaration{Schema: basketResearchRequestSchema, Mode: "BACKTEST", MaxDrawdown: .1, Liquidity: &backtest.BasketLiquidity{Participation: .001, Availability: .5, EntryPriceBoundPct: .002}, Metadata: map[string][]json.RawMessage{"A": {metadata.Artifact()}}, Calendar: calendar.Artifact()}
	raw, e = json.Marshal(d)
	if e != nil {
		t.Fatal(e)
	}
	store, _ := testBasketResearchSession(t, raw)
	stock := backtest.BasketStock{Ticker: "A", IntervalMinutes: 5, WarmupBars: 20}
	for day := 0; day < 20; day++ {
		for i := 0; i < 36; i++ {
			price := float64(20000+day*36+i) / 100
			stock.Candles = append(stock.Candles, moex.Candle{Begin: at.AddDate(0, 0, day).Add(time.Duration(i) * 5 * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 2000000})
		}
	}
	p := gridParamsOf(gridBaseCombo())
	p.SessionCalendar = calendar
	p.RequireSessionCalendar = true
	p.EvalWindow = 20
	p.MinScore = 0
	p.RVOLMin = 0
	p.CompositeGate = 0
	p.AIScoreMin = .5
	return store, raw, []backtest.BasketStock{stock}, p, stockResearchSettings{Top: 1, Horizon: 2, MaxTrials: 15, MaxMinutes: 1}
}

func TestStockIsolationDeclaredUnitsAndFutureUniverse(t *testing.T) {
	_, raw, stocks, _, settings := stockIsolationFixture(t)
	plan, e := newStockResearchPlan(raw, stocks, settings)
	if e != nil {
		t.Fatal(e)
	}
	if plan.grid.Train[0].Lot != 10 || plan.grid.Train[0].WarmupBars != 20 || plan.Universe[0] != "A" {
		t.Fatal("declared lot was guessed")
	}
	for i := 14 * 36; i < len(stocks[0].Candles); i++ {
		stocks[0].Candles[i].Volume *= 1000
		stocks[0].Candles[i].Close *= 2
	}
	changed, e := newStockResearchPlan(raw, stocks, settings)
	if e != nil || !reflect.DeepEqual(plan.Universe, changed.Universe) || !reflect.DeepEqual(plan.grid.Train, changed.grid.Train) {
		t.Fatal("future changed development", e)
	}
	stocks[0].Lot = 1
	if _, e := newStockResearchPlan(raw, stocks, settings); e == nil {
		t.Fatal("conflicting lot silently replaced")
	}
	var d basketResearchDeclaration
	if json.Unmarshal(raw, &d) != nil {
		t.Fatal("fixture")
	}
	d.Metadata = nil
	missing, _ := json.Marshal(d)
	stocks[0].Lot = 0
	if _, e := newStockResearchPlan(missing, stocks, settings); e == nil {
		t.Fatal("unknown lot became one")
	}
}

func TestStockIsolationRecordedSelectionPrecedesForwardDiagnostics(t *testing.T) {
	store, raw, stocks, p, settings := stockIsolationFixture(t)
	calls := 0
	checked := func(s *researchstore.Store, d []byte, ind interface{}, history []backtest.BasketStock, params backtest.BasketParams, h int) (*backtest.DiagReport, []backtest.DiagPoint) {
		ids, e := s.List(30)
		if e != nil || len(ids) == 0 {
			t.Fatal("inference before durable research start")
		}
		frozen := false
		for _, id := range ids {
			st, e := s.Inspect(id)
			if e != nil {
				t.Fatal(e)
			}
			if st.Start.Kind == "STOCK_SELECTION" && st.State == "TESTED" {
				frozen = true
			}
		}
		if (calls == 0 && frozen) || (calls > 0 && !frozen) {
			t.Fatal("selection/forward ordering")
		}
		if calls > 0 && history[0].WarmupBars == 0 {
			t.Fatal("forward omitted causal warmup")
		}
		calls++
		return runStockDiagnostic(s, d, ind, history, params, h)
	}
	r := runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, checked)
	if r.Error != "" || calls != 3 || r.Attempt == nil || !r.Attempt.Recorded || r.Attempt.State != "TESTED" || r.SelectionReceipt == nil || len(r.Selection.Candidates) != 1 || !r.Selection.Candidates[0].Rule.Forbid || len(r.Rules) != 1 || !r.Rules[0].Forbid {
		t.Fatalf("pipeline failure: %+v diagnostic=%+v", r, r.Development)
	}
	if r.Profiles["A"].Days != 14 || r.Rules[0].ResearchAttempt != r.Attempt.ID || r.Rules[0].MeasurementScope == "" {
		t.Fatal("profile or hypothesis lineage missing")
	}
	ids, e := store.List(20)
	if e != nil || len(ids) != 8 {
		t.Fatalf("all attempts not retained: %d %v", len(ids), e)
	}
}

func TestStockIsolationRejectsRewrittenDiagnosticAndBudgetBeforeInference(t *testing.T) {
	store, raw, stocks, p, settings := stockIsolationFixture(t)
	calls := 0
	run := func(s *researchstore.Store, d []byte, ind interface{}, history []backtest.BasketStock, params backtest.BasketParams, h int) (*backtest.DiagReport, []backtest.DiagPoint) {
		calls++
		r, points := runStockDiagnostic(s, d, ind, history, params, h)
		if len(points) == 0 {
			t.Fatalf("fixture has no labels: %+v", r)
		}
		points[0].Fwd++
		return r, points
	}
	tooSmall := settings
	tooSmall.MaxTrials = 14
	r := runStockResearch(store, raw, stocks, p, tooSmall, stockIsolationSet, run)
	if r.Error == "" || calls != 0 || r.Attempt.State != "REJECTED" {
		t.Fatal("budget failure admitted inference")
	}
	r = runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, run)
	if r.Error == "" || calls != 1 || r.SelectionReceipt != nil || r.Attempt.State != "REJECTED" {
		t.Fatal("rewritten labels bypassed recorded measurement")
	}
}

func TestStockIsolationMissingForwardCannotBecomeZeroValidation(t *testing.T) {
	store, raw, stocks, p, settings := stockIsolationFixture(t)
	calls := 0
	run := func(s *researchstore.Store, d []byte, ind interface{}, history []backtest.BasketStock, params backtest.BasketParams, h int) (*backtest.DiagReport, []backtest.DiagPoint) {
		calls++
		if calls > 1 {
			return &backtest.DiagReport{InputError: "observed forward window unavailable"}, nil
		}
		return runStockDiagnostic(s, d, ind, history, params, h)
	}
	r := runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, run)
	if r.Error == "" || calls != 2 || r.SelectionReceipt == nil || r.Attempt.State != "REJECTED" || len(r.Rules) != 0 {
		t.Fatalf("missing future accepted: %s", fmt.Sprint(r))
	}
}

func stockIsolationSet() *strategy.Set {
	c := strategy.NewComposite()
	c.Fast, c.Slow, c.MACDFast, c.MACDSlow, c.MACDSignal = 2, 3, 2, 3, 2
	c.BuyThr, c.SellThr = .01, .01
	return strategy.NewSet(strategy.SetConfig{Composite: c, Enabled: map[string]bool{"композит": true}})
}

func TestStockIsolationTwoInstrumentTurnoverUsesDevelopment(t *testing.T) {
	_, raw, stocks, _, settings := stockIsolationFixture(t)
	var d basketResearchDeclaration
	if json.Unmarshal(raw, &d) != nil {
		t.Fatal("fixture")
	}
	var declaration marketmeta.Declaration
	base, _ := marketmeta.Parse(d.Metadata["A"][0])
	info := base.Info()
	declaration = marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "B", Board: "TQBR", Lot: 20, Tick: "0.01", KnownAt: info.KnownAt, EffectiveFrom: info.EffectiveFrom, EffectiveUntil: info.EffectiveUntil}
	encoded, _ := json.Marshal(declaration)
	metadata, e := marketmeta.Declared(encoded, info.CapturedAt)
	if e != nil {
		t.Fatal(e)
	}
	d.Metadata["B"] = []json.RawMessage{metadata.Artifact()}
	raw, _ = json.Marshal(d)
	b := stocks[0]
	b.Ticker = "B"
	b.Candles = append(b.Candles[:0:0], b.Candles...)
	for i := range b.Candles {
		b.Candles[i].Volume *= 2
	}
	stocks = append(stocks, b)
	first, e := newStockResearchPlan(raw, stocks, settings)
	if e != nil || first.Universe[0] != "B" || first.grid.Train[0].Lot != 20 {
		t.Fatalf("two instrument setup %v", e)
	}
	for i := 14 * 36; i < len(stocks[0].Candles); i++ {
		stocks[0].Candles[i].Volume *= 1000000
	}
	second, e := newStockResearchPlan(raw, stocks, settings)
	if e != nil || !reflect.DeepEqual(first.Universe, second.Universe) || !reflect.DeepEqual(first.grid.Train, second.grid.Train) {
		t.Fatal("future turnover changed selected universe", e)
	}
}

func TestStockIsolationDifferentStrategyCannotBypassRootDefinition(t *testing.T) {
	store, raw, stocks, p, settings := stockIsolationFixture(t)
	calls := 0
	factory := func() *strategy.Set {
		calls++
		if calls > 1 {
			return strategy.NewSet(strategy.SetConfig{})
		}
		return stockIsolationSet()
	}
	r := runStockResearch(store, raw, stocks, p, settings, factory, runStockDiagnostic)
	if r.Error == "" || r.SelectionReceipt != nil || r.Attempt.State != "REJECTED" {
		t.Fatal("strategy changed after research input capture")
	}
}

func TestStockIsolationEngineeringEvidence(t *testing.T) {
	root := os.Getenv("ST1_EVIDENCE_ROOT")
	if root == "" {
		t.Skip("explicit isolated evidence directory required")
	}
	_, raw, stocks, p, settings := stockIsolationFixture(t)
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
	r := runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, runStockDiagnostic)
	if r.Error != "" || len(r.Rules) != 1 || !r.Rules[0].Forbid {
		t.Fatalf("recorded control: %+v", r)
	}
	small := settings
	small.MaxTrials = 14
	budgetRejected := runStockResearch(store, raw, stocks, p, small, stockIsolationSet, runStockDiagnostic)
	if budgetRejected.Error == "" {
		t.Fatal("budget negative control")
	}
	changed := func(s *researchstore.Store, d []byte, ind interface{}, history []backtest.BasketStock, params backtest.BasketParams, h int) (*backtest.DiagReport, []backtest.DiagPoint) {
		r, pts := runStockDiagnostic(s, d, ind, history, params, h)
		pts[0].Fwd++
		return r, pts
	}
	labelRejected := runStockResearch(store, raw, stocks, p, settings, stockIsolationSet, changed)
	if labelRejected.Error == "" {
		t.Fatal("label negative control")
	}
	points := map[string][]tune.StockPoint{}
	for day := 1; day <= 20; day++ {
		for i := 0; i < 30; i++ {
			at := time.Date(2026, 1, day, 10, 0, 0, 0, optMSK).Add(time.Duration(i) * 5 * time.Minute)
			score, fwd, composite := .62, -.3, -.1
			if i%2 == 1 {
				score, fwd, composite = .95, .5, .1
			}
			points["A"] = append(points["A"], tune.StockPoint{Day: at.Format("2006-01-02"), SignalAt: at, LabelAt: at.Add(5 * time.Minute), Score: score, Composite: composite, RVOL: 1.5, Fwd: fwd})
		}
	}
	pure, e := tune.SelectStockHypotheses(points, r.Plan.Windows, tune.StockResearchBase{MinScore: .6, RVOL: .9, CompositeGate: .25}, tune.StockSearchBudget{MaxTrials: 15})
	if e != nil {
		t.Fatal(e)
	}
	assessment, e := tune.AssessStockHypotheses(pure, points, 30)
	if e != nil {
		t.Fatal(e)
	}
	ids, e := store.List(30)
	if e != nil || len(ids) != 12 {
		t.Fatalf("missing durable records %d %v", len(ids), e)
	}
	states := map[string]researchstore.Inspection{}
	for _, id := range ids {
		st, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		states[id] = st
	}
	encoded, e := json.Marshal(map[string]interface{}{"schema": "st1-engineering-controls-v1", "synthetic": true, "financial_results": nil, "live_authorized": false, "declared_go_code_id": store.CodeID(), "result": r, "budget_rejected": budgetRejected, "labels_rejected": labelRejected, "pure_points": points, "pure_selection": pure, "pure_assessment": assessment, "inspections": states})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("ST1_EVIDENCE=" + string(encoded))
}
