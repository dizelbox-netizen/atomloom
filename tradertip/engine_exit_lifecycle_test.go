package main

import (
	"context"
	"path/filepath"
	"testing"
)

// A stale position-bound exit must not attach an obligation to a new holding.
func TestAutomaticExitRejectsReopenedPositionBeforeRecordingIntent(t *testing.T) {
	b := &urgentExitBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["MAGN"] = &ledgerPos{qty: 10, opened: 10, avg: 19}
	a := scheduledMarketExit("MAGN", 10, "expired").action
	e.bindCurrentPosition(&a)
	if a.PositionLifeID == "" {
		t.Fatal("missing initial position binding")
	}
	e.mu.Lock()
	e.positionChangedLocked("MAGN", 10, 0)
	e.positionChangedLocked("MAGN", 0, 10)
	e.mu.Unlock()
	if err := e.placeAutomatic(context.Background(), a); err == nil {
		t.Fatal("old exit accepted")
	}
	if len(b.submitted) != 0 || len(e.exitContinuations) != 0 {
		t.Fatalf("replacement position affected: orders %d, intents %d", len(b.submitted), len(e.exitContinuations))
	}
}
