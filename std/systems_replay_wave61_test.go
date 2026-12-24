package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func w61TestEvent(kind string, kv ...any) al.Inputs {
	m := al.Inputs{"kind": kind}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}
func TestSystemsReplayWave61(t *testing.T) {
	ev := w61TestEvent
	I := func(x int64) int64 { return x }
	cases := []struct {
		fn       func(context.Context, al.Inputs) (any, error)
		in, want al.Inputs
	}{
		{w61Cache, al.Inputs{"events": []any{ev("write", "address", I(0)), ev("read", "address", I(4)), ev("read", "address", I(1)), ev("write", "address", I(8))}, "block_size": I(4), "sets": I(1), "ways": I(2)}, al.Inputs{"hits": I(1), "misses": I(3), "dirty_writebacks": I(0), "line_reads": I(3)}},
		{w61TLB, al.Inputs{"events": []any{ev("switch", "asid", "p"), ev("access", "page", I(1)), ev("switch", "asid", "q"), ev("access", "page", I(1)), ev("switch", "asid", "p"), ev("access", "page", I(1)), ev("invalidate_asid", "asid", "p"), ev("access", "page", I(1))}, "entries": I(2), "walk_levels": I(4)}, al.Inputs{"hits": I(1), "misses": I(3), "walk_reads": I(12), "invalidated": I(1), "evictions": I(0)}},
		{w61Buddy, al.Inputs{"events": []any{ev("alloc", "id", "a", "size", I(3)), ev("alloc", "id", "b", "size", I(1)), ev("alloc", "id", "c", "size", I(4)), ev("free", "id", "a"), ev("free", "id", "b")}, "arena_order": I(3)}, al.Inputs{"arena_size": I(8), "requested_total": I(0), "reserved_total": I(0), "peak_reserved": I(5), "failed_allocations": I(1), "free_blocks": []any{al.Inputs{"base": I(0), "size": I(8)}}}},
		{w61COW, al.Inputs{"events": []any{ev("create", "pid", "p"), ev("map", "pid", "p", "page", I(0)), ev("fork", "pid", "p", "child", "q"), ev("write", "pid", "q", "page", I(0)), ev("write", "pid", "p", "page", I(0)), ev("exit", "pid", "q")}}, al.Inputs{"cow_copies": I(1), "peak_physical": I(2), "live_physical": I(1), "mappings": I(1), "allocated_physical_total": I(2)}},
		{w61WAL, al.Inputs{"events": []any{ev("append", "key", "a", "value", I(1)), ev("flush"), ev("append", "key", "a", "value", I(2)), ev("checkpoint"), ev("append", "key", "b", "value", I(3)), ev("crash")}}, al.Inputs{"snapshot": []any{al.Inputs{"key": "a", "value": I(1)}}, "durable": []any{al.Inputs{"key": "a", "value": I(1)}}, "visible": []any{al.Inputs{"key": "a", "value": I(1)}}, "lost_records": I(2), "durable_log_records": I(0), "volatile_log_records": I(0)}},
		{w61Segments, al.Inputs{"events": []any{ev("put", "key", "a"), ev("put", "key", "b"), ev("put", "key", "a"), ev("clean", "segment", I(0))}, "segments": I(3), "segment_capacity": I(2)}, al.Inputs{"logical_writes": I(3), "copy_writes": I(1), "physical_writes": I(4), "erases": I(1), "live": I(2), "invalid": I(0), "occupied": I(2)}},
		{w61Disk, al.Inputs{"requests": []any{al.Inputs{"arrival": I(0), "cylinder": I(9)}, al.Inputs{"arrival": I(0), "cylinder": I(2)}, al.Inputs{"arrival": I(4), "cylinder": I(1)}}, "start_tick": I(0), "initial_head": I(0), "seek_ticks": I(1), "service_ticks": I(2)}, al.Inputs{"distance": "11", "seek_time": "11", "end_tick": "17", "final_head": I(9)}},
		{w61Raid, al.Inputs{"writes": []any{al.Inputs{"batch": I(0), "block": I(0)}, al.Inputs{"batch": I(0), "block": I(0)}, al.Inputs{"batch": I(0), "block": I(1)}, al.Inputs{"batch": I(1), "block": I(3)}}, "data_disks": I(3)}, al.Inputs{"logical_requests": I(4), "unique_data_writes": I(3), "coalesced_duplicates": I(1), "physical_reads": I(3), "physical_writes": I(5)}},
	}
	for _, c := range cases {
		got, e := c.fn(t.Context(), c.in)
		if e != nil {
			t.Fatal(c.in, e)
		}
		m := got.(al.Inputs)
		for k, v := range c.want {
			if !reflect.DeepEqual(m[k], v) {
				t.Fatal(c.in, k, m[k], v)
			}
		}
	}
}
func TestSystemsReplayWave61WideAndRefusals(t *testing.T) {
	ev := w61TestEvent
	got, e := w61Disk(t.Context(), al.Inputs{"requests": []any{al.Inputs{"arrival": int64(math.MinInt64), "cylinder": int64(math.MaxInt64)}}, "start_tick": int64(math.MinInt64), "initial_head": int64(0), "seek_ticks": int64(math.MaxInt64), "service_ticks": int64(1)})
	if e != nil || got.(al.Inputs)["seek_time"] != "85070591730234615847396907784232501249" {
		t.Fatal(got, e)
	}
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{w61Cache, al.Inputs{"events": []any{ev("read", "address", int64(-1))}, "block_size": int64(1), "sets": int64(1), "ways": int64(1)}, al.Invalid},
		{w61TLB, al.Inputs{"events": []any{ev("access", "page", int64(0))}, "entries": int64(1), "walk_levels": int64(1)}, al.Invalid},
		{w61Buddy, al.Inputs{"events": []any{ev("free", "id", "absent")}, "arena_order": int64(1)}, al.Invalid},
		{w61Buddy, al.Inputs{"events": []any{}, "arena_order": int64(21)}, al.Limit},
		{w61COW, al.Inputs{"events": []any{ev("write", "pid", "p", "page", int64(1))}}, al.Invalid},
		{w61WAL, al.Inputs{"events": []any{ev("append", "key", "a", "value", true)}}, al.Invalid},
		{w61Segments, al.Inputs{"events": []any{ev("clean", "segment", int64(2))}, "segments": int64(2), "segment_capacity": int64(1)}, al.Invalid},
		{w61Disk, al.Inputs{"requests": []any{}, "start_tick": int64(0), "initial_head": int64(-1), "seek_ticks": int64(1), "service_ticks": int64(1)}, al.Invalid},
		{w61Raid, al.Inputs{"writes": []any{al.Inputs{"batch": int64(1), "block": int64(0)}, al.Inputs{"batch": int64(0), "block": int64(0)}}, "data_disks": int64(3)}, al.Invalid},
	} {
		got, e := c.fn(t.Context(), c.in)
		if got != nil || !al.Is(e, c.code) {
			t.Fatal(c.in, got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := w61Cache(ctx, al.Inputs{"events": []any{ev("read", "address", int64(0))}, "block_size": int64(1), "sets": int64(1), "ways": int64(1)}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}

// Direct aligned block oracle: exhaustive sequences of 4 allocations and
// frees, no buddy tree. Verify every allocation and all post-operation
// occupied/free unit coverage for small arena, then complete coalescing.
func TestSystemsReplayWave61BuddyWitness(t *testing.T) {
	ev := w61TestEvent
	for x := int64(1); x <= 4; x++ {
		for y := int64(1); y <= 4; y++ {
			rows := []any{ev("alloc", "id", "a", "size", x), ev("alloc", "id", "b", "size", y)}
			got, e := w61Buddy(t.Context(), al.Inputs{"events": rows, "arena_order": int64(3)})
			if e != nil {
				t.Fatal(x, y, e)
			}
			m := got.(al.Inputs)
			seen := make([]bool, 8)
			covered := 0
			for _, v := range m["allocations"].([]any) {
				r := v.(al.Inputs)
				base, size := r["base"].(int64), r["reserved"].(int64)
				if base%size != 0 || size < r["requested"].(int64) {
					t.Fatal(got)
				}
				for i := base; i < base+size; i++ {
					if seen[i] {
						t.Fatal(got)
					}
					seen[i] = true
					covered++
				}
				rows = append(rows, ev("free", "id", r["id"]))
			}
			for _, v := range m["free_blocks"].([]any) {
				r := v.(al.Inputs)
				base, size := r["base"].(int64), r["size"].(int64)
				if base%size != 0 {
					t.Fatal(got)
				}
				for i := base; i < base+size; i++ {
					if seen[i] {
						t.Fatal(got)
					}
					seen[i] = true
					covered++
				}
			}
			if covered != 8 {
				t.Fatal(got)
			}
			got, e = w61Buddy(t.Context(), al.Inputs{"events": rows, "arena_order": int64(3)})
			if e != nil || !reflect.DeepEqual(got.(al.Inputs)["free_blocks"], []any{al.Inputs{"base": int64(0), "size": int64(8)}}) {
				t.Fatal(got, e)
			}
		}
	}
}
