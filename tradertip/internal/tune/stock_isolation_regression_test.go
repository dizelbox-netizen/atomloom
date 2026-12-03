package tune

import (
	"fmt"
	"testing"
)

func TestStockIsolationValidationCannotInventBan(t *testing.T) {
	points := map[string][]StockPoint{}
	for day := 1; day <= 20; day++ {
		for i := 0; i < 30; i++ {
			fwd := .3
			if day > 14 {
				fwd = -.3
			}
			points["A"] = append(points["A"], StockPoint{Day: fmt.Sprintf("2026-01-%02d", day), Score: .95, RVOL: 1.5, Fwd: fwd})
		}
	}
	for _, r := range MineStockRules(points, .6, .9, .25, 30) {
		if r.Forbid {
			t.Fatal("validation losses invented an instrument ban absent from development")
		}
	}
}

func TestStockIsolationPositiveCompositeIsNotBearish(t *testing.T) {
	points := []StockPoint{{Day: "2026-01-12", Score: .1, RVOL: 1.5, Fwd: .3}}
	if got := filterPass(points, 0, .9, .25, StockRule{Ticker: "A"}); len(got) != 1 {
		t.Fatal("positive composite rejected by bearish gate: expected comparison with negative gate")
	}
}
