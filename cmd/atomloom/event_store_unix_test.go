//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestEventInspectionWhileWriterLockedAndNoCreateForExistingCommands(t *testing.T) {
	ctx := context.Background()
	atoms := std.Registry().Snapshot()
	root := t.TempDir()
	store := filepath.Join(root, "owner-state")
	const id = "status-fixture"
	f := al.New("private_formula", al.Ports{"n": al.Int})
	f.Outputs["result"] = al.Ref("inputs.n")
	p, e := al.Compile(atoms, f)
	if e != nil {
		t.Fatal(e)
	}
	formula := filepath.Join(root, "formula.json")
	if e = os.WriteFile(formula, p.Canonical(), 0600); e != nil {
		t.Fatal(e)
	}
	unusedEvent := filepath.Join(root, "never-created-event.json")
	common := []string{"--store", store, "--id", id}
	status := append([]string{"event-status"}, common...)
	result := append([]string{"event-result"}, common...)
	project := append([]string{"event-status", "--at", time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339Nano)}, common...)
	signal := append([]string{"event-signal", formula, "--revision", "1", "--event", unusedEvent}, common...)
	tick := append([]string{"event-tick", formula, "--revision", "1"}, common...)
	for _, args := range [][]string{status, project, result, signal, tick} {
		if _, e := eventCommand(ctx, atoms, args); !al.Is(e, al.Unavailable) {
			t.Fatalf("%s opened missing store: %v", args[0], e)
		}
	}
	if _, e = os.Stat(store); !os.IsNotExist(e) {
		t.Fatalf("existing-only command created a store: %v", e)
	}
	if e = os.Mkdir(store, 0700); e != nil {
		t.Fatal(e)
	}
	for _, args := range [][]string{status, project, result, signal, tick} {
		if _, e := eventCommand(ctx, atoms, args); !al.Is(e, al.Unavailable) {
			t.Fatalf("%s initialized empty dir: %v", args[0], e)
		}
	}
	empty, e := os.ReadDir(store)
	if e != nil || len(empty) != 0 {
		t.Fatalf("empty store changed: %v %v", empty, e)
	}
	db, e := al.OpenFileStore(store)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	host := process.Host{DB: db}
	now := time.Now().UTC()
	const source = "urn:synthetic:private-source"
	const kind = "synthetic.event"
	armed, e := host.StartEventWait(id, p, source, kind, now.Add(-time.Minute), now.Add(5*time.Minute), 2)
	if e != nil {
		t.Fatal(e)
	}
	statePath := filepath.Join(store, "state.json")
	readState := func() []byte {
		t.Helper()
		data, e := os.ReadFile(statePath)
		if e != nil {
			t.Fatal(e)
		}
		return data
	}
	before := readState()
	got, e := eventCommand(ctx, atoms, status)
	want := al.Inputs{"id": id, "status": process.Waiting, "revision": armed.Revision, "plan_sha256": p.Hash()}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("read while writer locked: %v want %v, error %v", got, want, e)
	}
	projected, e := eventCommand(ctx, atoms, project)
	if e != nil {
		t.Fatalf("gate projection while writer locked: %v", e)
	}
	fields := projected.(al.Inputs)
	if fields["revision"] != armed.Revision || fields["status"] != process.Waiting || fields["event_gate"].(al.Inputs)["phase"] != "expired" {
		t.Fatalf("gate projection while writer locked: %v", fields)
	}
	if _, e = eventCommand(ctx, atoms, result); !al.Is(e, al.Conflict) {
		t.Fatalf("uncompleted result: %v", e)
	}
	for _, args := range [][]string{signal, tick} {
		if _, e = eventCommand(ctx, atoms, args); !al.Is(e, al.Conflict) {
			t.Fatalf("%s bypassed writer lock (%v)", args[0], e)
		}
	}
	if !bytes.Equal(before, readState()) {
		t.Fatal("read or rejected mutation changed state")
	}

	payload, e := json.Marshal(al.Inputs{"specversion": "1.0", "id": "synthetic-event", "source": source, "type": kind, "time": now.Add(-time.Second).Format(time.RFC3339Nano), "data": al.Inputs{"n": int64(math.MaxInt64)}})
	if e != nil {
		t.Fatal(e)
	}
	queued, accepted, e := host.SignalEvent(id, armed.Revision, p, payload)
	if e != nil || !accepted {
		t.Fatalf("test signal %v %t", e, accepted)
	}
	completed, e := host.Tick(ctx, id, queued.Revision, p, nil, al.Limits{})
	if e != nil || completed.Status != process.Succeeded {
		t.Fatalf("test tick %+v %v", completed, e)
	}
	before = readState()

	got, e = eventCommand(ctx, atoms, result)
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"result": int64(math.MaxInt64)}) {
		t.Fatalf("committed result under writer lock: %+v %v", got, e)
	}
	got, e = eventCommand(ctx, atoms, status)
	want = al.Inputs{"id": id, "status": process.Succeeded, "revision": completed.Revision, "plan_sha256": p.Hash()}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("committed status under writer lock: %+v %v", got, e)
	}
	encoded, e := json.Marshal(got)
	if e != nil || strings.Contains(string(encoded), source) || strings.Contains(string(encoded), fmt.Sprint(int64(math.MaxInt64))) {
		t.Fatal("status exposed source or payload")
	}
	if !bytes.Equal(before, readState()) {
		t.Fatal("status/result mutated state")
	}
	if _, e = os.Stat(unusedEvent); !os.IsNotExist(e) {
		t.Fatalf("inspection touched source/event path: %v", e)
	}
}
