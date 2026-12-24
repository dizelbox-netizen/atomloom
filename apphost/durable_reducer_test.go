package apphost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func reducerFixture(t *testing.T, count *atomic.Int64, onNext func(), objectResult bool, effect al.Effect) *al.Plan {
	t.Helper()
	var reg al.Registry
	spec := al.Spec{Name: "fixture.reducer_next", Version: "1.0.0", Inputs: al.Ports{"state": al.Object, "request": al.Object}, Output: al.Object, Effect: effect}
	if effect != al.Pure {
		spec.Capabilities = []string{"fixture.read"}
	}
	if e := reg.Register(al.Func{Descriptor: spec, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
		count.Add(1)
		if onNext != nil {
			onNext()
		}
		state, request := in["state"].(al.Inputs), in["request"].(al.Inputs)
		v, a := state["count"].(int64)
		delta, b := request["delta"].(int64)
		if !a || !b || delta > 0 && v > math.MaxInt64-delta || delta < 0 && v < math.MinInt64-delta {
			return nil, al.Reject(al.Invalid)
		}
		if request["mode"] == "fail" {
			return nil, al.Reject(al.Temporary)
		}
		next := al.Inputs{"count": v + delta}
		if blob, ok := request["blob"].(string); ok {
			next["blob"] = blob
		}
		if request["mode"] == "oversize" {
			next["blob"] = strings.Repeat("x", MaxDurableReducerStateBytes+1)
		}
		return next, nil
	}}); e != nil {
		t.Fatal(e)
	}
	if e := reg.Register(al.Func{
		Descriptor: al.Spec{Name: "fixture.reducer_report", Version: "1.0.0", Inputs: al.Ports{"state": al.Object}, Output: al.Int, Effect: al.Pure},
		Apply:      func(_ context.Context, in al.Inputs) (any, error) { return in["state"].(al.Inputs)["count"], nil },
	}); e != nil {
		t.Fatal(e)
	}
	raw := `{"schema":1,"name":"durable_counter","inputs":{"state":"object","request":"object"},"steps":[{"id":"next","use":"fixture.reducer_next@1.0.0","with":{"state":{"ref":"inputs.state"},"request":{"ref":"inputs.request"}}},{"id":"report","use":"fixture.reducer_report@1.0.0","with":{"state":{"ref":"steps.next"}}}],"outputs":{"state":{"ref":"steps.next"},"result":{"ref":"steps.report"}}}`
	if objectResult {
		raw = strings.ReplaceAll(raw, `,{"id":"report","use":"fixture.reducer_report@1.0.0","with":{"state":{"ref":"steps.next"}}}`, "")
		raw = strings.ReplaceAll(raw, "steps.report", "steps.next")
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	if effect != al.Pure {
		c.Allow = map[al.Effect]bool{effect: true}
	}
	f, e := al.Parse([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	p, e := c.Compile(f)
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func reducerTestOpen(t *testing.T, store al.Store, p *al.Plan, initial []byte, cap int) *DurableReducer {
	t.Helper()
	spec := DurableReducerSpec{PlanSHA256: p.Hash(), InitialSHA256: reducerDigest(initial), MaxReceipts: cap}
	r, e := OpenDurableReducer(t.Context(), store, p, spec, initial)
	if e != nil {
		t.Fatal(e)
	}
	return r
}

// Independently fix the canonical wire shape, ordinal and exact value. No
// native reducer receipt encoder or decodeRecord helper is called here.
func reducerExpected(t *testing.T, p *al.Plan, id string, body []byte, ordinal int64, v int64) []byte {
	t.Helper()
	return []byte(fmt.Sprintf(`{"schema":1,"request_id":%q,"request_sha256":%q,"plan_sha256":%q,"ordinal":%d,"result":%d}`, id, fmt.Sprintf("%x", sha256.Sum256(body)), p.Hash(), ordinal, v))
}

func reducerSnapshot(t *testing.T, store al.Store) (uint64, []byte) {
	t.Helper()
	var rev uint64
	var raw []byte
	if e := store.View(func(s al.State) error {
		rev = s.Revision
		raw = bytes.Clone(s.Data[durableReducerKey])
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	return rev, raw
}

func TestDurableReducerExactReplayAndConcurrent(t *testing.T) {
	var count atomic.Int64
	p := reducerFixture(t, &count, nil, false, al.Pure)
	store := &al.Memory{}
	initial := []byte(`{"count":0}`)
	r := reducerTestOpen(t, store, p, initial, 3)
	if rev, raw := reducerSnapshot(t, store); rev != 0 || len(raw) != 0 || count.Load() != 0 {
		t.Fatal("read-only open mutated store or dispatched")
	}
	body := []byte(`{"delta":2}`)
	want := reducerExpected(t, p, "first", body, 1, 2)
	// Multiple callers use one ID at once. Exactly one plan dispatch and one
	// revision are expected, independent of goroutine order.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			out, e := r.Apply(t.Context(), "first", body)
			if e != nil || !bytes.Equal(out, want) {
				t.Errorf("duplicate got %s, %v", out, e)
			}
		})
	}
	wg.Wait()
	rev, before := reducerSnapshot(t, store)
	if rev != 1 || count.Load() != 1 {
		t.Fatal(rev, count.Load())
	}
	r = reducerTestOpen(t, store, p, initial, 3)
	for _, raw := range [][]byte{body, body} {
		out, e := r.Apply(t.Context(), "first", raw)
		if e != nil || !bytes.Equal(out, want) {
			t.Fatal(string(out), e)
		}
	}
	if out, e := r.Apply(t.Context(), "first", []byte(`{ "delta":2}`)); out != nil || !al.Is(e, al.Conflict) {
		t.Fatal(out, e)
	}
	if rev, after := reducerSnapshot(t, store); rev != 1 || !bytes.Equal(before, after) || count.Load() != 1 {
		t.Fatal("replay or conflict changed state")
	}
	nextBody := []byte(`{"delta":3}`)
	if got, e := r.Apply(t.Context(), "second", nextBody); e != nil || !bytes.Equal(got, reducerExpected(t, p, "second", nextBody, 2, 5)) {
		t.Fatal(string(got), e)
	}
	lastBody := []byte(`{"delta":-4}`)
	if got, e := r.Apply(t.Context(), "third", lastBody); e != nil || !bytes.Equal(got, reducerExpected(t, p, "third", lastBody, 3, 1)) {
		t.Fatal(string(got), e)
	}
	rev, before = reducerSnapshot(t, store)
	if rev != 3 || count.Load() != 3 {
		t.Fatal(rev, count.Load())
	}
	if got, e := r.Apply(t.Context(), "fourth", body); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(string(got), e)
	}
	if got, e := r.Apply(t.Context(), "first", body); e != nil || !bytes.Equal(got, want) {
		t.Fatal("old exact replay must remain available at count cap", string(got), e)
	}
	if rev, after := reducerSnapshot(t, store); rev != 3 || count.Load() != 3 || !bytes.Equal(before, after) {
		t.Fatal("full refusal or old replay changed store")
	}
}

func TestDurableReducerPinnedRefusalsAndRollback(t *testing.T) {
	var count atomic.Int64
	p := reducerFixture(t, &count, nil, false, al.Pure)
	store := &al.Memory{}
	initial := []byte(`{"count":9223372036854775807}`)
	spec := DurableReducerSpec{p.Hash(), reducerDigest(initial), 4}
	r := reducerTestOpen(t, store, p, initial, 4)
	for _, tc := range []struct {
		id   string
		body []byte
		code al.Code
	}{
		{"bad id", []byte(`{"delta":0}`), al.Invalid},
		{"bad", []byte(`{"delta":0,"delta":1}`), al.Invalid},
		{"bad", []byte(`{"delta":1e0}`), al.Invalid},
		{"bad", []byte(`{"delta":9223372036854775808}`), al.Invalid},
		{"bad", []byte(`[1,2]`), al.Invalid},
		{"bad", []byte{0xff}, al.Invalid},
		{"too-big", bytes.Repeat([]byte{'x'}, MaxDurableReducerRequestBytes+1), al.Limit},
	} {
		if got, e := r.Apply(t.Context(), tc.id, tc.body); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("%s: got %q, %v; want %s", tc.id, got, e, tc.code)
		}
	}
	if count.Load() != 0 {
		t.Fatal("invalid encoded input dispatched")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, e := r.Apply(ctx, "cancel", []byte(`{"delta":0}`)); out != nil || !al.Is(e, al.Canceled) {
		t.Fatal(out, e)
	}
	for _, tc := range []struct {
		raw  []byte
		code al.Code
	}{
		{[]byte(`{"delta":1}`), al.Invalid},
		{[]byte(`{"delta":0,"mode":"fail"}`), al.Temporary},
		{[]byte(`{"delta":0,"mode":"oversize"}`), al.Limit},
	} {
		if out, e := r.Apply(t.Context(), "retry", tc.raw); out != nil || !al.Is(e, tc.code) {
			t.Fatal(string(out), e)
		}
		if rev, raw := reducerSnapshot(t, store); rev != 0 || len(raw) != 0 {
			t.Fatal("failed dispatch committed")
		}
	}
	if count.Load() != 3 {
		t.Fatal("expected three actual failed dispatches", count.Load())
	}
	zero := []byte(`{"delta":0}`)
	if out, e := r.Apply(t.Context(), "retry", zero); e != nil || !bytes.Equal(out, reducerExpected(t, p, "retry", zero, 1, math.MaxInt64)) {
		t.Fatal(string(out), e)
	}
	// The maximum-to-minimum transition is deliberately performed through
	// exact representable additions, never overflowing signed int64.
	low := []byte(`{"delta":-9223372036854775808}`)
	if out, e := r.Apply(t.Context(), "lower", low); e != nil || !bytes.Equal(out, reducerExpected(t, p, "lower", low, 2, -1)) {
		t.Fatal(string(out), e)
	}
	low2 := []byte(`{"delta":-9223372036854775807}`)
	if out, e := r.Apply(t.Context(), "min", low2); e != nil || !bytes.Equal(out, reducerExpected(t, p, "min", low2, 3, math.MinInt64)) {
		t.Fatal(string(out), e)
	}
	rev, before := reducerSnapshot(t, store)
	for _, tc := range []struct {
		spec DurableReducerSpec
		init []byte
	}{
		{DurableReducerSpec{strings.Repeat("0", 64), spec.InitialSHA256, spec.MaxReceipts}, initial},
		{DurableReducerSpec{spec.PlanSHA256, strings.Repeat("0", 64), spec.MaxReceipts}, initial},
		{DurableReducerSpec{spec.PlanSHA256, reducerDigest([]byte(`{"count":0}`)), spec.MaxReceipts}, []byte(`{"count":0}`)},
		{DurableReducerSpec{spec.PlanSHA256, spec.InitialSHA256, 3}, initial},
	} {
		if d, e := OpenDurableReducer(t.Context(), store, p, tc.spec, tc.init); d != nil || !al.Is(e, al.Conflict) {
			t.Fatal(d, e)
		}
	}
	if now, after := reducerSnapshot(t, store); now != rev || !bytes.Equal(before, after) {
		t.Fatal("pin refusal changed store")
	}
	badStore := &al.Memory{}
	if e := badStore.Update(func(s *al.State) error {
		s.Data["foreign"] = json.RawMessage(`{"schema":1}`)
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if out, e := OpenDurableReducer(t.Context(), badStore, p, spec, initial); out != nil || !al.Is(e, al.Conflict) {
		t.Fatal(out, e)
	}
	// A semantically wrong revision, even with the otherwise exact record,
	// is foreign state and must not be accepted on reopen or Apply.
	if e := store.Update(func(_ *al.State) error { return nil }); e != nil {
		t.Fatal(e)
	}
	if d, e := OpenDurableReducer(t.Context(), store, p, spec, initial); d != nil || !al.Is(e, al.Conflict) {
		t.Fatal(d, e)
	}
	if out, e := r.Apply(t.Context(), "retry", zero); out != nil || !al.Is(e, al.Conflict) {
		t.Fatal(out, e)
	}
}

func TestDurableReducerCanceledInsideAndDeniedPlan(t *testing.T) {
	var count atomic.Int64
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := reducerFixture(t, &count, cancel, false, al.Pure)
	store := &al.Memory{}
	initial := []byte(`{"count":0}`)
	r := reducerTestOpen(t, store, p, initial, 2)
	if out, e := r.Apply(ctx, "inside", []byte(`{"delta":1}`)); out != nil || !al.Is(e, al.Canceled) || count.Load() != 1 {
		t.Fatal(out, e, count.Load())
	}
	if rev, raw := reducerSnapshot(t, store); rev != 0 || len(raw) != 0 {
		t.Fatal("canceled dispatch committed")
	}
	p = reducerFixture(t, &count, nil, false, al.Read)
	if out, e := OpenDurableReducer(t.Context(), store, p, DurableReducerSpec{p.Hash(), reducerDigest(initial), 2}, initial); out != nil || !al.Is(e, al.Denied) || count.Load() != 1 {
		t.Fatal(out, e, count.Load())
	}
}

func TestDurableReducerAggregateByteCapAndTypedResult(t *testing.T) {
	var count atomic.Int64
	p := reducerFixture(t, &count, nil, true, al.Pure)
	store := &al.Memory{}
	initial := []byte(`{"count":0}`)
	r := reducerTestOpen(t, store, p, initial, MaxDurableReducerReceipts)
	body, e := json.Marshal(map[string]any{"delta": 1, "blob": strings.Repeat("x", 204800)})
	if e != nil {
		t.Fatal(e)
	}
	var first []byte
	for i := 0; i < MaxDurableReducerReceipts; i++ {
		id := fmt.Sprintf("r%d", i+1)
		rev, before := reducerSnapshot(t, store)
		got, e := r.Apply(t.Context(), id, body)
		if al.Is(e, al.Limit) {
			// The receipt count is still below its independent limit.
			if i < 1 || i >= MaxDurableReducerReceipts || len(got) != 0 {
				t.Fatal(i, e, len(got))
			}
			if now, after := reducerSnapshot(t, store); now != rev || !bytes.Equal(before, after) {
				t.Fatal("aggregate byte overflow mutated record")
			}
			calls := count.Load()
			if replay, err := r.Apply(t.Context(), "r1", body); err != nil || !bytes.Equal(replay, first) || count.Load() != calls {
				t.Fatal("receipt replay refused or dispatched at byte cap", err)
			}
			return
		}
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(got)
		if e != nil || v.(al.Inputs)["result"].(al.Inputs)["count"] != int64(i+1) {
			t.Fatal("wrong exact object receipt", e)
		}
		if i == 0 {
			first = bytes.Clone(got)
		}
	}
	t.Fatal("expected aggregate byte cap before 32 receipts")
}

func TestDurableReducerStockEditableCounter(t *testing.T) {
	path := "../examples/durable-reducer-counter/"
	read := func(name string) []byte {
		t.Helper()
		b, e := os.ReadFile(path + name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	text, e := textdsl.CompileWorkflowDocument(read("flow.loom"), c)
	if e != nil {
		t.Fatal(e)
	}
	portable, e := textdsl.CompileWorkflowDocument(read("flow.loom.json"), c)
	if e != nil || text.Hash() != portable.Hash() {
		t.Fatal("editable and portable plan identity differs", e)
	}
	store := &al.Memory{}
	initial := read("initial.json")
	first := read("request-first.json")
	second := read("request-second.json")
	r := reducerTestOpen(t, store, text, initial, 2)
	want1 := reducerExpected(t, text, "one", first, 1, 2)
	want2 := reducerExpected(t, text, "two", second, 2, 5)
	if out, e := r.Apply(t.Context(), "one", first); e != nil || !bytes.Equal(out, want1) {
		t.Fatal(string(out), e)
	}
	// Reopen from the independently compiled portable document.
	r = reducerTestOpen(t, store, portable, initial, 2)
	if out, e := r.Apply(t.Context(), "two", second); e != nil || !bytes.Equal(out, want2) {
		t.Fatal(string(out), e)
	}
	rev, before := reducerSnapshot(t, store)
	if out, e := r.Apply(t.Context(), "one", first); e != nil || !bytes.Equal(out, want1) {
		t.Fatal(string(out), e)
	}
	if now, after := reducerSnapshot(t, store); rev != 2 || now != rev || !bytes.Equal(before, after) {
		t.Fatal("stock replay changed store", rev, now)
	}
}

// Simulate cancellation at the exact gap after the reducer callback has
// accepted the transaction but before the underlying Store publishes it.
// Memory.Update is still inside its own callback when cancellation occurs.
type reducerCancelAfterCallback struct {
	al.Store
	cancel context.CancelFunc
}

func (w reducerCancelAfterCallback) Update(fn func(*al.State) error) error {
	return w.Store.Update(func(s *al.State) error {
		if e := fn(s); e != nil {
			return e
		}
		w.cancel()
		return nil
	})
}

func TestDurableReducerCancellationAfterLastCheckMayCommit(t *testing.T) {
	var count atomic.Int64
	p := reducerFixture(t, &count, nil, false, al.Pure)
	store := &al.Memory{}
	initial := []byte(`{"count":0}`)
	body := []byte(`{"delta":2}`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := reducerTestOpen(t, reducerCancelAfterCallback{store, cancel}, p, initial, 2)
	want := reducerExpected(t, p, "last-check", body, 1, 2)
	got, e := r.Apply(ctx, "last-check", body)
	if e != nil || !bytes.Equal(got, want) || ctx.Err() != context.Canceled || count.Load() != 1 {
		t.Fatal("successful callback must be allowed to publish despite later cancellation", string(got), e, ctx.Err(), count.Load())
	}
	rev, before := reducerSnapshot(t, store)
	if rev != 1 || len(before) == 0 {
		t.Fatal("expected exactly one committed state", rev)
	}
	// Use an uncanceled caller and reopen the same dedicated Store. The
	// replay must resolve the committed receipt without any new dispatch.
	r = reducerTestOpen(t, store, p, initial, 2)
	got, e = r.Apply(t.Context(), "last-check", body)
	if e != nil || !bytes.Equal(got, want) || count.Load() != 1 {
		t.Fatal("late cancellation replay changed receipt or dispatched", string(got), e, count.Load())
	}
	if now, after := reducerSnapshot(t, store); now != rev || !bytes.Equal(before, after) {
		t.Fatal("committed replay modified the Store", now)
	}
}
