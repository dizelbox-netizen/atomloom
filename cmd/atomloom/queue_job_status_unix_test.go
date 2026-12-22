//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

type queueJobTestClock struct{ at time.Time }

func (c *queueJobTestClock) Now() time.Time                             { return c.at }
func (c *queueJobTestClock) Sleep(context.Context, time.Duration) error { panic("unexpected sleep") }

func TestQueueJobStatusCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "queue")
	state := filepath.Join(dir, "state.json")
	call := func(at time.Time, want string) []byte {
		t.Helper()
		old, oldErr := os.ReadFile(state)
		args := []string{"queue-job-status", "--dir", dir, "--job", "test-job"}
		if !at.IsZero() {
			args = append(args, "--at", at.Format(time.RFC3339Nano))
		}
		var out, stderr bytes.Buffer
		rc := execute(t.Context(), args, &out, &stderr)
		if want == "" {
			if rc != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), `"code":"source_unavailable"`) {
				t.Fatalf("%d %s %s", rc, &out, &stderr)
			}
		} else if rc != 0 || stderr.Len() != 0 || out.String() != want+"\n" {
			t.Fatalf("%d %s %s, want %s", rc, &out, &stderr, want)
		}
		next, nextErr := os.ReadFile(state)
		if (oldErr == nil) != (nextErr == nil) || !bytes.Equal(old, next) {
			t.Fatal("status changed store")
		}
		for _, secret := range []string{"output-sentinel", "node-sentinel", "input-sentinel", "token", "plan_hash"} {
			if strings.Contains(out.String(), secret) {
				t.Fatalf("projection leaked %s", secret)
			}
		}
		return out.Bytes()
	}
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	call(base, "")
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatalf("status created missing directory: %v", e)
	}
	db, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	c := &queueJobTestClock{base}
	q, e := workerqueue.New(db, std.Registry().Snapshot(), c, workerqueue.Config{Nodes: []string{"node-sentinel"}, Lease: time.Second, RetryDelay: 2 * time.Second})
	if e != nil {
		t.Fatal(e)
	}
	f := al.New("canary", al.Ports{"s": al.String})
	f.Outputs["out"] = al.Ref("inputs.s")
	if _, e = q.Submit(t.Context(), "test-job", f, al.Inputs{"s": "input-sentinel"}, 2); e != nil {
		t.Fatal(e)
	}
	call(base, `{"status":"queued","attempt":0,"max_attempts":2}`)
	a, ok, e := q.Claim(t.Context(), "node-sentinel")
	if e != nil || !ok {
		t.Fatal(e, ok)
	}
	call(base, `{"status":"running","attempt":1,"max_attempts":2,"timing":"lease_active","deadline":"2026-12-20T00:00:01Z"}`)
	call(base.Add(time.Second), `{"status":"running","attempt":1,"max_attempts":2,"timing":"lease_expired","deadline":"2026-12-20T00:00:01Z"}`)
	completion := func(a workerqueue.Assignment) workerqueue.Completion {
		return workerqueue.Completion{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt}
	}
	retry := completion(a)
	retry.Error = al.Temporary
	if _, e = q.Finish(t.Context(), "node-sentinel", "test-job", retry); e != nil {
		t.Fatal(e)
	}
	call(base, `{"status":"retrying","attempt":1,"max_attempts":2,"code":"temporary","timing":"retry_waiting","deadline":"2026-12-20T00:00:02Z"}`)
	c.at = base.Add(2 * time.Second)
	call(c.at, `{"status":"retrying","attempt":1,"max_attempts":2,"code":"temporary","timing":"retry_due","deadline":"2026-12-20T00:00:02Z"}`)
	a, ok, e = q.Claim(t.Context(), "node-sentinel")
	if e != nil || !ok {
		t.Fatal(e, ok)
	}
	done := completion(a)
	done.Outputs = []byte(`{"out":"output-sentinel"}`)
	if _, e = q.Finish(t.Context(), "node-sentinel", "test-job", done); e != nil {
		t.Fatal(e)
	}
	call(c.at, `{"status":"succeeded","attempt":2,"max_attempts":2}`)
	if _, e = q.PruneTerminal(t.Context(), c.at, 1); e != nil {
		t.Fatal(e)
	}
	call(c.at, "")
}
