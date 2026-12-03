package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
	"time"

	"tradertip/internal/backtest"
)

func TestGridIsolationRejectedResultCannotBeatMeasuredLoss(t *testing.T) {
	raw, s, p := basketRequestFixture(t)
	r := runBasketDeclaredExperiment(raw, basketRequestControl{}, s, p)
	good := gridComboRes{Research: r.Full.Research, ResearchArtifact: r.Full.ResearchArtifact, PnL: -10, N: 2}
	bad := gridComboRes{Error: "source rejected", PnL: 0}
	if better(&bad, &good) {
		t.Fatal("rejected zero-result beat a measured loss")
	}
	if !better(&good, &bad) {
		t.Fatal("measured candidate did not outrank rejected data")
	}
}
func TestGridIsolationEntryCloseCannotChangeCellRegime(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 49, 0, 0, time.FixedZone("MSK", 3*3600))
	bars := []time.Time{at}
	closes := make([]float64, 50)
	for i := range closes {
		closes[i] = 100 + float64(i)*.01
	}
	idx := map[string]map[int64]int{"A": {at.Unix(): 49}}
	trade := backtest.Trade{Ticker: "A", EntryTime: 0}
	a, _ := gridCellInfo(trade, bars, map[string][]float64{"A": closes}, idx)
	closes[49] = 500
	b, _ := gridCellInfo(trade, bars, map[string][]float64{"A": closes}, idx)
	if a != b {
		t.Fatalf("unknown entry candle Close changed entry context: %q -> %q", a, b)
	}
}
func TestGridIsolationApplicationDoesNotRunCombinedTape(t *testing.T) {
	for _, name := range []string{"tune_grid_web.go", "tune_grid.go"} {
		file, e := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if ok && (id.Name == "runBasketExperiment" || id.Name == "splitOf" || id.Name == "gridSplit") {
				t.Errorf("grid must use isolated execution/selection boundary, found %s in %s", id.Name, name)
			}
			return true
		})
	}
}
