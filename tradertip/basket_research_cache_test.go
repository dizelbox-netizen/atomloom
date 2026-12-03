package main

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func testBasketResearchSession(t *testing.T, raw []byte) (*researchstore.Store, string) {
	t.Helper()
	store, root := basketRegistryStore(t)
	basketResearchConfig.mu.Lock()
	oldRaw := basketResearchConfig.raw
	basketResearchConfig.raw = string(raw)
	basketResearchConfig.mu.Unlock()
	basketResearchSession.mu.Lock()
	oldStore := basketResearchSession.store
	basketResearchSession.store = store
	basketResearchSession.mu.Unlock()
	t.Cleanup(func() {
		basketResearchConfig.mu.Lock()
		basketResearchConfig.raw = oldRaw
		basketResearchConfig.mu.Unlock()
		basketResearchSession.mu.Lock()
		basketResearchSession.store = oldStore
		basketResearchSession.mu.Unlock()
	})
	return store, root
}
func cacheOrderMetadata(t *testing.T, at, from, until time.Time, tick string) *marketmeta.Snapshot {
	t.Helper()
	raw, e := json.Marshal(marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 1, Tick: tick, KnownAt: at.Add(-time.Hour), EffectiveFrom: from, EffectiveUntil: until})
	if e != nil {
		t.Fatal(e)
	}
	m, e := marketmeta.Declared(raw, at.AddDate(0, 0, 1))
	if e != nil {
		t.Fatal(e)
	}
	return m
}
func cacheOrderFixture(t *testing.T) ([]byte, []backtest.BasketStock, backtest.BasketParams, *strategy.Set) {
	t.Helper()
	raw, s, p := basketRequestFixture(t)
	at := s[0].Candles[0].Begin
	s[0].Candles = nil
	for i := 0; i < 80; i++ {
		price := 100. + float64(i)
		s[0].Candles = append(s[0].Candles, moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 200000})
	}
	s[0].WarmupBars = 20
	d, e := parseBasketResearchDeclaration(raw)
	if e != nil {
		t.Fatal(e)
	}
	m := cacheOrderMetadata(t, at, at, at.Add(3*time.Hour), "0.01")
	d.Metadata["A"] = []json.RawMessage{m.Artifact()}
	raw, e = json.Marshal(d)
	if e != nil {
		t.Fatal(e)
	}
	c := strategy.NewComposite()
	c.Fast, c.Slow, c.MACDFast, c.MACDSlow, c.MACDSignal = 2, 3, 2, 3, 2
	c.BuyThr, c.SellThr = .01, .01
	ind := strategy.NewSet(strategy.SetConfig{Composite: c, Enabled: map[string]bool{"композит": true}})
	return raw, s, p, ind
}
func cloneCache(t *testing.T, c *backtest.SignalCache) *backtest.SignalCache {
	t.Helper()
	raw, e := json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	var out backtest.SignalCache
	if e = json.Unmarshal(raw, &out); e != nil {
		t.Fatal(e)
	}
	return &out
}

func TestBasketCacheOrderRecordedValuesMatchPreparedCalculation(t *testing.T) {
	raw, s, p, ind := cacheOrderFixture(t)
	store, _ := testBasketResearchSession(t, raw)
	c := precomputeBasketResearchSignals(ind, s, p)
	if c.InputError != "" || c.Binding == nil || c.Attempt == nil || !c.Attempt.Recorded || c.Attempt.State != "TESTED" {
		t.Fatalf("cache rejected: %+v", c)
	}
	prepared, _, e := prepareBasketExperiment(raw, ind, s, p)
	if e != nil {
		t.Fatal(e)
	}
	direct := backtest.PrecomputeSignals(ind, prepared, p)
	if !reflect.DeepEqual(c.ByTk, direct.ByTk) || !reflect.DeepEqual(c.Binding, direct.Binding) {
		t.Fatal("metadata preparation changed signal values or binding")
	}
	if len(s[0].Metadata) != 0 {
		t.Fatal("caller metadata slice mutated")
	}
	p.Signals = c
	r := runBasketRecordedExperiment(store, raw, ind, s, p)
	if r.Full.InputError != "" || r.Dates != 80 || r.Attempt == nil || !r.Attempt.Recorded {
		t.Fatalf("recorded dependency failed execution: %s", r.Full.InputError)
	}
	ids, e := store.List(10)
	if e != nil || len(ids) != 2 {
		t.Fatal(ids, e)
	}
}
func TestBasketCacheOrderMissingConflictingAndNilMetadataFail(t *testing.T) {
	for _, kind := range []string{"missing", "conflicting", "nil"} {
		t.Run(kind, func(t *testing.T) {
			raw, s, p, ind := cacheOrderFixture(t)
			store, _ := testBasketResearchSession(t, raw)
			d, _ := parseBasketResearchDeclaration(raw)
			if kind == "missing" {
				d.Metadata = nil
				raw, _ = json.Marshal(d)
			}
			if kind == "conflicting" {
				at := s[0].Candles[0].Begin
				s[0].Metadata = []*marketmeta.Snapshot{cacheOrderMetadata(t, at, at, at.Add(3*time.Hour), "0.02")}
			}
			if kind == "nil" {
				s[0].Metadata = []*marketmeta.Snapshot{nil}
				if _, _, e := prepareBasketExperiment(raw, ind, s, p); e == nil {
					t.Fatal("nil metadata accepted")
				}
			}
			c := precomputeDeclaredBasketSignals(store, raw, ind, s, p)
			if c.InputError == "" || c.Binding != nil || c.Attempt == nil || !c.Attempt.Recorded {
				t.Fatalf("invalid metadata became a cache: %+v", c)
			}
			if state, e := store.Inspect(c.Attempt.ID); e != nil || state.State == "TESTED" {
				t.Fatal(state, e)
			}
		})
	}
}
func TestBasketCacheOrderAdjacentMetadataAndSourceMutation(t *testing.T) {
	raw, s, p, ind := cacheOrderFixture(t)
	store, _ := testBasketResearchSession(t, raw)
	at := s[0].Candles[0].Begin
	d, _ := parseBasketResearchDeclaration(raw)
	d.Metadata["A"] = []json.RawMessage{cacheOrderMetadata(t, at, at, at.Add(40*time.Minute), "0.01").Artifact(), cacheOrderMetadata(t, at, at.Add(40*time.Minute), at.Add(3*time.Hour), "0.02").Artifact()}
	raw, _ = json.Marshal(d)
	c := precomputeDeclaredBasketSignals(store, raw, ind, s, p)
	if c.InputError != "" {
		t.Fatal(c.InputError)
	}
	p.Signals = c
	s[0].Candles[0].Volume++
	r := runBasketRecordedExperiment(store, raw, ind, s, p)
	if r.Full.InputError == "" || r.Dates != 0 || r.Attempt == nil || r.Attempt.State != "REJECTED" {
		t.Fatal("stale cache was rebound after source mutation")
	}
}
func TestBasketCacheOrderDependencyReceiptCodeValuesAndEvidence(t *testing.T) {
	for _, kind := range []string{"missing_receipt", "receipt", "code", "values", "object"} {
		t.Run(kind, func(t *testing.T) {
			raw, s, p, ind := cacheOrderFixture(t)
			store, root := testBasketResearchSession(t, raw)
			c := precomputeDeclaredBasketSignals(store, raw, ind, s, p)
			if c.InputError != "" {
				t.Fatal(c.InputError)
			}
			c = cloneCache(t, c)
			switch kind {
			case "missing_receipt":
				c.Attempt = nil
			case "receipt":
				c.Attempt.TerminalHash = strings.Repeat("0", 64)
			case "code":
				c.Attempt.CodeID = strings.Repeat("0", 64)
			case "values":
				c.ByTk["A"][30].Score = .321
			case "object":
				state, e := store.Inspect(c.Attempt.ID)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(filepath.Join(root, "objects", state.Terminal.ResultHash), []byte(`{}`), 0600); e != nil {
					t.Fatal(e)
				}
			}
			p.Signals = c
			r := runBasketRecordedExperiment(store, raw, ind, s, p)
			if r.Full.InputError == "" || r.Dates != 0 || r.Attempt == nil || r.Attempt.State != "REJECTED" {
				t.Fatal("invalid cache dependency admitted")
			}
		})
	}
}
func TestBasketCacheOrderRecordedDiagnosticParityAndWarmup(t *testing.T) {
	raw, s, p, ind := cacheOrderFixture(t)
	store, _ := testBasketResearchSession(t, raw)
	report, points := diagnoseDeclaredBasketResearch(store, raw, ind, s, p, 2)
	if report.InputError != "" || report.Attempt == nil || !report.Attempt.Recorded || report.CacheAttempt == nil || report.Signals == 0 || len(points) != report.Signals {
		t.Fatalf("recorded diagnostic unavailable: %+v", report)
	}
	prepared, _, e := prepareBasketExperiment(raw, ind, s, p)
	if e != nil {
		t.Fatal(e)
	}
	legacy, legacyPts := backtest.DiagnoseFull(ind, prepared, p, 2)
	copyReport := *report
	copyReport.Attempt = nil
	copyReport.CacheAttempt = nil
	if !reflect.DeepEqual(copyReport, *legacy) || !reflect.DeepEqual(points, legacyPts) {
		t.Fatal("recording changed diagnostic observations")
	}
	// Every retained opportunity must be beyond the declared warmup barrier.
	for _, pt := range points {
		if pt.Price < s[0].Candles[s[0].WarmupBars].Close {
			t.Fatal("warmup opportunity entered tuning")
		}
	}
	if report.Scope != "signal_forward_change_diagnostic_not_portfolio_return" {
		t.Fatal("diagnostic overclaimed as portfolio result")
	}
}
func TestBasketCacheOrderDiagnosticFailureIsNotZeroSignalEvidence(t *testing.T) {
	raw, s, p, ind := cacheOrderFixture(t)
	store, _ := testBasketResearchSession(t, raw)
	d, _ := parseBasketResearchDeclaration(raw)
	d.Metadata = nil
	raw, _ = json.Marshal(d)
	report, pts := diagnoseDeclaredBasketResearch(store, raw, ind, s, p, 2)
	if report.InputError == "" || pts != nil || report.Attempt == nil || !report.Attempt.Recorded || report.Attempt.State != "REJECTED" {
		t.Fatal("failed diagnostic became ordinary zero signals")
	}
}
func TestBasketCacheOrderApplicationDiagnosticsUseRecordedBoundary(t *testing.T) {
	files, e := filepath.Glob("*.go")
	if e != nil {
		t.Fatal(e)
	}
	direct := 0
	for _, name := range files {
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, e := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Diagnose" && sel.Sel.Name != "DiagnoseFull") {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != "backtest" {
				return true
			}
			direct++
			if name != "basket_research_diagnostic.go" {
				t.Errorf("unrecorded diagnostic in %s", name)
			}
			return true
		})
	}
	if direct != 1 {
		t.Fatalf("diagnostic compute boundaries=%d", direct)
	}
}

func TestBasketCacheOrderDiagnosticDoesNotRecomputeRejectedCache(t *testing.T) {
	raw, s, p, ind := cacheOrderFixture(t)
	store, _ := testBasketResearchSession(t, raw)
	c := precomputeDeclaredBasketSignals(store, raw, ind, s, p)
	if c.InputError != "" {
		t.Fatal(c.InputError)
	}
	prepared, _, e := prepareBasketExperiment(raw, ind, s, p)
	if e != nil {
		t.Fatal(e)
	}
	c.Binding.DataID = strings.Repeat("0", 64)
	p.Signals = c
	r, pts := backtest.DiagnoseFull(ind, prepared, p, 2)
	if r.InputError == "" || pts != nil || r.Bars != 0 {
		t.Fatal("diagnostic silently recomputed a rejected cache")
	}
}
func TestBasketCacheOrderNoStoreOrHistoryDoesNotCompute(t *testing.T) {
	raw, s, p, ind := cacheOrderFixture(t)
	c := precomputeDeclaredBasketSignals(nil, raw, ind, s, p)
	if c.InputError == "" || c.Binding != nil {
		t.Fatal("unrecorded computation admitted")
	}
	store, _ := testBasketResearchSession(t, raw)
	c = precomputeDeclaredBasketSignals(store, raw, ind, nil, p)
	if c.InputError == "" || c.Binding != nil || c.Attempt == nil || c.Attempt.State != "REJECTED" {
		t.Fatal("absent history became successful empty signals")
	}
}

func TestBasketCacheOrderEngineeringEvidence(t *testing.T) {
	root := os.Getenv("MC1_EVIDENCE_ROOT")
	if root == "" {
		t.Skip("explicit isolated engineering artifact only")
	}
	manifest, e := researchstore.ReadFile(filepath.Join(root, "go-source.json"), 4<<20)
	if e != nil {
		t.Fatal(e)
	}
	archive, e := researchstore.ReadFile(filepath.Join(root, "go-source.tar.gz"), 32<<20)
	if e != nil {
		t.Fatal(e)
	}
	store, e := researchstore.Open(filepath.Join(root, "registry"), manifest, archive, researchstore.Hash(manifest))
	if e != nil {
		t.Fatal(e)
	}
	raw, s, p, ind := cacheOrderFixture(t)
	cache := precomputeDeclaredBasketSignals(store, raw, ind, s, p)
	if cache.InputError != "" {
		t.Fatal(cache.InputError)
	}
	p.Signals = cache
	good := runBasketRecordedExperiment(store, raw, ind, s, p)
	report, points := diagnoseDeclaredBasketResearch(store, raw, ind, s, p, 2)
	stale := cloneCache(t, cache)
	stale.Attempt.TerminalHash = strings.Repeat("0", 64)
	p.Signals = stale
	rejected := runBasketRecordedExperiment(store, raw, ind, s, p)
	d, _ := parseBasketResearchDeclaration(raw)
	d.Metadata = nil
	missing, _ := json.Marshal(d)
	bad := precomputeDeclaredBasketSignals(store, missing, ind, s, p)
	ids, e := store.List(10)
	if e != nil {
		t.Fatal(e)
	}
	inspections := map[string]researchstore.Inspection{}
	for _, id := range ids {
		value, e := store.Inspect(id)
		if e != nil {
			t.Fatal(e)
		}
		inspections[id] = value
	}
	encoded, e := json.Marshal(map[string]interface{}{"schema": "mc1-engineering-controls-v1", "synthetic": true, "financial_results": nil, "declared_go_code_id": store.CodeID(), "cache": cache, "result": good, "diagnostic": report, "points": points, "rejected_result": rejected, "rejected_cache": bad, "inspections": inspections, "live_authorized": false})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("MC1_EVIDENCE=" + string(encoded))
}

func TestBasketCacheOrderMissingEnvironmentStopsBeforeLoading(t *testing.T) {
	basketResearchConfig.mu.Lock()
	oldRaw := basketResearchConfig.raw
	basketResearchConfig.raw = ""
	basketResearchConfig.mu.Unlock()
	basketResearchSession.mu.Lock()
	oldStore := basketResearchSession.store
	basketResearchSession.store = nil
	basketResearchSession.mu.Unlock()
	defer func() {
		basketResearchConfig.mu.Lock()
		basketResearchConfig.raw = oldRaw
		basketResearchConfig.mu.Unlock()
		basketResearchSession.mu.Lock()
		basketResearchSession.store = oldStore
		basketResearchSession.mu.Unlock()
	}()
	_, _, _, err := stockTuneBuild(1, 1, 1, nil)
	if err == nil || !strings.Contains(err.Error(), "--basket-research-profile") {
		t.Fatal("stock tuning touched data before environment preflight")
	}
	report := runTuneDiagCLI(1, 1, 1, nil)
	if report == nil || !strings.Contains(report.InputError, "--basket-research-profile") {
		t.Fatal("diagnostics touched data before preflight")
	}
	job := &mineJob{}
	job.run(context.Background(), nil, 1, 1, 1)
	if !strings.Contains(job.snapshot().Error, "--basket-research-profile") {
		t.Fatal("mining touched dashboard before preflight")
	}
}
