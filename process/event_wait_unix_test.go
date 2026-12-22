//go:build darwin || linux || freebsd

package process_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
)

func TestEventWaitAbruptProcessRecovery(t *testing.T) {
	var (
		base   = time.Unix(100, 0)
		source = "urn:synthetic:inventory"
		p      = waitPlan(t, "durable")
		envDir = os.Getenv("ATOMLOOM_WAIT_TEST_STORE")
	)
	// Values stay exact past the JavaScript-safe integer boundary.
	msg := waitMessage(t, "sample-1", source, base, al.Inputs{"amount": int64(9007199254740993)})
	open := func(dir string) (process.Host, func()) {
		t.Helper()
		db, err := al.OpenFileStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		return process.Host{DB: db, Clock: &waitClock{base}}, func() { db.Close() }
	}
	if envDir != "" {
		h, closeDB := open(envDir)
		defer closeDB()
		phase := os.Getenv("ATOMLOOM_WAIT_TEST_PHASE")
		switch phase {
		case "arm":
			r, err := h.StartEventWait("sample", p, source, "inventory.count", base, base.Add(time.Minute), 3)
			if err != nil || r.Status != process.Waiting || r.Revision != 1 {
				t.Fatal(r, err)
			}
		case "signal":
			prior, err := h.Get("sample")
			if err != nil || prior.Status != process.Waiting || prior.Revision != 1 {
				t.Fatal(prior, err)
			}
			if _, err = h.Tick(context.Background(), prior.ID, prior.Revision, p, nil, al.Limits{}); !al.Is(err, al.Conflict) {
				t.Fatal(err)
			}
			r, accepted, err := h.SignalEvent("sample", prior.Revision, p, msg)
			if err != nil || !accepted || r.Status != process.Queued || r.Revision != 2 {
				t.Fatal(r, accepted, err)
			}
		case "running":
			prior, err := h.Get("sample")
			if err != nil || prior.Status != process.Queued || prior.Revision != 2 {
				t.Fatal(prior, err)
			}
			_, err = h.Tick(context.Background(), prior.ID, prior.Revision, p, nil, al.Limits{
				Timeout: time.Second,
				OnStep: func(string, int, int) {
					fmt.Println("committed:running")
					time.Sleep(time.Minute) // After the pure computation, before the result commit.
				},
			})
			t.Fatal("running child should have been killed", err)
		default:
			t.Fatal("unexpected recovery phase")
		}
		fmt.Println("committed:" + phase)
		time.Sleep(time.Minute) // Parent sends SIGKILL; no deferred cleanup is relied on.
		return
	}
	dir := filepath.Join(t.TempDir(), "private")
	stop := func(phase string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEventWaitAbruptProcessRecovery$")
		cmd.Env = append(os.Environ(), "ATOMLOOM_WAIT_TEST_STORE="+dir, "ATOMLOOM_WAIT_TEST_PHASE="+phase)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = os.Stderr
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		scanner := bufio.NewScanner(out)
		ready := scanner.Scan() && scanner.Text() == "committed:"+phase
		if err = cmd.Process.Kill(); err != nil {
			_ = cmd.Wait()
			t.Fatal(err)
		}
		_ = cmd.Wait()
		if !ready {
			t.Fatal("child did not commit", phase, scanner.Text(), scanner.Err(), ctx.Err())
		}
	}
	stop("arm")
	stop("signal")
	stop("running")
	h, closeDB := open(dir)
	defer closeDB()
	r, err := h.Get("sample")
	if err != nil || r.Status != process.Running || r.Revision != 3 || r.Event.ID != "sample-1" || r.Offset != 0 || len(r.Results) != 0 {
		t.Fatal(r, err)
	}
	if _, err = h.Tick(context.Background(), r.ID, r.Revision, p, func(context.Context, int, string) (al.Inputs, string, error) {
		t.Fatal("untrusted input source was called")
		return nil, "", nil
	}, al.Limits{}); !al.Is(err, al.Denied) {
		t.Fatal(err)
	}
	if _, err = h.Tick(context.Background(), r.ID, r.Revision-1, p, nil, al.Limits{}); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	if _, err = h.Tick(context.Background(), r.ID, r.Revision, p, nil, al.Limits{}); !al.Is(err, al.Conflict) {
		t.Fatal("live lease reclaimed", err)
	}
	h.Clock.(*waitClock).now = base.Add(2 * time.Second)
	foreign := &al.Checkpoint{Binding: "foreign-run"}
	r, err = h.Tick(context.Background(), r.ID, r.Revision, p, nil, al.Limits{Checkpoint: foreign})
	if foreign.Binding != "foreign-run" || len(foreign.Results) != 0 {
		t.Fatal("caller checkpoint consumed")
	}
	if err != nil || r.Status != process.Succeeded || r.Offset != 1 || r.Cursor != "sample-1" || len(r.Results) != 1 || r.Event.Input != nil {
		t.Fatal(r, err)
	}
	out, err := al.Decode(r.Results[0])
	if err != nil || out.(al.Inputs)["value"] != int64(18014398509481986) {
		t.Fatal(out, err)
	}
	replay, ok, err := h.SignalEvent(r.ID, 1, p, msg)
	if err != nil || ok || replay.Revision != r.Revision || len(replay.Results) != 1 {
		t.Fatal(replay, ok, err)
	}
	stale := waitMessage(t, "sample-1", source, base, al.Inputs{"amount": int64(2)})
	if _, ok, err = h.SignalEvent(r.ID, r.Revision, p, stale); ok || !al.Is(err, al.Conflict) {
		t.Fatal(ok, err)
	}
}
