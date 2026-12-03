package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/risk"
)

func submissionTimeEngine(cfg risk.Config) *Engine {
	return NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), risk.New(cfg), execution.CostModel{}, false)
}

func TestSubmissionTimeExecutionFixturePreservesFinancialRiskAndExplicitCalendar(t *testing.T) {
	e := newExecutionTestEngine(EngineConfig{}, &fakeBroker{}, nil, nil, execution.CostModel{}, false)
	got := e.rk.Config()
	if !got.TradeOnGap {
		t.Fatal("execution fixture still depends on wall-clock market hours")
	}
	got.TradeOnGap = false
	if !reflect.DeepEqual(got, risk.DefaultConfig()) {
		t.Fatal("execution fixture changed financial defaults")
	}
	explicit := risk.New(risk.Config{Blackouts: []string{"2026-11-05"}})
	e = newExecutionTestEngine(EngineConfig{}, &fakeBroker{}, nil, explicit, execution.CostModel{}, false)
	if e.rk != explicit || e.rk.Config().TradeOnGap || e.rk.CanEnter(time.Date(2026, 11, 5, 12, 0, 0, 0, risk.MSK)).Allow {
		t.Fatal("execution fixture weakened an explicit calendar")
	}
}

func TestSubmissionTimeBoundaryRejectsClosedSessionAndBlackout(t *testing.T) {
	open := time.Date(2026, 11, 5, 12, 0, 0, 0, risk.MSK)
	for _, tc := range []struct {
		name      string
		now       time.Time
		gap       bool
		blackouts []string
		want      string
	}{
		{"before-open", open.Add(-3 * time.Hour), false, nil, "рынок закрыт"},
		{"after-close", open.Add(11 * time.Hour), false, nil, "рынок закрыт"},
		{"weekend", open.AddDate(0, 0, 2), false, nil, "рынок закрыт"},
		{"blackout", open, false, []string{"2026-11-05"}, "чёрная дата"},
		{"gap-never-bypasses-blackout", open.Add(11 * time.Hour), true, []string{"2026-11-05"}, "чёрная дата"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := submissionTimeEngine(risk.Config{TradeOnGap: tc.gap, Blackouts: tc.blackouts})
			err := e.checkSubmissionSafety(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil, tc.now)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("time veto bypassed: %v", err)
			}
		})
	}
}

func TestSubmissionTimeBoundaryHonorsIntradayCutoff(t *testing.T) {
	e := submissionTimeEngine(risk.Config{TradeOnGap: true})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	for _, clock := range []struct {
		hour, minute int
		allow        bool
	}{
		{22, 14, true}, {22, 15, false}, {22, 30, false}, {23, 0, false},
	} {
		now := time.Date(2026, 11, 5, clock.hour, clock.minute, 0, 0, risk.MSK)
		err := e.checkSubmissionSafety(a, nil, now)
		if (err == nil) != clock.allow {
			t.Errorf("%02d:%02d allowed=%v: %v", clock.hour, clock.minute, clock.allow, err)
		}
	}
}

func TestSubmissionTimeBoundaryHonorsLossAndRejectionPauses(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, risk.MSK)
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	for _, kind := range []string{"after-loss", "backward-clock", "broker-rejection"} {
		t.Run(kind, func(t *testing.T) {
			e := submissionTimeEngine(risk.Config{TradeOnGap: true})
			switch kind {
			case "after-loss":
				e.cfg.AfterLossCooldown = 10 * time.Minute
				e.lastLoss["A"] = now.Add(-time.Minute)
			case "backward-clock":
				e.cfg.AfterLossCooldown = 10 * time.Minute
				e.lastLoss["A"] = now.Add(time.Minute)
			case "broker-rejection":
				e.entryDenied["A"] = now.Add(time.Minute)
			}
			if err := e.checkSubmissionSafety(a, nil, now); err == nil {
				t.Fatal("entry pause bypassed")
			}
			if err := e.checkSubmissionSafety(a, nil, now.Add(11*time.Minute)); err != nil {
				t.Fatal("elapsed pause still blocked entry:", err)
			}
		})
	}
}

func TestSubmissionTimeBoundaryPermitsVerifiedReduction(t *testing.T) {
	now := time.Date(2026, 11, 7, 23, 0, 0, 0, risk.MSK)
	for _, held := range []int{10, -10} {
		e := submissionTimeEngine(risk.Config{Blackouts: []string{"2026-11-07"}})
		e.SetIntraday(intraday.New(intraday.DefaultConfig()))
		e.cfg.AfterLossCooldown = time.Hour
		e.lastLoss["A"], e.entryDenied["A"] = now, now.Add(time.Hour)
		e.ledger["A"] = &ledgerPos{qty: held, opened: 10, avg: 100}
		a := Action{Ticker: "A", IsBuy: held < 0, Cover: held < 0, Shares: 5, Price: 100}
		if err := e.checkSubmissionSafety(a, nil, now); err != nil {
			t.Fatal("entry time veto blocked reduction:", err)
		}
	}
}

func TestSubmissionTimeVetoIsCheckedAgainAfterDurableIntent(t *testing.T) {
	for _, kind := range []string{"blackout", "intraday", "after-loss", "broker-rejection"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			b := &fakeBroker{}
			e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
			e.SetStatePath(path)
			a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
			seen := false
			ctx := &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: func() {
				seen = true
				switch kind {
				case "blackout":
					e.rk = risk.New(risk.Config{TradeOnGap: true, Blackouts: []string{time.Now().In(risk.MSK).Format("2006-01-02")}})
				case "intraday":
					// A deliberately closed synthetic session at every wall-clock time.
					e.SetIntraday(intraday.New(intraday.Config{Enabled: true, EntryCutoff: 24 * time.Hour}))
				case "after-loss":
					e.mu.Lock()
					e.cfg.AfterLossCooldown = time.Hour
					e.lastLoss["A"] = time.Now()
					e.mu.Unlock()
				case "broker-rejection":
					e.denyEntry("A")
				}
			}}
			if err := placeAtSubmissionCheckpoints(e, ctx, a); err == nil || !seen || b.buys != 0 {
				t.Fatalf("late time veto reached broker: seen=%v buys=%d err=%v", seen, b.buys, err)
			}
			pending, err := readPendingSubmissions(path + ".submissions.jsonl")
			if err != nil || len(pending) != 0 || e.entryAttempts != 1 || e.entryCountSnapshot() != 0 {
				t.Fatal("late veto broke intent or attempt accounting")
			}
		})
	}
}

type afterValidationContext struct {
	context.Context
	path            string
	checkpoints     int
	afterValidation func()
}

func (c *afterValidationContext) Err() error {
	if _, err := os.Stat(c.path + ".submissions.jsonl"); err == nil {
		c.checkpoints++
		if c.checkpoints == 2 {
			c.afterValidation()
		}
	}
	return c.Context.Err()
}

func TestSubmissionTimeRechecksAfterOtherValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	b := &fakeBroker{}
	e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
	e.SetStatePath(path)
	ctx := &afterValidationContext{Context: context.Background(), path: path, afterValidation: func() {
		e.denyEntry("A")
	}}
	err := placeAtSubmissionCheckpoints(e, ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100})
	if err == nil || b.buys != 0 || ctx.checkpoints < 2 {
		t.Fatalf("time veto arising during other validation was missed: err=%v buys=%d checkpoints=%d", err, b.buys, ctx.checkpoints)
	}
}
