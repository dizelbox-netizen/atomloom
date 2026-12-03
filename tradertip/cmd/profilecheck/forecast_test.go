package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForecastCommandIncompleteOrMixedInputsHaveNoSuccess(t *testing.T) {
	for _, args := range [][]string{
		{"--forecast-network", "absent"},
		{"--forecast-raw-root", "absent"},
		{"--expected-forecast-sha256", strings.Repeat("a", 64)},
		{"--replay-forecast-fit"},
		{"--replay-forecast-fit", "--profile", "absent", "--expected-profile-sha256", strings.Repeat("a", 64)},
		{"--forecast-network", "absent", "--forecast-raw-root", "absent", "--expected-forecast-sha256", strings.Repeat("a", 64), "--compose"},
		{"--forecast-network", "absent", "--forecast-raw-root", "absent", "--expected-forecast-sha256", strings.Repeat("a", 64), "--compose-observation"},
	} {
		var out, errs bytes.Buffer
		if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("invalid verification command returned success", args, err, out.String())
		}
	}
}

func TestForecastCommandUnknownLineageCannotBecomeVerified(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "network.json")
	raw := []byte(`{}`)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(raw)
	for _, expected := range []string{strings.Repeat("b", 64), hex.EncodeToString(h[:])} {
		var out, errs bytes.Buffer
		if err := run([]string{"--forecast-network", file, "--forecast-raw-root", dir, "--expected-forecast-sha256", expected}, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("unknown/changed network was verified", err, out.String())
		}
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("read-only command mutated network", err)
	}
}
