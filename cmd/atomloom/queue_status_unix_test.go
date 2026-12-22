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
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func TestQueueStatusIsReadOnlyAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private-queue")
	args := []string{"queue-status", "--dir", dir}
	if _, e := queueStatusCommand(ctx, args); !al.Is(e, al.Unavailable) {
		t.Fatalf("missing: %v", e)
	}
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatalf("status created missing directory: %v", e)
	}
	db, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e := queueStatusCommand(ctx, args); !al.Is(e, al.Unavailable) {
		t.Fatalf("store without queue: %v", e)
	}
	q, e := workerqueue.New(db, std.Registry().Snapshot(), nil, workerqueue.Config{Nodes: []string{"private-node"}, Lease: time.Second, RetryDelay: time.Second})
	if e != nil {
		t.Fatal(e)
	}
	f := al.New("private_formula", al.Ports{"s": al.String})
	f.Outputs["out"] = al.Ref("inputs.s")
	if _, e = q.Submit(ctx, "private-job", f, al.Inputs{"s": "private sample value"}, 2); e != nil {
		t.Fatal(e)
	}
	a, ok, e := q.Claim(ctx, "private-node")
	if e != nil || !ok {
		t.Fatalf("setup claim %t %v", ok, e)
	}
	state := filepath.Join(dir, "state.json")
	before, e := os.ReadFile(state)
	if e != nil {
		t.Fatal(e)
	}
	got, e := queueStatusCommand(ctx, args)
	if e != nil || got.Counts.Running != 1 || got.Retained != 1 || got.Status != "ok" {
		t.Fatalf("while locked: %+v %v", got, e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db, e = al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	again, e := queueStatusCommand(ctx, args)
	if e != nil || again != got {
		t.Fatalf("reopen: %+v %v", again, e)
	}
	after, e := os.ReadFile(state)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("status wrote state")
	}
	raw, e := json.Marshal(got)
	if e != nil {
		t.Fatal(e)
	}
	for _, needle := range []string{"private-", "private_", "private sample", dir, a.Token} {
		if strings.Contains(string(raw), needle) {
			t.Fatal("private diagnostic included")
		}
	}
}
