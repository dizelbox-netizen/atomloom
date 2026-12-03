package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/strategy"
)

func TestBasketCacheOrderForwardApplicationAcceptsDeclaredSources(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	store, _ := basketRegistryStore(t)
	basketResearchConfig.mu.Lock()
	oldRaw := basketResearchConfig.raw
	basketResearchConfig.raw = string(raw)
	basketResearchConfig.mu.Unlock()
	basketResearchSession.mu.Lock()
	oldStore := basketResearchSession.store
	basketResearchSession.store = store
	basketResearchSession.mu.Unlock()
	defer func() {
		basketResearchConfig.mu.Lock()
		basketResearchConfig.raw = oldRaw
		basketResearchConfig.mu.Unlock()
		basketResearchSession.mu.Lock()
		basketResearchSession.store = oldStore
		basketResearchSession.mu.Unlock()
	}()
	cfg := defaultOptCfg()
	cfg.Fit.NMin = 0
	cfg.Fit.NMinTest = 0
	cfg.Fit.MinFreqWindow = 0
	cfg.WFMinTrades = 0
	c := gridCombo{MinStopPct: p.MinStopPct, MaxPositions: p.MaxPositions, PerTradeRisk: p.Risk.PerTradeRisk, MaxDailyLoss: p.Risk.MaxDailyLoss, MaxPosShare: p.Risk.MaxPosShare}
	var result *backtest.BasketResult
	run := func(ind interface{}, s []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
		result = runBasketRecordedExperiment(store, raw, ind, s, p)
		return result
	}
	folds := []wfFold{{OptStart: "2026-01-11", OptEnd: "2026-01-11", ValStart: "2026-01-12", ValEnd: "2026-01-12"}}
	optForwardValidation(cfg, stocks, folds, []optRes{{Cfg: c, Valid: true}}, strategy.NewSet(strategy.SetConfig{}), run)
	if result == nil || result.Full.InputError != "" || result.Dates != 3 {
		t.Fatalf("application cache constructed before metadata: %+v", result)
	}
}

func TestBasketCacheOrderApplicationUsesOneRecordedComputeBoundary(t *testing.T) {
	files, e := filepath.Glob("*.go")
	if e != nil {
		t.Fatal(e)
	}
	direct := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, ".") {
			continue
		}
		file, e := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "PrecomputeSignals" {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "backtest" {
				return true
			}
			direct++
			if name != "basket_research_cache.go" {
				t.Errorf("unprepared/unrecorded signal compute in %s", name)
			}
			return true
		})
	}
	if direct != 1 {
		t.Fatalf("application compute boundaries=%d, want1", direct)
	}
}
