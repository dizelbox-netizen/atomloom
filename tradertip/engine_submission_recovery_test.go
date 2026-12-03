package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type recoveringSubmissionBroker struct {
	identityBroker
	account      string
	status       string
	filled       int
	order        broker.Order
	lookups      int
	stateErr     error
	lookup       func(broker.SubmissionObservation) (broker.SubmissionObservation, error)
	beforeReturn func()
}

func (b *recoveringSubmissionBroker) SelectedAccountID() string { return b.account }

func (b *recoveringSubmissionBroker) SubmitOrder(r broker.OrderRequest) (*broker.Order, error) {
	o, err := b.identityBroker.SubmitOrder(r)
	if err != nil {
		return o, err
	}
	o.Status, o.FilledShares = b.status, b.filled
	if b.filled > 0 {
		fee := float64(b.filled) / 10
		o.FilledPrice, o.Commission = 99, &fee
	}
	b.order = *o
	if b.beforeReturn != nil {
		b.beforeReturn()
	}
	return o, nil
}

func (b *recoveringSubmissionBroker) LookupSubmission(_ context.Context, r broker.OrderRequest) (broker.SubmissionObservation, error) {
	b.lookups++
	if len(b.requests) != 1 || r != b.requests[0] {
		b.t.Fatal("recovery did not use the original request", r)
	}
	observation := broker.SubmissionObservation{RequestID: r.RequestID, AccountID: b.account, RetrievedAt: time.Now(), Order: b.order}
	if b.lookup != nil {
		return b.lookup(observation)
	}
	return observation, nil
}

func (b *recoveringSubmissionBroker) OrderStateContext(_ context.Context, id string) (*broker.OrderState, error) {
	if id != b.order.ID {
		b.t.Fatal("unexpected status request", id)
	}
	if b.stateErr != nil {
		return nil, b.stateErr
	}
	return &broker.OrderState{Status: b.order.Status, FilledShares: b.order.FilledShares, Price: b.order.FilledPrice, Commission: b.order.Commission}, nil
}

func TestWorkingOrderReadRecoversAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		laterFill    int
		otherHold    bool
	}{
		{"late fill and cancellation", statusCanceled, 4, false},
		{"same partial status", broker.StatusPartial, 2, false},
		{"independent bookkeeping hold", statusCanceled, 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &recoveringSubmissionBroker{identityBroker: identityBroker{t: t, path: path}, account: "selected", status: broker.StatusPartial, filled: 2}
			e := recoveryEngine(t, path, b, nil)
			if err := e.place(ctx, Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100}, nil); err != nil {
				t.Fatal(err)
			}
			reserved := e.Reserved()
			const separateIssue = "independent commission reconciliation"
			if tc.otherHold {
				e.mu.Lock()
				e.accountingHaltLocked("A", separateIssue)
				e.mu.Unlock()
			}
			b.stateErr = context.DeadlineExceeded
			e.refreshWorking(ctx)
			entry := Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}
			exit := Action{Ticker: "A", Shares: 2, Price: 100}
			for i := 0; i < 2; i++ {
				if reserved <= 0 || e.Reserved() != reserved || !e.requiresReconciliation() ||
					e.checkAccountingOrder(entry) == nil || e.checkAccountingOrder(exit) == nil {
					t.Fatal("an unavailable status lost its reservation or allowed another order")
				}
				e = recoveryEngine(t, path, b, nil)
				e.RestoreState()
			}
			fee := float64(tc.laterFill) / 10
			b.stateErr = nil
			b.order.Status, b.order.FilledShares, b.order.Commission = tc.status, tc.laterFill, &fee
			e.refreshWorking(ctx)
			wantReserved, wantDeltas := 0.0, 2
			if tc.status == broker.StatusPartial {
				wantReserved, wantDeltas = reserved, 1
			}
			for i := 0; i < 2; i++ {
				p := e.ledger["A"]
				journal, err := readOrderFillJournal(ctx, path+".fills.jsonl")
				fills := journal.Orders[b.order.ID]
				if err != nil || p == nil || p.qty != tc.laterFill || p.commission != fee || e.Reserved() != wantReserved ||
					len(b.requests) != 1 || fills.RecordedDeltas != wantDeltas || fills.CumulativeShares != tc.laterFill || !fills.FeesConfirmed {
					t.Fatalf("wrong fill or reserve after recovery: position=%+v fills=%+v reserve=%v error=%v", p, fills, e.Reserved(), err)
				}
				if e.requiresReconciliation() != tc.otherHold || (e.checkAccountingOrder(entry) != nil) != tc.otherHold ||
					e.checkAccountingOrder(exit) != nil || tc.otherHold && e.accountingIssues["A"] != separateIssue {
					t.Fatalf("wrong restrictions after a confirmed status: %v", e.accountingIssues)
				}
				e = recoveryEngine(t, path, b, nil)
				e.RestoreState()
				e.refreshWorking(ctx)
			}
		})
	}
}

func interruptedCheckpointedSubmission(t *testing.T, status string, filled int) (string, *recoveringSubmissionBroker, *engineStateJSON) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &recoveringSubmissionBroker{identityBroker: identityBroker{t: t, path: path}, account: "selected", status: status, filled: filled}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(path)
	if err != nil || st == nil || st.EntryQuota == nil || st.EntryQuota.Count != 1 {
		t.Fatalf("missing accepted-order checkpoint: %+v %v", st, err)
	}
	interruptSubmissionJournal(t, path)
	return path, b, st
}

func interruptSubmissionJournal(t *testing.T, path string) {
	t.Helper()
	journal := path + ".submissions.jsonl"
	raw, err := os.ReadFile(journal)
	if err != nil || bytes.Count(raw, []byte{'\n'}) != 2 {
		t.Fatalf("expected intent and completion: %s %v", raw, err)
	}
	// Preserve the exact prefix present after the checkpoint, just before
	// finishSubmission appended its acknowledgement.
	if err := os.Truncate(journal, int64(bytes.IndexByte(raw, '\n')+1)); err != nil {
		t.Fatal(err)
	}
}

func TestRestartCompletesAccountedSubmissionWithoutRepeatingEffects(t *testing.T) {
	for _, tc := range []struct {
		status string
		filled int
	}{{broker.StatusWorking, 0}, {broker.StatusPartial, 2}, {broker.StatusFilled, 5}} {
		t.Run(tc.status, func(t *testing.T) {
			path, b, st := interruptedCheckpointedSubmission(t, tc.status, tc.filled)
			for i := 0; i < 2; i++ {
				r := recoveryEngine(t, path, b, nil)
				r.RestoreState()
				if err := r.SyncWorking(context.Background()); err != nil {
					t.Fatal(err)
				}
				if got := readSubmissionEvents(t, path); len(got) != 2 || !got[1].Done || got[1].BrokerOrderID != b.order.ID {
					t.Fatalf("accepted submission remained unresolved after restart: %+v", got)
				}
				if r.requiresReconciliation() || b.lookups != 1 || len(b.requests) != 1 || r.entryCountSnapshot() != 1 {
					t.Fatalf("recovery changed the restriction or duplicated admission: lookups=%d holds=%v", b.lookups, r.accountingIssues)
				}
				if p := r.ledger["A"]; tc.filled > 0 && (p == nil || p.qty != tc.filled || p.commission != *b.order.Commission) {
					t.Fatalf("recovery changed the booked fill: %+v", p)
				}
				if r.fillCheckpoint.cursor != *st.FillJournal || len(r.pending) != len(st.Pending) {
					t.Fatal("recovery changed fill watermark or working reservation")
				}
			}
		})
	}
}

func TestAccountedSubmissionRetriesFailedCompletionWrite(t *testing.T) {
	for _, tc := range []struct {
		name              string
		restart, recorded bool
	}{
		{name: "in_process"},
		{name: "after_restart", restart: true},
		{name: "completion_bytes_already_present", recorded: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			journal := path + ".submissions.jsonl"
			b := &recoveringSubmissionBroker{identityBroker: identityBroker{t: t, path: path}, account: "selected", status: broker.StatusPartial, filled: 2}
			b.beforeReturn = func() {
				if err := os.Chmod(journal, 0400); err != nil {
					t.Fatal(err)
				}
				probe, err := os.OpenFile(journal, os.O_WRONLY, 0)
				if err == nil {
					probe.Close()
					t.Skip("process can write read-only journal")
				}
				if !errors.Is(err, os.ErrPermission) {
					t.Fatal(err)
				}
			}
			e := recoveryEngine(t, path, b, nil)
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100}, nil); err != nil {
				t.Fatal(err)
			}
			events := readSubmissionEvents(t, path)
			if len(events) != 1 || events[0].Done || !e.requiresReconciliation() {
				t.Fatalf("expected a held request after completion write failure: %+v", events)
			}
			if err := os.Chmod(journal, 0600); err != nil {
				t.Fatal(err)
			}
			if tc.recorded {
				// A completed write can still report an error while syncing the
				// journal or its parent. Recovery must not append another row.
				if err := appendAccountingJSON(journal, submissionEvent{Version: 1, ID: events[0].ID, Ticker: "A", BrokerOrderID: b.order.ID, Done: true, At: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.restart {
				e = recoveryEngine(t, path, b, nil)
				e.RestoreState()
			}
			if err := e.SyncWorking(context.Background()); err != nil {
				t.Fatal(err)
			}
			events = readSubmissionEvents(t, path)
			if len(events) != 2 || !events[1].Done || events[1].BrokerOrderID != b.order.ID || e.requiresReconciliation() {
				t.Fatalf("recovery did not release the accounted request: events=%+v issues=%v", events, e.accountingIssues)
			}
			e = recoveryEngine(t, path, b, nil)
			e.RestoreState()
			if err := e.SyncWorking(context.Background()); err != nil {
				t.Fatal(err)
			}
			position := e.ledger["A"]
			if e.requiresReconciliation() || b.lookups != 1 || len(b.requests) != 1 || e.entryCountSnapshot() != 1 ||
				position == nil || position.qty != 2 || !sameFillAmount(position.commission, *b.order.Commission) || e.Reserved() <= 0 {
				t.Fatalf("recovery changed order effects: lookups=%d issues=%v position=%+v", b.lookups, e.accountingIssues, position)
			}
		})
	}
}

func TestRestartHoldsConflictingSubmissionCompletion(t *testing.T) {
	for _, kind := range []string{"wrong_broker_order", "duplicate_broker_order", "missing_intent"} {
		t.Run(kind, func(t *testing.T) {
			path, b, _ := interruptedCheckpointedSubmission(t, broker.StatusPartial, 2)
			journal := path + ".submissions.jsonl"
			intent := readSubmissionEvents(t, path)[0]
			complete := func(id, order string) {
				t.Helper()
				if err := appendAccountingJSON(journal, submissionEvent{Version: 1, ID: id, Ticker: "A", BrokerOrderID: order, Done: true, At: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "wrong_broker_order":
				complete(intent.ID, "another-order")
			case "duplicate_broker_order":
				complete(intent.ID, b.order.ID)
				const otherID = "00000000-0000-4000-8000-000000000001"
				intent.ID, intent.Request.RequestID = otherID, otherID
				if err := appendAccountingJSON(journal, intent); err != nil {
					t.Fatal(err)
				}
				complete(otherID, b.order.ID)
			case "missing_intent":
				if err := os.Remove(journal); err != nil {
					t.Fatal(err)
				}
			}
			e := recoveryEngine(t, path, b, nil)
			e.RestoreState()
			if err := e.SyncWorking(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !e.requiresReconciliation() || e.checkAccountingOrder(Action{Ticker: "A", Shares: 1}) == nil ||
				b.lookups != 0 || len(b.requests) != 1 || e.ledger["A"].qty != 2 {
				t.Fatal("restart trusted a conflicting submission journal or changed recorded executions")
			}
		})
	}
}

func TestRestartKeepsUnprovedCheckpointedSubmissionPending(t *testing.T) {
	for _, kind := range []string{"missing", "transport", "wrong selected account", "wrong observed account", "wrong order", "new fill", "wrong amount", "no fee", "different fee", "unconsumed journal"} {
		t.Run(kind, func(t *testing.T) {
			path, b, st := interruptedCheckpointedSubmission(t, broker.StatusPartial, 2)
			if kind == "wrong selected account" {
				b.account = "other"
			}
			if kind == "unconsumed journal" {
				err := appendAccountingJSON(path+".fills.jsonl", fillJournalRecord{Ticker: "B", Shares: 1, Buy: true, Price: 99, At: time.Now()})
				if err != nil {
					t.Fatal(err)
				}
			}
			b.lookup = func(o broker.SubmissionObservation) (broker.SubmissionObservation, error) {
				switch kind {
				case "missing":
					return o, broker.ErrSubmissionNotLocated
				case "transport":
					return o, errors.New("temporary broker failure")
				case "wrong observed account":
					o.AccountID = "other"
				case "wrong order":
					o.Order.ID = "another-order"
				case "new fill":
					o.Order.FilledShares++
				case "wrong amount":
					o.Order.FilledPrice--
				case "no fee":
					o.Order.Commission = nil
				case "different fee":
					different := *o.Order.Commission + 1
					o.Order.Commission = &different
				}
				return o, nil
			}
			for i := 0; i < 2; i++ {
				r := recoveryEngine(t, path, b, nil)
				r.RestoreState()
				if err := r.SyncWorking(context.Background()); err != nil {
					t.Fatal(err)
				}
				if !r.requiresReconciliation() || r.checkAccountingOrder(Action{Ticker: "A", Shares: 1}) == nil || r.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) == nil {
					t.Fatal("unproved recovery allowed a duplicate or new order")
				}
				if got := readSubmissionEvents(t, path); len(got) != 1 || got[0].Done || len(b.requests) != 1 {
					t.Fatalf("unproved recovery acknowledged or repeated a request: %+v", got)
				}
				if r.ledger["A"].qty != 2 || r.ledger["A"].commission != *b.order.Commission || r.entryCountSnapshot() != st.EntryQuota.Count {
					t.Fatal("broker lookup altered accounting")
				}
			}
			if (kind == "wrong selected account" || kind == "unconsumed journal") && b.lookups != 0 {
				t.Fatal("queried broker without proof of scope or fill checkpoint")
			}
		})
	}
}

func TestRestartRetriesSubmissionAndPreservesIndependentHold(t *testing.T) {
	path, b, _ := interruptedCheckpointedSubmission(t, broker.StatusPartial, 2)
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	b.lookup = func(o broker.SubmissionObservation) (broker.SubmissionObservation, error) {
		return o, broker.ErrSubmissionNotLocated
	}
	if err := r.SyncWorking(context.Background()); err != nil || !r.requiresReconciliation() {
		t.Fatal("lookup failure did not leave the recovery hold", err)
	}
	view := (&dashboard{eng: r, br: b}).executionStatus()
	found := false
	for _, restriction := range view.Restrictions {
		if restriction == (localExecutionRestriction{Scope: "A", Code: "ORDER_OUTCOME_UNCERTAIN"}) {
			found = true
		}
	}
	if !found {
		t.Fatal("dashboard hid the unresolved order", view)
	}
	r.mu.Lock()
	r.uncertainExecutionLocked("A", "independent position disagreement")
	r.mu.Unlock()
	r.saveState()
	before, err := os.ReadFile(path + ".holds.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	r = recoveryEngine(t, path, b, nil)
	r.RestoreState()
	b.lookup = nil
	if err := r.SyncWorking(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := readSubmissionEvents(t, path); len(got) != 2 || !got[1].Done || b.lookups != 2 {
		t.Fatalf("retry did not acknowledge the request once: %+v", got)
	}
	if after, err := os.ReadFile(path + ".holds.jsonl"); err != nil || !bytes.Equal(after, before) {
		t.Fatal("recovery changed independent hold history", err)
	}
	r = recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if !r.uncertainTickers["A"] || len(r.submissionRecovery) != 0 || r.checkAccountingOrder(Action{Ticker: "A", Shares: 1}) == nil {
		t.Fatal("request completion erased a different uncertainty")
	}
}

func TestRestartReconcilesCheckpointedOrderBeforeNextCycle(t *testing.T) {
	for _, outcome := range []string{statusFilled, statusCanceled, statusPartial} {
		t.Run(outcome, func(t *testing.T) {
			path, b, _ := interruptedCheckpointedSubmission(t, statusPartial, 2)
			b.order.Status = outcome
			if outcome != statusCanceled {
				b.order.FilledShares = 4
				if outcome == statusFilled {
					b.order.FilledShares = 5
				}
				fee := float64(b.order.FilledShares) / 10
				b.order.Commission = &fee
			}
			if outcome == statusPartial {
				b.working = []broker.Order{b.order}
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if err := r.SyncWorking(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(readSubmissionEvents(t, path)) != 2 || r.requiresReconciliation() || b.lookups != 1 ||
				(r.Reserved() > 0) != (outcome == statusPartial) {
				t.Fatal("startup did not settle the known order and its reservation")
			}
			r = recoveryEngine(t, path, b, nil)
			r.RestoreState()
			p := r.ledger["A"]
			if p.qty != b.order.FilledShares || !sameFillAmount(p.commission, *b.order.Commission) || r.entryCountSnapshot() != 1 ||
				(len(r.pending) > 0) != (outcome == statusPartial) || len(b.requests) != 1 {
				t.Fatalf("restart did not preserve the final order effects exactly once: %+v", p)
			}
		})
	}
}

func TestRestartCheckpointedOrderReadFailureKeepsOnlyOriginalRecoveryHold(t *testing.T) {
	path, b, _ := interruptedCheckpointedSubmission(t, statusPartial, 2)
	b.order.Status, b.stateErr = statusCanceled, context.DeadlineExceeded
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if err := r.SyncWorking(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(readSubmissionEvents(t, path)) != 1 || !r.requiresReconciliation() || len(r.accountingIssues) != 0 || r.Reserved() <= 0 {
		t.Fatal("unavailable startup read changed the pending order or its scoped hold")
	}
	r.refreshWorking(context.Background())
	if r.uncertainTickers["A"] || !r.requiresReconciliation() {
		t.Fatal("another unavailable read replaced the scoped recovery hold")
	}
	b.stateErr = nil
	r.nextSubmissionRecovery = time.Time{}
	r.refreshWorking(context.Background())
	if len(readSubmissionEvents(t, path)) != 2 || r.requiresReconciliation() || r.Reserved() != 0 || len(b.requests) != 1 {
		t.Fatal("confirmed cancellation failed to release its original reservation")
	}
}

type recoveryPreflightBroker struct {
	*executionOriginBroker
	order broker.Order
}

func (*recoveryPreflightBroker) SelectedAccountID() string { return "fixture" }

func (b *recoveryPreflightBroker) SubmitOrder(r broker.OrderRequest) (*broker.Order, error) {
	o, err := b.executionOriginBroker.SubmitOrder(r)
	if err == nil {
		b.order = *o
	}
	return o, err
}

func (b *recoveryPreflightBroker) LookupSubmission(_ context.Context, r broker.OrderRequest) (broker.SubmissionObservation, error) {
	return broker.SubmissionObservation{RequestID: r.RequestID, AccountID: b.SelectedAccountID(), RetrievedAt: time.Now(), Order: b.order}, nil
}

func TestRestartKeepsOriginalPreflightVerifiable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &recoveryPreflightBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	code := decisionParametersCode()
	if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), code, 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.closeDecisionAudit(); err != nil {
			t.Error(err)
		}
	})
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100, StopDist: .05}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	preflights, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	interruptSubmissionJournal(t, path)
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if err := r.SyncWorking(context.Background()); err != nil || r.requiresReconciliation() {
		t.Fatal("failed to reconcile original broker order", err)
	}
	journal, err := os.ReadFile(path + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	result, err := verifyEntryPreflightBundle(preflights, journal, code, maxEntryPreflightJournalBytes)
	if err != nil || len(result.Bindings) != 1 || !result.Bindings[0].SubmissionCompleted {
		t.Fatal("recovery lost original admission evidence", err)
	}
	rows := readSubmissionEvents(t, path)
	rows[0].AccountSHA256 = adaptiveSourceHash([]byte("another-account"))
	var forged bytes.Buffer
	for _, row := range rows {
		if err := json.NewEncoder(&forged).Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := verifyEntryPreflightBundle(preflights, forged.Bytes(), code, maxEntryPreflightJournalBytes); err == nil {
		t.Fatal("late completion accepted under another account")
	}
}
