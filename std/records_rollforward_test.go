package std

import (
	"context"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestRecordsRollforward(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	snap := func(k string, b int64) any { return al.Inputs{"key": k, "balance": b} }
	move := func(id, k string, d int64) any { return al.Inputs{"id": id, "key": k, "delta": d} }
	run := func(o, m, z []any) (any, error) {
		return c.Invoke(t.Context(), "records.audit_rollforward_int@1.0.0", al.Inputs{"opening": o, "movements": m, "closing": z}, al.Limits{})
	}
	a, b, c1, d, e, f := "0007", "overflow", "no-ending", "movement-only", "new", "idle"
	o := []any{snap(a, 7), snap(b, math.MaxInt64), snap(c1, 0), snap(f, 0)}
	m := []any{move("m1", a, -4), move("m2", b, math.MaxInt64), move("m3", d, 0), move("m4", b, math.MaxInt64)}
	z := []any{snap(b, math.MinInt64), snap(e, 0), snap(a, 3), snap(f, 0)}
	rec := func(k string, o, z any, n int64, net string, exp, diff any, s string) any {
		return al.Inputs{
			"key": k, "opening_balance": o, "closing_balance": z, "movement_count": n, "movement_total": net, "expected_closing": exp, "difference": diff, "status": s}
	}
	want := []any{rec(a, int64(7), int64(3), 1, "-4", "3", "0", "agrees"),
		rec(b, int64(math.MaxInt64), int64(math.MinInt64), 2, "18446744073709551614", "27670116110564327421", "-36893488147419103229", "disagrees"),
		rec(c1, int64(0), nil, 0, "0", "0", nil, "missing_closing"),
		rec(f, int64(0), int64(0), 0, "0", "0", "0", "agrees"),
		rec(d, nil, nil, 1, "0", nil, nil, "missing_both"),
		rec(e, nil, int64(0), 0, "0", nil, nil, "missing_opening")}
	if got, err := run(o, m, z); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong full report: %v / %v", got, err)
	}
	if got, err := run([]any{}, []any{}, []any{}); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("wrong empty: %v / %v", got, err)
	}
	for _, tcase := range []struct {
		tail any
		code al.Code
	}{
		{snap(b, 0), al.Conflict}, {snap(strings.Repeat("é", 65), 0), al.Limit},
		{al.Inputs{"key": "extra", "balance": int64(0), "x": nil}, al.Invalid},
		{al.Inputs{"key": "null", "balance": nil}, al.Invalid},
	} {
		if got, err := run(o, m, append(z[:len(z):len(z)], tcase.tail)); got != nil || !al.Is(err, tcase.code) {
			t.Fatalf("wrong late refusal: %v / %v", got, err)
		}
	}
	if got, err := run(o, append(m[:len(m):len(m)], move("m1", "other", 0)), z); got != nil || !al.Is(err, al.Conflict) {
		t.Fatalf("duplicate movement ID: %v / %v", got, err)
	}
	wide := make([]any, rollforwardKeyCap+1)
	for i := range wide {
		wide[i] = move(fmt.Sprint(i), fmt.Sprintf("key%d", i), 0)
	}
	if got, err := run([]any{}, wide[:rollforwardKeyCap], []any{}); err != nil || len(got.([]any)) != rollforwardKeyCap {
		t.Fatalf("at key cap: %v", err)
	}
	if got, err := run([]any{}, wide, []any{}); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("over key cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := auditRollforward(ctx, al.Inputs{"opening": o, "movements": m, "closing": z}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("wrong cancel: %v / %v", got, err)
	}
}
