package main

import (
	"context"
	"testing"
	"time"
)

// Only old APIs are used, allowing reproduction on frozen source-before.
func TestAdaptiveBoundaryRegressionEntryBanCannotBeBypassed(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	a := NewAdaptive(adaptiveConfig{BlockWR: .5, MinTrades: 1})
	a.account(admittedLearningTrade("loss", -10, time.Now().Add(-time.Minute)))
	e.SetAdaptive(a)
	if !a.blocked("A") {
		t.Fatal("fixture did not block ticker")
	}
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil || b.buys != 0 {
		t.Fatal("entry submission bypassed adaptive ticker ban")
	}
}

func TestAdaptiveBoundaryRegressionQuarantineCannotBeBypassed(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5})
	a.restore(adaptiveStateJSON{Losses: 1})
	e.SetAdaptive(a)
	if !a.status().NeedsRebuild {
		t.Fatal("fixture did not quarantine history")
	}
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil || b.buys != 0 {
		t.Fatal("entry submission bypassed adaptive history quarantine")
	}
}
