package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
)

func TestRiskCheckpointDoesNotPublishUnstoredPreopenBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	e := dailyRiskBudgetEngine(t, path, &fakeBroker{})
	now := time.Now()
	date := now.In(risk.MSK).Format(time.DateOnly)
	e.cfg.Proactive.BeginSession(date)
	e.cfg.Proactive.RecordAdmission(date, "SBER", nil, false)
	e.cfg.Proactive.ObserveCash(date, -4)
	before := e.cfg.Proactive.BudgetState()
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	backup := path + ".backup"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if state, err := e.updateRiskCheckpoint(10000, now); err == nil || state.DayStart != 10000 {
		t.Fatalf("expected failed storage of a valid valuation: %+v, %v", state, err)
	}
	if budget, reason := e.cfg.Proactive.BudgetStatus(); budget != before || reason == "" || !e.needsPreopenBudget(now) {
		t.Fatalf("failed checkpoint enabled the day's budget: %+v %q; retry=%v", budget, reason, e.needsPreopenBudget(now))
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, path); err != nil {
		t.Fatal(err)
	}
	if _, err := e.updateRiskCheckpoint(10000, now); err != nil {
		t.Fatal(err)
	}
	if budget, reason := e.cfg.Proactive.BudgetStatus(); budget != before || reason != "" || e.needsPreopenBudget(now) {
		t.Fatalf("successful retry did not publish the original budget and counters: %+v %q", budget, reason)
	}
	restored := dailyRiskBudgetEngine(t, path, &fakeBroker{})
	restored.RestoreState()
	if budget, reason := restored.cfg.Proactive.BudgetStatus(); budget != before || reason != "" || restored.needsPreopenBudget(now) {
		t.Fatalf("restart lost the durable basis or accounting: %+v %q", budget, reason)
	}
	if !restored.requiresReconciliation() {
		t.Fatal("successful risk checkpoint cleared the independent accounting hold")
	}
}

func (e *Engine) updateRiskCheckpoint(equity float64, now time.Time) (risk.State, error) {
	return e.updateRiskCheckpointWithClock(broker.AccountSnapshot{Equity: equity, RetrievedAt: now}, now, nil, func() time.Time { return now })
}

type staleRiskProbeBroker struct {
	*workflowTestBroker
	expires time.Time
}

func (b *staleRiskProbeBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	s, err := b.workflowTestBroker.AccountSnapshot()
	b.expires = time.Now().Add(300 * time.Millisecond)
	s.RetrievedAt = b.expires.Add(-broker.AccountSnapshotTTL)
	return s, err
}

func (b *staleRiskProbeBroker) WorkingOrders() ([]broker.Order, error) {
	time.Sleep(time.Until(b.expires.Add(10 * time.Millisecond)))
	return b.workflowTestBroker.WorkingOrders()
}

func TestRiskCheckpointIgnoresSnapshotExpiredWhileCheckingOrders(t *testing.T) {
	b := &staleRiskProbeBroker{workflowTestBroker: &workflowTestBroker{cash: 9800}}
	e := dailyRiskBudgetEngine(t, filepath.Join(t.TempDir(), "state.json"), b)
	e.cfg.MaxShare = .1
	now := time.Now()
	before, err := e.updateRiskCheckpoint(10000, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.checkBrokerAccountEvidenceContext(context.Background(), Action{Ticker: "SBER", Shares: 1, IsBuy: true, Price: 100}, false, positionObservationBasis{}); !errors.Is(err, broker.ErrAccountSnapshotStale) {
		t.Fatalf("preflight must reject the expired account evidence: %v", err)
	}
	after := e.RiskState()
	if after != before {
		t.Fatalf("expired snapshot mutated risk checkpoint: halted %v → %v, DayPnL %.4f → %.4f", before.Halted, after.Halted, before.DayPnL, after.DayPnL)
	}
	stored, err := LoadEngineState(e.statePath)
	if err != nil || stored.RiskState == nil || !risk.EqualObservedState(*stored.RiskState, before) {
		t.Fatalf("expired snapshot rewrote risk on disk: %v", err)
	}
}

func TestRiskCheckpointIgnoresSnapshotExpiredInTradingCycle(t *testing.T) {
	b := &staleRiskProbeBroker{workflowTestBroker: &workflowTestBroker{cash: 9800}}
	e := dailyRiskBudgetEngine(t, "", b)
	before, err := e.updateRiskCheckpoint(10000, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time {
		if !b.expires.IsZero() {
			time.Sleep(time.Until(b.expires.Add(10 * time.Millisecond)))
		}
		return time.Now()
	}
	e.cycleWithDecisionClock(context.Background(), workflowTestSource{}, nil, nil, 5, 2, 0, 0, clock)
	if b.expires.IsZero() || e.CycleObservation().State != "completed" {
		t.Fatal("fixture cycle did not reach the account and decision phases")
	}
	if after := e.RiskState(); after != before {
		t.Fatalf("expired cycle snapshot changed risk: before=%+v after=%+v", before, after)
	}
}

func TestRiskCheckpointRejectsClockFromPreviousMoscowDay(t *testing.T) {
	e := dailyRiskBudgetEngine(t, "", &fakeBroker{})
	midnight := time.Date(2026, 11, 19, 0, 0, 0, 0, risk.MSK)
	yesterday := midnight.Add(-time.Second)
	before, err := e.updateRiskCheckpoint(10000, yesterday)
	if err != nil {
		t.Fatal(err)
	}
	budget := e.cfg.Proactive.BudgetState()
	snapshot := broker.AccountSnapshot{Equity: 9800, RetrievedAt: midnight}
	clock := func() time.Time { return midnight }
	if _, err := e.updateRiskCheckpointWithClock(snapshot, yesterday, nil, clock); err == nil ||
		!strings.Contains(err.Error(), "risk decision belongs to a different Moscow date") {
		t.Fatalf("fresh equity from a new day entered the prior day's decision: %v", err)
	}
	if e.RiskState() != before || e.cfg.Proactive.BudgetState() != budget {
		t.Fatal("rejected update mutated risk or the proactive budget")
	}
	state, err := e.updateRiskCheckpointWithClock(snapshot, midnight, nil, clock)
	if err != nil || state.DayStart != 9800 || !state.Day.Equal(midnight) {
		t.Fatalf("new day's baseline not established: %+v, %v", state, err)
	}
}

func TestRiskCheckpointChecksSnapshotAfterAcquiringState(t *testing.T) {
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, risk.MSK)
	for _, tc := range []struct {
		name        string
		retrievedAt time.Time
		lockedAt    time.Time
		stale       bool
	}{
		{"snapshot expires", day.Add(9 * time.Hour), day.Add(9*time.Hour + broker.AccountSnapshotTTL + time.Nanosecond), true},
		{"Moscow date rolls over", day.Add(24*time.Hour - time.Second), day.Add(24 * time.Hour), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			e := dailyRiskBudgetEngine(t, path, &fakeBroker{})
			e.cfg.Proactive.BeginSession(day.Format(time.DateOnly))
			before, err := e.updateRiskCheckpoint(10000, tc.retrievedAt)
			if err != nil {
				t.Fatal(err)
			}
			budget := e.cfg.Proactive.BudgetState()
			stored, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// Model the time spent obtaining the state lock without a real sleep.
			clock := func() time.Time {
				if e.mu.TryLock() {
					e.mu.Unlock()
					return tc.retrievedAt
				}
				return tc.lockedAt
			}
			snapshot := broker.AccountSnapshot{Equity: 9500, RetrievedAt: tc.retrievedAt}
			_, err = e.updateRiskCheckpointWithClock(snapshot, tc.retrievedAt, nil, clock)
			if tc.stale {
				if !errors.Is(err, broker.ErrAccountSnapshotStale) {
					t.Fatalf("expired snapshot must be rejected at the state lock: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "account snapshot belongs to a different Moscow date") {
				t.Fatalf("prior-day snapshot must be rejected at the state lock: %v", err)
			}
			if e.RiskState() != before || e.cfg.Proactive.BudgetState() != budget {
				t.Fatal("rejected valuation changed the risk state or the proactive budget")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(stored, after) {
				t.Fatalf("rejected valuation changed the stored checkpoint: %v", err)
			}
			snapshot.RetrievedAt = tc.lockedAt
			state, err := e.updateRiskCheckpointWithClock(snapshot, tc.lockedAt, nil, clock)
			if err != nil || state == before {
				t.Fatalf("fresh account data should update the checkpoint: %+v, %v", state, err)
			}
		})
	}
}
