//go:build darwin || linux || freebsd

package process

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type prefixChildReport struct {
	Phase  string          `json:"phase"`
	PID    int             `json:"pid"`
	Status PrefixStatus    `json:"status"`
	Calls  []string        `json:"calls"`
	Output json.RawMessage `json:"output,omitempty"`
}

func prefixChild(t *testing.T, mode, dir string) {
	t.Helper()
	ctx := context.Background()
	var db *al.FileStore
	var err error
	if mode == "commit" {
		db, err = al.OpenFileStore(dir)
	} else {
		db, err = al.OpenExistingFileStore(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := PrefixHost{DB: db}
	var calls []string
	var status PrefixStatus
	writer := json.NewEncoder(os.Stdout)
	p := prefixTestPlan(t, "prefix-restart", func(ctx context.Context, step string) error {
		calls = append(calls, step)
		if mode == "interrupt" {
			if err := writer.Encode(prefixChildReport{Phase: "inflight", PID: os.Getpid(), Status: status, Calls: calls}); err != nil {
				t.Fatal(err)
			}
			<-ctx.Done() // the parent kills this process before any completion
			return al.Reject(al.Canceled)
		}
		return nil
	})
	if mode == "commit" {
		limits := prefixTestLimits()
		limits.TimeoutMS = 30_000
		// Exactly three dispatches fit across all local process incarnations.
		limits.Steps = 3
		status, err = h.Start(ctx, "sample", p, al.Inputs{"n": int64(math.MaxInt64 - 2)}, limits)
	} else {
		status, err = h.Status("sample")
	}
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "commit":
		status, err = h.Advance(ctx, "sample", status.Revision, p)
		if err != nil || status.Completed != 1 {
			t.Fatalf("partial checkpoint: %+v %v", status, err)
		}
		if err = writer.Encode(prefixChildReport{Phase: "committed", PID: os.Getpid(), Status: status, Calls: calls}); err != nil {
			t.Fatal(err)
		}
		// Keep the file lock to show the parent performs abrupt death, not
		// a normal Close or in-memory carryover.
		time.Sleep(time.Minute)
	case "interrupt":
		_, _ = h.Advance(ctx, "sample", status.Revision, p)
		t.Fatal("parent should have terminated the in-flight process")
	case "finish":
		for !status.Done {
			status, err = h.Advance(ctx, "sample", status.Revision, p)
			if err != nil {
				t.Fatal(err)
			}
		}
		out, err := h.Result("sample")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.Encode(prefixChildReport{Phase: "finished", PID: os.Getpid(), Status: status, Calls: calls, Output: raw}); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("unknown child mode")
	}
}

func TestPrefixCheckpointAcrossRealProcesses(t *testing.T) {
	if mode := os.Getenv("ATOMLOOM_PREFIX_TEST_CHILD"); mode != "" {
		prefixChild(t, mode, os.Getenv("ATOMLOOM_PREFIX_TEST_STORE"))
		os.Exit(0)
	}
	dir := filepath.Join(t.TempDir(), "private")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	run := func(mode string, abrupt bool) prefixChildReport {
		t.Helper()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPrefixCheckpointAcrossRealProcesses$")
		cmd.Env = []string{"ATOMLOOM_PREFIX_TEST_CHILD=" + mode, "ATOMLOOM_PREFIX_TEST_STORE=" + dir}
		cmd.Stderr = os.Stderr
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waited := false
		defer func() {
			if !waited {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		}()
		line, err := bufio.NewReader(stdout).ReadBytes('\n')
		var report prefixChildReport
		if err != nil || json.Unmarshal(line, &report) != nil || report.PID != cmd.Process.Pid {
			t.Fatalf("child %s did not report: %s (%v)", mode, line, err)
		}
		if abrupt {
			if db, err := al.OpenExistingFileStore(dir); !al.Is(err, al.Conflict) {
				if db != nil {
					_ = db.Close()
				}
				t.Fatalf("child %s lacked exclusive local lock: %v", mode, err)
			}
			if err = cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
		}
		err = cmd.Wait()
		waited = true
		var exit *exec.ExitError
		if abrupt && !errors.As(err, &exit) || !abrupt && err != nil {
			t.Fatalf("child %s unexpected exit: %v", mode, err)
		}
		return report
	}
	checkpoint := run("commit", true)
	if checkpoint.Phase != "committed" || checkpoint.Status.Completed != 1 || checkpoint.Status.Done || !slices.Equal(checkpoint.Calls, []string{"first"}) {
		t.Fatalf("expected only first step durably committed before abrupt death: %+v", checkpoint)
	}
	inflight := run("interrupt", true)
	if inflight.Phase != "inflight" || inflight.PID == checkpoint.PID || inflight.Status != checkpoint.Status ||
		!slices.Equal(inflight.Calls, []string{"second"}) {
		t.Fatalf("expected new process to enter only uncommitted second step: %+v", inflight)
	}
	snapshot, err := al.ReadExistingFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	afterCrash, err := prefixRead(snapshot, "sample")
	if err != nil || afterCrash.Status != checkpoint.Status || afterCrash.Checkpoint.Steps != 1 || len(afterCrash.Result) != 0 {
		t.Fatalf("process killed during second step changed committed state: %+v %v", afterCrash, err)
	}
	finished := run("finish", false)
	output, err := prefixObject(finished.Output)
	direct, directErr := prefixTestPlan(t, "prefix-restart", nil).Run(ctx, al.Inputs{"n": int64(math.MaxInt64 - 2)})
	if err != nil || directErr != nil || output["n"] != int64(math.MaxInt64) || output["n"] != direct["n"] ||
		finished.PID == checkpoint.PID || finished.PID == inflight.PID || finished.Phase != "finished" ||
		!finished.Status.Done || finished.Status.Completed != 3 || finished.Status.Revision != checkpoint.Status.Revision+2 ||
		!slices.Equal(finished.Calls, []string{"second", "third"}) {
		t.Fatalf("restart did not skip committed prefix or retain exact output: %+v %#v %v (direct %#v %v)", finished, output, err, direct, directErr)
	}
	snapshot, err = al.ReadExistingFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	full, err := prefixRead(snapshot, "sample")
	if err != nil || full.Checkpoint.Steps != 3 || len(full.Checkpoint.Results) != 0 || len(full.Input) != 0 {
		t.Fatalf("terminal commit reset counters or retained prefix/input: %+v %v", full, err)
	}
}
