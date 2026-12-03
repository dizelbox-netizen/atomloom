package main

import (
	"os"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// Negative control: the old production wiring used these two separate calls.
// Revocation between them is a deterministic stand-in for an external update.
func TestAI2PairLegacyCallsCanMixObservations(t *testing.T) {
	at := time.Now()
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	m := ai2StrategySignal(a)("SBER")
	if err := os.Remove(a.release.certificate); err != nil {
		t.Fatal(err)
	}
	p := ai2ProgSignal(a)("SBER")
	if !m.Fired || m.Signal != strategy.Buy || p.Fired || p.Signal != strategy.Hold {
		t.Fatal("negative control did not reproduce split observations", m, p)
	}
	t.Log("old split calls: module BUY from accepted observation, forecast HOLD after certificate removal; no broker calls")
}
