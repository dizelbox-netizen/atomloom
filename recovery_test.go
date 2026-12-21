//go:build darwin || linux || freebsd

package atomloom_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func TestRestart(t *testing.T) {
	dir := os.Getenv("LOOM_TEST_STATE")
	if dir != "" {
		db, e := al.OpenFileStore(dir)
		if e != nil {
			t.Fatal(e)
		}
		h := process.Host{DB: db}
		p, g, _, in := payment(t, db)
		g.Policy = func(context.Context, al.Request) al.Decision { return al.Allow }
		g.Budget["USD"] = 500
		run, e := h.Start("demo", p, 3, 10)
		if e != nil {
			t.Fatal(e)
		}
		run, e = h.Tick(context.Background(), run.ID, run.Revision, p, func(context.Context, int, string) (al.Inputs, string, error) { return in, "first", nil }, al.Limits{Guard: g})
		if e != nil || run.Offset != 1 {
			t.Fatal(e, run)
		}
		os.Exit(0)
	}
	dir = filepath.Join(t.TempDir(), "private")
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestart$")
	cmd.Env = append(os.Environ(), "LOOM_TEST_STATE="+dir)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	db, e := al.OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = al.OpenFileStore(dir); !al.Is(e, al.Conflict) {
		t.Fatal("lock", e)
	}
	p, g, provider, i := payment(t, db)
	h := process.Host{DB: db}
	g.Policy = func(context.Context, al.Request) al.Decision { return al.Allow }
	g.Budget["USD"] = 500
	r, e := h.Get("demo")
	if e != nil || r.Offset != 1 || r.Cursor != "first" {
		t.Fatal(e, r)
	}
	tick := func(rev uint64) (process.Run, error) {
		return h.Tick(context.Background(), "demo", rev, p, func(_ context.Context, n int, _ string) (al.Inputs, string, error) {
			if n == 0 {
				t.Error("replayed")
			}
			return i, strconv.Itoa(n), nil
		}, al.Limits{Guard: g})
	}
	var wg sync.WaitGroup
	var wins atomic.Int32
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := tick(r.Revision); e == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("fencing")
	}
	r, _ = h.Get("demo")
	r, e = tick(r.Revision)
	if e != nil || r.Status != process.Succeeded || provider.calls.Load() != 2 {
		t.Fatal(r, e)
	}
	db.Close()
	os.WriteFile(filepath.Join(dir, "state.json"), []byte("{}"), 0600)
	if _, e := al.OpenFileStore(dir); e == nil {
		t.Fatal("corrupt")
	}
}

func TestLostResponseRestart(t *testing.T) {
	d := filepath.Join(t.TempDir(), "s")
	db, e := al.OpenFileStore(d)
	if e != nil {
		t.Fatal(e)
	}
	p, g, stub, i := payment(t, db)
	stub.lost = true
	g.Policy = func(context.Context, al.Request) al.Decision { return al.Allow }
	if _, e = p.Execute(context.Background(), i, al.Limits{Guard: g}); !al.Is(e, al.Unknown) {
		t.Fatal(e)
	}
	db.Close()
	db, e = al.OpenFileStore(d)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	g.Store = db
	if _, e = p.Execute(context.Background(), i, al.Limits{Guard: g}); e != nil || stub.calls.Load() != 1 {
		t.Fatal(e)
	}
}

func TestEventAndWatch(t *testing.T) {
	now := time.Unix(20, 0)
	h := process.Host{DB: &al.Memory{}, Clock: &clock{now: now}}
	msg := process.Message{ID: "a", At: now, Stream: "test", Cursor: "1"}
	for i := range 2 {
		ok, e := h.Accept(msg, time.Second, func(s *al.State, m process.Message) error { s.Data["ok"] = json.RawMessage("true"); return nil })
		if ok != (i == 0) || e != nil {
			t.Fatal(ok, e)
		}
	}
	w := process.Watch{Threshold: 3, Idle: time.Minute}
	a, b := int64(2), int64(3)
	if w.Observe(now, &a)[0] != "baseline" || len(w.Observe(now.Add(time.Minute), nil)) != 2 || w.Baseline != 2 || len(w.Observe(now.Add(time.Hour), &b)) != 4 {
		t.Fatal(w)
	}
	loc, e := time.LoadLocation("America/New_York")
	if e != nil {
		t.Fatal(e)
	}
	day, e := process.NextDaily(time.Date(2026, 3, 8, 1, 50, 0, 0, loc), loc, 2, 30)
	if e != nil || day.Day() != 9 {
		t.Fatal(day)
	}
}
