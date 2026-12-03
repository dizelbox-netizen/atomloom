package proactive

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestProactiveBudgetCheckpointJSONRequiresEveryField(t *testing.T) {
	good := `{"version":1,"date":"2026-11-10","entries":2,"pnl":-50,"previousDayPnl":0,"unknown":false}`
	var state BudgetState
	if err := json.Unmarshal([]byte(good), &state); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(good), &fields); err != nil {
		t.Fatal(err)
	}
	for key, value := range fields {
		delete(fields, key)
		raw, _ := json.Marshal(fields)
		if json.Unmarshal(raw, &state) == nil {
			t.Fatal("missing field became zero", key)
		}
		fields[key] = json.RawMessage("null")
		raw, _ = json.Marshal(fields)
		if json.Unmarshal(raw, &state) == nil {
			t.Fatal("null field became zero", key)
		}
		fields[key] = value
	}
	for _, bad := range []string{`null`, `{}`, `{"version":1,"date":"2026-11-10","entries":2,"pnl":-50,"pnl":0,"previousDayPnl":0,"unknown":false}`} {
		if json.Unmarshal([]byte(bad), &state) == nil {
			t.Fatal("malformed budget accepted", bad)
		}
	}
}

func TestProactiveBudgetSessionRolloverIsIdempotent(t *testing.T) {
	c := NewIsolated(Cfg{MaxTradesPerDay: 1})
	c.BeginSession("2026-11-09")
	c.ObserveCash("2026-11-09", -40)
	c.ObserveCash("2026-11-10", -1)
	c.RecordAdmission("2026-11-10", "A", nil, true)
	c.BeginSession("2026-11-10")
	s := c.BudgetState()
	if s.PnL != -1 || s.PreviousDayPnL != -40 || s.Entries != 1 || s.Unknown {
		t.Fatalf("rollover erased new-session execution: %+v", s)
	}
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("quota erased")
	}
	c.BeginSession("2026-11-11")
	if s := c.BudgetState(); s.PnL != 0 || s.PreviousDayPnL != -1 || s.Entries != 0 {
		t.Fatal(s)
	}
}

func TestProactiveBudgetLateOrNonfiniteCashFailsClosed(t *testing.T) {
	for _, event := range []struct {
		date  string
		delta float64
	}{
		{"2026-11-09", 100}, {"invalid", -10}, {"2026-11-10", math.NaN()}, {"2026-11-10", math.Inf(1)},
	} {
		c := NewIsolated(Cfg{})
		c.BeginSession("2026-11-10")
		c.ObserveCash("2026-11-10", -3)
		c.ObserveCash(event.date, event.delta)
		if ok, _ := c.EntryBudgetAllowed(); ok {
			t.Fatal("unknown cash authorized entry", event)
		}
		if s := c.BudgetState(); !s.Unknown || s.Date != "2026-11-10" || s.PnL != -3 {
			t.Fatal(s)
		}
	}
}

func TestProactiveBudgetRestoreDoesNotImportLimits(t *testing.T) {
	s := BudgetState{Version: 1, Date: "2026-11-10", Entries: 2, PnL: -51, PreviousDayPnL: -30}
	c := NewIsolated(Cfg{MaxTradesPerDay: 5})
	c.SetBudget(.005, 10000)
	if err := c.RestoreBudget(&s, s.Date); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.BudgetState(), s) {
		t.Fatal(c.BudgetState())
	}
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("restored loss did not exhaust configured limit")
	}
	s.PnL = 9999
	if c.BudgetState().PnL != -51 {
		t.Fatal("restored state aliases input")
	}
	c.BeginSession("2026-11-11")
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("day rollover borrowed the preceding session's equity")
	}
	c.SetSessionBudget("2026-11-11", .005, 10000)
	if ok, _ := c.EntryBudgetAllowed(); !ok {
		t.Fatal("next day with a fresh valuation did not reset")
	}
	c.ObserveCash("2026-11-11", -50)
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("restore lost current limits")
	}
}

func TestProactiveBudgetUnknownSurvivesRuntimeAndCheckpoint(t *testing.T) {
	c := NewIsolated(Cfg{})
	if err := c.RestoreBudget(nil, "2026-11-10"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("legacy absence granted budget")
	}
	c.ObserveCash("2026-11-10", 100)
	snapshot, err := c.TrySnapshotRuntime()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseRuntime(snapshot.Artifact())
	if err != nil {
		t.Fatal(err)
	}
	r, err := parsed.Restore()
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.EntryBudgetAllowed(); ok {
		t.Fatal("runtime restore erased unknown budget")
	}
	budget := r.BudgetState()
	d := NewIsolated(Cfg{})
	if err := d.RestoreBudget(&budget, budget.Date); err != nil {
		t.Fatal(err)
	}
	if ok, _ := d.EntryBudgetAllowed(); ok {
		t.Fatal("checkpoint erased unknown budget")
	}
	d.BeginSession("2026-11-11")
	if d.BudgetState().PreviousDayPnL != 0 {
		t.Fatal("unknown profit entered next-day feedback")
	}
}

func TestProactiveBudgetInvalidRestoreFailsClosed(t *testing.T) {
	for _, s := range []BudgetState{
		{Version: 2, Date: "2026-11-10"}, {Version: 1, Date: "2026-02-30"},
		{Version: 1, Date: "2026-11-10", Entries: -1}, {Version: 1, Date: "2026-11-10", PnL: math.NaN()},
		{Version: 1, Date: "2026-11-11"},
	} {
		c := NewIsolated(Cfg{})
		if err := c.RestoreBudget(&s, "2026-11-10"); err == nil {
			t.Fatal("invalid restore accepted", s)
		}
		if ok, _ := c.EntryBudgetAllowed(); ok {
			t.Fatal("failed restore granted entry", s)
		}
	}
}

func TestProactiveBudgetManualAdmissionSharesQuotaWithoutStrategyLearning(t *testing.T) {
	c := NewIsolated(Cfg{MaxTradesPerDay: 1})
	c.RecordAdmission("2026-11-10", "A", nil, false)
	if c.BudgetState().Entries != 1 || c.Stats().Approved != 0 {
		t.Fatal("manual attribution incorrect")
	}
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("manual entry bypassed quota")
	}
}

func TestProactiveBudgetNeedsCurrentEquityAfterDayRollover(t *testing.T) {
	c := NewIsolated(Cfg{MaxTradesPerDay: 2})
	c.SetSessionBudget("2026-11-18", .005, 10000)
	c.RecordAdmission("2026-11-18", "A", nil, false)
	c.ObserveCash("2026-11-18", -25)
	c.BeginSession("2026-11-19")
	if state, reason := c.BudgetStatus(); state.Date != "2026-11-19" || state.PreviousDayPnL != -25 ||
		state.Entries != 0 || state.PnL != 0 || reason != "нет подтверждённой оценки капитала для дневного лимита убытка" {
		t.Fatalf("rollover used yesterday's equity or lost accounting: %+v, %q", state, reason)
	}
	c.RecordAdmission("2026-11-19", "A", nil, false)
	c.ObserveCash("2026-11-19", -20)
	c.SetSessionBudget("2026-11-19", .005, 8000)
	if state, reason := c.BudgetStatus(); state.Entries != 1 || state.PnL != -20 || reason != "" {
		t.Fatalf("fresh equity did not establish the budget without erasing events: %+v, %q", state, reason)
	}
}
