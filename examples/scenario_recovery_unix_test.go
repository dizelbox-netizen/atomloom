//go:build darwin || linux || freebsd

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

const scenarioChildDir = "ATOMLOOM_TEST_SCENARIO_PAGE_DIR"
const scenarioInterrupted = 23

// Both source contracts are deterministic for a given cursor. The status
// source carries forward the previous status at the page boundary. The
// batch source keeps equal IDs on one page, where the formula deduplicates.
func scenarioPage(name string, in al.Inputs, offset int, cursor string) (al.Inputs, string, error) {
	rows := in["rows"].([]any)
	switch {
	case offset == 0 && cursor == "":
		end := 2
		if name == "status-watch" {
			end = 3
		}
		return al.Inputs{"rows": rows[:end]}, "first", nil
	case offset == 1 && cursor == "first":
		return al.Inputs{"rows": rows[2:]}, "last", nil
	default:
		return nil, "", al.Reject(al.Conflict)
	}
}

func interruptScenarios(t *testing.T, dir string) {
	db, err := al.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := process.Host{DB: db, Clock: &scenarioClock{time.Unix(600, 0)}}
	for _, name := range []string{"status-watch", "bulk-check"} {
		p, in, _ := scenarioFixture(t, name)
		r, err := h.Start(name, p, 2, 3)
		if err != nil {
			t.Fatal(err)
		}
		source := func(_ context.Context, offset int, cursor string) (al.Inputs, string, error) {
			if name == "status-watch" && offset == 1 {
				return nil, "uncommitted", al.Reject(al.Unavailable)
			}
			return scenarioPage(name, in, offset, cursor)
		}
		r, err = h.Tick(t.Context(), name, r.Revision, p, source, al.Limits{})
		if err != nil || r.Status != process.Queued || r.Offset != 1 || r.Cursor != "first" {
			t.Fatal(name, r, err)
		}
		limits := al.Limits{OnStep: func(id string, _, _ int) {
			if name == "bulk-check" && id == "uniq" {
				// The second page has begun, but its map and final commit
				// have not run. Exit without releasing the store lock.
				os.Exit(scenarioInterrupted)
			}
		}}
		r, err = h.Tick(t.Context(), name, r.Revision, p, source, limits)
		if err != nil || name != "status-watch" || r.Status != process.Waiting || r.Error != al.Unavailable {
			t.Fatalf("expected a source outage before the batch interruption: %+v, %v", r, err)
		}
	}
	t.Fatal("did not interrupt the second batch page")
}

func TestScenarioPageRestart(t *testing.T) {
	if dir := os.Getenv(scenarioChildDir); dir != "" {
		interruptScenarios(t, dir)
		return
	}
	dir := filepath.Join(t.TempDir(), "pages")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), exe, "-test.run=^TestScenarioPageRestart$")
	child.Env = []string{scenarioChildDir + "=" + dir}
	output, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != scenarioInterrupted {
		t.Fatalf("wrong child exit: %v\n%s", err, output)
	}
	db, err := al.OpenExistingFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, name := range []string{"status-watch", "bulk-check"} {
		t.Run(name, func(t *testing.T) {
			clock := &scenarioClock{time.Unix(600, 0)}
			h := process.Host{DB: db, Clock: clock}
			p, in, want := scenarioFixture(t, name)
			r, err := h.Get(name)
			if err != nil || r.Hash != p.Hash() || r.Offset != 1 || r.Cursor != "first" || len(r.Results) != 1 || r.Remaining != 1 {
				t.Fatal(r, err)
			}
			due := r.LeaseUntil
			if name == "status-watch" {
				if r.Status != process.Waiting || r.Error != al.Unavailable {
					t.Fatal(r)
				}
				due = r.Due
			} else if r.Status != process.Running {
				t.Fatal(r)
			}
			reads := 0
			source := func(_ context.Context, offset int, cursor string) (al.Inputs, string, error) {
				reads++
				if offset != 1 || cursor != "first" {
					t.Fatalf("replayed committed input: %d %q", offset, cursor)
				}
				return scenarioPage(name, in, offset, cursor)
			}
			tick := func(rev uint64) (process.Run, error) {
				return h.Tick(t.Context(), name, rev, p, source, al.Limits{Workers: 3})
			}
			if _, err := tick(r.Revision); !al.Is(err, al.Conflict) || reads != 0 {
				t.Fatal("early retry", reads, err)
			}
			clock.now = due
			done, err := tick(r.Revision)
			if err != nil || done.Status != process.Succeeded || done.Offset != 2 || done.Cursor != "last" || len(done.Results) != 2 || reads != 1 {
				t.Fatal(done, reads, err)
			}
			for _, rev := range []uint64{r.Revision, done.Revision} {
				if _, err := tick(rev); !al.Is(err, al.Conflict) || reads != 1 {
					t.Fatal("duplicate continuation", reads, err)
				}
			}
			stored, err := h.Get(name)
			if err != nil || !reflect.DeepEqual(stored, done) {
				t.Fatal("terminal state changed", stored, err)
			}
			combined := al.Inputs{}
			for _, page := range stored.Results {
				value, err := al.Decode(page)
				if err != nil {
					t.Fatal(err)
				}
				for key, rows := range value.(al.Inputs) {
					previous, _ := combined[key].([]any)
					combined[key] = append(previous, rows.([]any)...)
				}
			}
			if !reflect.DeepEqual(combined, want) {
				t.Fatalf("resumed output: %#v, want %#v", combined, want)
			}
		})
	}
}
