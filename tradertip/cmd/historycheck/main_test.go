package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/history"
)

func TestHistorycheckExplicitSnapshotAndMachineReadableFailure(t *testing.T) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, e := w.Write([]byte(`[{"b":"2022-01-10 10:00","o":100,"h":101,"l":99,"c":100,"v":10}]`)); e != nil {
		t.Fatal(e)
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	// macOS's default test temp root may traverse /var, which is a symlink.
	// Keep the research path guard and create this owned fixture under /private.
	folder, e := os.MkdirTemp("/private/tmp", "tradertip-hs1-cli-test-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	p := filepath.Join(folder, "SBER.json.gz")
	if e := os.WriteFile(p, buf.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(buf.Bytes())
	args := []string{"--source", p, "--ticker", "SBER", "--sha256", hex.EncodeToString(sum[:]), "--from", "2022-01-10", "--until", "2022-01-11", "--interval", "1", "--volume-unit", "shares", "--session", history.Session}
	for _, bad := range []bool{false, true} {
		command := append([]string(nil), args...)
		if bad {
			command[5] = "0000000000000000000000000000000000000000000000000000000000000000"
		}
		r, w, e := os.Pipe()
		if e != nil {
			t.Fatal(e)
		}
		previous := os.Stdout
		os.Stdout = w
		status := run(command)
		os.Stdout = previous
		if e := w.Close(); e != nil {
			t.Fatal(e)
		}
		raw, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		var audit history.Audit
		if e = json.Unmarshal(raw, &audit); e != nil {
			t.Fatal(e, string(raw))
		}
		if !bad && (status != 0 || audit.CompleteBuckets != 1 || audit.EconomicsValidated || audit.LiveAuthorized) {
			t.Fatal(status, audit)
		}
		if bad && (status != 1 || audit.Status != "REJECTED" || audit.Reason == "") {
			t.Fatal("hash failure not reported", status, audit)
		}
	}
}

func TestHistorycheckMissingDatesAndUnknownArgumentsReject(t *testing.T) {
	for _, args := range [][]string{nil, {"--from", "2022-1-10", "--until", "2022-01-11"}, {"--from", "2022-01-10", "--until", "2022-01-11", "extra"}, {"--live"}} {
		if status := run(args); status != 2 {
			t.Fatal("invalid invocation accepted", args, status)
		}
	}
}
