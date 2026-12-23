package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPurgeOverlappingWindows(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(a, b []any) (any, error) {
		return c.Invoke(t.Context(), "records.purge_overlapping_windows_int@1.0.0", al.Inputs{"candidates": a, "holdout": b}, al.Limits{})
	}
	window := func(s, e int64, id string) al.Inputs { return al.Inputs{"start": s, "end": e, "id": id} }
	a := window(math.MinInt64, 0, "a")
	b := window(0, 10, "b")
	d := window(10, math.MaxInt64, "d")
	h := []any{window(10, 20, "later"), window(-10, 1, "earlier"), window(10, 20, "duplicate")}
	got, e := call([]any{a, b, d, b}, h)
	want := al.Inputs{"kept": []any{}, "excluded": []any{
		al.Inputs{"row": a, "candidate_ordinal": int64(0), "first_holdout_ordinal": int64(1), "overlap_count": int64(1)},
		al.Inputs{"row": b, "candidate_ordinal": int64(1), "first_holdout_ordinal": int64(1), "overlap_count": int64(1)},
		al.Inputs{"row": d, "candidate_ordinal": int64(2), "first_holdout_ordinal": int64(0), "overlap_count": int64(2)},
		al.Inputs{"row": b, "candidate_ordinal": int64(3), "first_holdout_ordinal": int64(1), "overlap_count": int64(1)},
	}}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	got, e = call([]any{a, b, d, b}, []any{window(10, 11, "touch")})
	want = al.Inputs{"kept": []any{a, b, b}, "excluded": []any{al.Inputs{"row": d, "candidate_ordinal": int64(2), "first_holdout_ordinal": int64(0), "overlap_count": int64(1)}}}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	if g, e := call([]any{a, b, b}, []any{}); e != nil || !reflect.DeepEqual(g, al.Inputs{"kept": []any{a, b, b}, "excluded": []any{}}) {
		t.Fatal(g, e)
	}
	// Nested decoded extras survive unchanged in both output partitions.
	nested := al.Inputs{"start": int64(0), "end": int64(1), "extra": al.Inputs{"max": int64(math.MaxInt64), "text": "a\x00\n\"β", "array": []any{nil, true, int64(math.MinInt64), al.Inputs{"k": "v"}}}}
	edges := []any{window(math.MinInt64, math.MinInt64+1, "low"), nested, window(math.MaxInt64-1, math.MaxInt64, "high"), nested}
	blocked := []any{window(0, 1, "first"), window(0, 1, "duplicate"), window(math.MinInt64+1, math.MinInt64+2, "touch-low"), window(math.MaxInt64-2, math.MaxInt64-1, "touch-high")}
	g, e := call(edges, blocked)
	w := al.Inputs{"kept": []any{edges[0], edges[2]}, "excluded": []any{
		al.Inputs{"row": nested, "candidate_ordinal": int64(1), "first_holdout_ordinal": int64(0), "overlap_count": int64(2)},
		al.Inputs{"row": nested, "candidate_ordinal": int64(3), "first_holdout_ordinal": int64(0), "overlap_count": int64(2)},
	}}
	if e != nil || !reflect.DeepEqual(g, w) {
		t.Fatal(g, e)
	}
	for _, bad := range []any{al.Inputs{}, al.Inputs{"start": int64(1)}, al.Inputs{"start": nil, "end": int64(1)}, al.Inputs{"start": "0", "end": int64(1)}, window(1, 1, "empty"), window(2, 1, "reverse")} {
		if g, e := call([]any{a, bad}, h); e == nil || g != nil {
			t.Fatal(g, e)
		}
		if g, e := call([]any{}, []any{bad}); e == nil || g != nil {
			t.Fatal(g, e)
		}
	}
	many := make([]any, purgeWindowRows)
	for i := range many {
		many[i] = b
	}
	if g, e := call(many, many); e != nil || len(g.(al.Inputs)["excluded"].([]any)) != purgeWindowRows {
		t.Fatal(e)
	}
	if g, e := call(append(many, b), h); !al.Is(e, al.Limit) || g != nil {
		t.Fatal(e)
	}
	if g, e := call([]any{}, append(many, b)); !al.Is(e, al.Limit) || g != nil {
		t.Fatal(e)
	}
	big := window(0, 1, strings.Repeat("x", purgeWindowOutput))
	if g, e := purgeOverlappingWindows(t.Context(), al.Inputs{"candidates": []any{big}, "holdout": []any{}}); !al.Is(e, al.Limit) || g != nil {
		t.Fatal(e)
	}
	escaped := window(0, 1, strings.Repeat("\x00", purgeWindowOutput/6))
	if g, e := purgeOverlappingWindows(t.Context(), al.Inputs{"candidates": []any{escaped}, "holdout": []any{b}}); !al.Is(e, al.Limit) || g != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if g, e := purgeOverlappingWindows(ctx, al.Inputs{"candidates": many, "holdout": many}); !al.Is(e, al.Canceled) || g != nil {
		t.Fatal(e)
	}
}
