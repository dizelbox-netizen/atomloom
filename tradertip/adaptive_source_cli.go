package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
)

// Strict offline entry point. Only reads a pinned original prefix and its
// captured reference; no broker configuration, collector or trading startup.
func runAdaptiveSourceCheck(args []string, out, errors io.Writer) error {
	fs := flag.NewFlagSet("adaptive-journal-check", flag.ContinueOnError)
	fs.SetOutput(errors)
	journal := fs.String("journal", "", "original controller journal")
	journalHash := fs.String("expected-journal-sha256", "", "SHA256 of captured prefix")
	reference := fs.String("reference", "", "captured source reference JSON")
	referenceHash := fs.String("expected-reference-sha256", "", "SHA256 of exact reference bytes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *journal == "" || *reference == "" || len(*journalHash) != 64 || len(*referenceHash) != 64 {
		return fmt.Errorf("pinned original adaptive inputs required")
	}
	if !adaptiveSourcePathAllowed(*reference) {
		return fmt.Errorf("restricted adaptive reference path")
	}
	info, err := os.Lstat(*reference)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 64<<10 {
		return fmt.Errorf("adaptive reference unavailable")
	}
	refRaw, err := readAdaptiveSourcePrefix(*reference, int(info.Size()))
	if err != nil || adaptiveSourceHash(refRaw) != *referenceHash {
		return fmt.Errorf("adaptive reference pin differs")
	}
	var ref adaptiveSourceRef
	if decisionStrictJSON(refRaw, &ref) != nil || ref.PrefixSHA256 != *journalHash {
		return fmt.Errorf("adaptive reference invalid or inconsistent")
	}
	raw, err := readAdaptiveSourcePrefix(*journal, ref.Bytes)
	if err != nil || adaptiveSourceHash(raw) != *journalHash {
		return fmt.Errorf("adaptive source prefix pin differs")
	}
	report, err := replayAdaptiveSource(raw, ref)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
