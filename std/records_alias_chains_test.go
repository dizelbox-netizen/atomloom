package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAliasChainResolution(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(rows []any) (any, error) {
		return c.Invoke(t.Context(), "records.resolve_alias_chains@1.0.0", al.Inputs{"aliases": rows}, al.Limits{})
	}
	pair := func(from, to any) al.Inputs { return al.Inputs{"from": from, "to": to} }
	expected := func(from, to any, hops int64) al.Inputs {
		return al.Inputs{"from": from, "to": to, "hops": hops}
	}
	rows := []any{pair("001", "006"), pair(int64(1), int64(math.MinInt64)), pair("006", "актив"), pair("старый", "006"), pair(int64(math.MinInt64), int64(math.MaxInt64))}
	want := []any{expected("001", "актив", 2), expected(int64(1), int64(math.MaxInt64), 2), expected("006", "актив", 1), expected("старый", "актив", 2), expected(int64(math.MinInt64), int64(math.MaxInt64), 1)}
	if got, err := run(rows); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected resolution: %v / %v", got, err)
	}
	if got, err := run([]any{}); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("unexpected empty result: %v / %v", got, err)
	}
	for _, item := range []struct {
		tail []any
		code al.Code
	}{
		{[]any{pair("x", "y"), pair("y", "x")}, al.Conflict},
		{[]any{pair("x", "x")}, al.Conflict},
		{[]any{pair("001", "006")}, al.Conflict},
		{[]any{pair("x", nil)}, al.Invalid},
		{[]any{pair(true, "x")}, al.Invalid},
		{[]any{pair("", "x")}, al.Invalid},
		{[]any{al.Inputs{"from": "x", "to": "y", "more": false}}, al.Invalid},
		{[]any{pair("x", strings.Repeat("é", 65))}, al.Limit},
	} {
		if got, err := run(append(rows[:len(rows):len(rows)], item.tail...)); got != nil || !al.Is(err, item.code) {
			t.Fatalf("wrong typed refusal: %v / %v", got, err)
		}
	}
	long := make([]any, aliasChainMaxRows+1)
	for i := range long {
		long[i] = pair(int64(i), int64(i+1))
	}
	if got, err := run(long[:aliasChainMaxRows]); err != nil || !reflect.DeepEqual(got.([]any)[0], expected(int64(0), int64(aliasChainMaxRows), aliasChainMaxRows)) {
		t.Fatalf("wrong max chain: %v", err)
	}
	if got, err := run(long); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("over cap not refused: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := resolveAliasChains(ctx, al.Inputs{"aliases": rows}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("canceled resolver: %v / %v", got, err)
	}
}
