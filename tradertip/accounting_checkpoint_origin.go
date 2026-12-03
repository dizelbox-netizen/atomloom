package main

// A native checkpoint records its minimum original hold prefix and a detached
// position snapshot. This is not a complete commit/epoch history or a source of
// runtime capabilities. No signer key is serialized or restored.
import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

type accountingCheckpointOrigin struct {
	Version          int                        `json:"version"`
	RunID            string                     `json:"runID"`
	PositionEpoch    uint64                     `json:"positionEpoch"`
	PositionVersions map[string]positionVersion `json:"positionVersions"`
	Source           *accountingOriginalRef     `json:"source,omitempty"`
	SourceIssue      string                     `json:"sourceIssue,omitempty"`
	Digest           string                     `json:"digest"`
}

func accountingJSONHash(v any) string {
	raw, _ := json.Marshal(v)
	return adaptiveSourceHash(raw)
}

func accountingOriginDigest(o accountingCheckpointOrigin) string {
	o.Digest = ""
	return accountingJSONHash(o)
}

func validAccountingOriginalRef(r *accountingOriginalRef) bool {
	return r != nil && r.Schema == accountingOriginalSchema && decisionValidHash(r.PrefixSHA256) &&
		decisionValidHash(r.StateSHA256) && r.Bytes >= 0 && r.Bytes <= maxAccountingOriginalBytes &&
		r.Records >= 0 && r.Records <= maxAccountingOriginalRecords && r.Native >= 0 && r.Legacy >= 0 &&
		r.Native+r.Legacy == r.Records && (r.Records == 0) == (r.Bytes == 0) &&
		(r.Native == 0 || !r.LatestAt.IsZero())
}

func validateAccountingCheckpointOrigin(st *engineStateJSON) error {
	o := st.AccountingOrigin
	if o == nil {
		if st.AccountingVersion >= 3 {
			return fmt.Errorf("native accounting checkpoint origin required")
		}
		return nil // historical absence does not gain a native source anchor
	}
	bad := func() error { return fmt.Errorf("invalid independent accounting checkpoint origin") }
	if st.AccountingVersion != 3 || o.Version != 1 || !validPositionRunID(o.RunID) ||
		o.PositionEpoch == 0 || o.PositionVersions == nil || len(o.PositionVersions) > 4096 ||
		st.AccountingSafety == nil ||
		o.Digest != accountingOriginDigest(*o) {
		return bad()
	}
	for ticker := range o.PositionVersions {
		if strings.TrimSpace(ticker) == "" || len(ticker) > 128 {
			return bad()
		}
	}
	if o.Source != nil && (!validAccountingOriginalRef(o.Source) || !st.SavedAt.IsZero() && o.Source.LatestAt.After(st.SavedAt)) {
		return bad()
	}
	switch o.SourceIssue {
	case "":
		if o.Source == nil || !o.Source.Durable {
			return bad()
		}
	case "original_source_not_durable":
		if o.Source == nil || o.Source.Durable {
			return bad()
		}
	case "original_source_unavailable":
		// A prior minimum boundary may survive a later source failure.
	default:
		return bad()
	}
	return nil
}

func accountingBoundaryPrefix(raw []byte, exists bool, ref *accountingOriginalRef) error {
	if !validAccountingOriginalRef(ref) || !ref.Durable || !exists || ref.Bytes > len(raw) {
		return fmt.Errorf("checkpointed independent hold prefix unavailable")
	}
	j, err := parseAccountingOriginal(raw[:ref.Bytes])
	if err != nil {
		return err
	}
	actual := j.reference()
	actual.Durable = true
	if !reflect.DeepEqual(actual, ref) {
		return fmt.Errorf("checkpointed independent hold prefix differs")
	}
	return nil
}

// Caller holds mu. Never append diagnostics into a replaced/missing source.
func (e *Engine) restoreAccountingOriginLocked(st *engineStateJSON) error {
	if st == nil || st.AccountingOrigin == nil || st.AccountingOrigin.Source == nil || !st.AccountingOrigin.Source.Durable {
		return nil
	}
	ref := *st.AccountingOrigin.Source
	j := e.ensureAccountingOriginalLocked()
	prior := e.accountingBoundary
	if prior == nil || ref.Bytes >= prior.Bytes {
		e.accountingBoundary = &ref
	}
	if j.failed || accountingBoundaryPrefix(j.raw, j.exists, &ref) != nil ||
		prior != nil && accountingBoundaryPrefix(j.raw, j.exists, prior) != nil {
		j.failed = true
		e.latchAccountingSourceUnknownLocked()
		return fmt.Errorf("original independent hold source lost its checkpointed prefix")
	}
	return nil
}

// Capture under the same mu as the checkpoint's restrictions and ledger. File
// verification belongs to persistence, never to the final submission guard.
func (e *Engine) captureAccountingOriginLocked(st *engineStateJSON) error {
	j := e.ensureAccountingOriginalLocked()
	if !j.failed && j.path != "" {
		actual, err := readAccountingOriginal(j.path)
		if err != nil || j.exists && !actual.exists || adaptiveSourceHash(actual.raw) != adaptiveSourceHash(j.raw) || j.latest.After(time.Now()) {
			j.failed = true
			e.latchAccountingSourceUnknownLocked()
		}
	}
	o := &accountingCheckpointOrigin{Version: 1, RunID: e.positionSigner.prefix, PositionEpoch: e.positionEpoch,
		PositionVersions: map[string]positionVersion{}}
	for ticker, v := range e.positionVersions {
		o.PositionVersions[ticker] = v
	}
	if j.failed {
		o.SourceIssue = "original_source_unavailable"
		if e.accountingBoundary != nil {
			ref := *e.accountingBoundary
			o.Source = &ref
		}
	} else {
		o.Source = j.reference()
		if !o.Source.Durable {
			o.SourceIssue = "original_source_not_durable"
		}
	}
	var err error
	st.AccountingSafety, err = e.accountingSafetyCheckpointLocked()
	if err != nil {
		return err
	}
	o.Digest, st.AccountingOrigin = accountingOriginDigest(*o), o
	if err := validateAccountingCheckpointOrigin(st); err != nil {
		return err
	}
	if o.Source != nil && o.Source.Durable {
		ref := *o.Source
		e.accountingBoundary = &ref
	}
	return nil
}

func checkAccountingOriginNotWeakened(previous, next *accountingCheckpointOrigin) error {
	if previous == nil || previous.Source == nil || !previous.Source.Durable {
		return nil
	}
	if next == nil || next.Source == nil || !next.Source.Durable || next.Source.Bytes < previous.Source.Bytes ||
		next.Source.Bytes == previous.Source.Bytes && !reflect.DeepEqual(previous.Source, next.Source) {
		return fmt.Errorf("cannot weaken checkpointed independent hold source boundary")
	}
	return nil
}

type runtimeAccountingCheckpointBinding struct {
	RunIdentityMatched                             *bool `json:",omitempty"`
	OriginID, RunID                                string
	PositionEpoch                                  uint64
	PositionSnapshotMatched, OriginalPrefixMatched bool
	SourceDurable, RestrictionStateMatched         bool
	ConsumedPrefixesWithinBoundary                 bool
	CompletePriorEpochHistory, FullHoldProvenance  bool
	SourceIssue                                    string `json:",omitempty"`
}

func verifyRuntimeAccountingCheckpoint(in runtimeChainInputs, closing cycleAccountObservation, pairs map[string]entryPreflightPair, result *runtimeChainResult, gaps map[string]bool) error {
	state, err := decodeEngineCheckpoint(in.Checkpoint)
	if err != nil {
		return err
	}
	o := state.AccountingOrigin
	if o == nil {
		return nil // exact historical report compatibility, no native origin proof
	}
	var catalogue runtimeAccountingCatalogue
	if decisionStrictJSON(in.AccountingSources, &catalogue) != nil {
		return fmt.Errorf("original accounting catalogue required for checkpoint boundary")
	}
	b := &runtimeAccountingCheckpointBinding{OriginID: o.Digest, RunID: o.RunID, PositionEpoch: o.PositionEpoch,
		SourceIssue: o.SourceIssue, PositionSnapshotMatched: o.PositionEpoch == closing.PositionEpoch,
		ConsumedPrefixesWithinBoundary: o.Source != nil}
	if closing.PositionRunID != "" {
		matched := sameObservedRun(true, o.RunID, closing.PositionRunID)
		b.RunIdentityMatched = &matched
		if !matched {
			return fmt.Errorf("runtime accounting checkpoint run identity differs from closing original account")
		}
	}
	for ticker, position := range closing.Ledger {
		v := o.PositionVersions[ticker]
		b.PositionSnapshotMatched = b.PositionSnapshotMatched && position.Life == v.Life && position.Revision == v.Revision
	}
	for ticker, version := range o.PositionVersions {
		p := closing.Ledger[ticker]
		b.PositionSnapshotMatched = b.PositionSnapshotMatched && p.Life == version.Life && p.Revision == version.Revision
	}
	if o.Source != nil {
		ref := *o.Source
		ref.Durable = true // validate supplied prefix bytes without inventing a durable file
		if accountingBoundaryPrefix([]byte(catalogue.Journal), true, &ref) != nil {
			return fmt.Errorf("runtime accounting checkpoint prefix differs from original catalogue")
		}
		b.OriginalPrefixMatched, b.SourceDurable = true, o.Source.Durable
		b.RestrictionStateMatched = o.Source.StateSHA256 == accountingJSONHash(state.AccountingSafety)
	}
	for _, pair := range pairs {
		for _, read := range pair.Concluded.AccountingChecks {
			b.ConsumedPrefixesWithinBoundary = b.ConsumedPrefixesWithinBoundary && read.Source != nil && o.Source != nil && read.Source.Bytes <= o.Source.Bytes
		}
	}
	if !b.PositionSnapshotMatched || !b.SourceDurable || !b.OriginalPrefixMatched || !b.RestrictionStateMatched ||
		!b.ConsumedPrefixesWithinBoundary || b.SourceIssue != "" {
		gaps["accounting_checkpoint_origin_incomplete"] = true
	}
	// This minimum boundary does not prove every older checkpoint/epoch commit
	// or protect an arbitrarily removed later suffix beyond that saved boundary.
	result.AccountingCheckpoint = b
	return nil
}
