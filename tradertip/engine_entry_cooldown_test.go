package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/strategy"
)

func TestEntryCooldownSharedBoundary(t *testing.T) {
	now := time.Date(2027, 11, 16, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name         string
		pause        time.Duration
		last         time.Time
		known, allow bool
	}{
		{"recent", 10 * time.Minute, now.Add(-time.Minute), true, false},
		{"last_nanosecond", 10 * time.Minute, now.Add(-10*time.Minute + time.Nanosecond), true, false},
		{"exact_boundary", 10 * time.Minute, now.Add(-10 * time.Minute), true, true},
		{"elapsed", 10 * time.Minute, now.Add(-11 * time.Minute), true, true},
		{"future_clock", 10 * time.Minute, now.Add(time.Minute), true, false},
		{"missing_timestamp", 10 * time.Minute, time.Time{}, true, false},
		{"no_previous_entry", 10 * time.Minute, time.Time{}, false, true},
		{"disabled", 0, now, true, true},
		{"invalid_duration", -time.Minute, now.Add(-time.Hour), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := configuredWindowEngine(EngineConfig{Cooldown: tc.pause})
			if tc.known {
				e.lastTrade["A"] = tc.last
			}
			err := e.checkSubmissionSafety(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil, now)
			if (err == nil) != tc.allow {
				t.Fatalf("configured cooldown contradicted: allow=%v error=%v", tc.allow, err)
			}
			if !tc.allow && !strings.Contains(err.Error(), "cooldown") {
				t.Fatal("wrong refusal", err)
			}
			b := e.br.(*fakeBroker)
			if b.buys+b.sells+b.cancels != 0 || e.entryAttempts != 0 {
				t.Fatal("eligibility check changed execution")
			}
		})
	}
}

func TestEntryCooldownScopedAndReduceOnly(t *testing.T) {
	now := time.Now()
	for _, held := range []int{10, -10} {
		e := configuredWindowEngine(EngineConfig{Cooldown: time.Hour})
		e.lastTrade["A"] = now
		if err := e.checkSubmissionSafety(Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}, nil, now); err != nil {
			t.Fatal("ticker cooldown leaked", err)
		}
		e.ledger["A"] = &ledgerPos{qty: held, avg: 100, opened: 10}
		a := Action{Ticker: "A", IsBuy: held < 0, Cover: held < 0, Shares: 5, Price: 100}
		if err := e.checkSubmissionSafety(a, nil, now); err != nil {
			t.Fatal("cooldown blocked reduction", err)
		}
	}
}

func TestEntryCooldownAdvisoryCannotBypass(t *testing.T) {
	b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 10000}, lot: 1}
	e := newExecutionTestEngine(EngineConfig{Cooldown: time.Hour}, b, nil, nil, execution.CostModel{}, false)
	e.lastTrade["A"] = time.Now()
	d := &dashboard{br: b, eng: e, quotes: []Quote{{Ticker: "A", Price: 100}}}
	v, err := d.agentPrecheckBody(context.Background(), []byte(`{"ticker":"A","side":"buy","qty":10}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if v.(map[string]any)["ok"] != false || !strings.Contains(string(raw), "cooldown") {
		t.Fatal("advisory admits early reentry", string(raw))
	}
	if b.buys+b.sells+b.cancels != 0 {
		t.Fatal("advisory sent order")
	}
}

func TestEntryCooldownLateFillAfterIntent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	b := &fakeBroker{}
	e := newExecutionTestEngine(EngineConfig{Cooldown: time.Hour}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.SetStatePath(path)
	seen := false
	ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() {
		seen = true
		e.mu.Lock()
		e.lastTrade["A"] = time.Now()
		e.mu.Unlock()
	}}
	err := placeAtSubmissionCheckpoints(e, ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100})
	if err == nil || !seen || b.buys != 0 || !strings.Contains(err.Error(), "cooldown") {
		t.Fatal("post-intent cooldown bypassed", seen, b.buys, err)
	}
	pending, err := readPendingSubmissions(path + ".submissions.jsonl")
	if err != nil || len(pending) != 0 || e.entryAttempts != 1 || e.entryCountSnapshot() != 0 {
		t.Fatal("late veto broke reservation accounting")
	}
}

func TestEntryCooldownImmediatePartialSurvivesRestart(t *testing.T) {
	b := &partialBuyBroker{}
	e := newExecutionTestEngine(EngineConfig{Cooldown: time.Hour}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	path := filepath.Join(t.TempDir(), "state.json")
	e.SetStatePath(path)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	stamp, ok := e.lastTrade["A"]
	if !ok || stamp.IsZero() || e.ledger["A"].qty != 5 {
		t.Fatal("partial entry did not start cooldown", ok, stamp)
	}
	r := newExecutionTestEngine(e.cfg, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	r.SetStatePath(path)
	r.RestoreState()
	if !r.lastTrade["A"].Equal(stamp) {
		t.Fatal("restart forgot partial-entry cooldown")
	}
	// Canceling the remainder cannot erase the timestamp of an actual fill.
	if err := r.checkEntryTime("A", stamp.Add(time.Minute)); err == nil {
		t.Fatal("restart bypassed cooldown")
	}
}

type cooldownObservationBroker struct {
	fakeBroker
	state broker.OrderState
}

func (b *cooldownObservationBroker) OrderState(string) (*broker.OrderState, error) {
	v := b.state
	return &v, nil
}

func TestEntryCooldownObservedPartialAndRepeatedRead(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		t.Run(map[bool]string{false: "partial", true: "canceled_partial"}[terminal], func(t *testing.T) {
			b := &cooldownObservationBroker{state: broker.OrderState{Status: broker.StatusPartial, FilledShares: 5, Price: 100}}
			if terminal {
				b.state.Status = "отменена"
			}
			e := newExecutionTestEngine(EngineConfig{Cooldown: time.Hour}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
			addWorking(e, "p1", "A", true, 10, 100)
			e.refreshWorking(context.Background())
			if at, ok := e.lastTrade["A"]; !ok || at.IsZero() {
				t.Fatal("observed entry fill did not start cooldown")
			}
			stamp := time.Now().Add(-time.Minute)
			e.lastTrade["A"] = stamp
			e.refreshWorking(context.Background())
			if !e.lastTrade["A"].Equal(stamp) {
				t.Fatal("same execution observation restarted cooldown")
			}
			if e.ledger["A"].qty != 5 {
				t.Fatal("duplicate observation changed position")
			}
		})
	}
}

func TestEntryCooldownZeroIncrementDoesNotRestart(t *testing.T) {
	b := &cooldownObservationBroker{state: broker.OrderState{Status: broker.StatusFilled, FilledShares: 10, Price: 100}}
	e := newExecutionTestEngine(EngineConfig{Cooldown: time.Hour}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	addWorking(e, "p1", "A", true, 10, 100)
	e.pending[0].Filled, e.pending[0].FilledNotional = 10, 1000
	e.ledger["A"] = &ledgerPos{qty: 10, avg: 100, opened: 10}
	stamp := time.Now().Add(-time.Minute)
	e.lastTrade["A"] = stamp
	e.refreshWorking(context.Background())
	if !e.lastTrade["A"].Equal(stamp) {
		t.Fatal("terminal status without new fill restarted cooldown")
	}
}

func TestEntryCooldownStrategyReentryDoesNotOverride(t *testing.T) {
	now := time.Now()
	q := mkQuote("A", 100, 0, 0, strategy.Buy)
	q.ReentryAbove = 99
	last := map[string]time.Time{"A": now.Add(-time.Minute)}
	cfg := EngineConfig{Cooldown: 10 * time.Minute, MaxShare: .2}
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), last, now, nil, nil, 0, nil, nil, nil); len(acts) != 0 {
		t.Fatal("profitable-exit signal bypassed configured frequency limit", acts)
	}
	last["A"] = now.Add(-10 * time.Minute)
	if acts := decide(cfg, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), last, now, nil, nil, 0, nil, nil, nil); len(acts) != 1 {
		t.Fatal("elapsed cooldown prevents otherwise eligible reentry", acts)
	}
}

func TestEntryCooldownStatusExplainsLocalPause(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pause time.Duration
		last  time.Time
		code  string
	}{
		{"active", time.Hour, time.Now(), "ENTRY_COOLDOWN_ACTIVE"},
		{"future", time.Hour, time.Now().Add(time.Hour), "ENTRY_COOLDOWN_ACTIVE"},
		{"unknown", time.Hour, time.Time{}, "ENTRY_COOLDOWN_UNKNOWN"},
		{"invalid", -time.Hour, time.Now(), "ENTRY_COOLDOWN_INVALID"},
		{"elapsed", time.Hour, time.Now().Add(-2 * time.Hour), ""},
		{"disabled", 0, time.Now(), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := configuredWindowEngine(EngineConfig{Cooldown: tc.pause})
			e.lastTrade["A"] = tc.last
			d := &dashboard{eng: e, br: e.br}
			v := d.executionStatus()
			if v.ExecutionAuthorized || !v.ReadOnly {
				t.Fatal("status gained execution authority")
			}
			if tc.code == "" {
				if v.TotalRestrictions != 0 {
					t.Fatal("elapsed or disabled pause shown as blocked", v)
				}
				return
			}
			if v.Status != "BLOCKED" || len(v.Restrictions) != 1 || v.Restrictions[0].Code != tc.code {
				t.Fatal("local pause missing", v)
			}
			if tc.name != "invalid" && v.Restrictions[0].Scope != "A" {
				t.Fatal("ticker scope lost", v)
			}
		})
	}
}
