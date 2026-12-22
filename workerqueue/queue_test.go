package workerqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

type testClock struct{ nano atomic.Int64 }

func (c *testClock) Now() time.Time                                   { return time.Unix(0, c.nano.Load()) }
func (c *testClock) Sleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }
func (c *testClock) add(d time.Duration)                              { c.nano.Add(int64(d)) }

var cfg = Config{Nodes: []string{"node-a", "node-b"}, Lease: 2 * time.Second, RetryDelay: time.Second}

func testSnapshot(t *testing.T) al.Snapshot {
	t.Helper()
	var r al.Registry
	for _, mode := range []al.Effect{al.Pure, al.Write} {
		name := "test.value"
		var caps []string
		if mode != al.Pure {
			name = "test.effect"
			caps = []string{"test.effect"}
		}
		e := r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: mode, Capabilities: caps},
			Apply: func(_ context.Context, in al.Inputs) (any, error) {
				if mode != al.Pure {
					t.Fatal("effect invoked")
				}
				return in["value"], nil
			}})
		if e != nil {
			t.Fatal(e)
		}
	}
	return r.Snapshot()
}

func testFormula(op string) al.Formula {
	f := al.New("pure_task", al.Ports{"number": al.Int})
	f.Outputs["result"] = f.Add("value", op, al.Args{"value": al.Ref("inputs.number")})
	return f
}

func testSubmit(t *testing.T, q *Queue, id string, value int64, budget int) Snapshot {
	t.Helper()
	s, e := q.Submit(context.Background(), id, testFormula("test.value@1.0.0"), al.Inputs{"number": value}, budget)
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func testClaim(t *testing.T, q *Queue, node, id string) Assignment {
	t.Helper()
	a, ok, e := q.Claim(context.Background(), node)
	if e != nil || !ok || a.Job != id {
		t.Fatalf("claim: %+v %t %v", a, ok, e)
	}
	return a
}

func completion(a Assignment, out string, code al.Code) Completion {
	return Completion{Token: a.Token, PlanHash: a.PlanHash, TaskHash: a.TaskHash, Attempt: a.Attempt, Outputs: json.RawMessage(out), Error: code}
}

func executeAssignment(t *testing.T, s al.Snapshot, a Assignment) json.RawMessage {
	t.Helper()
	p, e := (al.Compiler{Atoms: s}).CompileJSON(a.Formula)
	if e != nil || p.Hash() != a.PlanHash {
		t.Fatalf("plan: %v", e)
	}
	in, e := al.Decode(a.Inputs)
	if e != nil {
		t.Fatal(e)
	}
	out, e := p.Run(context.Background(), in.(al.Inputs))
	if e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(out)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestQueueClaimRaceFaultsAndRetry(t *testing.T) {
	ctx := context.Background()
	s := testSnapshot(t)
	clock := new(testClock)
	q, e := New(new(al.Memory), s, clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	id := "task-one"
	testSubmit(t, q, id, math.MaxInt64, 3)
	var wg sync.WaitGroup
	results := make(chan Assignment, 2)
	errs := make(chan error, 2)
	for _, node := range cfg.Nodes {
		wg.Add(1)
		go func(node string) {
			defer wg.Done()
			a, ok, err := q.Claim(ctx, node)
			if err != nil {
				errs <- err
			}
			if ok {
				results <- a
			}
		}(node)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("claim count: %d", len(results))
	}
	a := <-results
	other := "node-a"
	if a.Node == other {
		other = "node-b"
	}
	if _, e = q.Finish(ctx, other, id, completion(a, `{"result":9223372036854775807}`, "")); !al.Is(e, al.Conflict) {
		t.Fatalf("wrong node: %v", e)
	}
	wrong := completion(a, "", al.Temporary)
	wrong.TaskHash = strings64("f")
	if _, e = q.Finish(ctx, a.Node, id, wrong); !al.Is(e, al.Conflict) {
		t.Fatalf("wrong task: %v", e)
	}
	wrong = completion(a, "", al.Temporary)
	wrong.PlanHash = strings64("e")
	if _, e = q.Finish(ctx, a.Node, id, wrong); !al.Is(e, al.Conflict) {
		t.Fatalf("wrong plan: %v", e)
	}
	if _, e = q.Finish(ctx, a.Node, id, completion(a, `{"result":"no"}`, "")); !al.Is(e, al.Invalid) {
		t.Fatalf("wrong type: %v", e)
	}
	if _, e = q.Finish(ctx, a.Node, id, completion(a, `{"result":1,"result":2}`, "")); !al.Is(e, al.Invalid) {
		t.Fatalf("malformed: %v", e)
	}
	retry := completion(a, "", al.Temporary)
	ack, e := q.Finish(ctx, a.Node, id, retry)
	if e != nil || ack.Status != Retrying || ack.Due != clock.Now().UTC().Add(cfg.RetryDelay) {
		t.Fatalf("retry ack %+v %v", ack, e)
	}
	if _, ok, e := q.Claim(ctx, other); e != nil || ok {
		t.Fatalf("early claimed: %t %v", ok, e)
	}
	clock.add(cfg.RetryDelay)
	b := testClaim(t, q, other, id)
	if replay, e := q.Finish(ctx, a.Node, id, retry); e != nil || replay != ack {
		t.Fatalf("retry replay %+v %v", replay, e)
	}
	if _, e = q.Finish(ctx, a.Node, id, completion(a, `{"result":9223372036854775807}`, "")); !al.Is(e, al.Conflict) {
		t.Fatalf("altered replay %v", e)
	}
	out := executeAssignment(t, s, b)
	fin := completion(b, string(out), "")
	ack, e = q.Finish(ctx, b.Node, id, fin)
	if e != nil || ack.Status != Succeeded || ack.Attempt != 2 {
		t.Fatalf("completion %+v %v", ack, e)
	}
	if replay, e := q.Finish(ctx, b.Node, id, fin); e != nil || replay != ack {
		t.Fatalf("completion replay %+v %v", replay, e)
	}
	state, e := q.Get(id)
	if e != nil || !bytes.Equal(state.Result, []byte(`{"result":9223372036854775807}`)) {
		t.Fatalf("exact state result: %+v %v", state, e)
	}
}

func strings64(s string) string { return fmt.Sprintf("%064s", s) }

func TestQueueCancellationExhaustionAndPolicy(t *testing.T) {
	ctx := context.Background()
	s := testSnapshot(t)
	clock := new(testClock)
	q, e := New(new(al.Memory), s, clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = q.Claim(ctx, "outsider"); !al.Is(e, al.Denied) {
		t.Fatalf("outsider: %v", e)
	}
	if _, e = q.Submit(ctx, "effect", testFormula("test.effect@1.0.0"), al.Inputs{"number": int64(5)}, 2); !al.Is(e, al.Denied) {
		t.Fatalf("effect: %v", e)
	}
	testSubmit(t, q, "failed", 5, 1)
	a := testClaim(t, q, "node-a", "failed")
	clock.add(cfg.Lease)
	if _, e = q.Finish(ctx, "node-a", "failed", completion(a, `{"result":5}`, "")); !al.Is(e, al.Conflict) {
		t.Fatalf("expired: %v", e)
	}
	if _, ok, e := q.Claim(ctx, "node-b"); e != nil || ok {
		t.Fatalf("exhausted reassigned: %t %v", ok, e)
	}
	state, e := q.Get("failed")
	if e != nil || state.Status != Rejected || state.Error != al.Limit {
		t.Fatalf("exhausted: %+v %v", state, e)
	}
	testSubmit(t, q, "stop", 5, 2)
	a = testClaim(t, q, "node-a", "stop")
	if e = q.Cancel(ctx, "stop"); e != nil {
		t.Fatal(e)
	}
	if _, e = q.Finish(ctx, "node-a", "stop", completion(a, `{"result":5}`, "")); !al.Is(e, al.Conflict) {
		t.Fatalf("canceled completion: %v", e)
	}
	state, e = q.Get("stop")
	if e != nil || state.Status != Canceled || state.Result != nil {
		t.Fatalf("canceled: %+v %v", state, e)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, e = q.Claim(cancelCtx, "node-a"); !al.Is(e, al.Canceled) {
		t.Fatalf("canceled call: %v", e)
	}
}

func TestQueueFreezesOwnerPayloadAndDoesNotAliasLeaseBuffers(t *testing.T) {
	ctx := context.Background()
	clock := new(testClock)
	s := testSnapshot(t)
	q, e := New(new(al.Memory), s, clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	in := al.Inputs{"number": int64(math.MinInt64)}
	f := testFormula("test.value@1.0.0")
	submitted, e := q.Submit(ctx, "immutable", f, in, 2)
	if e != nil {
		t.Fatal(e)
	}
	in["number"] = int64(0)
	f.Steps[0].With["value"] = al.Value(int64(1))
	a := testClaim(t, q, "node-a", "immutable")
	if a.TaskHash != submitted.TaskHash || !bytes.Equal(executeAssignment(t, s, a), []byte(`{"result":-9223372036854775808}`)) {
		t.Fatal("submission changed after caller mutation")
	}
	a.Formula[0], a.Inputs[0] = 'X', 'Y'
	clock.add(cfg.Lease)
	b := testClaim(t, q, "node-b", "immutable")
	if b.TaskHash != a.TaskHash || !bytes.Equal(executeAssignment(t, s, b), []byte(`{"result":-9223372036854775808}`)) {
		t.Fatal("first assignment mutated next attempt")
	}
}

func TestQueueQuarantinesRetiredPlanWithoutBlockingHealthyClaims(t *testing.T) {
	makeSnapshot := func(keepRetired bool) al.Snapshot {
		var r al.Registry
		names := []string{"test.value"}
		if keepRetired {
			names = append(names, "test.retired")
		}
		for _, name := range names {
			e := r.Register(al.Func{
				Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Pure},
				Apply: func(_ context.Context, in al.Inputs) (any, error) {
					return in["value"], nil
				},
			})
			if e != nil {
				t.Fatal(e)
			}
		}
		return r.Snapshot()
	}

	ctx := context.Background()
	clock := new(testClock)
	db := new(al.Memory)
	q, e := New(db, makeSnapshot(true), clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "expired", 9, 1)
	testClaim(t, q, "node-a", "expired")
	if _, e = q.Submit(ctx, "stale", testFormula("test.retired@1.0.0"), al.Inputs{"number": int64(11)}, 2); e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "healthy", 17, 2)

	clock.add(cfg.Lease)
	s := makeSnapshot(false)
	q, e = New(db, s, clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	a := testClaim(t, q, "node-b", "healthy")
	if a.Attempt != 1 || !bytes.Equal(executeAssignment(t, s, a), []byte(`{"result":17}`)) {
		t.Fatalf("healthy assignment %+v", a)
	}
	expired, e := q.Get("expired")
	if e != nil || expired.Status != Rejected || expired.Error != al.Limit || expired.Attempt != 1 {
		t.Fatalf("expiry was rolled back: %+v %v", expired, e)
	}
	stale, e := q.Get("stale")
	if e != nil || stale.Status != Rejected || stale.Error != al.Version || stale.Attempt != 0 {
		t.Fatalf("retired task not quarantined: %+v %v", stale, e)
	}
}

func TestQueueCorruptSealFailsClosedWithoutPartialClaim(t *testing.T) {
	ctx := context.Background()
	clock := new(testClock)
	db := new(al.Memory)
	q, e := New(db, testSnapshot(t), clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	testSubmit(t, q, "expired", 1, 1)
	testClaim(t, q, "node-a", "expired")
	testSubmit(t, q, "corrupt", 2, 2)
	testSubmit(t, q, "later", 3, 2)
	if e = db.Update(func(s *al.State) error {
		record, err := readJob(*s, "corrupt")
		if err != nil {
			return err
		}
		record.Inputs = json.RawMessage(`{"number":4}`)
		return writeRecord(s, jobPrefix+"corrupt", record)
	}); e != nil {
		t.Fatal(e)
	}
	clock.add(cfg.Lease)
	if _, ok, e := q.Claim(ctx, "node-b"); ok || !al.Is(e, al.Conflict) {
		t.Fatalf("corruption did not fail closed: %t %v", ok, e)
	}
	for id, state := range map[string]Status{"expired": Running, "corrupt": Queued, "later": Queued} {
		status, e := q.Get(id)
		if e != nil || status.Status != state {
			t.Fatalf("%s changed after aborted transaction: %+v %v", id, status, e)
		}
	}
}

func TestQueuePruneTerminalRetiredCapacityAndCutoff(t *testing.T) {
	ctx := context.Background()
	clock := new(testClock)
	db := new(al.Memory)
	q, e := New(db, testSnapshot(t), clock, cfg)
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"first", "second"} {
		testSubmit(t, q, id, 2, 1)
		if e = q.Cancel(ctx, id); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = q.PruneTerminal(ctx, clock.Now().Add(time.Second), 1); !al.Is(e, al.Invalid) {
		t.Fatalf("future cutoff: %v", e)
	}
	if _, e = q.PruneTerminal(ctx, clock.Now(), maxJobs+1); !al.Is(e, al.Invalid) {
		t.Fatalf("oversize batch: %v", e)
	}
	// Position the synthetic store at the count boundary without allocating
	// 65,535 tombstones. The ordinary reopen test exercises real tombstones.
	if e = db.Update(func(s *al.State) error {
		m, e := q.readManifest(*s)
		if e != nil {
			return e
		}
		m.Retired = maxRetired - 1
		return writeRecord(s, stateKey, m)
	}); e != nil {
		t.Fatal(e)
	}
	if pruned, e := q.PruneTerminal(ctx, clock.Now(), 2); !al.Is(e, al.Limit) || len(pruned) != 0 {
		t.Fatalf("partial tombstone overflow: %v %v", pruned, e)
	}
	if state, e := q.Get("first"); e != nil || state.Status != Canceled {
		t.Fatalf("failed prune removed a row: %+v %v", state, e)
	}
	if pruned, e := q.PruneTerminal(ctx, clock.Now(), 1); e != nil || len(pruned) != 1 || pruned[0] != "first" {
		t.Fatalf("last tombstone: %v %v", pruned, e)
	}
	if _, e := q.PruneTerminal(ctx, clock.Now(), 1); !al.Is(e, al.Limit) {
		t.Fatalf("retired capacity: %v", e)
	}
	if state, e := q.Get("second"); e != nil || state.Status != Canceled {
		t.Fatalf("remaining job removed: %+v %v", state, e)
	}
}
