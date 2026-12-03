package main

import (
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

func TestEngineUndatedRiskHoldSurvivesCheckpointBeforeFreshValuation(t *testing.T) {
	at := time.Date(2026, 11, 17, 12, 0, 0, 0, risk.MSK)
	for _, tc := range []struct {
		name string
		st   risk.State
	}{
		{"daily", risk.State{Halted: true, HaltReason: "saved daily halt", DayStart: 100000, DayPnL: -.04}},
		{"recorded_daily_loss", risk.State{DayStart: 100000, DayPnL: -.04}},
		{"permanent", risk.State{DrawdownHalted: true, DrawdownReason: "original review hold"}},
		{"permanent_missing_reason", risk.State{DrawdownHalted: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			if err := SaveEngineState(path, engineStateJSON{RiskState: &tc.st}); err != nil {
				t.Fatal(err)
			}
			b := &fakeBroker{}
			cfg := risk.Config{MaxDailyLoss: .03, TradeOnGap: true}
			create := func() *Engine {
				e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), risk.New(cfg), execution.CostModel{}, false)
				e.SetStatePath(path)
				e.RestoreState()
				return e
			}
			e := create()
			if st := e.rk.State(); !st.Day.IsZero() || !st.DrawdownHalted || st.DrawdownReason == "" || e.rk.CanEnter(at).Allow {
				t.Fatal("production restore lost the undated restriction", st)
			}
			// Save before a quote/equity update. Unknown Day must not cause the
			// serializer to omit an existing risk hold from the next checkpoint.
			e.fillMu.Lock()
			err := e.saveStateSerial()
			e.fillMu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			checkpoint, err := LoadEngineState(path)
			if err != nil || checkpoint == nil || checkpoint.RiskState == nil || !checkpoint.RiskState.Day.IsZero() || !checkpoint.RiskState.DrawdownHalted {
				t.Fatal("checkpoint omitted a latched risk halt because Day was absent", checkpoint, err)
			}
			restarted := create()
			if restarted.rk.CanEnter(at).Allow || !restarted.rk.Update(110000, at.AddDate(0, 0, 1)).DrawdownHalted {
				t.Fatal("second production restore or new valuation erased the hold", restarted.rk.State())
			}
			if b.buys != 0 || b.sells != 0 || b.cancels != 0 {
				t.Fatal("risk checkpoint test mutated broker orders")
			}
		})
	}
}

func TestEngineUndatedRiskFreshStateStaysOptional(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	if err := SaveEngineState(path, engineStateJSON{}); err != nil {
		t.Fatal(err)
	}
	b := &fakeBroker{}
	e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), risk.New(risk.Config{MaxDailyLoss: .03, TradeOnGap: true}), execution.CostModel{}, false)
	e.SetStatePath(path)
	e.RestoreState()
	e.fillMu.Lock()
	err := e.saveStateSerial()
	e.fillMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(path)
	if err != nil || st == nil || st.RiskState != nil || !e.rk.CanEnter(time.Date(2026, 11, 17, 12, 0, 0, 0, risk.MSK)).Allow {
		t.Fatal("fresh engine gained a fabricated risk state", st, err)
	}
}
