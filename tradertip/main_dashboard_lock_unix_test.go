//go:build unix

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestDashboardLockReleasesWhileChildIsRunning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dashboard.lock")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	proc := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDashboardLockProcess$")
	proc.Env = append(proc.Environ(), "TRADERTIP_DASHBOARD_LOCK_TEST_PROCESS=1")
	proc.ExtraFiles = []*os.File{file}
	proc.Stderr = os.Stderr
	out, err := proc.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := proc.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = proc.Process.Kill()
		_ = proc.Wait()
	}()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	var child int
	if _, err := fmt.Fscan(out, &child); err != nil || child <= 0 {
		t.Fatalf("child did not start: pid=%d, %v", child, err)
	}
	defer unix.Kill(child, unix.SIGTERM)
	other, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := unix.Flock(int(other.Fd()), unix.LOCK_EX|unix.LOCK_NB); !errors.Is(err, unix.EWOULDBLOCK) {
		t.Fatalf("a second trader obtained the account lock: %v", err)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := proc.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := unix.Kill(child, 0); err != nil {
		t.Fatalf("child stopped during trader exit: %v", err)
	}
	if err := unix.Flock(int(other.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatalf("child retained the account lock after trader exit: %v", err)
	}
}

func TestDashboardLockProcess(t *testing.T) {
	if os.Getenv("TRADERTIP_DASHBOARD_LOCK_TEST_PROCESS") != "1" {
		return
	}
	if err := retainDashboardAccountLock(3); err != nil {
		t.Fatal(err)
	}
	child := exec.Command("/bin/sleep", "15")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Println(child.Process.Pid)
	var release [1]byte
	_, _ = os.Stdin.Read(release[:])
}
