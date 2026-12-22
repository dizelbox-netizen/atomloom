package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestOrderedQuantityMatchExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(supply, demand []any) (any, error) {
		return c.Invoke(t.Context(), "records.match_ordered_quantities_int@1.0.0",
			al.Inputs{"supply": supply, "demand": demand}, al.Limits{})
	}
	row := func(id, key string, q int64) al.Inputs {
		return al.Inputs{"id": id, "key": key, "quantity": q}
	}
	match := func(key, supply, demand string, q int64) al.Inputs {
		return al.Inputs{"key": key, "supply_id": supply, "demand_id": demand, "quantity": q}
	}
	empty := []any{}
	for _, tc := range []struct {
		supply, demand, matches, surplus, shortage []any
	}{
		{[]any{row("s1", "A", 3), row("s2", "B", 7), row("s3", "A", 5), row("s4", "C", 2)},
			[]any{row("d1", "A", 4), row("d2", "B", 3), row("d3", "A", 2), row("d4", "D", 1), row("d5", "A", 4)},
			[]any{match("A", "s1", "d1", 3), match("A", "s3", "d1", 1), match("B", "s2", "d2", 3),
				match("A", "s3", "d3", 2), match("A", "s3", "d5", 2)},
			[]any{row("s2", "B", 4), row("s4", "C", 2)}, []any{row("d4", "D", 1), row("d5", "A", 2)}},
		{[]any{row("same", "A", math.MaxInt64), row("s2", "A", math.MaxInt64)},
			[]any{row("same", "A", math.MaxInt64-1), row("d2", "A", math.MaxInt64)},
			[]any{match("A", "same", "same", math.MaxInt64-1), match("A", "same", "d2", 1), match("A", "s2", "d2", math.MaxInt64-1)},
			[]any{row("s2", "A", 1)}, empty},
		{empty, empty, empty, empty, empty},
		{empty, []any{row("x", "A", 1)}, empty, empty, []any{row("x", "A", 1)}},
	} {
		v, e := invoke(tc.supply, tc.demand)
		want := al.Inputs{"matches": tc.matches, "supply_remaining": tc.surplus, "demand_remaining": tc.shortage}
		if e != nil || !reflect.DeepEqual(v, want) {
			t.Fatalf("want %v, got %v (%v)", want, v, e)
		}
	}
	supplyMax, demandMax := make([]any, 128), make([]any, 128)
	for i := range supplyMax {
		supplyMax[i] = row(fmt.Sprintf("s%d", i), "A", 128)
		q := int64(129)
		if i == 127 {
			q = 1
		}
		demandMax[i] = row(fmt.Sprintf("d%d", i), "A", q)
	}
	if v, e := invoke(supplyMax, demandMax); e != nil || len(v.(al.Inputs)["matches"].([]any)) != 255 || len(v.(al.Inputs)["supply_remaining"].([]any)) != 0 || len(v.(al.Inputs)["demand_remaining"].([]any)) != 0 {
		t.Fatalf("exact matching cap or residual mismatch: %v", e)
	}
	many := make([]any, 129)
	for i := range many {
		many[i] = row("x", "A", 1)
	}
	for _, tc := range []struct {
		demand []any
		code   al.Code
	}{
		{many, al.Limit},
		{[]any{row("x", strings.Repeat("a", 129), 1)}, al.Limit},
		{[]any{row("x", "A", 1), row("x", "B", 2)}, al.Invalid},
		{[]any{row("x", "A", 1), row("tail", "A", 0)}, al.Invalid},
		{[]any{al.Inputs{"id": "x", "key": "A", "quantity": true}}, al.Invalid},
		{[]any{al.Inputs{"id": "x", "key": "A", "quantity": int64(1), "extra": true}}, al.Invalid},
	} {
		v, e := invoke([]any{row("s", "A", 4)}, tc.demand)
		if v != nil || !al.Is(e, tc.code) {
			t.Fatalf("want no result and %s, got %v (%v)", tc.code, v, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v, e := matchOrderedQuantities(ctx, nil); v != nil || !al.Is(e, al.Canceled) {
		t.Fatal("canceled matcher did not fail closed")
	}
}
