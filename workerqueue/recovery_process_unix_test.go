//go:build darwin || linux || freebsd

package workerqueue

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	abruptClaimEnv = "ATOMLOOM_TEST_ABRUPT_CLAIM_CHILD"
	abruptClaimJob = "abrupt-claim"
)

func TestQueueAbruptCoordinatorClaimRecovery(t *testing.T) {
	if os.Getenv(abruptClaimEnv) == "1" {
		abruptClaimChild(t, os.Args[len(os.Args)-1])
		return
	}

	dir := filepath.Join(t.TempDir(), "synthetic-queue")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestQueueAbruptCoordinatorClaimRecovery$", "--", dir)
	cmd.Env = append(os.Environ(), abruptClaimEnv+"=1")
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	// The child publishes one local readiness record only after Claim returns,
	// then waits on stdin without settling or releasing the durable lease.
	type ready struct {
		assignment Assignment
		err        error
	}
	done := make(chan ready, 1)
	go func() {
		var report ready
		scanner := bufio.NewScanner(output)
		if scanner.Scan() {
			report.err = json.Unmarshal(scanner.Bytes(), &report.assignment)
		} else if report.err = scanner.Err(); report.err == nil {
			report.err = io.ErrUnexpectedEOF
		}
		done <- report
	}()
	var first Assignment
	select {
	case report := <-done:
		if report.err != nil {
			t.Fatalf("child did not record durable claim: %v", report.err)
		}
		first = report.assignment
	case <-ctx.Done():
		t.Fatal("timed out waiting for a durable claim in the helper")
	}

	clock := new(testClock)
	clock.add(time.Hour)
	if first.Job != abruptClaimJob || first.Node != "node-a" || first.Attempt != 1 ||
		!first.LeaseUntil.Equal(clock.Now().Add(cfg.Lease)) {
		t.Fatal("unexpected lease before coordinator death")
	}
	if store, err := al.OpenExistingFileStore(dir); store != nil || !al.Is(err, al.Conflict) {
		if store != nil {
			_ = store.Close()
		}
		t.Fatalf("coordinator did not own the private store until death: %v", err)
	}

	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	waited = true
	status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if err == nil || !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL || ctx.Err() != nil {
		t.Fatalf("expected abrupt child termination, got %v; %s", err, diagnostics.Bytes())
	}

	atoms := testSnapshot(t)
	var store *al.FileStore
	reopen := func() *Queue {
		t.Helper()
		next, err := al.OpenExistingFileStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		queue, err := OpenExisting(next, atoms, clock, cfg)
		if err != nil {
			_ = next.Close()
			t.Fatal(err)
		}
		store = next
		return queue
	}
	closeStore := func() {
		t.Helper()
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	q := reopen()
	defer func() { _ = store.Close() }()
	running, err := q.Get(abruptClaimJob)
	if err != nil || running.Status != Running || running.Attempt != 1 || len(running.Result) != 0 {
		t.Fatalf("only the claim should survive coordinator death: %+v %v", running, err)
	}
	clock.add(cfg.Lease - time.Nanosecond)
	if _, found, err := q.Claim(ctx, "node-b"); err != nil || found {
		t.Fatalf("node B reclaimed non-expired lease: found=%t err=%v", found, err)
	}
	clock.add(time.Nanosecond)
	second := testClaim(t, q, "node-b", abruptClaimJob)
	if second.Attempt != 2 || second.Token == first.Token ||
		second.PlanHash != first.PlanHash || second.TaskHash != first.TaskHash {
		t.Fatal("expired attempt was not replaced with a new lease for the same task")
	}
	value := string(executeAssignment(t, atoms, second))
	if value != `{"result":9223372036854775807}` {
		t.Fatalf("recovered pure result was not exact: %s", value)
	}
	if _, err := q.Finish(ctx, first.Node, first.Job, completion(first, value, "")); !al.Is(err, al.Conflict) {
		t.Fatalf("stale completion changed the reclaimed attempt: %v", err)
	}

	ack := completion(second, value, "")
	receipt, err := q.Finish(ctx, second.Node, second.Job, ack)
	if err != nil || receipt.Status != Succeeded || receipt.Attempt != 2 {
		t.Fatalf("recovered coordinator could not settle attempt 2: %+v %v", receipt, err)
	}
	closeStore()
	q = reopen()
	replay, err := q.Finish(ctx, second.Node, second.Job, ack)
	if err != nil || replay != receipt {
		t.Fatalf("committed acknowledgement was not recoverable after reopen: %+v %v", replay, err)
	}
	if _, found, err := q.Claim(ctx, "node-a"); err != nil || found {
		t.Fatalf("settled job was assigned again: found=%t err=%v", found, err)
	}
	final, err := q.Get(abruptClaimJob)
	if err != nil || final.Status != Succeeded || final.Attempt != 2 || string(final.Result) != value {
		t.Fatalf("settled exact result did not survive reopening: %+v %v", final, err)
	}
}

func abruptClaimChild(t *testing.T, dir string) {
	t.Helper()
	clock := new(testClock)
	clock.add(time.Hour)
	atoms := testSnapshot(t)
	store, err := al.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	q, err := New(store, atoms, clock, cfg)
	if err != nil {
		t.Fatal(err)
	}
	testSubmit(t, q, abruptClaimJob, math.MaxInt64, 2)
	a := testClaim(t, q, "node-a", abruptClaimJob)
	if err := json.NewEncoder(os.Stdout).Encode(a); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	t.Fatal("helper exited without abrupt coordinator termination")
}
