package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPlatformRiskConfigurationNativeReadOnly(t *testing.T) {
	set, path := startupRiskFixture(t)
	before := startupRiskValues(set)
	raw := []byte(`{"name":"private metadata","flags":{"risk-max-daily-loss":"0.01","cooldown":"7m"}}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	view, err := inspectPlatformComponent("risk-config", path, "", time.Now())
	if err != nil || !view.NativeReaderMatched || !view.ReadOnly || view.Records != 2 || view.SourceSHA256 != platformHash(raw) ||
		view.ExecutionAuthorized || view.LiveApproved || view.WholePlatformMigrated {
		t.Fatal(view, err)
	}
	if !reflect.DeepEqual(before, startupRiskValues(set)) {
		t.Fatal("read-only risk inspection applied limits to the global FlagSet")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("risk inspection changed selected bytes", err)
	}
}

func TestPlatformRiskConfigurationInvalidNeverDisclosesValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "risk.json")
	for name, raw := range map[string]string{
		"credential": `{"flags":{"token":"SYNTHETIC_PRIVATE_MARKER"}}`,
		"live":       `{"flags":{"live":"true"}}`,
		"file":       `{"flags":{"risk-config":"SYNTHETIC_PRIVATE_MARKER"}}`,
		"negative":   `{"flags":{"cooldown":"-1m"}}`,
		"nonfinite":  `{"flags":{"risk-max-daily-loss":"NaN"}}`,
		"null":       `{"flags":{"cooldown":null}}`,
		"duplicate":  `{"flags":{"cooldown":"1m","cooldown":"2m"}}`,
		"number":     `{"flags":{"risk-per-trade":0.008}}`,
		"unknown":    `{"flags":{},"authorization":"SYNTHETIC_PRIVATE_MARKER"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			err := runPlatformComponentCheck([]string{"--kind", "risk-config", "--file", path, "--at", "2026-11-12T00:00:00Z"}, &out, &errOut)
			if err == nil || strings.Contains(out.String()+errOut.String()+err.Error(), "SYNTHETIC_PRIVATE_MARKER") {
				t.Fatal("invalid risk source accepted or values disclosed", err)
			}
			var view platformComponentInspection
			if json.Unmarshal(out.Bytes(), &view) != nil || view.NativeReaderMatched || view.Status != "REVIEW_REQUIRED" || view.ExecutionAuthorized {
				t.Fatal("invalid risk configuration promoted")
			}
		})
	}
}

func TestPlatformRiskConfigurationUsesStartupFileBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "risk.json")
	if err := os.WriteFile(path, bytes.Repeat([]byte(" "), (1<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if view, err := inspectPlatformComponent("risk-config", path, "", time.Now()); err == nil || view.NativeReaderMatched {
		t.Fatal("risk source larger than the startup budget was accepted")
	}
}

func TestPlatformProfileOwnerInputsRefusedWithoutDisclosure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	const marker = "SYNTHETIC_PRIVATE_MARKER"
	for _, name := range []string{"token", "--token", "TOKEN", "--Token", "-live", "ACCOUNT", "trade", "journal", "portfolio", "profile", "--sandbox", " name", "unknown=flag"} {
		t.Run(name, func(t *testing.T) {
			raw, _ := json.Marshal(profileSpec{Flags: map[string]string{name: marker}})
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			err := runPlatformComponentCheck([]string{"--kind", "profile", "--file", path, "--at", "2026-11-12T00:00:00Z"}, &out, &errOut)
			if err == nil || strings.Contains(out.String()+errOut.String()+err.Error(), marker) {
				t.Fatal("invalid profile accepted or value disclosed")
			}
			var view platformComponentInspection
			if json.Unmarshal(out.Bytes(), &view) != nil || view.NativeReaderMatched || view.Status != "REVIEW_REQUIRED" {
				t.Fatal("invalid inspection contract")
			}
		})
	}
	for _, raw := range []string{`{"flags":{"behavior":null}}`, `{"name":null,"flags":{}}`, `{"flags":{},"unknown":true}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := inspectPlatformComponent("profile", path, "", time.Now()); err == nil {
			t.Fatal("ambiguous profile accepted")
		}
	}
	if err := os.WriteFile(path, []byte(`{"flags":{"behavior":"true"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if view, err := inspectPlatformComponent("profile", path, "", time.Now()); err != nil || !view.NativeReaderMatched || view.ExecutionAuthorized {
		t.Fatal(view, err)
	}
}

func TestPlatformComponentNativeReadOnlyAndInvalidPreservation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "aibuf.json")
	at := time.Now().UTC()
	raw, _ := json.Marshal(forecastBufferJSON{SavedAt: at, Tasks: map[string]aiBufTaskP{}, LastFeed: map[string]time.Time{}})
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	view, err := inspectPlatformComponent("forecast-buffer", path, root, at)
	if err != nil || !view.NativeReaderMatched || view.SourceSHA256 != platformHash(raw) || view.ExecutionAuthorized || view.WholePlatformMigrated {
		t.Fatal(view, err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	view, err = inspectPlatformComponent("forecast-buffer", path, root, at)
	if err == nil || view.Status != "REVIEW_REQUIRED" || view.NativeReaderMatched || view.SourceSHA256 != platformHash([]byte("broken")) {
		t.Fatal(view, err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "broken" {
		t.Fatal("inspection repaired or removed bad data")
	}
	var out, errOut bytes.Buffer
	if err := runPlatformComponentCheck([]string{"--kind", "forecast-buffer", "--file", path, "--at", at.Format(time.RFC3339Nano)}, &out, &errOut); err == nil || out.Len() == 0 {
		t.Fatal("invalid source diagnostics missing")
	}
	for _, args := range [][]string{{}, {"--live"}, {"--kind", "forecast-buffer", "--file", path, "--trade"}} {
		if runPlatformComponentCheck(args, &out, &errOut) == nil {
			t.Fatal("invalid command accepted")
		}
	}
}
