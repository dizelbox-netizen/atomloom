package main

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// IR1 APIs only: runs on the exact retained pre-fix source archive.
func TestLifecycleCashPartialExitAdditionPublishedFieldsReconcile(t *testing.T) {
	tr := initialRiskNativeRegression(t, []Action{
		{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02},
		{Ticker: "A", Shares: 4, Price: 101},
		{Ticker: "A", IsBuy: true, Shares: 4, Price: 110, StopDist: 10.0 / 110},
		{Ticker: "A", Shares: 10, Price: 100},
	})
	if tr.PnL != -36 || tr.Qty != 14 {
		t.Fatal("cashflow positive control failed", tr)
	}
	if math.Abs(tr.EntryPrice-1440.0/14) > 1e-10 || math.Abs(tr.ExitPrice-1404.0/14) > 1e-10 || math.Abs(tr.PnLPct-(-2.5)) > 1e-10 {
		t.Error("closed fields used remaining average/last exit rather than lifecycle cash", tr.EntryPrice, tr.ExitPrice, tr.PnLPct)
	}
}

func TestLifecycleCashMultipleExitsCannotUseLastExecutionPrice(t *testing.T) {
	tr := initialRiskNativeRegression(t, []Action{
		{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02},
		{Ticker: "A", Shares: 4, Price: 110},
		{Ticker: "A", Shares: 6, Price: 90},
	})
	if tr.PnL != -20 || tr.EntryPrice != 100 {
		t.Fatal("cashflow positive control failed", tr)
	}
	if tr.ExitPrice != 98 {
		t.Error("last close price replaced weighted exit average", tr.ExitPrice, "want 98")
	}
}

func TestLifecycleCashLegacyShortReturnDoesNotMultiplyByCurrentLeverage(t *testing.T) {
	root := t.TempDir()
	e := recoveryEngine(t, filepath.Join(root, "engine.json"), &fakeBroker{}, nil)
	s, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(s)
	rc := e.rk.Config()
	rc.ShortLeverage = 2
	e.rk = risk.New(rc)
	// Historical book facts only: no short order is submitted or enabled.
	e.applyFill("A", false, 10, 100, 0, "legacy recorded short", "", nil, time.Now(), false)
	e.applyFill("A", true, 10, 99, 0, "legacy recorded cover", "", nil, time.Now(), true)
	rows, err := s.All()
	if err != nil || len(rows) != 1 || rows[0].PnL != 10 {
		t.Fatal(err, rows)
	}
	if rows[0].PnLPct != 1 {
		t.Error("current leverage inflated trade notional return", rows[0].PnLPct, "want 1% of 1000 RUB entry notional")
	}
}
