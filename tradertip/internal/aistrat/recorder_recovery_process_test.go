package aistrat

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecorderRecoveryProcessHelper(t *testing.T) {
	root, phase := os.Getenv("TRADERTIP_RAW_RECOVERY_FIXTURE"), os.Getenv("TRADERTIP_RAW_RECOVERY_PHASE")
	if root == "" {
		t.Skip("explicit isolated subprocess fixture required")
	}
	if !filepath.IsAbs(root) || !strings.HasPrefix(filepath.Base(root), "tradertip-raw-recovery-") {
		t.Fatal("temporary recovery fixture required")
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	r := NewDataRecorder(cfg, func(line string) {
		hit := phase == "queued" && strings.Contains(line, "raw recovery saved rows=1 ") || phase == "written" && strings.Contains(line, "raw recovery written ") || phase == "acknowledged" && strings.Contains(line, "raw recovery acknowledged ")
		if hit {
			os.Exit(73) // intentional process termination, without defers
		}
	})
	if err := r.startRecording(); err != nil {
		t.Fatal(err)
	}
	if phase == "hold" {
		fmt.Println("RAW_WRITER_READY")
		_, _ = io.ReadFull(os.Stdin, make([]byte, 1))
		_ = r.endRecording()
		return
	}
	row := mkBar(forecastDate(time.Now()).Add(10*time.Hour), 100)
	path := r.dayPath(row.Bar.Time, row.Ticker)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	r.recordBar(row)
	r.recordBar(mkBar(row.Bar.Time.Add(time.Minute), 101))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := r.endRecording(); err != nil {
		t.Fatal(err)
	}
	t.Fatal("requested crash barrier was not reached")
}

func recoverySubprocess(t *testing.T, ctx context.Context, root, phase string) *exec.Cmd {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, bin, "-test.run=^TestRecorderRecoveryProcessHelper$", "-test.v")
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_RAW_RECOVERY_FIXTURE=" + root, "TRADERTIP_RAW_RECOVERY_PHASE=" + phase}
	return cmd
}

func TestRecorderRecoveryProcessCrashBoundaries(t *testing.T) {
	for _, phase := range []string{"queued", "written", "acknowledged"} {
		t.Run(phase, func(t *testing.T) {
			root, err := os.MkdirTemp(t.TempDir(), "tradertip-raw-recovery-")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := recoverySubprocess(t, ctx, root, phase)
			output, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 73 {
				t.Fatalf("unexpected child termination: %v\n%s", err, output)
			}
			cfg := DefaultConfig()
			cfg.Storage.Path = root
			r := NewDataRecorder(cfg, nil)
			row := mkBar(forecastDate(time.Now()).Add(10*time.Hour), 100)
			path := r.dayPath(row.Bar.Time, row.Ticker)
			if phase == "queued" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.startRecording(); err != nil {
				t.Fatal("kernel release/restart recovery failed", err)
			}
			defer r.endRecording()
			want := encodeLine(row)
			if phase != "queued" {
				want += encodeLine(mkBar(row.Bar.Time.Add(time.Minute), 101))
			}
			before, err := os.ReadFile(path)
			if err != nil || string(before) != want {
				t.Fatalf("crash lost or duplicated raw rows: %v\n%q", err, before)
			}
			r.recordBar(row)
			after, _ := os.ReadFile(path)
			if string(after) != want {
				t.Fatal("rolling source poll duplicated recovered rows")
			}
			status := r.RecordingStatus()
			if !status.Available || !status.Persisted || status.PendingRows != 0 {
				t.Fatal(status)
			}
		})
	}
}

func TestRecorderRecoveryKernelLeaseRejectsOtherProcessAndReleasesOnKill(t *testing.T) {
	root, err := os.MkdirTemp(t.TempDir(), "tradertip-raw-recovery-")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := recoverySubprocess(t, ctx, root, "hold")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	scanner := bufio.NewScanner(stdout)
	ready := false
	for scanner.Scan() {
		if scanner.Text() == "RAW_WRITER_READY" {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatal("writer did not report readiness", scanner.Err())
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = root
	other := NewDataRecorder(cfg, nil)
	if err := other.startRecording(); err == nil || other.running {
		t.Fatal("second process acquired an active writer's archive", err)
	}
	if release, err := lockRawArchive(cfg); err == nil {
		release()
		t.Fatal("backfill/compaction lease bypassed the active recorder")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("intentional child kill unexpectedly succeeded")
	}
	if err := other.startRecording(); err != nil {
		t.Fatal("leftover lock filename was treated as a live writer", err)
	}
	if err := other.endRecording(); err != nil {
		t.Fatal(err)
	}
}
