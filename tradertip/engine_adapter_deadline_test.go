package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/intraday"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

type deadlineEngineBroker struct {
	*snapshotBroker
	t                           *testing.T
	path                        string
	legacy, contextual, effects int
	deadline                    time.Time
	refuse, uncertain           bool
}

func (b *deadlineEngineBroker) SubmitOrder(r broker.OrderRequest) (*broker.Order, error) {
	b.legacy++
	return b.response(r), nil
}

func (b *deadlineEngineBroker) response(r broker.OrderRequest) *broker.Order {
	b.effects++
	return &broker.Order{ID: "exchange-" + r.RequestID, Ticker: r.Ticker, IsBuy: r.IsBuy, Shares: r.Shares, Price: r.Limit, Status: broker.StatusWorking}
}

func (b *deadlineEngineBroker) SubmitOrderContext(ctx context.Context, r broker.OrderRequest) (*broker.Order, error) {
	b.contextual++
	events := readSubmissionEvents(b.t, b.path)
	if len(events) != 1 || events[0].Request == nil || *events[0].Request != r || events[0].ID != r.RequestID {
		b.t.Fatal("context changed the durably committed request")
	}
	d, ok := ctx.Deadline()
	if !ok {
		b.t.Fatal("adapter context has no evidence deadline")
	}
	b.deadline = d
	if b.refuse {
		return nil, context.DeadlineExceeded
	}
	if b.uncertain {
		b.effects++
		return nil, &broker.UncertainExecutionError{RequestID: r.RequestID, Cause: context.DeadlineExceeded}
	}
	return b.response(r), nil
}

func TestAdapterDeadlineEngineUsesEarliestEvidenceAndParentDeadline(t *testing.T) {
	for _, kind := range []string{"account", "quote", "parent", "signal"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			b := &deadlineEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path}
			e := recoveryEngine(t, path, b, nil)
			ctx := context.Background()
			want := b.snapshot.RetrievedAt.Add(broker.AccountSnapshotTTL)
			if kind == "quote" {
				b.quoteAt = time.Now().Add(-2*time.Minute + 3*time.Second)
				want = b.quoteAt.Add(2 * time.Minute)
			}
			if kind == "parent" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 3*time.Second)
				defer cancel()
				want, _ = ctx.Deadline()
			}
			at := time.Now()
			if kind == "signal" {
				at = at.Add(-trades.EntrySignalTTL + 3*time.Second)
				want = at.Add(trades.EntrySignalTTL)
			}
			a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, at)
			if err := e.place(ctx, a, nil); err != nil {
				t.Fatal(err)
			}
			if b.legacy != 0 || b.contextual != 1 || b.effects != 1 || b.deadline.IsZero() || b.deadline.After(want) || b.deadline.Before(want.Add(-time.Second)) {
				t.Fatalf("missing or extended evidence deadline: legacy=%d contextual=%d got=%s want<=%s", b.legacy, b.contextual, b.deadline, want)
			}
		})
	}
}

func TestAdapterDeadlineEngineDistinguishesUnsentFromUncertain(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "state.json")
		b := &deadlineEngineBroker{snapshotBroker: validSnapshotBroker(), t: t, path: path, refuse: !uncertain, uncertain: uncertain}
		e := recoveryEngine(t, path, b, nil)
		a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
		err := e.place(context.Background(), a, nil)
		if err == nil || b.contextual != 1 || b.legacy != 0 || e.entryCountSnapshot() != 0 || e.entryAttempts != 1 {
			t.Fatalf("context result misclassified: %v", err)
		}
		pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
		if readErr != nil || (len(pending) == 1) != uncertain || e.uncertainTickers["A"] != uncertain || b.effects != map[bool]int{false: 0, true: 1}[uncertain] {
			t.Fatal("wrong intent completion or duplicate effect", readErr)
		}
		var unknown *broker.UncertainExecutionError
		if errors.As(err, &unknown) != uncertain {
			t.Fatal("lost uncertain request classification")
		}
		restored := recoveryEngine(t, path, b, nil)
		restored.RestoreState()
		if restored.uncertainTickers["A"] != uncertain || restored.entryAttempts != 1 || restored.entryCountSnapshot() != 0 {
			t.Fatal("restart changed the submission outcome or budget")
		}
	}
}

func TestAdapterDeadlineDerivesClockAndSourceExpiryWithoutExtendingIt(t *testing.T) {
	for _, kind := range []string{"dependency", "policy-hour", "intraday-cutoff", "blackout"} {
		t.Run(kind, func(t *testing.T) {
			now := time.Date(2030, 11, 5, 12, 0, 0, 0, risk.MSK)
			if kind == "policy-hour" {
				now = time.Date(2030, 11, 5, 12, 59, 59, 0, risk.MSK)
			}
			if kind == "intraday-cutoff" {
				now = time.Date(2030, 11, 5, 22, 14, 59, 0, risk.MSK)
			}
			if kind == "blackout" {
				now = time.Date(2030, 11, 5, 23, 59, 59, 0, risk.MSK)
			}
			b := validSnapshotBroker()
			e := recoveryEngine(t, "", b, nil)
			if kind == "intraday-cutoff" {
				e.SetIntraday(intraday.New(intraday.DefaultConfig()))
			}
			if kind == "blackout" {
				e.rk = risk.New(risk.Config{TradeOnGap: true, Blackouts: []string{"2030-11-06"}})
			}
			a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
			want := now.Add(time.Second)
			market := &trades.EntryMarketData{BarBegin: now.Add(-time.Minute), ObservedAt: now, IntervalMinutes: 5}
			if kind == "dependency" {
				want = now.Add(2 * time.Second)
				market.Dependencies = []trades.EntryTimeframeObservation{{BarBegin: now.Add(-2 * time.Minute), ObservedAt: now.Add(-trades.EntrySignalTTL + 2*time.Second), IntervalMinutes: 1}}
			}
			if kind == "policy-hour" {
				a.PolicyID = strings.Repeat("b", 64)
				a.PolicyContextID = strings.Repeat("a", 64)
			}
			d, err := trades.SealEntryDecision(trades.EntryDecision{At: now, Ticker: "A", Buy: true, ReferencePrice: 100, Market: market, PolicyID: a.PolicyID, PolicyContextID: a.PolicyContextID})
			if err != nil {
				t.Fatal(err)
			}
			a.EntryDecision = d
			basis := &brokerEntryEvidence{startedAt: now, account: broker.AccountSnapshot{RetrievedAt: now}, quotes: []broker.Quote{{At: now}}}
			limit := a.Price
			if kind == "intraday-cutoff" {
				limit = 0
			} // market entry at the evening session boundary
			ctx, cancel, err := e.submissionContextAt(context.Background(), a, limit, 0, basis, now, now)
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			got, ok := ctx.Deadline()
			if !ok || !got.Equal(want) {
				t.Fatalf("deadline not clipped: %s got=%s want=%s", kind, got, want)
			}
		})
	}
}
