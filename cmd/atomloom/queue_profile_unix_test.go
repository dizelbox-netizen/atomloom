//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestQueueSubmitRejectsUnselectedUnsupportedAlternateBeforeStoreOpen(t *testing.T) {
	ctx := context.Background()
	reg := std.Registry()
	if e := webdata.Register(reg); e != nil {
		t.Fatal(e)
	}
	atoms := reg.Snapshot()
	scratch := t.TempDir()
	store := filepath.Join(scratch, "private-queue")
	jobPath := filepath.Join(scratch, "branch-job.json")
	writeJob := func(id, alternate string) {
		t.Helper()
		f := al.New("profile_boundary", al.Ports{"text": al.String})
		f.Outputs["result"] = f.Block("choose", "text.trim@1.0.0",
			al.Args{"text": al.Ref("inputs.text"), "when": al.Value(true)},
			al.Control{Op: "if", Cases: map[string]string{"else": alternate}})
		raw, e := json.Marshal(al.Inputs{"schema": int64(1), "id": id, "max_attempts": int64(1), "formula": f, "inputs": al.Inputs{"text": " north "}})
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(jobPath, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	args := []string{"queue-submit", "--dir", store, "--job", jobPath}
	alternates := []struct{ id, key string }{
		{"unsupported-version", "text.trim@999.0.0"},
		{"pack-required", "local.mapper.item@1.0.0"},
	}
	checkReject := func() {
		t.Helper()
		for _, alt := range alternates {
			writeJob(alt.id, alt.key)
			got, e := queueLifecycleCommand(ctx, atoms, args)
			if !al.Is(e, al.Version) || got != nil || strings.Contains(e.Error(), scratch) || strings.Contains(e.Error(), alt.key) {
				t.Fatalf("unsupported alternate accepted or leaked: %v %v", got, e)
			}
		}
	}
	checkReject()
	if _, e := os.Stat(store); !os.IsNotExist(e) {
		t.Fatal("unsupported alternate initialized a store")
	}
	// Same args and native branch graph work when every target is available.
	writeJob("stock-only", "text.trim@1.0.0")
	if _, e := queueLifecycleCommand(ctx, atoms, args); e != nil {
		t.Fatalf("native control fixture: %v", e)
	}
	state := filepath.Join(store, "state.json")
	before, e := os.ReadFile(state)
	if e != nil {
		t.Fatal(e)
	}
	checkReject()
	after, e := os.ReadFile(state)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("unsupported alternate rewrote an existing store")
	}
}
