package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStateCompatibilityCLISchemaCheckIsReadOnlyAndDoesNotGrantExecution(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "checkpoint.json")
	raw := []byte(`{"accountingVersion":2,"ledger":{"A":{"qty":5,"avg":100,"commission":1}}}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(raw)
	args := []string{"--checkpoint", path, "--expected-checkpoint-sha256", hex.EncodeToString(hash[:])}
	var out, stderr bytes.Buffer
	if err := runEngineCheckpointCheck(args, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil {
		t.Fatal("invalid schema report")
	}
	if result["status"] != "SCHEMA_READABLE_NOT_RECONCILED" || result["readOnly"] != true || result["reconciliationRequired"] != true || result["accountingVerified"] != false || result["executionAuthorized"] != false || result["liveApproved"] != false {
		t.Fatal("schema check implied trading readiness", result)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("schema reader changed checkpoint")
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 {
		t.Fatal("schema reader created runtime sidecars")
	}
	if target := os.Getenv("SC1_EXPORT"); target != "" {
		if err := os.MkdirAll(filepath.Join(target, "cli"), 0700); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string][]byte{"checkpoint.json": raw, "result.json": out.Bytes()} {
			if err := os.WriteFile(filepath.Join(target, "cli", name), body, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestStateCompatibilityCLIRejectsHashMismatchUnsupportedInputAndTradingFlags(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "checkpoint.json")
	raw := []byte(`{}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	args := []string{"--checkpoint", path, "--expected-checkpoint-sha256", hex.EncodeToString(sum[:])}
	for _, extra := range []string{"--live", "--trade", "--sandbox", "position"} {
		var out, stderr bytes.Buffer
		if err := runEngineCheckpointCheck(append(append([]string(nil), args...), extra), &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("execution argument accepted", extra)
		}
	}
	for name, body := range incompatibleCheckpointCases() {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(body))
		changed := append([]string(nil), args...)
		changed[3] = hex.EncodeToString(sum[:])
		var out, stderr bytes.Buffer
		if err := runEngineCheckpointCheck(changed, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("unsupported checkpoint passed offline check", name)
		}
	}
	var out, stderr bytes.Buffer
	args[3] = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := runEngineCheckpointCheck(args, &out, &stderr); err == nil {
		t.Fatal("changed input hash accepted")
	}
}
