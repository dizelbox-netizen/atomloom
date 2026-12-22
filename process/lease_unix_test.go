//go:build darwin || linux || freebsd

package process_test

import (
	"context"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

// No successor is needed to invalidate a result. At exact expiry even an error
// cannot consume the run's cursor or publish a terminal state.
func TestExpiredTickCannotCommit(t *testing.T) {
	for _, failure := range []bool{false, true} {
		c := &waitClock{time.Unix(100, 0)}
		h := process.Host{DB: &al.Memory{}, Clock: c}
		p := waitPlan(t, "expiry")
		r, err := h.Start("page", p, 1, 2)
		if err != nil {
			t.Fatal(err)
		}
		source := func(context.Context, int, string) (al.Inputs, string, error) {
			if failure {
				c.now = c.now.Add(time.Minute)
				return nil, "", al.Reject(al.Invalid)
			}
			return al.Inputs{"amount": int64(1)}, "next", nil
		}
		_, err = h.Tick(t.Context(), r.ID, r.Revision, p, source, al.Limits{Timeout: time.Minute, OnStep: func(string, int, int) { c.now = c.now.Add(time.Minute) }})
		if !al.Is(err, al.Conflict) {
			t.Fatal("expired tick published success or error", failure, err)
		}
		current, err := h.Get(r.ID)
		if err != nil || current.Revision != 2 || current.Status != process.Running || current.Offset != 0 || current.Cursor != "" || len(current.Results) != 0 || current.Error != "" {
			t.Fatal(current, err)
		}
	}
}

func TestExpiredGuardCannotDispatch(t *testing.T) {
	for _, hook := range []string{"policy", "notification", "revocation"} {
		t.Run(hook, func(t *testing.T) {
			h, provider, g := openPage(t, t.TempDir(), true)
			p := mappedPage(t, provider, "1.0.0")
			r, err := h.Start("batch", p, 1, 2)
			if err != nil {
				t.Fatal(err)
			}
			clock := h.Clock.(*pageClock)
			calls := 0
			g.Policy = func(context.Context, al.Request) al.Decision {
				calls++
				if calls == 2 {
					switch hook {
					case "policy":
						clock.now = clock.now.Add(time.Minute)
					case "revocation":
						if _, err := h.Control(r.ID, r.Revision+1, process.Paused); err != nil {
							t.Error(err)
						}
					}
				}
				return al.Allow
			}
			if hook == "notification" {
				g.Notify = func(e al.Event) {
					if e.State == "authorized" {
						clock.now = clock.now.Add(time.Minute)
					}
				}
			}
			_, err = h.Tick(t.Context(), r.ID, r.Revision, p, pageSource, al.Limits{Guard: g, Timeout: time.Minute})
			provider.check(t, "inspect P")
			if !al.Is(err, al.Conflict) || calls != 2 {
				t.Fatal("expired approval dispatched or committed", err, calls)
			}
			current, err := h.Get(r.ID)
			status := process.Running
			if hook == "revocation" {
				status = process.Paused
			}
			if err != nil || current.Status != status || current.Offset != 0 || len(current.Results) != 0 {
				t.Fatal(current, err)
			}
		})
	}
}
