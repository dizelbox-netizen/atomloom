//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

func TestQueueResultExactAndNonMutating(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "private")
	args := []string{"queue-result", "--dir", dir, "--job", "exact"}
	if _, e := queueResultCommand(ctx, args); !al.Is(e, al.Unavailable) {
		t.Fatalf("not found: %v", e)
	}
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("result created nonexistent dir")
	}
	store, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	atoms := std.Registry().Snapshot()
	q, e := workerqueue.New(store, atoms, nil, queueCLIConfig())
	if e != nil {
		t.Fatal(e)
	}
	f := al.New("private_formula_name", al.Ports{"n": al.Int})
	f.Outputs["result"] = al.Ref("inputs.n")
	for _, id := range []string{"exact", "other_job"} {
		if _, e = q.Submit(ctx, id, f, al.Inputs{"n": int64(math.MinInt64)}, 1); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := queueResultCommand(ctx, args); !al.Is(e, al.Temporary) {
		t.Fatalf("unfinished: %v", e)
	}
	a, ok, e := q.Claim(ctx, "local-a")
	if e != nil || !ok || a.Job != "exact" {
		t.Fatalf("setup claim: %+v %t %v", a, ok, e)
	}
	if _, e = q.Finish(ctx, a.Node, a.Job, workerqueue.Completion{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt, Outputs: json.RawMessage(`{"result":-9223372036854775808}`)}); e != nil {
		t.Fatal(e)
	}
	state := filepath.Join(dir, "state.json")
	before, e := os.ReadFile(state)
	if e != nil {
		t.Fatal(e)
	}
	got, e := queueResultCommand(ctx, args)
	want := workerqueue.JobResult{Job: "exact", Status: workerqueue.Succeeded, Result: al.Inputs{"result": int64(math.MinInt64)}}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("result %+v %v", got, e)
	}
	raw, e := json.Marshal(got)
	if e != nil {
		t.Fatal(e)
	}
	for _, needle := range []string{dir, a.Token, a.PlanHash, a.Node, "private_formula_name", "other_job", "inputs"} {
		if strings.Contains(string(raw), needle) {
			t.Fatal("emitted internal task material")
		}
	}
	for _, bad := range [][]string{
		{"queue-result", "--dir", dir, "--job", "../exact"},
		{"queue-result", "--dir", dir, "--job", ""},
		{"queue-result", "--dir", dir, "--job", "exact", "extra"},
	} {
		if _, e := queueResultCommand(ctx, bad); !al.Is(e, al.Invalid) || strings.Contains(e.Error(), dir) {
			t.Fatalf("wrong argument error not sanitized: %v", e)
		}
	}
	after, e := os.ReadFile(state)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("queue-result changed durable state")
	}
}
