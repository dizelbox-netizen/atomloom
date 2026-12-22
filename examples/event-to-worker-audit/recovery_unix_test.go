//go:build darwin || linux || freebsd

package eventtoworkeraudit

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/process"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/workerqueue"
)

const (
	lossMode      = "ATOMLOOM_TEST_EVENT_WORKER_LOSS"
	lossRun       = "owned-observation-audit"
	lossJob       = "owned-observation-audit-summary"
	lossSource    = "urn:synthetic:observation-worker-bridge"
	lossEventType = "observation.audit.v1"
	lossLease     = 20 * time.Second
)

var lossEpoch = time.Unix(1_000, 0).UTC()

type lossClock struct{ at time.Time }

func (c lossClock) Now() time.Time                                   { return c.at }
func (c lossClock) Sleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }
func lossConfig() workerqueue.Config {
	return workerqueue.Config{Nodes: []string{"test-a", "test-b"}, Lease: lossLease, RetryDelay: time.Second}
}

type lossReady struct {
	Token, PlanHash, TaskHash       string
	Attempt                         int
	InputSHA, FormulaSHA, OutputSHA string
	LeaseUntil                      time.Time
}

func lossDigest(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
func lossRead(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func lossObject(t *testing.T, raw []byte) al.Inputs {
	t.Helper()
	m, e := al.Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	s, ok := m.(al.Inputs)
	if !ok {
		t.Fatal("expected a typed object")
	}
	return s
}
func lossJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func lossOpen(t *testing.T, dir string, newStore bool) *al.FileStore {
	t.Helper()
	open := al.OpenExistingFileStore
	if newStore {
		open = al.OpenFileStore
	}
	db, e := open(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
func lossClose(t *testing.T, db *al.FileStore) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}
func lossQueue(t *testing.T, db *al.FileStore, atoms al.Snapshot, at time.Time, newQueue bool) *workerqueue.Queue {
	t.Helper()
	open := workerqueue.OpenExisting
	if newQueue {
		open = workerqueue.New
	}
	q, e := open(db, atoms, lossClock{at}, lossConfig())
	if e != nil {
		t.Fatal(e)
	}
	return q
}

func TestBoundEventWorkerLossAfterPureWork(t *testing.T) {
	if phase := os.Getenv(lossMode); phase != "" {
		runLossChild(t, phase, os.Args[len(os.Args)-1])
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	atoms := std.Registry().Snapshot()
	eventPlan, e := textdsl.CompileWorkflowDocument(lossRead(t, "event.loom"), al.Compiler{Atoms: atoms})
	if e != nil || eventPlan.RequirePure() != nil {
		t.Fatal("event is not a stock pure plan", e)
	}
	f, e := textdsl.Parse(lossRead(t, "worker.loom"))
	if e != nil {
		t.Fatal(e)
	}
	plan, e := al.Compile(atoms, f)
	if e != nil || plan.RequirePure() != nil {
		t.Fatal("worker not a stock pure plan", e)
	}
	data := lossObject(t, lossRead(t, "input.json"))
	envelope := al.Inputs{"specversion": "1.0", "id": "synthetic-local-observation", "source": lossSource,
		"type": lossEventType, "time": lossEpoch.Format(time.RFC3339Nano), "data": data}
	raw := lossJSON(t, envelope)
	dir := t.TempDir()
	events, queueDir := filepath.Join(dir, "events"), filepath.Join(dir, "queue")
	edb := lossOpen(t, events, true)
	h := process.Host{DB: edb, Clock: lossClock{lossEpoch}}
	armed, e := h.StartEventWait(lossRun, eventPlan, lossSource, lossEventType, lossEpoch, lossEpoch.Add(time.Minute), 2)
	if e != nil || armed.Status != process.Waiting {
		t.Fatal("event arm", e)
	}
	r, accepted, e := h.SignalEvent(lossRun, armed.Revision, eventPlan, raw)
	if e != nil || !accepted || r.Status != process.Queued {
		t.Fatal("event signal", e)
	}
	r, e = h.Tick(ctx, lossRun, r.Revision, eventPlan, nil, al.Limits{})
	if e != nil || r.Status != process.Succeeded {
		t.Fatal("pure event did not commit", e)
	}
	lossClose(t, edb)
	eventState := lossRead(t, filepath.Join(events, "state.json"))
	edb = lossOpen(t, events, false)
	h = process.Host{DB: edb, Clock: lossClock{lossEpoch}}
	r, e = h.Get(lossRun)
	if e != nil || r.Status != process.Succeeded || len(r.Results) != 1 {
		t.Fatal("no unique committed event result", e)
	}
	handoff := lossObject(t, r.Results[0])
	if !reflect.DeepEqual(handoff, lossObject(t, lossRead(t, "expected-event.json"))) {
		t.Fatal("event handoff differs from independent oracle")
	}
	lossClose(t, edb)

	qdb := lossOpen(t, queueDir, true)
	q := lossQueue(t, qdb, atoms, lossEpoch, true)
	bound, e := q.Submit(ctx, lossJob, f, handoff, 2)
	if e != nil || bound.Status != workerqueue.Queued || bound.PlanHash != plan.Hash() {
		t.Fatal("worker binding", e)
	}
	wrongHandoff := lossObject(t, lossJSON(t, handoff))
	wrongHandoff["review"] = []any{}
	if _, e := q.Submit(ctx, lossJob, f, wrongHandoff, 2); !al.Is(e, al.Conflict) {
		t.Fatal("same ID and plan admitted different event data", e)
	}
	lossClose(t, qdb)
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	child := func(phase string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestBoundEventWorkerLossAfterPureWork$", "--", queueDir)
		cmd.Env = []string{lossMode + "=" + phase}
		return cmd
	}
	hold := child("hold")
	var diagnostics bytes.Buffer
	hold.Stderr = &diagnostics
	pipe, e := hold.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	defer pipe.Close()
	progress, e := hold.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = hold.Start(); e != nil {
		t.Fatal(e)
	}
	waited := false
	defer func() {
		if !waited {
			_ = hold.Process.Kill()
			_ = hold.Wait()
		}
	}()
	var ready lossReady
	if e = json.NewDecoder(bufio.NewReader(progress)).Decode(&ready); e != nil {
		t.Fatal("worker did not report computed readiness", e)
	}
	if ready.Attempt != 1 || ready.PlanHash != bound.PlanHash || ready.TaskHash != bound.TaskHash ||
		ready.InputSHA != lossDigest(lossJSON(t, handoff)) || !ready.LeaseUntil.Equal(lossEpoch.Add(lossLease)) ||
		ready.OutputSHA != lossDigest(lossJSON(t, lossObject(t, lossRead(t, "expected-worker.json")))) {
		t.Fatal("computed assignment or evidence mismatch")
	}
	noResult := func() {
		t.Helper()
		state, err := al.ReadExistingFileStore(queueDir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := workerqueue.InspectResult(state, lossJob); !al.Is(err, al.Temporary) {
			t.Fatal("uncommitted result was exposed", err)
		}
		if _, err := workerqueue.MatchJobIdentity(state, lossJob, bound.PlanHash, strings.Repeat("0", 64)); !al.Is(err, al.Conflict) {
			t.Fatal("unrelated task was accepted as identity", err)
		}
		match, err := workerqueue.MatchJobIdentity(state, lossJob, bound.PlanHash, bound.TaskHash)
		if err != nil || match.Status != workerqueue.Running || match.Attempt != 1 {
			t.Fatal("durable first claim missing", err)
		}
	}
	noResult()
	if e = hold.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	e = hold.Wait()
	waited = true
	wait, ok := hold.ProcessState.Sys().(syscall.WaitStatus)
	if e == nil || !ok || !wait.Signaled() || wait.Signal() != syscall.SIGKILL || ctx.Err() != nil {
		t.Fatal("expected owned SIGKILL", e)
	}
	noResult()
	for _, phase := range []string{"before", "recover", "readback"} {
		cmd := child(phase)
		cmd.Stdin = bytes.NewReader(lossJSON(t, ready))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", phase, err, out)
		}
	}
	finalBytes := lossRead(t, filepath.Join(queueDir, "state.json"))
	edb = lossOpen(t, events, false)
	h = process.Host{DB: edb, Clock: lossClock{lossEpoch}}
	rep, again, e := h.SignalEvent(lossRun, armed.Revision, eventPlan, raw)
	if e != nil || again || rep.Revision != r.Revision || len(rep.Results) != 1 {
		t.Fatal("event replay was not one durable outcome", e)
	}
	altered := lossObject(t, raw)
	altered["data"].(al.Inputs)["reports"].([]any)[0].(al.Inputs)["complete"] = false
	if _, again, e = h.SignalEvent(lossRun, r.Revision, eventPlan, lossJSON(t, altered)); again || !al.Is(e, al.Conflict) {
		t.Fatal("changed event not fenced", e)
	}
	lossClose(t, edb)
	if !bytes.Equal(eventState, lossRead(t, filepath.Join(events, "state.json"))) ||
		!bytes.Equal(finalBytes, lossRead(t, filepath.Join(queueDir, "state.json"))) {
		t.Fatal("replay mutated durable state")
	}
}

func runLossChild(t *testing.T, phase, where string) {
	t.Helper()
	ctx := t.Context()
	atoms := std.Registry().Snapshot()
	at := lossEpoch
	if phase == "before" {
		at = at.Add(lossLease - time.Nanosecond)
	}
	if phase == "recover" || phase == "readback" {
		at = at.Add(lossLease)
	}
	db := lossOpen(t, where, false)
	q := lossQueue(t, db, atoms, at, false)
	if phase == "before" {
		if _, found, e := q.Claim(ctx, "test-b"); e != nil || found {
			t.Fatal("lease reclaimed before deadline", e)
		}
		return
	}
	if phase == "readback" {
		got, e := workerqueue.ReadResult(db, lossJob)
		if e != nil || !reflect.DeepEqual(got.Result, lossObject(t, lossRead(t, "expected-worker.json"))) {
			t.Fatal("fresh process recovered no exact result", e)
		}
		r, e := q.Get(lossJob)
		if e != nil || r.Attempt != 2 || r.Status != workerqueue.Succeeded || r.MaxAttempts != 2 {
			t.Fatal("unexpected final status", e)
		}
		if _, found, e := q.Claim(ctx, "test-a"); e != nil || found {
			t.Fatal("final job became eligible again", e)
		}
		return
	}
	node := "test-a"
	if phase == "recover" {
		node = "test-b"
	} else if phase != "hold" {
		t.Fatal("unknown test-only phase")
	}
	a, found, e := q.Claim(ctx, node)
	if e != nil || !found || a.Job != lossJob {
		t.Fatal("no exact assignment", e)
	}
	p, e := textdsl.CompileWorkflowDocument(a.Formula, al.Compiler{Atoms: atoms})
	if e != nil || p.Hash() != a.PlanHash || p.RequirePure() != nil {
		t.Fatal("compiled assignment mismatch", e)
	}
	out, e := p.Run(ctx, lossObject(t, a.Inputs))
	if e != nil || !reflect.DeepEqual(out, lossObject(t, lossRead(t, "expected-worker.json"))) {
		t.Fatal("worker oracle mismatch", e)
	}
	result := lossJSON(t, out)
	ack := workerqueue.Completion{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt}
	ready := lossReady{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt, InputSHA: lossDigest(a.Inputs), FormulaSHA: lossDigest(a.Formula),
		OutputSHA: lossDigest(result), LeaseUntil: a.LeaseUntil}
	if phase == "hold" {
		if e := json.NewEncoder(os.Stdout).Encode(ready); e != nil {
			t.Fatal(e)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		t.Fatal("held worker should be abruptly killed")
	}
	var prior lossReady
	if e := json.NewDecoder(os.Stdin).Decode(&prior); e != nil {
		t.Fatal(e)
	}
	if ack.Attempt != 2 || ack.Token == prior.Token || ack.PlanHash != prior.PlanHash || ack.TaskHash != prior.TaskHash ||
		ready.InputSHA != prior.InputSHA || ready.FormulaSHA != prior.FormulaSHA || ready.OutputSHA != prior.OutputSHA {
		t.Fatal("reclaim changed immutable assignment", e)
	}
	stale := workerqueue.Completion{Token: prior.Token, PlanHash: prior.PlanHash, TaskHash: prior.TaskHash, Attempt: prior.Attempt, Outputs: result}
	if _, e = q.Finish(ctx, "test-a", lossJob, stale); !al.Is(e, al.Conflict) {
		t.Fatal("stale attempt completion not fenced", e)
	}
	wrong := ack
	wrong.TaskHash = strings.Repeat("0", 64)
	wrong.Outputs = result
	if _, e = q.Finish(ctx, node, lossJob, wrong); !al.Is(e, al.Conflict) {
		t.Fatal("wrong exact-binding completion not fenced", e)
	}
	ack.Outputs = result
	won, e := q.Finish(ctx, node, lossJob, ack)
	if e != nil || won.Attempt != 2 || won.Status != workerqueue.Succeeded {
		t.Fatal("second attempt failed to settle once", e)
	}
	replay, e := q.Finish(ctx, node, lossJob, ack)
	if e != nil || replay != won {
		t.Fatal("committed reply could not be replayed exactly", e)
	}
}
