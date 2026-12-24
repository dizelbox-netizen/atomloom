package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func w73A(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w73O(tx int64, k, kind string) al.Inputs {
	return al.Inputs{"transaction": tx, "key": k, "kind": kind}
}
func w73W(tx int64, k string) al.Inputs { return w73O(tx, k, "write") }
func w73R(tx int64, k string, source int64) al.Inputs {
	return al.Inputs{"transaction": tx, "key": k, "kind": "read", "source": source}
}
func w73End(tx int64, kind string) al.Inputs   { return al.Inputs{"transaction": tx, "kind": kind} }
func w73TokenTest(t int64, n string) al.Inputs { return al.Inputs{"token": t, "node": n} }
func w73ConfigTest(m []any, r, w int64) al.Inputs {
	return al.Inputs{"members": m, "read": r, "write": w}
}
func w73Link(s, si, r, ri int64) al.Inputs {
	return al.Inputs{"send_process": s, "send_index": si, "receive_process": r, "receive_index": ri}
}
func TestConsistencyWave73(t *testing.T) {
	a := w73A
	for _, r := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w73View, al.Inputs{"transaction_count": int64(2), "observations": a(w73W(0, "x"), w73W(1, "x"))}, "serial_order", w73IDs([]int{0, 1})},
		{w73Recover, al.Inputs{"transaction_count": int64(2), "events": a(w73W(0, "x"), w73R(1, "x", 0), w73End(1, "commit"), w73End(0, "abort"))}, "recoverable", false},
		{w73SI, al.Inputs{"transactions": a(al.Inputs{"start": int64(0), "commit": int64(2), "writes": a("x"), "reads": a()}, al.Inputs{"start": int64(1), "commit": int64(3), "writes": a("x"), "reads": a(al.Inputs{"key": "x", "writer": int64(-1)})})}, "consistent_with_snapshot_isolation", false},
		{w73Linear, al.Inputs{"model": "register", "initial": a(int64(0)), "operations": a(al.Inputs{"start": int64(0), "end": int64(2), "kind": "read", "result": int64(1)}, al.Inputs{"start": int64(1), "end": int64(3), "kind": "put", "value": int64(1)})}, "order", w73IDs([]int{1, 0})},
		{w73ORSet, al.Inputs{"states": a(al.Inputs{"adds": a(al.Inputs{"replica": "a", "counter": int64(1), "value": "x"}), "tombstones": a()}, al.Inputs{"adds": a(), "tombstones": a(al.Inputs{"replica": "a", "counter": int64(1)})})}, "visible", a()},
		{w73PN, al.Inputs{"states": a(al.Inputs{"components": a(al.Inputs{"replica": "a", "positive": int64(math.MaxInt64), "negative": int64(0)}, al.Inputs{"replica": "b", "positive": int64(math.MaxInt64), "negative": int64(0)})})}, "value", "18446744073709551614"},
		{w73Ring, al.Inputs{"modulus": int64(10), "old": a(w73TokenTest(2, "a"), w73TokenTest(7, "b")), "new": a(w73TokenTest(3, "a"), w73TokenTest(7, "b")), "replicas": int64(1)}, "changed_width", int64(1)},
		{w73Quorum, al.Inputs{"node_count": int64(3), "old": w73ConfigTest(a(int64(0), int64(1)), 1, 2), "new": w73ConfigTest(a(int64(1), int64(2)), 1, 2)}, "cross_intersection_safe", false},
		{w73Cut, al.Inputs{"process_lengths": a(int64(2), int64(2)), "cut": a(int64(0), int64(1)), "links": a(w73Link(0, 0, 1, 0))}, "orphan_receive_links", w73IDs([]int{0})},
		{w73Raft, al.Inputs{"servers": a(al.Inputs{"id": "a", "committed": int64(1), "entries": a(al.Inputs{"term": int64(1), "command": "x"})}, al.Inputs{"id": "b", "committed": int64(1), "entries": a(al.Inputs{"term": int64(1), "command": "y"})})}, "log_matching", false},
		{w73Session, al.Inputs{"events": a(al.Inputs{"session": "s", "key": "k", "kind": "write", "version": int64(5)}, al.Inputs{"session": "s", "key": "k", "kind": "read", "version": int64(4)})}, "read_your_writes", false},
	} {
		got, e := r.fn(t.Context(), r.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[r.key], r.want) {
			t.Fatal(r.key, got, e, r.want)
		}
	}
	// Exhaustive 5-position ring ownership movements: independent per-key scan.
	for a0 := int64(0); a0 < 5; a0++ {
		for a1 := a0 + 1; a1 < 5; a1++ {
			for b0 := int64(0); b0 < 5; b0++ {
				for b1 := b0 + 1; b1 < 5; b1++ {
					old := a(w73TokenTest(a0, "a"), w73TokenTest(a1, "b"))
					newv := a(w73TokenTest(b0, "a"), w73TokenTest(b1, "b"))
					var want int64
					for k := int64(0); k < 5; k++ {
						oldB := k > a0 && k <= a1
						newB := k > b0 && k <= b1
						if oldB != newB {
							want++
						}
					}
					got, e := w73Ring(t.Context(), al.Inputs{"modulus": int64(5), "old": old, "new": newv, "replicas": int64(1)})
					if e != nil || got.(al.Inputs)["changed_width"] != want {
						t.Fatal(a0, a1, b0, b1, got, e, want)
					}
				}
			}
		}
	}
	// All 9 cuts of two two-event processes.
	for i := int64(0); i <= 2; i++ {
		for j := int64(0); j <= 2; j++ {
			got, e := w73Cut(t.Context(), al.Inputs{"process_lengths": a(int64(2), int64(2)), "cut": a(i, j), "links": a(w73Link(0, 1, 1, 0))})
			if e != nil || got.(al.Inputs)["consistent"] != (j == 0 || i == 2) {
				t.Fatal(i, j, got, e)
			}
		}
	}
	// Valid linearization respects strict real-time order; touching timestamps can overlap.
	got, e := w73Linear(t.Context(), al.Inputs{"model": "fifo", "initial": a(), "operations": a(al.Inputs{"start": int64(0), "end": int64(1), "kind": "dequeue", "result": int64(1)}, al.Inputs{"start": int64(2), "end": int64(3), "kind": "enqueue", "value": int64(1)})})
	if e != nil || got.(al.Inputs)["linearizable"] != false {
		t.Fatal(got, e)
	}
	for _, r := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w73View, al.Inputs{"transaction_count": int64(1), "observations": a(w73W(0, "x"), w73W(0, "x"))}},
		{w73Cut, al.Inputs{"process_lengths": a(int64(1), int64(1)), "cut": a(int64(1), int64(1)), "links": a(w73Link(0, 0, 1, 0), w73Link(1, 0, 0, 0))}},
		{w73ORSet, al.Inputs{"states": a(al.Inputs{"adds": a(al.Inputs{"replica": "a", "counter": int64(1), "value": "x"}), "tombstones": a()}, al.Inputs{"adds": a(al.Inputs{"replica": "a", "counter": int64(1), "value": "y"}), "tombstones": a()})}},
	} {
		if _, e := r.fn(t.Context(), r.in); e == nil {
			t.Fatal("invalid admitted", r.in)
		}
	}
}
