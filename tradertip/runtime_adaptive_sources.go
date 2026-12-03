package main

// Explicit, offline join between consumed native reads and original transition
// prefixes. No paths from receipts are opened, and no permission is granted.
import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"tradertip/internal/adaptation"
)

const runtimeAdaptiveSourcesSchema = "original-adaptive-epochs-v1"

type runtimeAdaptiveEpoch struct {
	Epoch, Journal string
}

type runtimeAdaptiveSources struct {
	Schema string
	Epochs []runtimeAdaptiveEpoch
}

type runtimeAdaptiveSourceBinding struct {
	Consumer, ReadID, Status, SnapshotID string
	CapturedAt                           time.Time
	Source                               *adaptiveSourceRef `json:",omitempty"`
	OriginalTransitionsReplayed          bool
	SnapshotMatched                      bool
	CheckpointInputsObserved             bool
	FullAdmissionProvenance              bool
	Issue                                string `json:",omitempty"`
	Scope                                string
}

type runtimeAdaptiveRead struct {
	consumer, id, state, issue string
	at                         time.Time
	source                     *adaptiveSourceRef
}

func parseRuntimeAdaptiveSources(raw []byte) (map[string][]byte, error) {
	var catalogue runtimeAdaptiveSources
	if len(raw) == 0 || len(raw) > 128<<20 || decisionStrictJSON(raw, &catalogue) != nil ||
		catalogue.Schema != runtimeAdaptiveSourcesSchema || catalogue.Epochs == nil || len(catalogue.Epochs) > 32 {
		return nil, fmt.Errorf("bounded original adaptive epoch catalogue required")
	}
	epochs := map[string][]byte{}
	total := 0
	for _, epoch := range catalogue.Epochs {
		n := len(epoch.Journal)
		if !decisionValidHash(epoch.Epoch) || epochs[epoch.Epoch] != nil || n < 1 || n > adaptiveSourceLimit-total || epoch.Journal[n-1] != '\n' {
			return nil, fmt.Errorf("original adaptive epochs repeated, incomplete or over budget")
		}
		epochs[epoch.Epoch] = []byte(epoch.Journal)
		total += n
	}
	return epochs, nil
}

func collectRuntimeAdaptiveReads(order []string, cycles map[string]*runtimeCycle, pairs map[string]entryPreflightPair) ([]runtimeAdaptiveRead, error) {
	reads := []runtimeAdaptiveRead{}
	add := func(consumer, mode, state string, at time.Time, ref *adaptiveSourceRef, issue string, receipt any) error {
		if mode != "CAPTURED" {
			if ref != nil || issue != "" {
				return fmt.Errorf("uncaptured adaptive read invented an original reference")
			}
			return nil
		}
		if len(reads) >= 4096 {
			return fmt.Errorf("consumed adaptive source reads exceed budget")
		}
		raw, err := json.Marshal(receipt)
		if err != nil {
			return fmt.Errorf("invalid consumed adaptive source read")
		}
		reads = append(reads, runtimeAdaptiveRead{consumer: consumer, id: adaptiveSourceHash(raw),
			state: state, at: at, source: ref, issue: issue})
		return nil
	}
	for _, id := range order {
		c := cycles[id]
		if c.profile.AdaptiveObservation != "" {
			var r adaptiveBlockingRead
			if decisionStrictJSON([]byte(c.profile.AdaptiveObservation), &r) != nil {
				return nil, fmt.Errorf("consumed adaptive blocking receipt invalid")
			}
			if err := add("adaptive_blocking", r.Mode, r.State, r.CapturedAt, r.Source, r.SourceIssue, r); err != nil {
				return nil, err
			}
		}
		indices := make([]int, 0, len(c.sizing))
		for i := range c.sizing {
			indices = append(indices, i)
		}
		sort.Ints(indices)
		for _, i := range indices {
			r := c.sizing[i].AdaptiveSizing
			if r == nil {
				return nil, fmt.Errorf("consumed adaptive sizing receipt missing")
			}
			if err := add("adaptive_sizing", r.Mode, r.State, r.CapturedAt, r.Source, r.SourceIssue, r); err != nil {
				return nil, err
			}
		}
	}
	ids := make([]string, 0, len(pairs))
	for id := range pairs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, check := range pairs[id].Concluded.AdaptiveChecks {
			r := check.Control
			if err := add("adaptive_final_capital", r.Mode, r.State, r.CapturedAt, r.Source, r.SourceIssue, r); err != nil {
				return nil, err
			}
		}
	}
	return reads, nil
}

// The next recorded BEGIN, when supplied, proves that a shorter reference was
// already stale at the consumed read. Later inputs are not replayed as if they
// had existed at that read. A partial suffix is not accepted as a boundary.
func checkAdaptiveSourceReadBoundary(journal []byte, ref adaptiveSourceRef, at time.Time) error {
	if at.IsZero() || ref.LastAt.After(at) || ref.Bytes < 1 || ref.Bytes > len(journal) {
		return fmt.Errorf("adaptive original reference unavailable at consumed read")
	}
	if ref.Bytes == len(journal) {
		return nil
	}
	tail := journal[ref.Bytes:]
	end := bytes.IndexByte(tail, '\n')
	var next adaptiveSourceRecord
	if end < 0 || decisionStrictJSON(tail[:end], &next) != nil || next.Phase != "BEGIN" ||
		next.Sequence != ref.Records+1 || next.Previous != ref.HeadSHA256 || next.Epoch != ref.Epoch || next.ObservedAt.IsZero() {
		return fmt.Errorf("adaptive original prefix has an invalid next boundary")
	}
	canonical, err := json.Marshal(next)
	if err != nil || !bytes.Equal(canonical, tail[:end]) || next.ID != adaptiveSourceRecordID(next) ||
		next.Schema != adaptiveSourceSchema || next.ObservedAt.Before(ref.LastAt) {
		return fmt.Errorf("adaptive original next boundary identity differs")
	}
	if !next.ObservedAt.After(at) {
		return fmt.Errorf("adaptive original reference stale at consumed read")
	}
	return nil
}

func verifyRuntimeAdaptiveSources(in runtimeChainInputs, order []string, cycles map[string]*runtimeCycle, pairs map[string]entryPreflightPair, result *runtimeChainResult, gaps map[string]bool) error {
	epochs, err := parseRuntimeAdaptiveSources(in.AdaptiveSources)
	if err != nil {
		return err
	}
	reads, err := collectRuntimeAdaptiveReads(order, cycles, pairs)
	if err != nil {
		return err
	}
	result.AdaptiveSources = []runtimeAdaptiveSourceBinding{}
	// Prefix and snapshot matching does not establish incoming checkpoint,
	// predecessor epoch, independent hold history or broker authenticity.
	gaps["adaptive_admission_and_hold_provenance"] = true
	gaps["adaptive_checkpoint_epoch_and_independent_hold_lineage"] = true
	type cached struct {
		report   adaptiveSourceReport
		snapshot *adaptation.Snapshot
	}
	cache := map[string]cached{}
	used := map[string]bool{}
	work := 0
	deadline := time.Now().Add(30 * time.Second)
	for _, r := range reads {
		if time.Now().After(deadline) {
			return fmt.Errorf("adaptive original source replay exceeded time budget")
		}
		b := runtimeAdaptiveSourceBinding{Consumer: r.consumer, ReadID: r.id, CapturedAt: r.at,
			Status: "ORIGINAL_REFERENCE_UNAVAILABLE", Issue: r.issue,
			Scope: "original_current_epoch_prefix_and_consumed_snapshot_not_full_admission_or_release"}
		if r.source == nil {
			if b.Issue == "" {
				b.Issue = "legacy_original_reference_unavailable"
			}
			gaps["adaptive_original_reference_unverified"] = true
			result.AdaptiveSources = append(result.AdaptiveSources, b)
			continue
		}
		if r.issue != "" {
			return fmt.Errorf("failed adaptive source read supplied a reference")
		}
		ref := *r.source
		journal, exists := epochs[ref.Epoch]
		if !exists {
			return fmt.Errorf("consumed adaptive original epoch unavailable")
		}
		used[ref.Epoch] = true
		if err := checkAdaptiveSourceReadBoundary(journal, ref, r.at); err != nil {
			return err
		}
		refRaw, err := json.Marshal(ref)
		if err != nil {
			return fmt.Errorf("consumed adaptive original reference invalid")
		}
		key := adaptiveSourceHash(refRaw)
		value, exists := cache[key]
		if !exists {
			if ref.Bytes > (128<<20)-work {
				return fmt.Errorf("adaptive original replay work exceeds shared budget")
			}
			work += ref.Bytes
			value.report, err = replayAdaptiveSourceInspect(journal[:ref.Bytes], ref, func(a *adaptive) error {
				var snapshotErr error
				value.snapshot, snapshotErr = a.snapshot(r.at)
				return snapshotErr
			})
			if err != nil {
				return fmt.Errorf("consumed adaptive original replay failed: %w", err)
			}
			cache[key] = value
		}
		if value.snapshot == nil || !value.snapshot.AvailableAt(r.at) || string(value.snapshot.Artifact()) != r.state {
			return fmt.Errorf("consumed adaptive snapshot differs from original transitions")
		}
		b.Source, b.Status, b.SnapshotID = &ref, "MATCHED_RECORDED_TRANSITIONS", value.snapshot.Info().ID
		b.OriginalTransitionsReplayed, b.SnapshotMatched = true, true
		b.CheckpointInputsObserved = value.report.CheckpointInputsObserved
		if !ref.Durable {
			gaps["adaptive_original_prefix_not_durable_at_read"] = true
		}
		result.AdaptiveSources = append(result.AdaptiveSources, b)
	}
	for epoch := range epochs {
		if !used[epoch] {
			return fmt.Errorf("adaptive original catalogue contains an unconsumed epoch")
		}
	}
	return nil
}
