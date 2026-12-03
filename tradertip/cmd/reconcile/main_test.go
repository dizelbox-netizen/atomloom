package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const emptyFixture = `{"version":1,"account":"fixture","currency":"RUB","feeConvention":"SEPARATE","coverageComplete":true,"feesFinal":true,"sourceSHA256":[],"opening":{"at":"2026-11-01T00:00:00Z","cash":"1000","positions":{}},"closing":{"at":"2026-11-02T00:00:00Z","cash":"1000","positions":{}},"operations":[]}`

func TestOfflineCommandCreatesBoundedReportWithoutOverwriting(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "input.json"), filepath.Join(dir, "report.json")
	if err := os.WriteFile(in, []byte(emptyFixture), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	if err := run([]string{"--input", in, "--out", out}, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "REQUIRES_RECONCILIATION") {
		t.Fatal("missing evidence certified", stdout.String())
	}
	before, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if run([]string{"--input", in, "--out", out}, &stdout) == nil {
		t.Fatal("existing artifact overwritten")
	}
	after, _ := os.ReadFile(out)
	if !bytes.Equal(before, after) {
		t.Fatal("artifact changed")
	}
}

func TestAmbiguousUnknownOrTrailingJSONRejected(t *testing.T) {
	for _, raw := range []string{
		strings.Replace(emptyFixture, `"cash":"1000"`, `"cash":"1","cash":"1000"`, 1),
		strings.Replace(emptyFixture, `"cash":"1000"`, `"Cash":"1","cash":"1000"`, 1),
		strings.Replace(emptyFixture, `"version":1`, `"version":1,"override":true`, 1),
		emptyFixture + ` {"version":1}`,
	} {
		dir := t.TempDir()
		in, out := filepath.Join(dir, "input.json"), filepath.Join(dir, "report.json")
		if err := os.WriteFile(in, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if run([]string{"--input", in, "--out", out}, &bytes.Buffer{}) == nil {
			t.Fatal("ambiguous export accepted")
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatal("invalid export wrote report")
		}
	}
}
