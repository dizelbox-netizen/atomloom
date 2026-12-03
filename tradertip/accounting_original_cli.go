package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
)

type accountingOriginalReport struct {
	Schema, Scope              string
	Reference                  accountingOriginalRef
	GuardReadMatched           bool
	Outcome                    string `json:",omitempty"`
	FullHoldProvenance         bool
	CheckpointEpochLineage     bool
	ExecutionAuthorized        bool
	ValidatedOOS, LiveApproved bool
}

func accountingReadPrefix(raw []byte, read *accountingControlRead) ([]byte, error) {
	prefix := raw
	if read != nil {
		if verifyAccountingControlRead(*read) != nil || read.Source == nil || read.SourceIssue != "" ||
			read.Source.Schema != accountingOriginalSchema || read.Source.Bytes < 0 || read.Source.Bytes > len(raw) {
			return nil, fmt.Errorf("captured independent hold reference required")
		}
		prefix = raw[:read.Source.Bytes]
		if len(prefix) < len(raw) {
			suffix := raw[len(prefix):]
			end := bytes.IndexByte(suffix, '\n')
			var next accountingHold
			if end < 0 || decisionStrictJSON(suffix[:end], &next) != nil || next.Version < 1 || next.Version > 4 ||
				next.Sequence != read.Source.Records+1 || next.Previous != read.Source.PrefixSHA256 ||
				next.Digest != accountingHoldDigest(next) || !next.At.After(read.CapturedAt) {
				return nil, fmt.Errorf("independent hold reference stale or next boundary invalid")
			}
			if next.Version != 1 {
				// A correction must be valid against the historic source. A
				// matching hash alone cannot establish the next boundary.
				if _, err := parseAccountingOriginal(raw[:len(prefix)+end+1]); err != nil {
					return nil, fmt.Errorf("independent hold resolution at the next boundary is invalid: %w", err)
				}
			}
		}
	}
	return prefix, nil
}

func replayAccountingOriginal(raw []byte, read *accountingControlRead) (accountingOriginalReport, error) {
	var report accountingOriginalReport
	prefix, err := accountingReadPrefix(raw, read)
	if err != nil {
		return report, err
	}
	j, err := parseAccountingOriginal(prefix)
	if err != nil {
		return report, err
	}
	ref := j.reference()
	if read != nil {
		// Durable is an observed property of the captured source, not external
		// authenticity inferred merely from the supplied bytes.
		ref.Durable = read.Source.Durable
		actual, _ := json.Marshal(ref)
		expected, _ := json.Marshal(read.Source)
		state, _ := json.Marshal(read.State)
		if !bytes.Equal(actual, expected) || adaptiveSourceHash(state) != ref.StateSHA256 {
			return report, fmt.Errorf("captured independent hold state or prefix differs")
		}
		report.GuardReadMatched, report.Outcome = true, read.Outcome
	}
	report.Schema, report.Reference = "independent-hold-replay-v1", *ref
	report.Scope = "recorded_hold_rows_and_optional_local_guard_not_checkpoint_epoch_or_full_runtime"
	return report, nil
}

func runAccountingOriginalCheck(args []string, out, stderr io.Writer) error {
	fs := flag.NewFlagSet("accounting-journal-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("journal", "", "explicit original hold journal")
	pin := fs.String("expected-journal-sha256", "", "exact supplied journal bytes identity")
	read := fs.String("read", "", "optional original consumed local guard")
	readPin := fs.String("expected-read-sha256", "", "exact consumed guard bytes identity")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *path == "" || !decisionValidHash(*pin) {
		return fmt.Errorf("explicit pinned independent hold inputs required")
	}
	j, err := readAccountingOriginal(*path)
	if err != nil || !j.exists || adaptiveSourceHash(j.raw) != *pin {
		return fmt.Errorf("independent hold input unavailable or pin differs")
	}
	var captured *accountingControlRead
	if *read != "" || *readPin != "" {
		if *read == "" || !decisionValidHash(*readPin) || !accountingOriginalPathOwned(*read) {
			return fmt.Errorf("explicit pinned independent guard required")
		}
		raw, err := readEngineCheckpoint(*read)
		if err != nil || len(raw) > 8<<20 || adaptiveSourceHash(raw) != *readPin {
			return fmt.Errorf("independent guard input unavailable or pin differs")
		}
		captured = &accountingControlRead{}
		if decisionStrictJSON(raw, captured) != nil {
			return fmt.Errorf("independent guard input invalid")
		}
	}
	report, err := replayAccountingOriginal(j.raw, captured)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
