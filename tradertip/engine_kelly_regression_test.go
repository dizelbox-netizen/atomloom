package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func kellyFinancialTrade(id string, pnl float64, exit time.Time) trades.Trade {
	t := admittedLearningTrade(id, pnl, exit)
	t.ExitPrice = t.EntryPrice + (pnl+t.Commission)/float64(t.Qty)
	t.RMultiple = pnl / 10 // manually fixed ten-RUB initial risk in this fixture
	t.InitialRisk = &trades.InitialRiskBasis{Schema: trades.InitialRiskSchema, Convention: trades.InitialRiskConvention, Ticker: t.Ticker, OpenedShares: t.Qty, NominalRub: 10,
		Legs: []trades.InitialRiskLeg{{OrderID: id + "-entry", At: t.EntryTime, Shares: t.Qty, RequestedShares: t.Qty, CumulativeShares: t.Qty, CumulativeNotional: t.EntryPrice * float64(t.Qty), LimitPrice: t.EntryPrice, StopDist: 10 / (t.EntryPrice * float64(t.Qty)), FillPrice: t.EntryPrice}}}
	_ = t.InitialRisk.Seal()
	return t
}

func kellyRawStore(t *testing.T, rows []trades.Trade) *trades.Store {
	t.Helper()
	dir := t.TempDir()
	store, err := trades.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "2026", "11", "11.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return store
}

func kellyTenLosses(now time.Time) []trades.Trade {
	rows := []trades.Trade{}
	for i := 0; i < 10; i++ {
		rows = append(rows, kellyFinancialTrade(fmt.Sprint("loss-", i), -10, now.Add(-time.Duration(i+1)*time.Minute)))
	}
	return rows
}

// Only existing APIs are used so the exact EB1 archive can execute this file.
func TestKellyBoundaryUnadmittedOutcomesCannotRemoveExistingReduction(t *testing.T) {
	now := time.Now()
	for _, kind := range []string{"future", "fees", "accounting", "duplicates", "conflicts", "r-sign"} {
		t.Run(kind, func(t *testing.T) {
			rows := kellyTenLosses(now)
			for i := 0; i < 20; i++ {
				tr := kellyFinancialTrade(fmt.Sprint("poison-", i), 20, now.Add(-time.Minute))
				switch kind {
				case "future":
					tr = kellyFinancialTrade(tr.ID, 20, now.Add(time.Hour))
				case "fees":
					tr.CommissionSource = "estimated_or_unknown"
				case "accounting":
					tr.AccountingIssue = "disputed fill"
				case "duplicates":
					tr.ID = "same-win"
				case "conflicts":
					tr.ID = "conflicting-win"
					if i == 0 {
						tr = kellyFinancialTrade(tr.ID, 21, now.Add(-time.Minute))
					}
				case "r-sign":
					tr = kellyFinancialTrade(tr.ID, -10, now.Add(-time.Minute))
					tr.RMultiple = 2
				}
				rows = append(rows, tr)
			}
			e := recoveryEngine(t, "", &fakeBroker{}, kellyRawStore(t, rows))
			e.cfg.KellyCap = true
			if got := e.kellySizeFactor(); math.IsNaN(got) || math.IsInf(got, 0) || got < 0 || got > .2 {
				t.Errorf("unadmitted %s outcomes removed existing 0.2 reduction: %v", kind, got)
			}
		})
	}
	e := recoveryEngine(t, "", &fakeBroker{}, kellyRawStore(t, kellyTenLosses(now)))
	e.cfg.KellyCap = true
	if got := e.kellySizeFactor(); got != .2 {
		t.Fatal("ten-loss positive control failed", got)
	}
}

func TestKellyBoundaryUnavailableHistoryMustNotBecomeUnrestricted(t *testing.T) {
	for _, kind := range []string{"missing", "corrupt"} {
		t.Run(kind, func(t *testing.T) {
			e := recoveryEngine(t, "", &fakeBroker{}, nil)
			if kind == "corrupt" {
				dir := t.TempDir()
				store, err := trades.NewStore(dir)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, "2026", "11", "11.json")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
					t.Fatal(err)
				}
				e.SetTrades(store)
			}
			e.cfg.KellyCap = true
			if got := e.kellySizeFactor(); got != 0 {
				t.Errorf("unavailable Kelly history became unrestricted: %v", got)
			}
			e.cfg.KellyCap = false
			if got := e.kellySizeFactor(); got != 1 {
				t.Fatal("explicitly disabled control changed", got)
			}
		})
	}
}

func TestKellyBoundaryNonfiniteMathCannotDisableCap(t *testing.T) {
	for _, risk := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if got := kellySizingFactor([]trades.Trade{{RMultiple: 1}}, risk); got != 0 {
			t.Errorf("invalid Kelly risk produced %v instead of no-entry", got)
		}
	}
	rows := []trades.Trade{}
	for i := 0; i < 10; i++ {
		rows = append(rows, trades.Trade{RMultiple: math.MaxFloat64}, trades.Trade{RMultiple: -math.MaxFloat64})
	}
	if got := kellySizingFactor(rows, .01); got != 0 {
		t.Errorf("overflowed Kelly statistic returned %v instead of no-entry", got)
	}
}
