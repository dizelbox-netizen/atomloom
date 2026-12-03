package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type evidenceQuoteBroker struct {
	*snapshotBroker
	collateralAt     time.Time
	beforeCollateral func()
}

func (b *evidenceQuoteBroker) Quote(ticker string) (broker.Quote, error) {
	if ticker == "H" {
		if b.beforeCollateral != nil {
			b.beforeCollateral()
		}
		return broker.Quote{At: b.collateralAt, Bid: 100, Ask: 100.1}, nil
	}
	return b.snapshotBroker.Quote(ticker)
}

func evidenceEngine(t *testing.T, path string, collateral bool) (*Engine, *evidenceQuoteBroker, Action) {
	t.Helper()
	b := &evidenceQuoteBroker{snapshotBroker: validSnapshotBroker(), collateralAt: time.Now()}
	e := recoveryEngine(t, path, b, nil)
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now())
	if collateral {
		// Existing legacy holding, never a new short order.
		b.snapshot.Positions = []broker.Position{{Ticker: "H", Qty: -1, AvgPrice: 100}}
		e.ledger["H"] = &ledgerPos{qty: -1, opened: 1, avg: 100}
	}
	return e, b, a
}

func TestEntryEvidenceFreshnessDoesNotDependOnAdaptiveScaling(t *testing.T) {
	for _, kind := range []string{"account-age", "entry-quote-age", "collateral-quote-age", "different-order"} {
		t.Run(kind, func(t *testing.T) {
			e, b, a := evidenceEngine(t, "", kind == "collateral-quote-age")
			if kind == "entry-quote-age" {
				b.quoteAt = time.Now().Add(-2*time.Minute + time.Second)
			}
			if kind == "collateral-quote-age" {
				b.collateralAt = time.Now().Add(-2*time.Minute + time.Second)
			}
			basis, err := e.checkBrokerAccountEvidence(a, false)
			if err != nil {
				t.Fatal("invalid fresh control:", err)
			}
			if err := e.checkAdaptiveCapital(a, basis, time.Now()); err != nil {
				t.Fatal("fresh control blocked:", err)
			}
			now := time.Now().Add(2 * time.Second)
			if kind == "account-age" {
				now = time.Now().Add(broker.AccountSnapshotTTL + time.Second)
			}
			if kind == "different-order" {
				a.Shares++
			}
			if err := e.checkAdaptiveCapital(a, basis, now); err == nil {
				t.Fatal("unscaled entry accepted stale or differently bound broker evidence")
			}
		})
	}
}

func waitForEvidenceExpiry(t *testing.T, deadline time.Time) {
	t.Helper()
	wait := time.Until(deadline.Add(5 * time.Millisecond))
	if wait > 3*time.Second {
		t.Fatal("expiry fixture exceeds bounded wait")
	}
	if wait > 0 {
		time.Sleep(wait)
	}
}

func TestEntryEvidenceRejectsExpiryBeforeBrokerEffect(t *testing.T) {
	for _, kind := range []string{"account-after-intent", "quote-after-intent", "account-after-validation"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e, b, a := evidenceEngine(t, path, false)
			deadline := time.Now().Add(2 * time.Second)
			if kind == "quote-after-intent" {
				b.quoteAt = deadline.Add(-2 * time.Minute)
			} else {
				b.snapshot.RetrievedAt = deadline.Add(-broker.AccountSnapshotTTL)
			}
			var ctx context.Context
			visited := false
			wait := func() { visited = true; waitForEvidenceExpiry(t, deadline) }
			if kind == "account-after-validation" {
				ctx = &afterValidationContext{Context: context.Background(), path: path, afterValidation: wait}
			} else {
				ctx = &intentInterleavingContext{Context: context.Background(), path: path, afterIntent: wait}
			}
			err := placeAtSubmissionCheckpoints(e, ctx, a)
			if !visited {
				t.Fatalf("fixture did not reach expiry boundary: %v", err)
			}
			if err == nil || b.buys != 0 || e.entryCountSnapshot() != 0 {
				t.Fatalf("expired evidence reached broker: %v buys=%d", err, b.buys)
			}
			pending, readErr := readPendingSubmissions(path + ".submissions.jsonl")
			if readErr != nil || len(pending) != 0 || e.entryAttempts != 1 {
				t.Fatal("unsent expired intent left unresolved or refunded its reserved attempt")
			}
		})
	}
}

func TestEntryEvidenceRechecksEarlierQuoteAfterCollateralReads(t *testing.T) {
	e, b, a := evidenceEngine(t, "", true)
	deadline := time.Now().Add(2 * time.Second)
	b.quoteAt = deadline.Add(-2 * time.Minute)
	visited := false
	b.beforeCollateral = func() { visited = true; waitForEvidenceExpiry(t, deadline) }
	if _, err := e.checkBrokerAccountEvidence(a, false); err == nil || !visited {
		t.Fatal("earlier entry quote expired during dependent reads but was accepted")
	}
}

func TestEntryEvidenceRejectsChangedLocalAccounting(t *testing.T) {
	for _, kind := range []string{"new-position", "round-trip", "late-fee"} {
		t.Run(kind, func(t *testing.T) {
			e, _, a := evidenceEngine(t, "", true)
			basis, err := e.checkBrokerAccountEvidence(a, false)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "new-position":
				e.applyFill("B", true, 1, 100, 0, "synthetic external fill", "", nil, time.Now(), false)
			case "round-trip":
				e.applyFill("B", true, 1, 100, 0, "synthetic external fill", "", nil, time.Now(), false)
				e.applyFill("B", false, 1, 100, 0, "synthetic external fill", "", nil, time.Now(), true)
			case "late-fee":
				e.mu.Lock()
				e.ledger["H"].commission += 1
				e.mu.Unlock()
			}
			if err := e.checkBrokerEntryEvidence(a, basis, time.Now()); err == nil {
				t.Fatal("fresh timestamps hid changed local accounting")
			}
		})
	}
}

func TestEntryEvidenceExactExpiryAndBackwardClock(t *testing.T) {
	e, _, a := evidenceEngine(t, "", false)
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	basis.startedAt, basis.account.RetrievedAt = now, now
	basis.quotes[0].At = now.Add(-2*time.Minute + broker.AccountSnapshotTTL)
	if err := basis.validate(a, now.Add(broker.AccountSnapshotTTL)); err != nil {
		t.Fatal("exact existing freshness boundary rejected:", err)
	}
	if err := basis.validate(a, now.Add(broker.AccountSnapshotTTL+time.Nanosecond)); err == nil {
		t.Fatal("expired boundary accepted")
	}
	if err := basis.validate(a, now.Add(-time.Nanosecond)); err == nil {
		t.Fatal("backward clock refreshed broker evidence")
	}
}

func TestEntryEvidenceRequiredOnlyForVerifiedBrokerEntryContract(t *testing.T) {
	e, b, a := evidenceEngine(t, "", true)
	if err := e.checkBrokerEntryEvidence(a, nil, time.Now()); err == nil {
		t.Fatal("snapshot-capable broker entry accepted missing proof")
	}
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	// The broker fixture's mutable response is not the already captured proof.
	b.snapshot.Positions[0].Qty = -99
	b.snapshot.Equity = 1
	b.quoteAt = time.Now().Add(-time.Hour)
	if err := e.checkBrokerEntryEvidence(a, basis, time.Now()); err != nil {
		t.Fatal("captured proof aliased a mutable endpoint response:", err)
	}
	legacy := recoveryEngine(t, "", &fakeBroker{}, nil)
	if err := legacy.checkBrokerEntryEvidence(a, nil, time.Now()); err != nil {
		t.Fatal("deterministic legacy fixture contract changed:", err)
	}
}
