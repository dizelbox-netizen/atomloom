package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func walkForwardInput(s, e, tr, va, step, gap int64, exp bool) al.Inputs {
	return al.Inputs{"start": s, "end": e, "train_width": tr, "validation_width": va, "step": step, "gap": gap, "expanding": exp}
}
func walkForwardRow(i, a, b, c, d int64) al.Inputs {
	return al.Inputs{"fold": i, "train_start": a, "train_end": b, "validation_start": c, "validation_end": d}
}
func TestWalkForwardExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		in   al.Inputs
		want []any
	}{
		{walkForwardInput(0, 11, 3, 2, 2, 2, false), []any{walkForwardRow(0, 0, 3, 5, 7), walkForwardRow(1, 2, 5, 7, 9), walkForwardRow(2, 4, 7, 9, 11)}},
		{walkForwardInput(0, 11, 3, 2, 2, 2, true), []any{walkForwardRow(0, 0, 3, 5, 7), walkForwardRow(1, 0, 5, 7, 9), walkForwardRow(2, 0, 7, 9, 11)}},
		{walkForwardInput(0, 6, 3, 2, 2, 2, false), []any{}},
		{walkForwardInput(math.MinInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64, 1, false), []any{walkForwardRow(0, math.MinInt64, -1, 0, math.MaxInt64)}},
		{walkForwardInput(math.MaxInt64-1, math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64, true), []any{}},
	} {
		got, e := c.Invoke(t.Context(), "time.walk_forward_windows_int@1.0.0", tc.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tc.want)
		}
	}
}
func TestWalkForwardCaps(t *testing.T) {
	got, e := walkForwardWindows(t.Context(), walkForwardInput(0, 2049, 1, 1, 1, 0, false))
	if e != nil || len(got.([]any)) != 2048 {
		t.Fatalf("cap: %v", e)
	}
	for _, in := range []al.Inputs{
		walkForwardInput(0, 2050, 1, 1, 1, 0, false), walkForwardInput(math.MinInt64, math.MaxInt64, 1, 1, 1, 0, true),
		walkForwardInput(0, 0, 1, 1, 1, 0, false), walkForwardInput(2, 1, 1, 1, 1, 0, false), walkForwardInput(0, 10, 0, 1, 1, 0, false),
		walkForwardInput(0, 10, 1, 0, 1, 0, false), walkForwardInput(0, 10, 1, 2, 1, 0, false), walkForwardInput(0, 10, 1, 1, 1, -1, false),
	} {
		if v, e := walkForwardWindows(t.Context(), in); e == nil || v != nil {
			t.Fatalf("unexpected result for %v", in)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := walkForwardWindows(ctx, walkForwardInput(0, 10, 1, 1, 1, 0, false)); e == nil || v != nil {
		t.Fatal("cancellation not refused")
	}
}

// This deterministic context cancels at the second cancellation boundary,
// specifically after arithmetic but before the empty complete-fold return.
type walkForwardCancelOnSecond struct {
	context.Context
	cancel context.CancelFunc
	calls  int
}

func (c *walkForwardCancelOnSecond) Err() error {
	c.calls++
	if c.calls == 2 {
		c.cancel()
	}
	return c.Context.Err()
}
func TestWalkForwardCanceledEmpty(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	probe := &walkForwardCancelOnSecond{Context: ctx, cancel: cancel}
	if got, e := walkForwardWindows(probe, walkForwardInput(0, 1, 1, 1, 1, 0, false)); got != nil || !al.Is(e, al.Canceled) {
		t.Fatalf("empty cancellation: %v %v", got, e)
	}
}
