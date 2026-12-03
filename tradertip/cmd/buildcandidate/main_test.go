package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildCandidateCLIRejectsUnsafeAndMixedModes(t *testing.T) {
	for _, args := range [][]string{
		{}, {"--live"}, {"--trade"}, {"--broker", "tinkoff"},
		{"--inspect", "artifact"}, {"--expected-report-sha256", "id"},
		{"--inspect", "artifact", "--expected-report-sha256", "id", "--go", "/compiler"},
		{"--source-manifest", "manifest", "--out", "result"},
		{"extra-positional"},
	} {
		var out, errs bytes.Buffer
		if err := run(context.Background(), args, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("unsafe or mixed command accepted", args)
		}
	}
}

func TestBuildCandidateCLIInvalidSourceRetainsFailureWithoutStdout(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "failed")
	var out, errs bytes.Buffer
	err = run(context.Background(), []string{"--source-manifest", filepath.Join(root, "missing.json"),
		"--source-archive", filepath.Join(root, "missing.tar.gz"), "--expected-code-sha256", "unknown",
		"--go", "/explicit-tool", "--module-cache", root, "--build-cache", root, "--out", folder}, &out, &errs)
	if err == nil || out.Len() != 0 {
		t.Fatal("CLI reported source rejection as success")
	}
	raw, err := os.ReadFile(filepath.Join(folder, "report.json"))
	if err != nil || !bytes.Contains(raw, []byte(`"status": "FAILED"`)) {
		t.Fatal("CLI did not retain its failure", err)
	}
	before := append([]byte(nil), raw...)
	err = run(context.Background(), []string{"--inspect", folder, "--expected-report-sha256", "unknown"}, &out, &errs)
	if err == nil || out.Len() != 0 {
		t.Fatal("invalid inspection produced success output")
	}
	raw, err = os.ReadFile(filepath.Join(folder, "report.json"))
	if err != nil || !bytes.Equal(before, raw) {
		t.Fatal("read-only inspection changed the failure evidence")
	}
}
