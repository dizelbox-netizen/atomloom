package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAccountingCheckpointOriginNativeExactAndExtendedSourceControls(t *testing.T) {
	for _, extended := range []bool{false, true} {
		e, path := originalHoldEngine(t)
		e.mu.Lock()
		e.ledger["A"] = &ledgerPos{qty: 5, avg: 100}
		e.positionChangedLocked("A", 0, 5)
		e.accountingHaltLocked("A", "known financial restriction")
		e.mu.Unlock()
		e.saveState()
		st := checkpointSafety(t, path)
		o := st.AccountingOrigin
		if o == nil || o.Source == nil || !o.Source.Durable || o.SourceIssue != "" || o.Source.Records != 1 ||
			o.PositionEpoch != e.positionEpoch || o.RunID != e.positionSigner.prefix || !reflect.DeepEqual(o.PositionVersions, e.positionVersions) {
			t.Fatal("native origin does not describe its same-lock checkpoint", o)
		}
		if extended {
			e.mu.Lock()
			e.uncertainExecutionLocked("B", "later distinct unresolved request")
			e.mu.Unlock()
		}
		r := recoveryEngine(t, path, &fakeBroker{}, nil)
		r.RestoreState()
		if r.positionSigner.prefix == o.RunID || r.uncertainTickers["*"] || r.accountingIssues["A"] == "" ||
			r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}) != nil || r.uncertainTickers["B"] != extended {
			t.Fatal("valid source extension or safe financial reduction was refused, or old run capability restored", extended)
		}
		if extended && r.checkAccountingOrder(Action{Ticker: "B", Shares: 2}) == nil {
			t.Fatal("later original uncertainty was lost")
		}
		r.saveState()
		if checkpointSafety(t, path).AccountingOrigin.RunID != r.positionSigner.prefix {
			t.Fatal("new checkpoint copied the old runtime identity")
		}
	}
}

func TestAccountingCheckpointOriginWriterPreservesMinimumBeforeCache(t *testing.T) {
	e, path := originalHoldEngine(t)
	e.HoldNewEntries("native required minimum")
	e.saveState()
	original, _ := os.ReadFile(path)
	for _, kind := range []string{"drop-origin", "drop-source", "shorter", "different-prefix"} {
		t.Run(kind, func(t *testing.T) {
			st := checkpointSafety(t, path)
			switch kind {
			case "drop-origin":
				st.AccountingOrigin = nil
			case "drop-source":
				st.AccountingOrigin.Source = nil
				st.AccountingOrigin.SourceIssue = "original_source_unavailable"
			case "shorter":
				j, _ := parseAccountingOriginal(nil)
				st.AccountingOrigin.Source = j.reference()
				st.AccountingOrigin.Source.Durable = true
			case "different-prefix":
				st.AccountingOrigin.Source.PrefixSHA256 = strings.Repeat("f", 64)
			}
			if st.AccountingOrigin != nil {
				st.AccountingOrigin.Digest = accountingOriginDigest(*st.AccountingOrigin)
			}
			st.SavedAt = time.Time{}
			cache, _ := json.Marshal(st)
			before := append([]byte(nil), cache...)
			if err := SaveEngineStateIfChanged(path, *st, &cache); err == nil || !strings.Contains(err.Error(), "cannot weaken") {
				t.Fatal("writer/cache removed the known original boundary", kind, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, original) || !bytes.Equal(cache, before) {
				t.Fatal("refused writer changed source checkpoint/cache", err)
			}
		})
	}
}

func TestAccountingCheckpointOriginNativeVersionCannotDowngradeEvenWhenEmpty(t *testing.T) {
	e, path := originalHoldEngine(t)
	e.saveState()
	st := checkpointSafety(t, path)
	if st.AccountingVersion != 3 || st.AccountingOrigin == nil {
		t.Fatal("native origin contract was not versioned")
	}
	original, _ := os.ReadFile(path)
	st.AccountingVersion, st.AccountingOrigin = 2, nil
	st.SavedAt = time.Time{}
	cache, _ := json.Marshal(st)
	before := append([]byte(nil), cache...)
	if err := SaveEngineStateIfChanged(path, *st, &cache); err == nil || !strings.Contains(err.Error(), "cannot downgrade") {
		t.Fatal("empty native checkpoint silently became legacy", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, cache) || !bytes.Equal(original, after) {
		t.Fatal("refused downgrade changed file/cache")
	}
}

func TestAccountingCheckpointOriginMalformedNativeSectionsRemainQuarantined(t *testing.T) {
	e, path := originalHoldEngine(t)
	e.HoldNewEntries("native schema control")
	e.saveState()
	original, _ := os.ReadFile(path)
	for _, kind := range []string{"missing-origin", "null", "future", "missing-run", "null-versions", "unknown", "digest", "invalid-ref", "null-durable"} {
		t.Run(kind, func(t *testing.T) {
			var document map[string]any
			_ = json.Unmarshal(original, &document)
			o := document["accountingOrigin"].(map[string]any)
			switch kind {
			case "missing-origin":
				delete(document, "accountingOrigin")
			case "null":
				document["accountingOrigin"] = nil
			case "future":
				o["version"] = 2
			case "missing-run":
				delete(o, "runID")
			case "null-versions":
				o["positionVersions"] = nil
			case "unknown":
				o["allowLive"] = true
			case "digest":
				o["digest"] = strings.Repeat("f", 64)
			case "invalid-ref":
				o["source"].(map[string]any)["Bytes"] = -1
			case "null-durable":
				o["source"].(map[string]any)["Durable"] = nil
			}
			raw, _ := json.Marshal(document)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadEngineState(path); err == nil {
				t.Fatal("malformed native origin became a usable checkpoint", kind)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			r.RestoreState()
			r.saveState()
			after, _ := os.ReadFile(path)
			if !r.fillRecoveryBlocked() || !bytes.Equal(raw, after) {
				t.Fatal("unsupported native checkpoint was used or overwritten")
			}
		})
	}
}

func TestAccountingCheckpointOriginLostSourceBackupRetainsBoundaryAndUncertainty(t *testing.T) {
	e, path := originalHoldEngine(t)
	e.HoldNewEntries("native required source")
	e.saveState()
	before := checkpointSafety(t, path).AccountingOrigin.Source
	if err := os.Remove(path + ".holds.jsonl"); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	r.saveState()
	st := checkpointSafety(t, path)
	if !st.AccountingSafety.Uncertain["*"] || st.AccountingOrigin.SourceIssue != "original_source_unavailable" || !reflect.DeepEqual(before, st.AccountingOrigin.Source) {
		t.Fatal("backup lost its known minimum or uncertainty", st.AccountingOrigin)
	}
	if _, err := os.Stat(path + ".holds.jsonl"); !os.IsNotExist(err) {
		t.Fatal("backup invented a replacement original journal")
	}
	r2 := recoveryEngine(t, path, &fakeBroker{}, nil)
	r2.RestoreState()
	r2.ledger["A"] = &ledgerPos{qty: 5}
	if r2.checkAccountingOrder(Action{Ticker: "A", Shares: 1}) == nil {
		t.Fatal("a second restart cleared source-loss uncertainty")
	}
}

func TestAccountingCheckpointOriginRuntimeBoundaryAndHistoricalCompatibility(t *testing.T) {
	for _, mode := range []string{"accounting-success", "accounting-financial", "accounting-uncertain", "accounting-risk"} {
		t.Run(mode, func(t *testing.T) {
			in := runtimeChainFixture(t, true, mode)
			r, err := verifyRuntimeChain(in)
			if err != nil || r.AccountingCheckpoint == nil || !r.AccountingCheckpoint.PositionSnapshotMatched ||
				!r.AccountingCheckpoint.OriginalPrefixMatched || !r.AccountingCheckpoint.RestrictionStateMatched ||
				!r.AccountingCheckpoint.ConsumedPrefixesWithinBoundary || r.AccountingCheckpoint.FullHoldProvenance ||
				r.AccountingCheckpoint.CompletePriorEpochHistory || r.ExecutionAuthorized {
				t.Fatal("native checkpoint boundary missing or overstated", err, r.AccountingCheckpoint)
			}
			if r.AccountingCheckpoint.SourceDurable != (mode == "accounting-financial" || mode == "accounting-uncertain") {
				t.Fatal("uncreated empty source became durable")
			}
			state, _ := decodeEngineCheckpoint(in.Checkpoint)
			state.AccountingOrigin.Source.PrefixSHA256 = strings.Repeat("f", 64)
			state.AccountingOrigin.Digest = accountingOriginDigest(*state.AccountingOrigin)
			in.Checkpoint, _ = json.Marshal(state)
			if _, err := verifyRuntimeChain(in); err == nil || !strings.Contains(err.Error(), "checkpoint prefix") {
				t.Fatal("coherent foreign checkpoint source passed common runtime", err)
			}
			state.AccountingOrigin = nil
			state.AccountingVersion = 2 // explicit historical format, not a native v3 omission
			// A historical file predates the manual-control extension as well.
			state.ExecutionControl = nil
			in.Checkpoint, _ = json.Marshal(state)
			legacy, err := verifyRuntimeChain(in)
			if err != nil || legacy.AccountingCheckpoint != nil || legacy.ExecutionAuthorized {
				t.Fatal("legacy origin absence was fabricated or refused", err)
			}
		})
	}
}
