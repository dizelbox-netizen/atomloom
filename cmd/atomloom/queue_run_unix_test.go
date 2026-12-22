//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const queueTestJob = `{"schema":1,"id":"exact","max_attempts":2,"inputs":{"n":9223372036854775807},"formula":{"schema":1,"name":"exact","inputs":{"n":"int64"},"steps":[],"outputs":{"result":{"ref":"inputs.n"}}}}`

func TestQueueLifecycleSubmitAndNonMutatingInvalid(t *testing.T) {
	ctx := context.Background()
	atoms := std.Registry().Snapshot()
	root := t.TempDir()
	dir := filepath.Join(root, "private")
	job := filepath.Join(root, "job.json")
	run := []string{"queue-run", "--dir", dir, "--node", "local-a", "--limit", "1"}
	if _, e := queueLifecycleCommand(ctx, atoms, run); !al.Is(e, al.Unavailable) {
		t.Fatalf("missing run: %v", e)
	}
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatalf("run created state: %v", e)
	}
	submit := []string{"queue-submit", "--dir", dir, "--job", job}
	for _, raw := range []string{
		strings.Replace(queueTestJob, "9223372036854775807", `"bad"`, 1),
		strings.Replace(queueTestJob, `"id":"exact"`, `"id":"exact","id":"duplicate"`, 1),
		strings.Replace(queueTestJob, `"schema":1,`, `"schema":1,"extra":"do not emit",`, 1),
	} {
		if e := os.WriteFile(job, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := queueLifecycleCommand(ctx, atoms, submit); !al.Is(e, al.Invalid) {
			t.Fatalf("bad submission: %v", e)
		}
		if _, e := os.Stat(dir); !os.IsNotExist(e) {
			t.Fatalf("invalid submit created state: %v", e)
		}
	}
	if e := os.WriteFile(job, []byte(queueTestJob), 0600); e != nil {
		t.Fatal(e)
	}
	got, e := queueLifecycleCommand(ctx, atoms, submit)
	if e != nil || got != (queueCLIReceipt{"exact", 0, workerqueue.Queued, ""}) {
		t.Fatalf("submit %+v %v", got, e)
	}
	file := filepath.Join(dir, "state.json")
	before, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := queueLifecycleCommand(ctx, atoms, submit); !al.Is(e, al.Conflict) {
		t.Fatalf("duplicate submission: %v", e)
	}
	duplicate, e := os.ReadFile(file)
	if e != nil || !bytes.Equal(duplicate, before) {
		t.Fatal("duplicate submission changed state")
	}
	for _, opts := range [][]string{
		{"queue-run", "--dir", dir, "--node", "outsider", "--limit", "1"},
		{"queue-run", "--dir", dir, "--node", "local-a", "--limit", "9"},
		{"queue-run", "--dir", dir, "--node", "local-a", "--limit", "01"},
	} {
		if _, e := queueLifecycleCommand(ctx, atoms, opts); !al.Is(e, al.Invalid) {
			t.Fatalf("invalid options %v", e)
		}
	}
	after, e := os.ReadFile(file)
	if e != nil || !bytes.Equal(after, before) {
		t.Fatal("invalid run changed state")
	}
	foreign := filepath.Join(root, "foreign")
	db, e := al.OpenFileStore(foreign)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	other := append([]string(nil), run...)
	other[2] = foreign
	file = filepath.Join(foreign, "state.json")
	before, e = os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = queueLifecycleCommand(ctx, atoms, other); !al.Is(e, al.Unavailable) {
		t.Fatalf("run initialized unrelated store: %v", e)
	}
	after, e = os.ReadFile(file)
	if e != nil || !bytes.Equal(after, before) {
		t.Fatal("uninitialized store changed")
	}
}

func TestQueueLifecycleBoundedReceiptsAndPrivateOutputs(t *testing.T) {
	ctx := context.Background()
	atoms := std.Registry().Snapshot()
	dir := filepath.Join(t.TempDir(), "queue")
	db, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	q, e := workerqueue.New(db, atoms, nil, queueCLIConfig())
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"first", "second"} {
		j, e := parseQueueCLIJob([]byte(strings.Replace(queueTestJob, `"id":"exact"`, `"id":"`+id+`"`, 1)))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = j.submit(ctx, q); e != nil {
			t.Fatal(e)
		}
	}
	var token string
	r, e := runQueueCLI(ctx, q, "local-a", 1, func(_ context.Context, w process.Work) (process.WorkResult, error) {
		token = w.Binding
		if !bytes.Contains(w.Inputs, []byte("9223372036854775807")) {
			t.Fatal("assignment lost exact integer")
		}
		return process.WorkResult{Binding: w.Binding, PlanHash: w.PlanHash, Outputs: json.RawMessage(`{"result":9223372036854775807}`)}, nil
	})
	want := queueCLIReport{Processed: 1, Receipts: []queueCLIReceipt{{"first", 1, workerqueue.Succeeded, ""}}}
	if e != nil || !reflect.DeepEqual(r, want) {
		t.Fatalf("report %+v %v", r, e)
	}
	wire, e := json.Marshal(r)
	if e != nil || strings.Contains(string(wire), token) || strings.Contains(string(wire), "9223372036854775807") || strings.Contains(string(wire), dir) {
		t.Fatal("report exposed transport or payload")
	}
	state, e := q.Get("first")
	if e != nil || string(state.Result) != `{"result":9223372036854775807}` {
		t.Fatalf("private result %+v %v", state, e)
	}
	state, e = q.Get("second")
	if e != nil || state.Status != workerqueue.Queued {
		t.Fatalf("limit ignored %+v %v", state, e)
	}

	r, e = runQueueCLI(ctx, q, "local-b", 1, func(context.Context, process.Work) (process.WorkResult, error) {
		return process.WorkResult{}, al.Reject(al.Canceled)
	})
	if e != nil || r.Processed != 1 || r.Receipts[0] != (queueCLIReceipt{"second", 1, workerqueue.Retrying, al.Temporary}) {
		t.Fatalf("child deadline retry %+v %v", r, e)
	}
}
