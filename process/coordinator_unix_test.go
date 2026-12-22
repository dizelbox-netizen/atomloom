//go:build darwin || linux || freebsd

package process_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func provisionCoordinator(t *testing.T, dir string) {
	t.Helper()
	db, err := al.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func coordinatorStore(t *testing.T, dir string) al.Store {
	t.Helper()
	db, err := process.OpenCoordinatorStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestCoordinatorStoreBoundaries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if _, err := process.OpenCoordinatorStore(dir); !al.Is(err, al.Unavailable) {
		t.Fatal("missing store was accepted", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("opened or created absent directory", err)
	}
	provisionCoordinator(t, dir)
	a, b := coordinatorStore(t, dir), coordinatorStore(t, dir)
	reject := func(*al.State) error { t.Fatal("contended callback was invoked"); return nil }
	err := a.Update(func(s *al.State) error {
		if err := b.Update(reject); !al.Is(err, al.Conflict) {
			t.Fatal("second writer was admitted", err)
		}
		s.Data["sample"] = []byte("true")
		return al.Reject(al.Denied)
	})
	if !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	if err := b.View(func(s al.State) error {
		if s.Revision != 0 || s.Data["sample"] != nil {
			t.Fatal("aborted transaction became visible")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".previous"); err != nil {
		t.Fatal(err)
	}
	provisionCoordinator(t, dir)
	if err := a.Update(reject); !al.Is(err, al.Conflict) {
		t.Fatal("old handle accepted a different store", err)
	}
}

// The old host waits on a pipe, not a timer. It stays alive with its own clock,
// plans, store handles and provider while the new host finishes the run.
const coordinatorChild = "ATOMLOOM_COORDINATOR_TEST_DIR"

func stalledHost(t *testing.T, dir string) func() {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = []string{coordinatorChild + "=" + dir}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = in.Close()
			_ = cmd.Wait()
		}
	})
	reader := bufio.NewReader(out)
	if v, err := reader.ReadString('\n'); err != nil || v != "ready\n" {
		t.Fatalf("child not ready: %q, %v", v, err)
	}
	return func() {
		t.Helper()
		if _, err := fmt.Fprintln(in, "resume"); err != nil {
			t.Fatal(err)
		}
		_ = in.Close()
		output, err := io.ReadAll(reader)
		if e := cmd.Wait(); e != nil || err != nil {
			t.Fatalf("late host: %v %v\n%s", e, err, output)
		}
	}
}

func holdCoordinator() {
	fmt.Println("ready")
	if s, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil || s != "resume\n" {
		os.Exit(79)
	}
}

type delayedReceipt struct{ *pageProvider }

func (p delayedReceipt) Apply(ctx context.Context, key string, in al.Inputs) (al.Receipt, error) {
	receipt, err := p.pageProvider.Apply(ctx, key, in)
	if err == nil && in["id"] == "B" {
		holdCoordinator()
	}
	return receipt, err
}

func samePersistedRun(a, b process.Run) bool {
	left, err := json.Marshal(a)
	right, e := json.Marshal(b)
	return err == nil && e == nil && bytes.Equal(left, right)
}

func TestCoordinatorReceiptHandoff(t *testing.T) {
	dir := os.Getenv(coordinatorChild)
	child := dir != ""
	if !child {
		dir = t.TempDir()
		for _, name := range []string{"runs", "provider"} {
			provisionCoordinator(t, filepath.Join(dir, name))
		}
	}
	h := process.Host{DB: coordinatorStore(t, filepath.Join(dir, "runs")), Clock: &pageClock{time.Unix(100, 0)}}
	provider := &pageProvider{db: coordinatorStore(t, filepath.Join(dir, "provider"))}
	p := mappedPage(t, provider, "1.0.0")
	g := &al.Guard{
		Identity: al.Identity{Subject: "owner", Host: "local", Operation: "batch"},
		Store:    h.DB, Providers: map[string]al.Provider{"fixture.mark@1.0.0": provider},
		Policy:   func(context.Context, al.Request) al.Decision { return al.Allow },
		Describe: func(_ al.Spec, in al.Inputs) (al.Terms, error) { return al.Terms{Resource: in["id"].(string)}, nil },
	}
	tick := func(r process.Run) (process.Run, error) {
		return h.Tick(t.Context(), r.ID, r.Revision, p, func(ctx context.Context, i int, cursor string) (al.Inputs, string, error) {
			in, next, err := pageSource(ctx, i, cursor)
			if err == nil && i == 1 {
				in["rows"] = in["rows"].([]any)[:2]
			}
			return in, next, err
		}, al.Limits{Guard: g})
	}
	if child {
		g.Providers["fixture.mark@1.0.0"] = delayedReceipt{provider}
		r, err := h.Get("batch")
		if err != nil || r.Cursor != "first" || r.Status != process.Queued {
			t.Fatal(r, err)
		}
		if _, err = tick(r); !al.Is(err, al.Conflict) {
			t.Fatal("old coordinator committed", err)
		}
		return
	}
	r, err := h.Start("batch", p, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	r, err = tick(r)
	if err != nil || r.Offset != 1 || r.Cursor != "first" {
		t.Fatal(r, err)
	}
	resume := stalledHost(t, dir)
	running, err := h.Get(r.ID)
	if err != nil || running.Status != process.Running || running.Remaining != 1 || running.Revision != r.Revision+1 || running.Cursor != "first" || len(running.Results) != 1 {
		t.Fatal(running, err)
	}
	clock := h.Clock.(*pageClock)
	clock.now = running.LeaseUntil.Add(-time.Nanosecond)
	if _, err := tick(running); !al.Is(err, al.Conflict) {
		t.Fatal("live lease reclaimed", err)
	}
	clock.now = running.LeaseUntil
	if _, err := tick(r); !al.Is(err, al.Conflict) {
		t.Fatal("stale revision reclaimed", err)
	}
	provider.check(t, "inspect P", "apply P", "inspect A", "apply A", "inspect B", "apply B")
	done, err := tick(running)
	if err != nil || done.Status != process.Succeeded || done.Offset != 2 || done.Cursor != "last" || done.Remaining != 0 ||
		done.Revision != running.Revision+2 || len(done.Results) != 2 || !bytes.Equal(done.Results[0], r.Results[0]) ||
		string(done.Results[1]) != `{"items":[{"id":"A","value":{"marked":"A"}},{"id":"B","value":{"marked":"B"}}]}` {
		t.Fatal(done, err)
	}
	resume()
	if after, err := h.Get(r.ID); err != nil || !samePersistedRun(after, done) {
		t.Fatal("late completion changed result", after, err)
	}
	provider.check(t, "inspect P", "apply P", "inspect A", "apply A", "inspect B", "apply B", "inspect A", "inspect B", "lookup B")
	if err := h.DB.View(func(s al.State) error {
		if len(s.Intents) != 3 {
			t.Fatalf("intents: %d", len(s.Intents))
		}
		for _, intent := range s.Intents {
			if intent.Status != "confirmed" {
				t.Fatal(intent.Status)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCoordinatorEventHandoff(t *testing.T) {
	dir := os.Getenv(coordinatorChild)
	child := dir != ""
	if !child {
		dir = filepath.Join(t.TempDir(), "runs")
		provisionCoordinator(t, dir)
	}
	base := time.Unix(100, 0)
	h := process.Host{DB: coordinatorStore(t, dir), Clock: &waitClock{base}}
	p := waitPlan(t, "handoff")
	const source = "urn:synthetic:inventory"
	if child {
		r, err := h.Get("sample")
		if err != nil || r.Status != process.Queued {
			t.Fatal(r, err)
		}
		_, err = h.Tick(t.Context(), r.ID, r.Revision, p, nil, al.Limits{OnStep: func(string, int, int) { holdCoordinator() }})
		if !al.Is(err, al.Conflict) {
			t.Fatal("late event result committed", err)
		}
		return
	}
	r, err := h.StartEventWait("sample", p, source, "inventory.count", base, base.Add(time.Minute), 2)
	if err != nil {
		t.Fatal(err)
	}
	msg := waitMessage(t, "event-1", source, base, al.Inputs{"amount": int64(9007199254740993)})
	if _, ok, err := h.SignalEvent(r.ID, r.Revision, p, msg); err != nil || !ok {
		t.Fatal(ok, err)
	}
	resume := stalledHost(t, dir)
	running, ok, err := h.SignalEvent(r.ID, r.Revision, p, msg)
	if err != nil || ok || running.Status != process.Running || running.Revision != 3 {
		t.Fatal(running, ok, err)
	}
	changed := waitMessage(t, "event-1", source, base, al.Inputs{"amount": int64(3)})
	if _, ok, err := h.SignalEvent(r.ID, r.Revision, p, changed); ok || !al.Is(err, al.Conflict) {
		t.Fatal("changed replay accepted", ok, err)
	}
	h.Clock.(*waitClock).now = running.LeaseUntil
	done, err := h.Tick(t.Context(), r.ID, running.Revision, p, nil, al.Limits{})
	if err != nil || done.Status != process.Succeeded || done.Event.Input != nil || done.Cursor != "event-1" || done.Revision != 5 ||
		len(done.Results) != 1 || string(done.Results[0]) != `{"value":18014398509481986}` {
		t.Fatal(done, err)
	}
	resume()
	if after, ok, err := h.SignalEvent(r.ID, r.Revision, p, msg); err != nil || ok || !samePersistedRun(after, done) {
		t.Fatal(after, ok, err)
	}
	if s, err := al.ReadExistingFileStore(dir); err != nil || s.Revision != 5 {
		t.Fatal("replay or stale result changed store", s.Revision, err)
	}
}
