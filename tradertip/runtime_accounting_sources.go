package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// One captured account/session consumes one original hold stream. Other
// sessions are checked separately; no source path is inferred from a receipt.
type runtimeAccountingCatalogue struct {
	Schema, Session, Journal string
}

type runtimeAccountingReadBinding struct {
	Stage, ReadID, PrefixSHA256 string
	Records, Native, Legacy     int
	OriginalMatched             bool
	Issue                       string `json:",omitempty"`
}

type runtimeAccountingBinding struct {
	RunIdentityBound                                  *bool `json:",omitempty"`
	RequestID, PreparedID, ConcludedID                string
	ContractBound, PositionBound, FinalStagesComplete bool
	OriginalSourcesMatched                            bool
	FullHoldProvenance                                bool
	Reads                                             []runtimeAccountingReadBinding
	Status                                            string
}

func verifyRuntimeAccounting(in runtimeChainInputs, pairs map[string]entryPreflightPair, result *runtimeChainResult, gaps map[string]bool) error {
	var catalogue runtimeAccountingCatalogue
	if len(in.AccountingSources) > 32<<20 || decisionStrictJSON(in.AccountingSources, &catalogue) != nil ||
		catalogue.Schema != "runtime-original-accounting-v1" || catalogue.Session != result.Session || len(catalogue.Journal) > maxAccountingOriginalBytes {
		return fmt.Errorf("bounded original accounting catalogue/session required")
	}
	raw := []byte(catalogue.Journal)
	if _, err := parseAccountingOriginal(raw); err != nil {
		return err
	}
	ids := make([]string, 0, len(pairs))
	for id := range pairs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) > 1024 {
		return fmt.Errorf("runtime accounting requests exceed budget")
	}
	result.AccountingEvidence = []runtimeAccountingBinding{}
	gaps["accounting_checkpoint_epoch_and_complete_hold_history"] = true
	cache := map[string]accountingOriginalReport{}
	used, reads, work := false, 0, 0
	deadline := time.Now().Add(30 * time.Second)
	for _, id := range ids {
		pair := pairs[id]
		coverage, err := verifyAccountingPreflightPair(pair.Prepared, pair.Concluded)
		if err != nil {
			return err
		}
		b := runtimeAccountingBinding{RequestID: id, PreparedID: pair.Prepared.Digest, ConcludedID: pair.Concluded.Digest,
			ContractBound: coverage.ContractBound, PositionBound: coverage.PositionBound, FinalStagesComplete: coverage.FinalStagesComplete,
			OriginalSourcesMatched: len(pair.Concluded.AccountingChecks) > 0, Reads: []runtimeAccountingReadBinding{}}
		if pair.Prepared.Preflight != nil && pair.Prepared.Preflight.Schema == entryPreflightRunSchema {
			runBound := coverage.RunIdentityBound
			b.RunIdentityBound = &runBound
			if !runBound {
				gaps["accounting_original_runtime_identity_unverified"] = true
			}
		}
		if !b.ContractBound {
			gaps["accounting_required_guard_contract_unverified"] = true
		}
		if !b.PositionBound {
			gaps["accounting_original_position_identity_unverified"] = true
		}
		for _, read := range pair.Concluded.AccountingChecks {
			reads++
			if reads > 4096 || time.Now().After(deadline) {
				return fmt.Errorf("runtime accounting read/time budget exceeded")
			}
			encoded, _ := json.Marshal(read)
			x := runtimeAccountingReadBinding{Stage: read.Stage, ReadID: adaptiveSourceHash(encoded)}
			if read.Source == nil {
				x.Issue = read.SourceIssue
				if x.Issue == "" {
					x.Issue = "legacy_original_accounting_source_unavailable"
				}
				b.OriginalSourcesMatched = false
				gaps["accounting_original_source_unverified"] = true
				b.Reads = append(b.Reads, x)
				continue
			}
			prefix, err := accountingReadPrefix(raw, &read)
			if err != nil {
				return err
			}
			used = true
			refRaw, _ := json.Marshal(read.Source)
			key := adaptiveSourceHash(refRaw)
			report, exists := cache[key]
			if !exists {
				if len(prefix) > (128<<20)-work {
					return fmt.Errorf("runtime accounting replay work exceeds budget")
				}
				work += len(prefix)
				report, err = replayAccountingOriginal(raw, &read)
				if err != nil {
					return err
				}
				cache[key] = report
			} else {
				state, _ := json.Marshal(read.State)
				if adaptiveSourceHash(state) != report.Reference.StateSHA256 {
					return fmt.Errorf("runtime accounting state differs from original prefix")
				}
			}
			x.PrefixSHA256, x.Records, x.Native, x.Legacy, x.OriginalMatched = report.Reference.PrefixSHA256, report.Reference.Records,
				report.Reference.Native, report.Reference.Legacy, true
			if x.Legacy > 0 {
				gaps["accounting_legacy_prefix_authenticity_unverified"] = true
			}
			b.Reads = append(b.Reads, x)
		}
		b.Status = "MATCHED_ORIGINAL_ACCOUNTING_INPUTS"
		if !b.ContractBound || !b.PositionBound || !b.OriginalSourcesMatched {
			b.Status = "INCOMPLETE_ACCOUNTING_EVIDENCE"
		}
		result.AccountingEvidence = append(result.AccountingEvidence, b)
	}
	if !used && len(raw) > 0 {
		return fmt.Errorf("accounting catalogue contains an unconsumed source")
	}
	return nil
}
