package tune

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/strictjson"
)

type TransferInspection struct {
	Schema                   string   `json:"schema"`
	PolicyVersion            int      `json:"policyVersion"`
	LedgerRecords            int      `json:"ledgerRecords"`
	LedgerFingerprintMatched bool     `json:"ledgerFingerprintMatched"`
	HoldPresent              bool     `json:"holdPresent"`
	NativeFieldsChecked      bool     `json:"nativeFieldsChecked"`
	Review                   []string `json:"review"`
	ExecutionAuthorized      bool     `json:"executionAuthorized"`
	ValidatedOOS             bool     `json:"validatedOOS"`
	LiveApproved             bool     `json:"liveApproved"`
}

func transferJSON(raw []byte, target any) error {
	if len(raw) == 0 || len(raw) > 64<<20 || strictjson.Check(raw) != nil {
		return fmt.Errorf("JSON_OR_BUDGET")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(target)
}

// This never calls NewLiveProvider: startup may reset canary counters, append
// diagnostics and persist holds. Inspection preserves every original byte.
func InspectTransferState(table, ledger, bases, hold []byte, at time.Time) (TransferInspection, error) {
	r := TransferInspection{Schema: "policy-transfer-inspection-v1", Review: []string{"owner_execution_flags_not_observed"}}
	if at.IsZero() {
		return r, fmt.Errorf("policy inspection: OBSERVATION_REQUIRED")
	}
	var t LiveTable
	if len(table) > 0 {
		if transferJSON(table, &t) != nil || t.Cells == nil || t.Axes == nil || validatePolicyTable(&t) != nil {
			return r, fmt.Errorf("policy inspection: POLICY_INVALID")
		}
		r.PolicyVersion = t.Version
		r.HoldPresent = t.EntryHold != nil
		if t.SchemaVersion != PolicyStateSchema {
			r.Review = append(r.Review, "legacy_policy_schema")
		}
	}
	var records []tradeRec
	var legacy string
	if len(ledger) > 0 {
		var wire ledgerFile
		if transferJSON(ledger, &wire) != nil {
			return r, fmt.Errorf("policy inspection: LEDGER_JSON_INVALID")
		}
		var err error
		records, legacy, err = decodeLearningLedgerAt(ledger, at)
		if err != nil {
			return r, fmt.Errorf("policy inspection: LEDGER_NATIVE_INVALID")
		}
	}
	r.LedgerRecords = len(records)
	if legacy != "" {
		r.Review = append(r.Review, "legacy_ledger_unreconciled")
	}
	p := LiveProvider{tbl: &t, ledger: records, unverifiedLedger: legacy}
	digest, err := p.learningLedgerFingerprintLocked()
	if err != nil {
		return r, fmt.Errorf("policy inspection: LEDGER_FINGERPRINT_INVALID")
	}
	if len(records) > 0 || t.LedgerSHA256 != "" {
		r.LedgerFingerprintMatched = t.LedgerSHA256 == digest
		if !r.LedgerFingerprintMatched {
			r.Review = append(r.Review, "policy_ledger_checkpoint_mismatch")
		}
	}
	if len(bases) > 0 {
		var pin basesPin
		if transferJSON(bases, &pin) != nil || !validBases(pin.Pinned) || !validBases(pin.Flags) || pin.Pinned.MinScore < pin.Flags.MinScore || pin.Pinned.RVOLMin < pin.Flags.RVOLMin || pin.Pinned.MinTurnover < pin.Flags.MinTurnover || basesEqual(pin.Pinned, Bases{}) {
			return r, fmt.Errorf("policy inspection: BASES_INVALID_OR_RELAXING")
		}
	}
	if len(hold) > 0 {
		var marker EntryHoldState
		if transferJSON(hold, &marker) != nil || validateEntryHold(&marker) != nil {
			return r, fmt.Errorf("policy inspection: HOLD_INVALID")
		}
		r.HoldPresent = true
	}
	if r.HoldPresent {
		r.Review = append(r.Review, "existing_entry_hold_preserved")
	}
	if t.Sustain != nil && t.Sustain.Degraded {
		r.Review = append(r.Review, "existing_degradation_preserved")
	}
	r.NativeFieldsChecked = true
	return r, nil
}
