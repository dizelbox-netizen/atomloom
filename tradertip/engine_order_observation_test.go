package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"tradertip/internal/broker"
)

func TestOrderObservationKeepsLastVerifiedState(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		filled       int
	}{
		{"canceled cumulative decreased", statusCanceled, 3},
		{"filled without full quantity", broker.StatusFilled, 6},
		{"filled with missing quantity", broker.StatusFilled, 0},
		{"unknown status", "future-status", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &cancelStateBroker{state: &broker.OrderState{Status: tc.status, FilledShares: tc.filled, Price: 100}}
			e := recoveryEngine(t, path, b, nil)
			e.ledger["A"] = &ledgerPos{qty: 5, opened: 5, avg: 100}
			addWorking(e, "partial", "A", true, 10, 100)
			p := e.pending[0]
			p.Status = statusPartial
			p.Filled = 5
			p.FilledNotional = 500
			e.saveState()
			e.refreshWorking(context.Background())
			if p.Status != statusPartial || p.Filled != 5 || e.ledger["A"].qty != 5 {
				t.Fatalf("invalid observation replaced known accounting: pending=%+v ledger=%+v", p, e.ledger["A"])
			}
			e.saveState()
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if len(r.pending) != 1 || r.pending[0].Filled != 5 {
				t.Fatal("restart lost unresolved order")
			}
			if err := r.checkAccountingOrder(Action{Ticker: "A", Shares: 5, Price: 100}); err == nil {
				t.Fatal("inconsistent outcome permits another reduction")
			}
		})
	}
}

type malformedSubmissionBroker struct {
	fakeBroker
	response *broker.Order
}

func (b *malformedSubmissionBroker) Buy(string, int, float64) (*broker.Order, error) {
	b.buys++
	return b.response, nil
}

func TestOrderObservationMalformedSubmissionRemainsUncertain(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response *broker.Order
	}{
		{"nil", nil},
		{"unknown status", &broker.Order{ID: "external", Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Status: "future-status"}},
		{"missing ID", &broker.Order{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}},
		{"missing fill", &broker.Order{ID: "external", Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusFilled}},
		{"contradictory rejection", &broker.Order{ID: "external", Ticker: "A", IsBuy: true, Shares: 10, FilledShares: 3, Price: 100, Status: broker.StatusRejected}},
		{"wrong instrument", &broker.Order{ID: "external", Ticker: "B", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}},
		{"wrong direction", &broker.Order{ID: "external", Ticker: "A", IsBuy: false, Shares: 10, Price: 100, Status: broker.StatusWorking}},
		{"wrong requested quantity", &broker.Order{ID: "external", Ticker: "A", IsBuy: true, Shares: 20, Price: 100, Status: broker.StatusWorking}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &malformedSubmissionBroker{response: tc.response}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, b, nil)
			a := Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}
			if err := e.place(context.Background(), a, nil); err == nil {
				t.Fatal("successful transport treated as known order outcome")
			}
			pending, err := readPendingSubmissions(path + ".submissions.jsonl")
			if err != nil || len(pending) != 1 {
				t.Fatalf("unknown submission marked complete: %v %v", pending, err)
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if err := r.place(context.Background(), a, nil); err == nil || b.buys != 1 {
				t.Fatal("uncertain submission retried after restart")
			}
		})
	}
}

type observationSyncBroker struct {
	fakeBroker
	workingErr      error
	workingCalls    int
	positionsErr    error
	entered, resume chan struct{}
}

func (b *observationSyncBroker) WorkingOrders() ([]broker.Order, error) {
	b.workingCalls++
	if b.entered != nil {
		close(b.entered)
		<-b.resume
	}
	return b.working, b.workingErr
}

func (b *observationSyncBroker) Positions() ([]broker.Position, error) {
	return b.positions, b.positionsErr
}

func (b *observationSyncBroker) OrderStatus(id string) (string, error) {
	for _, order := range b.working {
		if order.ID == id {
			return order.Status, nil
		}
	}
	return "", errors.New("order not found")
}

func TestOrderObservationStartupReadFailureBlocksUnverifiedReduction(t *testing.T) {
	b := &observationSyncBroker{workingErr: errors.New("order list unavailable")}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.saveState()
	if err := e.SyncWorking(context.Background()); err == nil {
		t.Fatal("missing list accepted")
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if err := r.checkAccountingOrder(Action{Ticker: "A", Shares: 10, Price: 100}); err == nil {
		t.Fatal("startup with unknown external orders allows duplicate exit")
	}
}

func TestOrderObservationTemporaryStartupReadRecoversInCycle(t *testing.T) {
	for _, independent := range []bool{false, true} {
		t.Run(strconv.FormatBool(independent), func(t *testing.T) {
			b := &exitPreflightBroker{snapshotBroker: validSnapshotBroker(), workingErr: status.Error(codes.Unavailable, "DNS timed out before listing orders")}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, b, nil)
			e.saveState()
			if independent {
				e.mu.Lock()
				e.uncertainExecutionLocked("A", "independent lost submission response")
				e.mu.Unlock()
			}
			ctx := context.Background()
			if err := e.SyncWorking(ctx); status.Code(err) != codes.Unavailable || !e.requiresReconciliation() {
				t.Fatal("missing working list did not block execution", err)
			}
			a := Action{Ticker: "A", Shares: 1, IsBuy: true, Price: 100}
			if err := e.checkAccountingOrder(a); !errors.Is(err, errWorkingOrderSyncPending) {
				t.Fatal("new order could bypass incomplete startup synchronization", err)
			}
			basis := &brokerEntryEvidence{preflight: new(entryPreflightObservation)}
			if err := e.checkAccountingOrderEvidence(a, basis, "preflight"); !errors.Is(err, errWorkingOrderSyncPending) {
				t.Fatal("accounting evidence did not deny incomplete startup synchronization", err)
			}
			if code, _ := e.agentAccountingPreview(a); code != "working_order_sync_pending" {
				t.Fatal("precheck did not report incomplete startup synchronization", code)
			}
			if _, err := e.readReconciledAccount(ctx); err == nil || b.workingReads != 2 {
				t.Fatalf("pending startup sync did not retry before account processing: %d, %v", b.workingReads, err)
			}
			b.workingErr = nil
			if _, err := e.readReconciledAccount(ctx); err != nil || b.workingReads != 3 {
				t.Fatalf("broker recovery did not complete synchronization: %d, %v", b.workingReads, err)
			}
			if e.requiresReconciliation() != independent || (e.checkAccountingOrder(a) != nil) != independent {
				t.Fatal("successful read kept a transient block or cleared the separate incident")
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if r.requiresReconciliation() != independent || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("restart resurrected a transient incident or an order was sent")
			}
		})
	}
}

func TestOrderObservationSyncRejectsWholeMalformedList(t *testing.T) {
	for _, kind := range []string{"unknown status", "missing ID", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			one := broker.Order{ID: "one", Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}
			two := one
			two.ID = "two"
			switch kind {
			case "unknown status":
				two.Status = "future-status"
			case "missing ID":
				two.ID = ""
			case "duplicate":
				two.ID = one.ID
			}
			b := &observationSyncBroker{fakeBroker: fakeBroker{working: []broker.Order{one, two}}}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
			if err := e.SyncWorking(context.Background()); err == nil {
				t.Fatal("malformed list adopted")
			}
			if len(e.pending) != 0 {
				t.Fatal("partial list adopted before validation finished")
			}
			if err := e.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}); err == nil {
				t.Fatal("incomplete reserves permit new entry")
			}
		})
	}
}

func TestOrderObservationCanceledSyncDoesNotReadBroker(t *testing.T) {
	b := &observationSyncBroker{}
	e := recoveryEngine(t, "", b, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.SyncWorking(ctx); !errors.Is(err, context.Canceled) || b.workingCalls != 0 {
		t.Fatalf("canceled sync still reads broker: %v %d", err, b.workingCalls)
	}
}

func TestOrderObservationInvalidEvidenceSurvivesWithoutChangingLedger(t *testing.T) {
	for _, final := range []bool{false, true} {
		for _, tc := range []struct {
			name  string
			state broker.OrderState
		}{
			{"overfill", broker.OrderState{Status: statusFilled, FilledShares: 11, Price: 100}},
			{"negative fill", broker.OrderState{Status: statusCanceled, FilledShares: -1}},
			{"missing terminal fill", broker.OrderState{Status: statusFilled, Price: 100}},
			{"nonfinite price", broker.OrderState{Status: statusFilled, FilledShares: 10, Price: math.NaN()}},
			{"impossible incremental value", broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 40}},
			{"unknown status", broker.OrderState{Status: "future-status", FilledShares: 10, Price: 100}},
		} {
			t.Run(tc.name+"/final="+strconv.FormatBool(final), func(t *testing.T) {
				b := &cancelStateBroker{state: &tc.state}
				path := filepath.Join(t.TempDir(), "engine.json")
				e := recoveryEngine(t, path, b, nil)
				e.ledger["A"] = &ledgerPos{qty: 5, opened: 5, avg: 100}
				addWorking(e, "partial", "A", true, 10, 100)
				p := e.pending[0]
				p.Status = statusPartial
				p.Filled = 5
				p.FilledNotional = 500
				e.saveState()
				if final {
					if err := e.refreshFinalFill(p); err == nil {
						t.Fatal("invalid final state accepted")
					}
				} else {
					e.refreshWorking(context.Background())
				}
				if p.Status != statusPartial || p.Filled != 5 || p.FilledNotional != 500 || e.ledger["A"].qty != 5 {
					t.Fatal("unverified observation changed ledger or pending")
				}
				data, err := os.ReadFile(path + ".rejected-order-observations.jsonl")
				if err != nil || !json.Valid(data) {
					t.Fatalf("raw evidence lost: %s %v", data, err)
				}
				if math.IsNaN(tc.state.Price) && !strings.Contains(string(data), `"price":"NaN"`) {
					t.Fatal("NaN evidence not retained")
				}
				r := recoveryEngine(t, path, b, nil)
				r.RestoreState()
				if len(r.pending) != 1 || r.checkAccountingOrder(Action{Ticker: "A", Shares: 5, Price: 100}) == nil {
					t.Fatal("restart lost pending or uncertainty")
				}
			})
		}
	}
}

func TestOrderObservationValidLaggingStatusAccountsExactlyOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &cancelStateBroker{state: &broker.OrderState{Status: broker.StatusWorking, FilledShares: 4, Price: 100}}
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "partial", "A", true, 10, 100)
	e.refreshWorking(context.Background())
	if e.pending[0].Status != statusPartial || e.ledger["A"].qty != 4 {
		t.Fatal("verified partial ignored")
	}
	// Four shares at 100, then six at 110: cumulative average is 106.
	b.state = &broker.OrderState{Status: broker.StatusWorking, FilledShares: 10, Price: 106}
	e.refreshWorking(context.Background())
	e.refreshWorking(context.Background())
	e.saveState()
	if e.pending[0].Status != statusFilled || e.ledger["A"].qty != 10 || e.ledger["A"].avg != 106 {
		t.Fatal("cumulative execution double counted")
	}
	data, err := os.ReadFile(path + ".fills.jsonl")
	if err != nil || strings.Count(string(data), "\n") != 2 {
		t.Fatalf("wrong fill count: %s %v", data, err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.pending) != 0 || r.ledger["A"].qty != 10 || r.ledger["A"].avg != 106 {
		t.Fatal("completed order resurrected")
	}
}

func TestOrderObservationSyncCannotHideChangedKnownIdentity(t *testing.T) {
	for _, kind := range []string{"ticker", "side", "quantity", "cumulative"} {
		t.Run(kind, func(t *testing.T) {
			b := &observationSyncBroker{}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
			addWorking(e, "known", "A", true, 10, 100)
			p := e.pending[0]
			p.Filled = 5
			p.FilledNotional = 500
			p.Status = statusPartial
			o := broker.Order{ID: p.OrderID, Ticker: "A", IsBuy: true, Shares: 10, FilledShares: 5, FilledPrice: 100, Price: 100, Status: broker.StatusPartial}
			switch kind {
			case "ticker":
				o.Ticker = "B"
			case "side":
				o.IsBuy = false
			case "quantity":
				o.Shares = 20
			case "cumulative":
				o.FilledShares = 3
			}
			b.working = []broker.Order{{ID: "new", Ticker: "B", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}, o}
			if err := e.SyncWorking(context.Background()); err == nil {
				t.Fatal("changed identity ignored")
			}
			if len(e.pending) != 1 || p.Filled != 5 || !e.uncertainTickers["*"] {
				t.Fatal("partial adoption or lost uncertainty")
			}
		})
	}
}

func TestOrderObservationPositionsFailureDoesNotUseStaleLedger(t *testing.T) {
	b := &observationSyncBroker{positionsErr: errors.New("positions unavailable"), fakeBroker: fakeBroker{working: []broker.Order{{ID: "one", Ticker: "A", Shares: 10, Price: 100, Status: broker.StatusWorking}}}}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.saveState()
	if err := e.SyncWorking(context.Background()); err == nil || len(e.pending) != 0 {
		t.Fatal("unverified positions used to classify exits")
	}
	// A later successful read cannot silently remove a durable hold.
	b.positionsErr = nil
	b.working = nil
	if err := e.SyncWorking(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if r.checkAccountingOrder(Action{Ticker: "A", Shares: 10, Price: 100}) == nil {
		t.Fatal("successful read cleared unresolved hold")
	}
}

func TestOrderObservationTemporaryPositionsFailureRetriesWholeSync(t *testing.T) {
	b := &observationSyncBroker{
		positionsErr: status.Error(codes.Unavailable, "positions read timed out"),
		fakeBroker: fakeBroker{working: []broker.Order{
			{ID: "one", Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking},
		}},
	}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	e.saveState()
	ctx := context.Background()
	if err := e.SyncWorking(ctx); status.Code(err) != codes.Unavailable || !e.needsWorkingOrderSync() || len(e.pending) != 0 {
		t.Fatalf("incomplete startup snapshot was accepted or latched: %v", err)
	}
	if err := e.checkAccountingUncertainty("A"); !errors.Is(err, errWorkingOrderSyncPending) {
		t.Fatal("an unverified reduction could bypass synchronization", err)
	}
	b.positionsErr = nil
	if _, err := e.readReconciledAccount(ctx); err != nil || e.requiresReconciliation() || b.workingCalls != 2 {
		t.Fatalf("working orders were not re-read after recovery: %d, %v", b.workingCalls, err)
	}
	if len(e.pending) != 1 || e.pending[0].OrderID != "one" {
		t.Fatal("confirmed working order was not adopted")
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if r.requiresReconciliation() || len(r.pending) != 1 {
		t.Fatal("temporary positions failure left a lasting hold or lost the working order")
	}
}

func TestOrderObservationSyncSerializesAndHonorsCancellationAfterRead(t *testing.T) {
	b := &observationSyncBroker{entered: make(chan struct{}), resume: make(chan struct{})}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	release := func() { once.Do(func() { close(b.resume) }) }
	defer release()
	done := make(chan error, 1)
	go func() { done <- e.SyncWorking(ctx) }()
	select {
	case <-b.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not read broker")
	}
	if e.orderMu.TryLock() {
		e.orderMu.Unlock()
		t.Fatal("sync races with placement")
	}
	cancel()
	release()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("sync did not finish")
	}
	if len(e.pending) != 0 || !e.needsWorkingOrderSync() || e.uncertainTickers["*"] {
		t.Fatal("canceled read was adopted or recorded as an uncertain submission")
	}
}

func TestOrderObservationContradictoryRejectionSuspendsExit(t *testing.T) {
	b := &exitContinuationBroker{immediate: &broker.Order{Status: broker.StatusRejected, FilledShares: 3, Price: 100}}
	e, path := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err == nil {
		t.Fatal("contradictory rejection accepted")
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	got := r.ExitContinuations()
	if len(got) != 1 || !got[0].Suspended || got[0].Remaining != 10 || r.ledger["A"].qty != 10 {
		t.Fatalf("disputed execution consumed: %+v", got)
	}
	if r.checkAccountingOrder(Action{Ticker: "A", Shares: 10, Price: 100}) == nil {
		t.Fatal("disputed exit retried")
	}
}
