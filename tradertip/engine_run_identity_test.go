package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Generate a genuine historical shape, including nested copies of financial
// checks. This is a test-only conversion, never a persisted-state migration.
func legacyRunPreflightForTest(r *entryPreflightRecord) {
	if r.Preflight != nil {
		r.Preflight.Schema, r.Preflight.PositionRunID = entryPreflightSchema, ""
	}
	for i := range r.Checks {
		r.Checks[i].PositionRunID = ""
	}
	for i := range r.AdaptiveChecks {
		if r.AdaptiveChecks[i].BrokerCheck != nil {
			r.AdaptiveChecks[i].BrokerCheck.PositionRunID = ""
		}
	}
	for i := range r.AccountingChecks {
		if r.AccountingChecks[i].Schema == "consumed-independent-hold-v3-run-position" {
			r.AccountingChecks[i].Schema = "consumed-independent-hold-v2-position"
		}
		r.AccountingChecks[i].PositionRunID = ""
	}
}

func TestNativeRunCurrentCycleRequestGuardsAndCheckpointAgree(t *testing.T) {
	for _, mode := range []string{"accounting-success", "accounting-financial", "accounting-uncertain", "accounting-risk"} {
		t.Run(mode, func(t *testing.T) {
			in := runtimeChainFixture(t, true, mode)
			r, err := verifyRuntimeChain(in)
			if err != nil || r.AccountingCheckpoint == nil || r.AccountingCheckpoint.RunIdentityMatched == nil ||
				!*r.AccountingCheckpoint.RunIdentityMatched || len(r.AccountingEvidence) != 1 ||
				r.AccountingEvidence[0].RunIdentityBound == nil || !*r.AccountingEvidence[0].RunIdentityBound || r.ExecutionAuthorized {
				t.Fatal("native run identity chain missing or overstated", err)
			}
			pairs, err := readEntryPreflights(bytes.NewReader(in.Preflights), maxEntryPreflightJournalBytes)
			if err != nil || len(pairs) != 1 || pairs[0].Prepared.Preflight.Schema != entryPreflightRunSchema {
				t.Fatal("native versioned preflight unavailable", err)
			}
			run := pairs[0].Prepared.Preflight.PositionRunID
			if !validPositionRunID(run) || run != r.AccountingCheckpoint.RunID {
				t.Fatal("closing origin differs from original runtime")
			}
			seen := 0
			for _, cycle := range r.Cycles {
				for _, action := range cycle.Actions {
					if action.RunIdentityVerified == nil || !*action.RunIdentityVerified {
						t.Fatal("native request lost original cycle runtime")
					}
					seen++
				}
			}
			if seen != 1 {
				t.Fatal("wrong native request count", seen)
			}
			for _, c := range pairs[0].Concluded.AccountingChecks {
				if c.Schema != "consumed-independent-hold-v3-run-position" || c.PositionRunID != run {
					t.Fatal("native accounting guard came from a different runtime")
				}
			}
			exportRuntimeChain(t, in, r, "native-run-"+mode)
		})
	}
}

func TestNativeRunCoherentForeignPreflightCannotBorrowCurrentCycle(t *testing.T) {
	in := runtimeChainFixture(t, true, "accounting-success")
	in.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
		foreign := strings.Repeat("f", 32)
		if r.Preflight != nil {
			r.Preflight.PositionRunID = foreign
		}
		for i := range r.Checks {
			r.Checks[i].PositionRunID = foreign
		}
		for i := range r.AdaptiveChecks {
			if r.AdaptiveChecks[i].BrokerCheck != nil {
				r.AdaptiveChecks[i].BrokerCheck.PositionRunID = foreign
			}
		}
		for i := range r.AccountingChecks {
			r.AccountingChecks[i].PositionRunID = foreign
		}
	})
	if _, err := readEntryPreflights(bytes.NewReader(in.Preflights), maxEntryPreflightJournalBytes); err != nil {
		t.Fatal("coherent negative control failed before runtime join", err)
	}
	if _, err := verifyRuntimeChain(in); err == nil || !strings.Contains(err.Error(), "run identity differs from original cycle") {
		t.Fatal("foreign coherent preflight borrowed the original cycle runtime", err)
	}
}

func TestNativeRunMissingFinalIdentityAndContractCannotDowngrade(t *testing.T) {
	original := runtimeChainFixture(t, true, "accounting-success")
	for _, kind := range []string{"preflight-run", "guard-run", "financial-run", "foreign-guard", "drop-contract"} {
		t.Run(kind, func(t *testing.T) {
			in := original
			in.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
				if kind == "drop-contract" {
					r.AccountingRequired, r.AccountingAdapterGuardRequired, r.AccountingChecks = nil, nil, nil
				} else if kind == "preflight-run" && r.Preflight != nil {
					r.Preflight.PositionRunID = ""
				} else if r.Phase == "concluded" {
					switch kind {
					case "guard-run":
						r.AccountingChecks[len(r.AccountingChecks)-1].PositionRunID = ""
					case "foreign-guard":
						r.AccountingChecks[len(r.AccountingChecks)-1].PositionRunID = strings.Repeat("f", 32)
					case "financial-run":
						r.Checks[len(r.Checks)-1].PositionRunID = strings.Repeat("f", 32)
					}
				}
			})
			if _, err := verifyRuntimeChain(in); err == nil {
				t.Fatal("native runtime identity or required contract was removed", kind)
			}
		})
	}
}

func TestNativeRunLateContextChangeRemainsTruthfulUnsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &preflightContextBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	if err := configureDecisionAudit(e, filepath.Join(filepath.Dir(path), "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.closeDecisionAudit() })
	b.beforeGuard = func() {
		e.mu.Lock()
		e.positionSigner = newPositionReferenceSigner()
		e.mu.Unlock()
	}
	a := freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 3, Price: 100, StopDist: .05}, time.Now())
	if err := e.place(context.Background(), a, nil); err == nil || len(b.requests) != 0 || b.cash != 10000 {
		t.Fatal("changed runtime context reached broker effect", err)
	}
	raw, err := os.ReadFile(path + ".entry-preflights.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := readEntryPreflights(bytes.NewReader(raw), maxEntryPreflightJournalBytes)
	if err != nil || len(pairs) != 1 || pairs[0].Concluded.Outcome != "adapter_guard_unsent" {
		t.Fatal("truthful runtime invalidation became corrupt/successful receipt", err)
	}
	coverage, err := verifyAccountingPreflightPair(pairs[0].Prepared, pairs[0].Concluded)
	if err != nil || coverage.RunIdentityBound || coverage.FinalStagesComplete {
		t.Fatal("denied runtime context obtained complete run coverage", err, coverage)
	}
}

func TestNativeRunHistoricalPreflightStaysExplicitlyUnverified(t *testing.T) {
	in := runtimeChainFixture(t, true, "accounting-success")
	in.Preflights = runtimeRehashPreflights(t, in.Preflights, legacyRunPreflightForTest)
	r, err := verifyRuntimeChain(in)
	if err != nil || r.AccountingEvidence[0].RunIdentityBound != nil || r.ExecutionAuthorized ||
		!containsBinding(r.MissingBindings, "runtime_position_run_identity_unverified") {
		t.Fatal("historical preflight acquired a current runtime identity", err)
	}
	if r.Cycles[0].Actions[0].RunIdentityVerified == nil || *r.Cycles[0].Actions[0].RunIdentityVerified {
		t.Fatal("missing historical runtime became positive current proof")
	}
}

func TestNativeRunNewObservationSchemasRequireCanonicalIdentity(t *testing.T) {
	_, _, pairs := preflightReceiptFixture(t)
	for _, id := range []string{"", "short", strings.Repeat("A", 32), strings.Repeat("z", 32)} {
		o := *pairs[0].Prepared.Preflight
		o.PositionRunID = id
		if verifyEntryPreflight(&o) == nil {
			t.Fatal("native preflight accepted a missing/noncanonical runtime", id)
		}
		envelope, row, observation := cycleInputsFixture(t)
		observation.Account.PositionRunID = id
		raw, _ := json.Marshal(observation)
		envelope.Input.CycleInputsID = cycleValueID(observation)
		if _, err := verifyCycleInputs([]byte(row.Profile), envelope, string(raw)); err == nil {
			t.Fatal("native cycle accepted a missing/noncanonical runtime", id)
		}
	}
}

func TestNativeRunRestartDoesNotRestoreOldBrokerEvidenceIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e, _, a := evidenceEngine(t, path, false)
	e.RestoreState()
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	other, _, _ := evidenceEngine(t, path, false)
	other.RestoreState()
	if other.positionEpoch != e.positionEpoch || other.positionSigner.prefix == e.positionSigner.prefix {
		t.Fatal("restart fixture lacks the numeric epoch collision")
	}
	if err := other.checkBrokerEntryEvidence(a, basis, time.Now()); err == nil {
		t.Fatal("saved origin restored an old process's broker evidence")
	}
	if fresh, err := other.checkBrokerAccountEvidence(a, false); err != nil || other.checkBrokerEntryEvidence(a, fresh, time.Now()) != nil {
		t.Fatal("new own preflight after restart was refused", err)
	}
}
