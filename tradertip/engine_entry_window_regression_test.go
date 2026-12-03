package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

func configuredWindowEngine(cfg EngineConfig) *Engine {
	return NewEngine(cfg, &fakeBroker{}, broker.NewJournal(""), risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
}

func TestEntryConfiguredWindowBoundaryAndTimeZone(t *testing.T) {
	open := time.Date(2027, 11, 16, 10, 5, 0, 0, risk.MSK)
	close := time.Date(2027, 11, 16, 18, 0, 0, 0, risk.MSK)
	for _, tc := range []struct {
		name  string
		at    time.Time
		allow bool
	}{
		{"before-open", open.Add(-6 * time.Minute), false}, {"one-nanosecond-before", open.Add(-time.Nanosecond), false},
		{"open-inclusive", open, true}, {"open-UTC", open.UTC(), true}, {"last-nanosecond", close.Add(-time.Nanosecond), true},
		{"cutoff-exclusive", close, false}, {"after-cutoff", close.Add(time.Hour), false}, {"cutoff-UTC", close.UTC(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := configuredWindowEngine(EngineConfig{LastEntryMinute: 1080, NoEntryFirstMin: 5})
			err := e.checkSubmissionSafety(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil, tc.at)
			if (err == nil) != tc.allow {
				t.Fatalf("configured entry window contradicted at %s: allow=%v error=%v", tc.at, tc.allow, err)
			}
			b := e.br.(*fakeBroker)
			if b.buys+b.sells+b.cancels != 0 || e.entryAttempts != 0 || e.entryCountSnapshot() != 0 {
				t.Fatal("time check changed execution")
			}
		})
	}
}

func TestEntryConfiguredWindowDisabledInvalidAndReductions(t *testing.T) {
	now := time.Date(2027, 11, 16, 23, 30, 0, 0, risk.MSK)
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	if err := configuredWindowEngine(EngineConfig{}).checkSubmissionSafety(a, nil, now); err != nil {
		t.Fatal("disabled window changed existing behavior", err)
	}
	for _, cfg := range []EngineConfig{{LastEntryMinute: -1}, {LastEntryMinute: 1440}, {NoEntryFirstMin: -1}, {NoEntryFirstMin: 841}} {
		if err := configuredWindowEngine(cfg).checkSubmissionSafety(a, nil, now); err == nil {
			t.Fatal("invalid window admitted entry", cfg.LastEntryMinute, cfg.NoEntryFirstMin)
		}
	}
	for _, held := range []int{10, -10} {
		e := configuredWindowEngine(EngineConfig{LastEntryMinute: 1080, NoEntryFirstMin: 5})
		e.ledger["A"] = &ledgerPos{qty: held, avg: 100, opened: 10}
		a := Action{Ticker: "A", IsBuy: held < 0, Cover: held < 0, Shares: 5, Price: 100}
		if err := e.checkSubmissionSafety(a, nil, now); err != nil {
			t.Fatal("entry window blocked a verified reduction", held, err)
		}
	}
}

func TestEntryConfiguredWindowClipsTransportLifetime(t *testing.T) {
	year := time.Now().Year() + 1
	cutoff := time.Date(year, 11, 16, 18, 0, 0, 0, risk.MSK)
	now := cutoff.Add(-100 * time.Millisecond)
	e := configuredWindowEngine(EngineConfig{LastEntryMinute: 1080, NoEntryFirstMin: 5})
	parent, stop := context.WithDeadline(context.Background(), now.Add(15*time.Second))
	defer stop()
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	child, cancel, err := e.submissionContextAt(parent, a, a.Price, 0, nil, now, now)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	got, ok := child.Deadline()
	if !ok || !got.Equal(cutoff) {
		t.Fatal("transport lifetime can cross configured entry deadline", got, cutoff)
	}
	if _, _, err := e.submissionContextAt(parent, a, a.Price, 0, nil, now, cutoff); err == nil {
		t.Fatal("new transport admitted at cutoff")
	}
	e.ledger["A"] = &ledgerPos{qty: 10, avg: 100, opened: 10}
	reduction := Action{Ticker: "A", Shares: 5, Price: 100}
	child2, cancel2, err := e.submissionContextAt(parent, reduction, reduction.Price, 10, nil, now, cutoff)
	if err != nil {
		t.Fatal("reduction transport was blocked", err)
	}
	defer cancel2()
	deadline2, _ := child2.Deadline()
	parentDeadline, _ := parent.Deadline()
	if !deadline2.Equal(parentDeadline) {
		t.Fatal("entry cutoff shortened reduction lifetime")
	}
}

func TestEntryConfiguredWindowLateRestrictionAfterDurableIntent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	b := &fakeBroker{}
	e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
	e.SetStatePath(path)
	seen := false
	ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() {
		seen = true
		e.mu.Lock()
		e.cfg.NoEntryFirstMin = 840
		e.mu.Unlock() // Closed for every minute of an MSK day.
	}}
	err := placeAtSubmissionCheckpoints(e, ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100})
	if err == nil || !seen || b.buys != 0 || !strings.Contains(err.Error(), "утренний гейт") {
		t.Fatal("late configured window bypassed", seen, b.buys, err)
	}
	pending, err := readPendingSubmissions(path + ".submissions.jsonl")
	if err != nil || len(pending) != 0 || e.entryAttempts != 1 || e.entryCountSnapshot() != 0 {
		t.Fatal("time veto changed intent/entry accounting")
	}
}

func TestEntryConfiguredWindowReadAfterLocalStateLock(t *testing.T) {
	e := configuredWindowEngine(EngineConfig{})
	entered := make(chan struct{})
	done := make(chan error, 1)
	late := time.Date(2027, 11, 16, 18, 0, 0, 0, risk.MSK)
	e.mu.Lock()
	go func() {
		close(entered)
		done <- e.checkEntryTimeWithClock("A", false, func() time.Time { return late })
	}()
	<-entered
	e.cfg.LastEntryMinute = 1080
	e.mu.Unlock()
	if err := <-done; err == nil {
		t.Fatal("shared boundary ignored configured window read under lock")
	}
}

func TestEntryConfiguredWindowAdvisoryMatchesBlockedEntryAndAllowsReduction(t *testing.T) {
	for _, reduction := range []bool{false, true} {
		b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 1000}, lot: 10}
		e := NewEngine(EngineConfig{NoEntryFirstMin: 840}, b, nil, risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
		side := "buy"
		if reduction {
			side = "sell"
			b.positions = []broker.Position{{Ticker: "A", Qty: 20, AvgPrice: 100}}
			e.ledger["A"] = &ledgerPos{qty: 20, avg: 100}
			e.agentOwned["A"] = true
		}
		d := &dashboard{br: b, eng: e, quotes: []Quote{{Ticker: "A", Price: 100}}}
		body, _ := json.Marshal(map[string]any{"ticker": "A", "side": side, "qty": 10})
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/agent/precheck", strings.NewReader(string(body)))
		wrapBodyPost(d.agentPrecheckBody)(w, r)
		var result struct {
			OK         bool `json:"ok"`
			ReadOnly   bool `json:"readOnly"`
			Authorized bool `json:"executionAuthorized"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.OK != reduction || !result.ReadOnly || result.Authorized {
			t.Fatal("advisory contradicts entry window or gains authority", reduction, w.Code, w.Body.String())
		}
		if !reduction && !strings.Contains(w.Body.String(), "утренний гейт") {
			t.Fatal("missing timing explanation")
		}
		if b.buys+b.sells+b.cancels != 0 {
			t.Fatal("advisory sent an order")
		}
	}
}
