package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestAI2RunLeaseDefersToLegacyOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "py-run.lock")
	legacy := func(pid int, at time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(fmt.Sprintf("%d %s\n", pid, at.Format(time.RFC3339))), 0600); err != nil {
			t.Fatal(err)
		}
	}
	legacy(os.Getpid(), time.Now().Add(-4*time.Hour))
	lease, pid, err := ai2TryRunLock(path)
	if err != nil || lease != nil || pid != os.Getpid() {
		t.Fatalf("older worker is still alive: lease=%v pid=%d err=%v", lease, pid, err)
	}

	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	legacy(child.Process.Pid, time.Now())
	lease, _, err = ai2TryRunLock(path)
	if err != nil || lease == nil {
		t.Fatalf("exited legacy worker retained the lease: %v", err)
	}
	lease.release()
}

func TestAI2RunLeaseGrantsOnlyOneConcurrentOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "py-run.lock")
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d %s %s\n", os.Getpid(), time.Now().Format(time.RFC3339), ai2LeaseMarker)), 0600); err != nil {
		t.Fatal(err)
	}
	type result struct {
		lease *ai2RunLease
		err   error
	}
	const contenders = 24
	start, results := make(chan struct{}), make(chan result, contenders)
	for i := 0; i < contenders; i++ {
		go func() {
			<-start
			lease, _, err := ai2TryRunLock(path)
			results <- result{lease, err}
		}()
	}
	close(start)
	owners := 0
	for i := 0; i < contenders; i++ {
		result := <-results
		if result.lease != nil {
			defer result.lease.release()
			owners++
		}
		if result.err != nil {
			t.Error(result.err)
		}
	}
	if owners != 1 {
		t.Fatalf("expected one publisher after restart, got %d", owners)
	}
}

func TestAI2RunLeaseSurvivesEngineExit(t *testing.T) {
	dir := t.TempDir()
	path, stop := filepath.Join(dir, "py-run.lock"), filepath.Join(dir, "worker-stop")
	defer os.WriteFile(stop, nil, 0600)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAI2RunLeaseProcessHelper$")
	cmd.Env = append(os.Environ(), "TRADERTIP_TEST_AI2_LEASE_DIR="+dir, "TRADERTIP_TEST_AI2_LEASE_ROLE=engine")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("launch fixture: %v\n%s", err, out)
	}
	ready := filepath.Join(dir, "worker-started")
	for ctx.Err() == nil {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ctx.Err() != nil {
		t.Fatal("detached worker did not start")
	}
	if lease, _, err := ai2TryRunLock(path); err != nil || lease != nil {
		if lease != nil {
			lease.release()
		}
		t.Fatalf("the worker lost its lease when its engine exited: %v", err)
	}
	if err := os.WriteFile(stop, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		lease, _, err := ai2TryRunLock(path)
		if err != nil {
			t.Fatal(err)
		}
		if lease != nil {
			lease.release()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the exited worker retained its lease")
}

func TestAI2RunLeaseProcessHelper(t *testing.T) {
	dir := os.Getenv("TRADERTIP_TEST_AI2_LEASE_DIR")
	switch os.Getenv("TRADERTIP_TEST_AI2_LEASE_ROLE") {
	case "engine":
		lease, _, err := ai2TryRunLock(filepath.Join(dir, "py-run.lock"))
		if err != nil || lease == nil {
			t.Fatalf("fixture lease: %v", err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestAI2RunLeaseProcessHelper$")
		cmd.Env = append(os.Environ(), "TRADERTIP_TEST_AI2_LEASE_ROLE=worker")
		ai2DetachChild(cmd)
		ai2InheritRunLease(cmd, lease.file)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		// Simulate a restart before the engine can publish the worker's PID.
		os.Exit(0)
	case "worker":
		if err := os.WriteFile(filepath.Join(dir, "worker-started"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(12 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(dir, "worker-stop")); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	default:
		t.Skip("subprocess fixture")
	}
}
