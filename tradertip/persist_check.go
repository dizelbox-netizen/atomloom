package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// Offline schema preflight for a copied checkpoint. This route runs before
// trading flag parsing, broker construction, restore, sidecars or model work.
// Readable JSON does not prove ledger/journal/account reconciliation.
func runEngineCheckpointCheck(args []string, out, errors io.Writer) error {
	flags := flag.NewFlagSet("engine-checkpoint-check", flag.ContinueOnError)
	flags.SetOutput(errors)
	path := flags.String("checkpoint", "", "explicit nonhidden copied engine checkpoint")
	expected := flags.String("expected-checkpoint-sha256", "", "expected exact input bytes")
	if err := flags.Parse(args); err != nil {
		return err
	}
	expectedBytes, hashErr := hex.DecodeString(*expected)
	if flags.NArg() != 0 || *path == "" || hashErr != nil || len(expectedBytes) != sha256.Size || hex.EncodeToString(expectedBytes) != *expected {
		return fmt.Errorf("explicit checkpoint and SHA256 required; no execution arguments allowed")
	}
	abs, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	for _, part := range strings.Split(filepath.ToSlash(abs), "/") {
		if strings.HasPrefix(part, ".") {
			return fmt.Errorf("hidden checkpoint input is not supported")
		}
	}
	raw, err := readEngineCheckpoint(abs)
	if err != nil {
		return fmt.Errorf("checkpoint input unavailable or unsupported")
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if hash != *expected {
		return fmt.Errorf("checkpoint SHA256 differs")
	}
	state, err := decodeEngineCheckpoint(raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		Status                 string `json:"status"`
		ReadOnly               bool   `json:"readOnly"`
		InputSHA256            string `json:"inputSHA256"`
		AccountingVersion      int    `json:"accountingVersion"`
		LedgerRecords          int    `json:"ledgerRecords"`
		PendingRecords         int    `json:"pendingRecords"`
		ReconciliationRequired bool   `json:"reconciliationRequired"`
		AccountingVerified     bool   `json:"accountingVerified"`
		ExecutionAuthorized    bool   `json:"executionAuthorized"`
		LiveApproved           bool   `json:"liveApproved"`
	}{Status: "SCHEMA_READABLE_NOT_RECONCILED", ReadOnly: true, InputSHA256: hash, AccountingVersion: state.AccountingVersion,
		LedgerRecords: len(state.Ledger), PendingRecords: len(state.Pending), ReconciliationRequired: true})
}
