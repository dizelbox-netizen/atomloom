package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNativeRunForeignEngineCannotConsumeIdenticalNumericEpochEvidence(t *testing.T) {
	e, _, a := evidenceEngine(t, "", false)
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil || basis == nil || e.checkBrokerEntryEvidence(a, basis, time.Now()) != nil {
		t.Fatal("own fresh broker evidence positive control unavailable", err)
	}
	other, _, _ := evidenceEngine(t, "", false)
	if other.positionEpoch != e.positionEpoch || len(other.ledger) != len(e.ledger) || other.positionSigner.prefix == e.positionSigner.prefix {
		t.Fatal("fixture did not create independent runtimes with identical numeric state")
	}
	checks := len(basis.checks)
	if err := other.checkBrokerEntryEvidence(a, basis, time.Now()); err == nil {
		t.Fatal("foreign runtime broker evidence passed an identical numeric epoch gate")
	}
	if len(basis.checks) != checks {
		t.Fatal("refused foreign engine modified the original owner's financial checks")
	}
}

func TestNativeRunForeignCheckpointCannotClaimCurrentPositionSnapshot(t *testing.T) {
	in := runtimeChainFixture(t, true, "accounting-financial")
	if _, err := verifyRuntimeChain(in); err != nil {
		t.Fatal("native runtime positive control failed", err)
	}
	state, err := decodeEngineCheckpoint(in.Checkpoint)
	if err != nil || state.AccountingOrigin == nil {
		t.Fatal("checkpoint native origin unavailable", err)
	}
	state.AccountingOrigin.RunID = strings.Repeat("f", 32)
	state.AccountingOrigin.Digest = accountingOriginDigest(*state.AccountingOrigin)
	in.Checkpoint, _ = json.Marshal(state)
	r, err := verifyRuntimeChain(in)
	if err == nil && r.AccountingCheckpoint != nil && r.AccountingCheckpoint.PositionSnapshotMatched {
		t.Fatal("foreign recorded RunID retained current position snapshot coverage")
	}
}
