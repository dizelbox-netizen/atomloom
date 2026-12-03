package main

import (
	"bytes"
	"context"
	"os"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"tradertip/internal/broker"
)

const startupDNSFailure = `working-order reconciliation: rpc error: code = Unavailable desc = connection error: desc = "transport: Error while dialing: dial tcp: lookup sandbox-invest-public-api.tbank.ru: i/o timeout"`

func startupReadFixture(t *testing.T) (*Engine, *attributionRepairBroker) {
	t.Helper()
	e, b, trade := attributionRepairFixture(t)
	if err := e.ReconcileAdaptiveAttribution(context.Background(), "selected", trade.ID); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.uncertainExecutionLocked("*", startupDNSFailure)
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	return e, b
}

func TestStartupReadReconciliationPersistsVerifiedCorrection(t *testing.T) {
	e, b := startupReadFixture(t)
	checkpoint, err := os.ReadFile(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	prefix := append([]byte(nil), e.accountingOriginal.raw...)
	read, err := e.checkAccountingOrderObserved(Action{Ticker: "A"}, true, "before-startup-read-correction")
	if err == nil || read == nil || read.Outcome != "uncertain_denied" || read.Source == nil {
		t.Fatal("the original startup read restriction was not captured")
	}
	if err := e.ReconcileStartupRead(context.Background(), "selected"); err != nil {
		t.Fatal(err)
	}
	if e.requiresReconciliation() || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("verified correction left a hold or changed broker orders")
	}
	journal, err := readAccountingOriginal(e.statePath + ".holds.jsonl")
	if err != nil || !bytes.HasPrefix(journal.raw, prefix) || journal.records != 4 || journal.startupReadResolution == nil ||
		journal.state.StartupReadResolution != 4 || journal.state.AdaptiveResolution != 2 {
		t.Fatalf("durable correction changed the original source: %v", err)
	}
	historic, err := replayAccountingOriginal(journal.raw, read)
	if err != nil || !historic.GuardReadMatched || historic.Outcome != "uncertain_denied" {
		t.Fatalf("the correction changed the previous decision in audit: %+v, %v", historic, err)
	}
	if err := os.WriteFile(e.statePath, checkpoint, 0o600); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, e.statePath, b, e.trades)
	r.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	r.RestoreState()
	if r.requiresReconciliation() {
		t.Fatal("checkpoint before the append resurrected the startup hold")
	}
	if err := r.saveStateSerial(); err != nil {
		t.Fatalf("restart could not checkpoint the committed correction: %v", err)
	}

	r.mu.Lock()
	r.uncertainExecutionLocked("*", "real request without response")
	r.mu.Unlock()
	if err := r.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	r2 := recoveryEngine(t, e.statePath, b, e.trades)
	r2.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	r2.RestoreState()
	if !r2.requiresReconciliation() || r2.accountingIssues["*"] == "" || legacyStartupDNSHold(r2.accountingIssues["*"]) {
		t.Fatal("the correction overrode a later independent incident")
	}
}

func TestStartupReadReconciliationRejectsContradictions(t *testing.T) {
	for _, kind := range []string{"cash changed", "another hold", "active broker order", "unresolved request", "terminal result changed"} {
		t.Run(kind, func(t *testing.T) {
			e, b := startupReadFixture(t)
			switch kind {
			case "cash changed":
				base := b.changeSnapshot
				b.changeSnapshot = func(s *broker.AccountSnapshot) {
					base(s)
					s.Cash++
					s.Equity++
					s.AvailableCash++
				}
			case "another hold":
				e.mu.Lock()
				e.accountingHaltLocked("A", "independent financial incident")
				e.mu.Unlock()
			case "active broker order":
				b.working = true
			case "unresolved request":
				if _, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 1}, 100); err != nil {
					t.Fatal(err)
				}
			case "terminal result changed":
				for id, order := range b.orders {
					order.Status = broker.StatusWorking
					b.orders[id] = order
				}
			}
			prefix := append([]byte(nil), e.accountingOriginal.raw...)
			if err := e.ReconcileStartupRead(context.Background(), "selected"); err == nil || !e.requiresReconciliation() ||
				!bytes.Equal(prefix, e.accountingOriginal.raw) || b.buys+b.sells+b.cancels != 0 {
				t.Fatalf("contradiction altered accounting or broker state: %v", err)
			}
		})
	}
}

func TestStartupReadReconciliationRestoreRequiresOriginalEvidence(t *testing.T) {
	e, b := startupReadFixture(t)
	if err := e.ReconcileStartupRead(context.Background(), "selected"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.statePath+".submissions.jsonl", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, e.statePath, b, e.trades)
	r.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	r.RestoreState()
	if !r.requiresReconciliation() || !r.uncertainTickers["*"] {
		t.Fatal("missing earlier submission evidence allowed execution")
	}
}

type unavailableStartupBroker struct {
	*attributionRepairBroker
	workingReadError error
}

func (b *unavailableStartupBroker) WorkingOrders() ([]broker.Order, error) {
	if b.workingReadError != nil {
		return nil, b.workingReadError
	}
	return b.attributionRepairBroker.WorkingOrders()
}

func TestSandboxWorkingOrders70001RetriesWithoutAnUnknownSubmission(t *testing.T) {
	e, b, trade := attributionRepairFixture(t)
	ctx := context.Background()
	if err := e.ReconcileAdaptiveAttribution(ctx, "selected", trade.ID); err != nil {
		t.Fatal(err)
	}
	adapter := &unavailableStartupBroker{attributionRepairBroker: b, workingReadError: status.Error(codes.Internal, "70001")}
	e.br = adapter
	prefix := append([]byte(nil), e.accountingOriginal.raw...)
	if err := e.SyncWorking(ctx); status.Code(err) != codes.Internal || !e.needsWorkingOrderSync() || !e.requiresReconciliation() {
		t.Fatal("broker read error did not leave synchronization pending", err)
	}
	if !bytes.Equal(prefix, e.accountingOriginal.raw) {
		t.Fatal("failed read permanently latched an unknown submission")
	}
	if err := e.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}); err != errWorkingOrderSyncPending {
		t.Fatal("order passed with broker working orders unreadable", err)
	}
	adapter.workingReadError = nil
	if _, err := e.readReconciledAccount(ctx); err != nil || e.requiresReconciliation() || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("healthy broker read did not restore synchronization", err)
	}
	adapter.workingReadError = status.Error(codes.Internal, "a different broker error")
	if err := e.SyncWorking(ctx); err == nil || e.needsWorkingOrderSync() || !e.requiresReconciliation() ||
		bytes.Equal(prefix, e.accountingOriginal.raw) {
		t.Fatal("unrecognized broker error was reclassified", err)
	}
}

func appendSandboxWorkingReadHolds(t *testing.T, e *Engine, otherCause bool) {
	t.Helper()
	e.mu.Lock()
	reason := "working-order reconciliation: " + status.Error(codes.Internal, "70001").Error()
	e.uncertainExecutionLocked("*", reason)
	if otherCause {
		e.uncertainExecutionLocked("*", "separate lost submission response")
	}
	e.uncertainExecutionLocked("*", reason)
	e.mu.Unlock()
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
}

func TestSandboxWorkingOrders70001RecoversExistingHoldsOnAccountRead(t *testing.T) {
	ctx := context.Background()
	e, b := startupReadFixture(t)
	if err := e.ReconcileStartupRead(ctx, "selected"); err != nil {
		t.Fatal(err)
	}
	appendSandboxWorkingReadHolds(t, e, false)
	prefix := append([]byte(nil), e.accountingOriginal.raw...)
	b.readError = true
	if _, err := e.readReconciledAccount(ctx); err == nil || !e.requiresReconciliation() || !bytes.Equal(prefix, e.accountingOriginal.raw) {
		t.Fatal("account outage removed the restriction", err)
	}
	b.readError = false
	checkpoint, err := os.ReadFile(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot, err := e.readReconciledAccount(ctx); err != nil || snapshot.AccountID != "selected" ||
		e.requiresReconciliation() || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("consistent broker recovery did not resolve the read-only hold", err)
	}
	journal, err := readAccountingOriginal(e.statePath + ".holds.jsonl")
	if err != nil || journal.records != 7 || journal.state.StartupReadResolution != 7 ||
		!bytes.HasPrefix(journal.raw, prefix) || journal.state.AdaptiveResolution != 2 {
		t.Fatal("the original incident or prior DNS resolution was lost", err)
	}
	if err := os.WriteFile(e.statePath, checkpoint, 0o600); err != nil {
		t.Fatal(err)
	}
	restored := recoveryEngine(t, e.statePath, b, e.trades)
	restored.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02}))
	restored.RestoreState()
	if restored.requiresReconciliation() {
		t.Fatal("restart before the checkpoint write resurrected the hold")
	}
	if err := restored.saveStateSerial(); err != nil {
		t.Fatal("could not save restored accounting evidence", err)
	}
}

func TestSandboxWorkingOrders70001PreservesContradictoryEvidence(t *testing.T) {
	for _, scenario := range []string{"another cause under the same latch", "working order", "cash changed"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			e, b := startupReadFixture(t)
			if err := e.ReconcileStartupRead(ctx, "selected"); err != nil {
				t.Fatal(err)
			}
			appendSandboxWorkingReadHolds(t, e, scenario == "another cause under the same latch")
			if scenario == "working order" {
				b.working = true
			}
			if scenario == "cash changed" {
				prior := b.changeSnapshot
				b.changeSnapshot = func(s *broker.AccountSnapshot) {
					prior(s)
					s.Cash++
					s.Equity++
					s.AvailableCash++
				}
			}
			prefix := append([]byte(nil), e.accountingOriginal.raw...)
			if _, err := e.readReconciledAccount(ctx); err == nil || !e.requiresReconciliation() ||
				!bytes.Equal(prefix, e.accountingOriginal.raw) || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("contradictory broker evidence cleared the read restriction", err)
			}
		})
	}
}
