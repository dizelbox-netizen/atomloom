//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	childDir       = "ATOMLOOM_SHIPPING_TEST_DIR"
	committedSteps = "ATOMLOOM_SHIPPING_TEST_STEPS"
	interrupted    = 23
	record         = "shipping/checkpoint"
)

// Persist only after Execute has returned and finalized all budget counters.
// Then interrupt the next advance after a top-level result exists in memory,
// before it can reach the store. Abrupt exit also leaves the file lock open.
func interrupt(t *testing.T, dir string, saved int) {
	t.Helper()
	plan, in := fixture(t)
	store, err := al.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var cp al.Checkpoint
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	out, err := plan.Execute(ctx, in, al.Limits{
		Workers: 2, Checkpoint: &cp,
		OnStep: func(_ string, index, _ int) {
			if index == saved {
				stop()
			}
		},
	})
	if !al.Is(err, al.Canceled) || out != nil || len(cp.Results) != saved || cp.Steps == 0 {
		t.Fatalf("wrong boundary: %v %+v %v", out, cp, err)
	}
	raw, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(s *al.State) error {
		s.Data[record] = raw
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err = plan.Execute(t.Context(), in, al.Limits{
		Workers: 2, Checkpoint: &cp,
		OnStep: func(_ string, index, _ int) {
			if index == saved+1 {
				os.Exit(interrupted)
			}
		},
	})
	t.Fatalf("missed interruption: %v", err)
}

func TestRestartAroundParallelJoin(t *testing.T) {
	if dir := os.Getenv(childDir); dir != "" {
		n, err := strconv.Atoi(os.Getenv(committedSteps))
		if err != nil || (n != 1 && n != 2) {
			t.Fatal("bad checkpoint position")
		}
		interrupt(t, dir, n)
		return
	}
	for _, c := range []struct {
		name  string
		saved int
	}{
		{"join_in_memory", 1},
		{"join_committed", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "store")
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestRestartAroundParallelJoin$")
			cmd.Env = []string{childDir + "=" + dir, committedSteps + "=" + strconv.Itoa(c.saved)}
			log, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != interrupted {
				t.Fatalf("unexpected child status %v\n%s", err, log)
			}

			db, err := al.OpenExistingFileStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var cp al.Checkpoint
			if err := db.View(func(s al.State) error {
				return json.Unmarshal(s.Data[record], &cp)
			}); err != nil {
				t.Fatal(err)
			}
			if len(cp.Results) != c.saved || cp.Binding == "" {
				t.Fatalf("lost committed prefix: %+v", cp)
			}
			plan, in := fixture(t)
			// Changing only the shared nested definition must invalidate the
			// entire stored prefix, even with identical input and step names.
			changed := bytes.Replace(source, []byte("right = $steps.cents"), []byte("right = 1"), 1)
			edited, err := compile(changed)
			if err != nil || edited.Hash() == plan.Hash() {
				t.Fatalf("child change was not bound to the parent: %v", err)
			}
			if out, err := edited.Execute(t.Context(), in, al.Limits{Workers: 2, Checkpoint: &cp}); !al.Is(err, al.Conflict) || out != nil {
				t.Fatalf("resumed with a changed child: %v %v", out, err)
			}
			want, stats, err := plan.ExecuteMeasured(t.Context(), in, al.Limits{Workers: 2})
			if err != nil {
				t.Fatal(err)
			}
			var advanced []string
			got, err := plan.Execute(t.Context(), in, al.Limits{
				Workers: 2, Checkpoint: &cp,
				Steps: int(stats.StepBudgetUsed), Bytes: int(stats.OutputByteBudgetUsed),
				OnStep: func(id string, _, _ int) { advanced = append(advanced, id) },
			})
			if err != nil || !reflect.DeepEqual(got, want) || cp.Steps != stats.StepBudgetUsed || cp.Bytes != stats.OutputByteBudgetUsed {
				t.Fatalf("resume: %v %v counters=%d/%d, clean: %v %+v", got, err, cp.Steps, cp.Bytes, want, stats)
			}
			var remaining []string
			for _, node := range plan.Explain().Nodes[c.saved:] {
				remaining = append(remaining, node.ID)
			}
			if !reflect.DeepEqual(advanced, remaining) {
				t.Fatalf("resumed steps %v, expected %v", advanced, remaining)
			}
		})
	}
}
