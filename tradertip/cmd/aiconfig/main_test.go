package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigRelocationCLIContract(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "original.json")
	target := filepath.Join(dir, "new.json")
	storage := filepath.Join(dir, "storage")
	if err := os.WriteFile(source, []byte(`{"storage":{"path":"original"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if run([]string{"relocate", "--config", source, "--out", target, "--storage-root", storage}, &out, &errOut) != 0 {
		t.Fatal(errOut.String())
	}
	var receipt map[string]any
	if json.Unmarshal(out.Bytes(), &receipt) != nil || receipt["status"] != "CREATED_NOT_ACTIVATED" || receipt["executionAuthorized"] != false {
		t.Fatal(out.String())
	}
	out.Reset()
	errOut.Reset()
	if run([]string{"verify-relocation", "--config", source, "--relocated", target, "--storage-root", storage}, &out, &errOut) != 0 {
		t.Fatal(errOut.String())
	}
	for _, args := range [][]string{{"relocate"}, {"relocate", "--live"}, {"relocate", "--config", source, "--out", target, "--storage-root", storage}, {"verify-relocation", "--config", source}, {"defaults", "--storage-root", storage}, {"inspect", "--config", source, "--relocated", target}} {
		out.Reset()
		errOut.Reset()
		if run(args, &out, &errOut) != 2 {
			t.Fatal("invalid operation accepted", args)
		}
	}
}
