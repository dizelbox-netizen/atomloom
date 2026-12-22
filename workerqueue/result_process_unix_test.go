//go:build darwin || linux || freebsd

package workerqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const resultProcessEnv = "ATOMLOOM_TEST_WORKER_RESULT_STAGE"

func TestQueueResultAcrossProcessesWithConfigurationFence(t *testing.T) {
	if stage := os.Getenv(resultProcessEnv); stage != "" {
		resultProcessChild(t, stage, os.Args[len(os.Args)-1])
		return
	}
	dir := filepath.Join(t.TempDir(), "synthetic-queue")
	state := filepath.Join(dir, "state.json")
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	run := func(stage string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-test.run=^TestQueueResultAcrossProcessesWithConfigurationFence$", "--", dir)
		cmd.Env = append(os.Environ(), resultProcessEnv+"="+stage)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%s subprocess: %v\n%s", stage, e, out)
		}
	}
	run("write")
	before, e := os.ReadFile(state)
	if e != nil {
		t.Fatal(e)
	}
	run("changed-policy")
	after, e := os.ReadFile(state)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("different owner configuration changed durable state")
	}
	run("read")
	after, e = os.ReadFile(state)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("result inspection changed durable state")
	}
}

func resultProcessChild(t *testing.T, stage, dir string) {
	t.Helper()
	ctx := context.Background()
	clock := new(testClock)
	clock.add(1000 * time.Second)
	atoms := testSnapshot(t)
	switch stage {
	case "write":
		db, e := al.OpenFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		q, e := New(db, atoms, clock, cfg)
		if e != nil {
			t.Fatal(e)
		}
		testSubmit(t, q, "exact-result", math.MinInt64, 2)
		a := testClaim(t, q, "node-a", "exact-result")
		out := executeAssignment(t, atoms, a)
		if _, e = q.Finish(ctx, a.Node, a.Job, completion(a, string(out), "")); e != nil {
			t.Fatal(e)
		}
		// Deliberately return without exporting an acknowledgement; another
		// process must recover the committed result from the private store.
	case "changed-policy":
		db, e := al.OpenExistingFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		for _, other := range []Config{
			{Nodes: []string{"node-a", "node-c"}, Lease: cfg.Lease, RetryDelay: cfg.RetryDelay},
			{Nodes: cfg.Nodes, Lease: cfg.Lease + time.Second, RetryDelay: cfg.RetryDelay},
		} {
			if q, e := OpenExisting(db, atoms, clock, other); q != nil || !al.Is(e, al.Conflict) {
				t.Fatalf("mismatched owner configuration opened: %v", e)
			}
		}
	case "read":
		db, e := al.OpenExistingFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		reordered := Config{Nodes: []string{"node-b", "node-a"}, Lease: cfg.Lease, RetryDelay: cfg.RetryDelay}
		if _, e = OpenExisting(db, atoms, clock, reordered); e != nil {
			t.Fatalf("equivalent owner configuration did not reopen: %v", e)
		}
		got, e := ReadResult(db, "exact-result")
		if e != nil || got.Result["result"] != int64(math.MinInt64) {
			t.Fatalf("exact recovered result: %+v %v", got, e)
		}
		raw, e := json.Marshal(got)
		if e != nil || string(raw) != `{"job":"exact-result","status":"succeeded","result":{"result":-9223372036854775808}}` {
			t.Fatalf("result projection: %s %v", raw, e)
		}
	default:
		t.Fatalf("unknown result test stage %q", stage)
	}
}
