//go:build darwin || linux || freebsd

package workerqueue

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestQueueDurableRestartAndTwoNodeReclaim(t *testing.T) {
	ctx := context.Background()
	clock := new(testClock)
	s := testSnapshot(t)
	dir := filepath.Join(t.TempDir(), "queue")
	var store *al.FileStore
	var q *Queue
	open := func() {
		t.Helper()
		var e error
		store, e = al.OpenFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		q, e = New(store, s, clock, cfg)
		if e != nil {
			t.Fatal(e)
		}
	}
	closeStore := func() {
		t.Helper()
		if e := store.Close(); e != nil {
			t.Fatal(e)
		}
	}
	open()
	defer func() { _ = store.Close() }()
	if _, e := q.Submit(ctx, "restart", testFormula("test.value@1.0.0"), al.Inputs{"number": int64(42)}, 2); e != nil {
		t.Fatal(e)
	}
	a := testClaim(t, q, "node-a", "restart")
	aCommit := completion(a, string(executeAssignment(t, s, a)), "")
	// Simulate losing the claim reply and stopping the coordinator.
	closeStore()
	open()
	if _, ok, e := q.Claim(ctx, "node-b"); e != nil || ok {
		t.Fatalf("early reclaim: %t %v", ok, e)
	}
	clock.add(cfg.Lease)
	b := testClaim(t, q, "node-b", "restart")
	if b.Attempt != 2 || b.Token == a.Token || b.TaskHash != a.TaskHash || b.PlanHash != a.PlanHash {
		t.Fatalf("bad generation: %+v", b)
	}
	if _, e := q.Finish(ctx, "node-a", "restart", aCommit); !al.Is(e, al.Conflict) {
		t.Fatalf("stale A: %v", e)
	}
	bCommit := completion(b, string(executeAssignment(t, s, b)), "")
	stored, e := q.Finish(ctx, "node-b", "restart", bCommit)
	if e != nil || stored.Status != Succeeded {
		t.Fatalf("commit B: %+v %v", stored, e)
	}
	// Simulate losing B's completion reply after commit, then restart.
	closeStore()
	open()
	replay, e := q.Finish(ctx, "node-b", "restart", bCommit)
	if e != nil || replay != stored {
		t.Fatalf("receipt replay: %+v %v", replay, e)
	}
	if _, ok, e := q.Claim(ctx, "node-a"); e != nil || ok {
		t.Fatalf("terminal reassignment: %t %v", ok, e)
	}
	status, e := q.Get("restart")
	if e != nil || !bytes.Equal(status.Result, []byte(`{"result":42}`)) || status.Attempt != 2 {
		t.Fatalf("durable result: %+v %v", status, e)
	}
	privateState, e := os.ReadFile(filepath.Join(dir, "state.json"))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(privateState, []byte("test.value@1.0.0")) || bytes.Contains(privateState, []byte(`"number":42`)) {
		t.Fatal("terminal input/formula retained")
	}
	changed := cfg
	changed.Nodes = []string{"node-a"}
	if _, e = New(store, s, clock, changed); !al.Is(e, al.Conflict) {
		t.Fatalf("owner node config mismatch: %v", e)
	}
}

func TestQueuePruneTerminalDurablyFreesCapacityWithoutReusingIDs(t *testing.T) {
	ctx := context.Background()
	clock := new(testClock)
	s := testSnapshot(t)
	dir := filepath.Join(t.TempDir(), "retention")
	var store *al.FileStore
	var q *Queue
	open := func() {
		t.Helper()
		var e error
		store, e = al.OpenFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		q, e = New(store, s, clock, cfg)
		if e != nil {
			t.Fatal(e)
		}
	}
	closeStore := func() {
		t.Helper()
		if e := store.Close(); e != nil {
			t.Fatal(e)
		}
	}
	open()
	defer func() { _ = store.Close() }()

	testSubmit(t, q, "old", 5, 2)
	a := testClaim(t, q, "node-a", "old")
	result := completion(a, string(executeAssignment(t, s, a)), "")
	old, e := q.Finish(ctx, "node-a", "old", result)
	if e != nil || old.Status != Succeeded {
		t.Fatalf("old commit: %+v %v", old, e)
	}
	cutoff := clock.Now()

	clock.add(cfg.RetryDelay)
	testSubmit(t, q, "newer", 6, 2)
	if e := q.Cancel(ctx, "newer"); e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "retry-live", 8, 2)
	a = testClaim(t, q, "node-a", "retry-live")
	if _, e = q.Finish(ctx, "node-a", "retry-live", completion(a, "", al.Temporary)); e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "running-live", 7, 2)
	testClaim(t, q, "node-b", "running-live")
	for i := 4; i < maxJobs; i++ {
		testSubmit(t, q, fmt.Sprintf("queued-%d", i), 9, 2)
	}
	if _, e = q.Submit(ctx, "overflow", testFormula("test.value@1.0.0"), al.Inputs{"number": int64(1)}, 2); !al.Is(e, al.Limit) {
		t.Fatalf("expected pre-prune limit: %v", e)
	}

	closeStore()
	open()
	if replay, e := q.Finish(ctx, "node-a", "old", result); e != nil || replay != old {
		t.Fatalf("receipt unavailable before prune: %+v %v", replay, e)
	}
	pruned, e := q.PruneTerminal(ctx, cutoff, maxJobs)
	if e != nil || !slices.Equal(pruned, []string{"old"}) {
		t.Fatalf("prune cutoff: %v %v", pruned, e)
	}
	testSubmit(t, q, "overflow", 1, 2)
	closeStore()
	open()

	for id, status := range map[string]Status{
		"newer": Canceled, "retry-live": Retrying, "running-live": Running, "queued-4": Queued, "overflow": Queued,
	} {
		state, e := q.Get(id)
		if e != nil || state.Status != status {
			t.Fatalf("pruned active/newer job %s: %+v %v", id, state, e)
		}
	}
	if _, e = q.Get("old"); !al.Is(e, al.Unavailable) {
		t.Fatalf("pruned result: %v", e)
	}
	if _, e = q.Finish(ctx, "node-a", "old", result); !al.Is(e, al.Unavailable) {
		t.Fatalf("pruned receipt still accepted: %v", e)
	}
	if _, e = q.Submit(ctx, "old", testFormula("test.value@1.0.0"), al.Inputs{"number": int64(10)}, 2); !al.Is(e, al.Conflict) {
		t.Fatalf("retired ID reused: %v", e)
	}
	if pruned, e = q.PruneTerminal(ctx, clock.Now(), 1); e != nil || !slices.Equal(pruned, []string{"newer"}) {
		t.Fatalf("inclusive prune: %v %v", pruned, e)
	}
	if pruned, e = q.PruneTerminal(ctx, clock.Now(), maxJobs); e != nil || len(pruned) != 0 {
		t.Fatalf("active pruning: %v %v", pruned, e)
	}
}
