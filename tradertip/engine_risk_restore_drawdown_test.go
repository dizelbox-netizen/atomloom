package main

import (
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

func TestEngineRestoreRecordedDrawdownPersistsPermanentHold(t *testing.T) {
	day := time.Date(2026, 11, 17, 0, 0, 0, 0, risk.MSK)
	path := filepath.Join(t.TempDir(), "engine.json")
	saved := risk.State{Day: day, DayStart: 88000, DrawdownVersion: 1, PeakEquity: 100000, Drawdown: .12}
	if err := SaveEngineState(path, engineStateJSON{RiskState: &saved}); err != nil {
		t.Fatal(err)
	}
	b := &fakeBroker{}
	cfg := risk.Config{MaxDailyLoss: .03, MaxDrawdown: .10, TradeOnGap: true}
	newEngine := func() *Engine {
		e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), risk.New(cfg), execution.CostModel{}, false)
		e.SetStatePath(path)
		e.RestoreState()
		return e
	}
	e := newEngine()
	if state := e.rk.State(); !state.DrawdownHalted || e.rk.CanEnter(day.Add(12*time.Hour)).Allow {
		t.Fatal("production checkpoint restore authorized a recorded drawdown breach", state)
	}
	state, err := e.updateRiskCheckpoint(110000, day.AddDate(0, 0, 1))
	if err != nil || !state.DrawdownHalted || !state.Halted {
		t.Fatal("risk checkpoint failed to persist the recovered entry halt", state, err)
	}
	checkpoint, err := LoadEngineState(path)
	if err != nil || checkpoint == nil || checkpoint.RiskState == nil || !checkpoint.RiskState.DrawdownHalted {
		t.Fatal("durable engine checkpoint lost the restored halt", checkpoint, err)
	}
	restarted := newEngine()
	if state := restarted.rk.Update(120000, day.AddDate(0, 0, 2)); !state.DrawdownHalted || restarted.rk.CanEnter(day.AddDate(0, 0, 2)).Allow {
		t.Fatal("second production restore erased the risk halt", state)
	}
	if b.buys != 0 || b.sells != 0 || b.cancels != 0 {
		t.Fatal("checkpoint/risk recovery mutated broker orders")
	}
}
