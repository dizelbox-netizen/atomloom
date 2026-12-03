package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/strategy"
)

func TestParameterAuditActualCycleRetainsOriginalParameterProfile(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), br, nil)
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionTestCode, 2<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "audit/parameter-profiles.jsonl"))
	if err != nil || len(raw) == 0 {
		t.Fatal("actual cycle has no original parameter profile to bind to its decision", err)
	}
	if br.buys+br.sells != 0 {
		t.Fatal("HOLD evidence cycle submitted a mock order")
	}
}
