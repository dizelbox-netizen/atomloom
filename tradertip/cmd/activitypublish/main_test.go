package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"tradertip/internal/researchactivity"
)

func TestActivityCLIRequiresPinnedDescriptor(t *testing.T) {
	root := t.TempDir()
	spec := filepath.Join(root, "spec.json")
	raw := []byte(`{"schema":"research-activity-v1","kind":"ENGINEERING","title":"x","sources":{}}`)
	if err := os.WriteFile(spec, raw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{}, {"--spec", spec}, {"--spec", spec, "--expected-spec-sha256", string(bytes.Repeat([]byte("b"), 64))}, {"--spec", spec, "--expected-spec-sha256", researchactivity.Hash(raw)}, {"--live"}} {
		var out, stderr bytes.Buffer
		if err := run(args, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("invalid import emitted success", args, err, out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "research/activity")); !os.IsNotExist(err) {
		t.Fatal("invalid CLI created store", err)
	}
}
