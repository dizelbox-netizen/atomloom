//go:build darwin || linux || freebsd

package process

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

// Cancel a real durable stocktake advance while SCAN's second reducer is
// entered. The reducer's gate belongs only to the test registry.
func TestPrefixDurableScanMidStepCancellation(t *testing.T) {
	const flow = `loom 1;
formula stocktake_checkpoint;
input rows:records;
input initial:int64;
fold balance then fixture.stocktake@1.0.0(items=$inputs.rows,state=$inputs.initial);
scan balances then fixture.stocktake@1.0.0(items=$inputs.rows,state=$inputs.initial);
output balance=$steps.balance;
output balances=$steps.balances;`
	makePlan := func(source string, reducer func(context.Context, al.Inputs) (any, error)) *al.Plan {
		t.Helper()
		var r al.Registry
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: "fixture.stocktake", Version: "1.0.0", Effect: al.Pure, Inputs: al.Ports{"item": al.Object, "state": al.Int}, Output: al.Int}, Apply: reducer}); err != nil {
			t.Fatal(err)
		}
		f, err := textdsl.Parse([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		p, err := al.Compile(r.Snapshot(), f)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	raw := func(i al.Inputs) (string, int64) {
		row := i["item"].(al.Inputs)
		return row["label"].(string), row["amount"].(int64)
	}
	wantCalls := []string{"first", "second", "third"}
	var firstCalls, interrupted, resumed []string
	gated := false
	entered := make(chan struct{})
	initial := makePlan(flow, func(ctx context.Context, i al.Inputs) (any, error) {
		label, n := raw(i)
		if gated {
			interrupted = append(interrupted, label)
			if label == "second" {
				close(entered)
				<-ctx.Done()
				return nil, al.Reject(al.Canceled)
			}
		} else {
			firstCalls = append(firstCalls, label)
		}
		return i["state"].(int64) + n, nil
	})
	reducer := func(_ context.Context, i al.Inputs) (any, error) {
		label, n := raw(i)
		resumed = append(resumed, label)
		return i["state"].(int64) + n, nil
	}
	dir := filepath.Join(t.TempDir(), "store")
	open := func() *al.FileStore {
		t.Helper()
		s, err := al.OpenFileStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	store := open()
	defer store.Close()
	h := PrefixHost{DB: store}
	row := func(label string, n int64) al.Inputs { return al.Inputs{"label": label, "amount": n} }
	input := al.Inputs{"initial": int64(math.MaxInt64 - 4), "rows": []any{row("first", 2), row("second", 2), row("third", -1)}}
	const id = "stocktake"
	st, err := h.Start(t.Context(), id, initial, input, prefixTestLimits())
	if err != nil {
		t.Fatal(err)
	}
	committed, err := h.Advance(t.Context(), id, st.Revision, initial)
	if err != nil || committed.Done || committed.Completed != 1 || committed.Total != 2 || committed.Revision != st.Revision+1 || !reflect.DeepEqual(firstCalls, wantCalls) {
		t.Fatal(committed, firstCalls, err)
	}
	disk := filepath.Join(dir, "state.json")
	snapshot, err := os.ReadFile(disk)
	if err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		current, err := os.ReadFile(disk)
		if err != nil || !bytes.Equal(snapshot, current) {
			t.Fatal("prefix bytes changed", err)
		}
		if st, err := h.Status(id); err != nil || !reflect.DeepEqual(st, committed) {
			t.Fatal(st, err)
		}
		if out, err := h.Result(id); out != nil || !al.Is(err, al.Unavailable) {
			t.Fatal(out, err)
		}
	}

	gated = true
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := h.Advance(ctx, id, committed.Revision, initial); done <- err }()
	var bytesAtGate []byte
	var readErr error
	reached := false
	select {
	case <-entered:
		reached = true
		bytesAtGate, readErr = os.ReadFile(disk)
	case <-time.After(10 * time.Second):
	}
	cancel()
	var advanceErr error
	select {
	case advanceErr = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("SCAN did not finish after cancellation")
	}
	if !reached {
		t.Fatal("SCAN did not reach second reducer")
	}
	if readErr != nil || !bytes.Equal(bytesAtGate, snapshot) {
		t.Fatal("prefix bytes changed while SCAN was still running", readErr)
	}
	if err := advanceErr; !al.Is(err, al.Canceled) || !reflect.DeepEqual(interrupted, wantCalls[:2]) {
		t.Fatal(interrupted, err)
	}
	unchanged()

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	fresh := open()
	defer fresh.Close()
	h = PrefixHost{DB: fresh}
	reviewed := makePlan(flow, reducer)
	if reviewed.Hash() != initial.Hash() {
		t.Fatal("reviewed plan drift")
	}
	wrong := makePlan(strings.Replace(flow, "formula stocktake_checkpoint", "formula changed_checkpoint", 1), reducer)
	if _, err := h.Advance(t.Context(), id, committed.Revision, wrong); !al.Is(err, al.Version) {
		t.Fatal(err)
	}
	changed := al.Inputs{"initial": int64(0), "rows": input["rows"]}
	if _, err := h.Start(t.Context(), id, reviewed, changed, prefixTestLimits()); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	if _, err := h.Advance(t.Context(), id, st.Revision, reviewed); !al.Is(err, al.Conflict) {
		t.Fatal(err)
	}
	if len(resumed) != 0 {
		t.Fatal("refused attempts reached a reducer")
	}
	unchanged()

	final, err := h.Advance(t.Context(), id, committed.Revision, reviewed)
	if err != nil || !final.Done || final.Completed != 2 || final.Total != 2 || final.Revision != committed.Revision+1 || !reflect.DeepEqual(resumed, wantCalls) {
		t.Fatal(final, resumed, err)
	}
	want := al.Inputs{"balance": int64(math.MaxInt64 - 1), "balances": []any{int64(math.MaxInt64 - 2), int64(math.MaxInt64), int64(math.MaxInt64 - 1)}}
	if got, err := h.Result(id); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	resumed = nil
	if clean, err := reviewed.Execute(t.Context(), input, al.Limits{Steps: 128, Bytes: 4096}); err != nil || !reflect.DeepEqual(clean, want) || !reflect.DeepEqual(resumed, append(append([]string{}, wantCalls...), wantCalls...)) {
		t.Fatal(clean, resumed, err)
	}
}
