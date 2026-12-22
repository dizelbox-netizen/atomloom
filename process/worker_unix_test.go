//go:build darwin || linux || freebsd

package process_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
)

type workerClock struct{ nano atomic.Int64 }

func (c *workerClock) Now() time.Time                                   { return time.Unix(0, c.nano.Load()) }
func (c *workerClock) Sleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }

func TestWorkerLeaseAcrossProcesses(t *testing.T) {
	if os.Getenv("ATOMLOOM_PURE_WORKER_CHILD") == "1" {
		codec := json.NewDecoder(os.Stdin)
		var work process.Work
		if err := codec.Decode(&work); err != nil {
			t.Fatal(err)
		}
		f, err := al.Parse(work.Formula)
		if err != nil {
			t.Fatal(err)
		}
		p, err := al.Compile(std.Registry().Snapshot(), f)
		if err != nil || p.Hash() != work.PlanHash {
			t.Fatal(p, err)
		}
		in, err := al.Decode(work.Inputs)
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Run(context.Background(), in.(al.Inputs))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(os.Stdout, os.Getpid())
		var release bool
		if err = codec.Decode(&release); err != nil || !release {
			t.Fatal(release, err)
		}
		if err = json.NewEncoder(os.Stdout).Encode(process.WorkResult{Binding: work.Binding, PlanHash: work.PlanHash, Outputs: raw}); err != nil {
			t.Fatal(err)
		}
		os.Exit(0)
	}
	type signal struct {
		pid  string
		work process.Work
	}
	executor := func(ready chan<- signal, release <-chan struct{}) process.WorkerExecutor {
		return func(ctx context.Context, work process.Work) (process.WorkResult, error) {
			var result process.WorkResult
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkerLeaseAcrossProcesses$")
			cmd.Env = []string{"ATOMLOOM_PURE_WORKER_CHILD=1"}
			cmd.Stderr = os.Stderr
			in, err := cmd.StdinPipe()
			if err != nil {
				return result, err
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				return result, err
			}
			if err = cmd.Start(); err != nil {
				return result, err
			}
			defer func() {
				in.Close()
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			encode := json.NewEncoder(in)
			if err = encode.Encode(work); err != nil {
				return result, err
			}
			reader := bufio.NewReader(out)
			pid, err := reader.ReadString('\n')
			if err != nil {
				return result, err
			}
			if ready != nil {
				ready <- signal{pid, work}
			}
			if release != nil {
				select {
				case <-release:
				case <-ctx.Done():
					return result, ctx.Err()
				}
			}
			if err = encode.Encode(true); err != nil {
				return result, err
			}
			in.Close()
			if err = json.NewDecoder(reader).Decode(&result); err != nil {
				return result, err
			}
			return result, cmd.Wait()
		}
	}
	now := time.Unix(1000, 0)
	clock := &workerClock{}
	clock.nano.Store(now.UnixNano())
	dir := filepath.Join(t.TempDir(), "private")
	db, err := al.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	h := process.Host{DB: db, Clock: clock}
	p := waitPlan(t, "worker")
	inputs := al.Inputs{"amount": int64(9007199254740993)}
	r, err := h.StartWorker("sample", p, inputs, 3)
	if err != nil {
		t.Fatal(err)
	}
	// Caller mutation after submission cannot change the worker's data.
	inputs["amount"] = int64(1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	aReady, bReady := make(chan signal, 1), make(chan signal, 1)
	aRelease := make(chan struct{})
	aDone := make(chan error, 1)
	go func() {
		_, err := h.TickWorker(ctx, r.ID, r.Revision, p, executor(aReady, aRelease), 10*time.Second)
		aDone <- err
	}()
	var a signal
	select {
	case a = <-aReady:
	case e := <-aDone:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	running, err := h.Get(r.ID)
	if err != nil || running.Status != process.Running {
		t.Fatal(running, err)
	}
	if _, err = h.TickWorker(ctx, r.ID, running.Revision, p, executor(nil, nil), time.Second); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	clock.nano.Store(now.Add(11 * time.Second).UnixNano())
	committed, err := h.TickWorker(ctx, r.ID, running.Revision, p, executor(bReady, nil), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	b := <-bReady
	close(aRelease)
	if err = <-aDone; !al.Is(err, al.Conflict) {
		t.Fatal("stale result", err)
	}
	if a.pid == b.pid || a.work.Binding == b.work.Binding || a.work.PlanHash != b.work.PlanHash ||
		!bytes.Equal(a.work.Inputs, b.work.Inputs) || !bytes.Equal(a.work.Formula, b.work.Formula) {
		t.Fatal("assignment binding/identity")
	}
	if committed.Status != process.Succeeded || committed.Offset != 1 || committed.Remaining != 1 ||
		len(committed.Results) != 1 || committed.Worker.Input != nil {
		t.Fatal(committed)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = al.OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := (process.Host{DB: db, Clock: clock}).Get(r.ID)
	if err != nil || restored.Revision != committed.Revision || len(restored.Results) != 1 {
		t.Fatal(restored, err)
	}
	value, err := al.Decode(restored.Results[0])
	if err != nil || value.(al.Inputs)["value"] != int64(18014398509481986) {
		t.Fatal(value, err)
	}
}

func TestWorkerRejectsUnboundAndWrongType(t *testing.T) {
	c := &waitClock{time.Unix(10, 0)}
	h := process.Host{DB: &al.Memory{}, Clock: c}
	p := waitPlan(t, "worker")
	in := al.Inputs{"amount": int64(7)}
	for _, tc := range []struct {
		id, value string
		mismatch  bool
		reason    al.Code
	}{
		{"wrong-binding", `{"value":14}`, true, al.Conflict},
		{"wrong-type", `{"value":"14"}`, false, al.Invalid},
		{"bad-json", `{"value":14,"value":14}`, false, al.Invalid},
	} {
		r, err := h.StartWorker(tc.id, p, in, 2)
		if err != nil {
			t.Fatal(err)
		}
		if _, e := h.Tick(context.Background(), r.ID, r.Revision, p, nil, al.Limits{}); !al.Is(e, al.Denied) {
			t.Fatal(e)
		}
		if _, e := h.TickWorker(context.Background(), r.ID, r.Revision, waitPlan(t, "wrong"), func(context.Context, process.Work) (process.WorkResult, error) {
			t.Fatal("wrong plan reached worker")
			return process.WorkResult{}, nil
		}, time.Second); !al.Is(e, al.Version) {
			t.Fatal(e)
		}
		r, err = h.TickWorker(context.Background(), r.ID, r.Revision, p, func(_ context.Context, w process.Work) (process.WorkResult, error) {
			if tc.mismatch {
				w.Binding = "different"
			}
			return process.WorkResult{Binding: w.Binding, PlanHash: w.PlanHash, Outputs: json.RawMessage(tc.value)}, nil
		}, time.Second)
		if err != nil || r.Error != tc.reason || r.Status != process.Rejected || len(r.Results) != 0 || r.Worker.Input != nil {
			t.Fatal(r, err)
		}
	}
}
