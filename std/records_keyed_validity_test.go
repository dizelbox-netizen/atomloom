package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"strings"
	"testing"
)

func validityEvent(k []any, t int64) al.Inputs     { return al.Inputs{"key": k, "at": t} }
func validityWindow(k []any, s, e int64) al.Inputs { return al.Inputs{"key": k, "start": s, "end": e} }
func validityWant(i int64, s string, j, a, b any) al.Inputs {
	return al.Inputs{"event_ordinal": i, "state": s, "interval_ordinal": j, "start": a, "end": b}
}
func TestKeyedValidityExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	k := []any{"a|b", int64(7), false}
	k2 := []any{"a", int64(7), false}
	intervals := []any{validityWindow(k, 0, math.MaxInt64), validityWindow(k2, 0, 9), validityWindow(k, math.MinInt64, 0)}
	events := []any{validityEvent(k, 0), validityEvent(k, math.MinInt64), validityEvent(k, math.MaxInt64), validityEvent(k, 0), validityEvent(k2, 0), validityEvent([]any{"a", int64(7), true}, 0)}
	want := []any{
		validityWant(0, "matched", int64(0), int64(0), int64(math.MaxInt64)),
		validityWant(1, "matched", int64(2), int64(math.MinInt64), int64(0)),
		validityWant(2, "gap", nil, nil, nil), validityWant(3, "matched", int64(0), int64(0), int64(math.MaxInt64)),
		validityWant(4, "matched", int64(1), int64(0), int64(9)), validityWant(5, "unknown_key", nil, nil, nil),
	}
	got, e := c.Invoke(t.Context(), "records.match_keyed_validity_int@1.0.0", al.Inputs{"events": events, "intervals": intervals, "key_kinds": []any{"string", "int64", "bool"}}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v %v want %#v", got, e, want)
	}
}
func TestKeyedValidityBounds(t *testing.T) {
	k := []any{"x"}
	v := validityWindow(k, 0, 10)
	event := validityEvent(k, 0)
	kinds := []any{"string"}
	call := func(e, w, ks []any) (any, error) {
		return matchKeyedValidity(t.Context(), al.Inputs{"events": e, "intervals": w, "key_kinds": ks})
	}
	reject := func(e, w, ks []any) {
		t.Helper()
		if got, err := call(e, w, ks); err == nil || got != nil {
			t.Fatalf("expected refusal %v", err)
		}
	}
	for _, bad := range []any{validityWindow(k, 5, 12), validityWindow(k, 0, 10), validityWindow(k, 5, 5), validityWindow(k, 10, 9), validityWindow([]any{true}, 0, 5), validityWindow([]any{""}, 0, 5), validityWindow([]any{"\uFFFD"}, 0, 5), validityWindow([]any{strings.Repeat("a", 257)}, 0, 5), al.Inputs{"key": k, "start": int64(0), "end": int64(1), "extra": true}} {
		reject([]any{event}, []any{v, bad}, kinds)
	}
	reject([]any{}, []any{v, validityWindow(k, 5, 6)}, kinds) // overlap even without events
	for _, bad := range []any{validityEvent([]any{}, 0), validityEvent([]any{int64(7)}, 0), al.Inputs{"key": k, "at": "0"}, al.Inputs{"key": k, "at": int64(0), "extra": 0}} {
		reject([]any{event, bad}, []any{v}, kinds)
	}
	reject([]any{event}, []any{v}, []any{})
	reject([]any{event}, []any{v}, []any{"float"})
	events := make([]any, 4097)
	windows := make([]any, 4097)
	for i := range events {
		events[i] = validityEvent(k, int64(i))
		windows[i] = validityWindow(k, int64(i), int64(i+1))
	}
	if got, e := call(events[:4096], windows[:4096], kinds); e != nil || len(got.([]any)) != 4096 {
		t.Fatalf("exact cap refused %v", e)
	}
	reject(events, windows[:4096], kinds)
	reject(events[:1], windows, kinds)
	wide := make([]any, 8)
	ks := make([]any, 8)
	for i := range wide {
		wide[i] = strings.Repeat("a", 256)
		ks[i] = "string"
	}
	if _, e := call([]any{validityEvent(wide, 0)}, []any{}, ks); e != nil {
		t.Fatalf("arity cap refused %v", e)
	}
	reject([]any{}, []any{}, append(ks, "string"))
	for i := range wide {
		wide[i] = strings.Repeat("\x00", 256)
	}
	reject([]any{validityEvent(wide, 0)}, []any{}, ks)
	if got, e := matchKeyedValidity(t.Context(), al.Inputs{"events": []any{event}, "intervals": []any{v}, "key_kinds": kinds, "extra": true}); e == nil || got != nil {
		t.Fatal("raw extra input accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := matchKeyedValidity(ctx, al.Inputs{"events": []any{event}, "intervals": []any{v}, "key_kinds": kinds}); e == nil || got != nil {
		t.Fatal("canceled accepted")
	}
}
