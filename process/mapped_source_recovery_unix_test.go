//go:build darwin || linux || freebsd

package process_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

// A write has reached the provider but its reply has not reached the guard.
// The first attempt to reread that same page then loses its source.
func TestMappedSourceRecovery(t *testing.T) {
	for _, tc := range []struct {
		name      string
		outage    al.Code
		confirmed bool
	}{
		{"confirmed", al.Unavailable, true},
		{"budget_exhausted", al.Temporary, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Reuse the actual crash point and the two local stores from
			// TestMappedEffectRestart. No saved run or receipt is fabricated.
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMappedEffectRestart$")
			child.Env = []string{pageCrashEnv + "=" + dir}
			output, err := child.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != pageCrashCode {
				t.Fatalf("wrong child exit: %v\n%s", err, output)
			}

			initial := []string{"inspect P", "apply P", "inspect A", "apply A", "inspect B", "apply B"}
			reads := 0
			source := func(ctx context.Context, offset int, cursor string) (al.Inputs, string, error) {
				reads++
				if offset != 1 || cursor != "first" {
					t.Fatalf("unexpected source position: %d %q", offset, cursor)
				}
				if reads == 1 {
					// Even valid-looking data and a cursor are unusable on error.
					return al.Inputs{"rows": []any{al.Inputs{"id": "X"}}}, "discard", al.Reject(tc.outage)
				}
				return pageSource(ctx, offset, cursor)
			}

			var waiting process.Run
			if !t.Run("outage", func(t *testing.T) {
				h, provider, guard := openPage(t, dir, false)
				p := mappedPage(t, provider, "1.0.0")
				r, err := h.Get("batch")
				if err != nil || r.Status != process.Running || r.Remaining != 2 || len(r.Results) != 1 {
					t.Fatal(r, err)
				}
				h.Clock.(*pageClock).now = r.LeaseUntil
				waiting, err = h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{Guard: guard})
				if err != nil || waiting.Status != process.Waiting || waiting.Error != tc.outage ||
					waiting.Remaining != 1 || waiting.Offset != 1 || waiting.Cursor != "first" ||
					!waiting.Due.Equal(r.LeaseUntil.Add(time.Minute)) ||
					!reflect.DeepEqual(waiting.Results, r.Results) || reads != 1 {
					t.Fatal("failed read advanced the page or missed backoff", waiting, reads, err)
				}
				provider.check(t, initial...)
			}) {
				return
			}

			// Reopen both stores before the retry. No provider or host state
			// from the previous tick is held in memory by the new host.
			h, provider, guard := openPage(t, dir, false)
			provider.hideReceipt = !tc.confirmed
			p := mappedPage(t, provider, "1.0.0")
			r, err := h.Get("batch")
			if err != nil || r.Revision != waiting.Revision || !r.Due.Equal(waiting.Due) ||
				r.Status != process.Waiting || r.Error != tc.outage || r.Remaining != 1 ||
				!reflect.DeepEqual(r.Results, waiting.Results) {
				t.Fatal("lost retry state", r, err)
			}
			tick := func() (process.Run, error) {
				return h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{Guard: guard})
			}
			h.Clock.(*pageClock).now = r.Due.Add(-time.Nanosecond)
			if _, err := tick(); !al.Is(err, al.Conflict) || reads != 1 {
				t.Fatal("early retry", reads, err)
			}
			h.Clock.(*pageClock).now = r.Due
			r, err = tick()
			if err != nil || r.Remaining != 0 || reads != 2 {
				t.Fatal("expected one final read", r, reads, err)
			}
			calls := append(initial, "inspect A", "inspect B", "lookup B")
			if tc.confirmed {
				if r.Status != process.Succeeded || r.Error != "" || r.Offset != 2 ||
					r.Cursor != "last" || len(r.Results) != 2 || !reflect.DeepEqual(r.Results[:1], waiting.Results) {
					t.Fatal("incomplete recovery", r)
				}
				provider.check(t, append(calls, "inspect C", "apply C", "inspect D")...)
				return
			}
			if r.Status != process.Reconciling || r.Error != al.Unknown || r.Offset != 1 ||
				r.Cursor != "first" || !reflect.DeepEqual(r.Results, waiting.Results) {
				t.Fatal("unknown effect advanced the page", r)
			}
			provider.check(t, calls...)
			provider.hideReceipt = false
			r, err = h.Control(r.ID, r.Revision, process.Queued)
			if err != nil {
				t.Fatal(err)
			}
			r, err = tick()
			if err != nil || r.Status != process.Rejected || r.Error != al.Limit ||
				r.Remaining != 0 || reads != 2 || r.Offset != 1 || r.Cursor != "first" ||
				!reflect.DeepEqual(r.Results, waiting.Results) {
				t.Fatal("requeue replenished the budget", r, reads, err)
			}
			provider.check(t, calls...)
		})
	}
}
