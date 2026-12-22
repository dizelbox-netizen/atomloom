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

func TestKaplanMeierExact(t *testing.T) {
	const name = "metrics.kaplan_meier_int@1.0.0"
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Records ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"observations": al.Records}) {
		t.Fatal("wrong survival atom descriptor")
	}
	obs := func(id string, tick int64, event bool) any { return al.Inputs{"id": id, "tick": tick, "event": event} }
	pt := func(tick, risk, events, censors int64, num, den string) any {
		return al.Inputs{"tick": tick, "at_risk": risk, "events": events, "censored": censors, "survival_num": num, "survival_den": den}
	}
	call := func(ctx context.Context, rows []any) (any, error) {
		return c.Invoke(ctx, name, al.Inputs{"observations": rows}, al.Limits{})
	}
	for _, tc := range []struct{ rows, want []any }{
		{[]any{}, []any{}},
		{[]any{obs("e", math.MaxInt64, false), obs("a", 0, true), obs("f", math.MaxInt64-1, false),
			obs("b", 0, false), obs("c", 9007199254740993, true), obs("d", 9007199254740993, true)},
			[]any{pt(0, 6, 1, 1, "5", "6"), pt(9007199254740993, 4, 2, 0, "5", "12"),
				pt(math.MaxInt64-1, 2, 0, 1, "5", "12"), pt(math.MaxInt64, 1, 0, 1, "5", "12")}},
		{[]any{obs("a", 3, false), obs("b", 3, false)}, []any{pt(3, 2, 0, 2, "1", "1")}},
		{[]any{obs("a", 0, true), obs("b", 0, true)}, []any{pt(0, 2, 2, 0, "0", "1")}},
		{[]any{obs("a", 1, true), obs("b", 2, false), obs("c", 3, true)},
			[]any{pt(1, 3, 1, 0, "2", "3"), pt(2, 2, 0, 1, "2", "3"), pt(3, 1, 1, 0, "0", "1")}},
	} {
		got, err := call(t.Context(), tc.rows)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %#v %v; want %#v", got, err, tc.want)
		}
		reversed := append([]any(nil), tc.rows...)
		if len(reversed) > 0 {
			for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
				reversed[i], reversed[j] = reversed[j], reversed[i]
			}
			permuted, err := call(t.Context(), reversed)
			if err != nil || !reflect.DeepEqual(permuted, got) {
				t.Fatalf("order affected result: %v", err)
			}
		}
	}
	check := func(ctx context.Context, rows []any, code al.Code) {
		t.Helper()
		got, err := call(ctx, rows)
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-cohort-marker") {
			t.Fatalf("expected atomic %s, got %#v %v", code, got, err)
		}
	}
	for _, bad := range []any{
		obs("dup", -1, false), obs("", 0, false), obs(".invalid", 1, false), obs("x"+strings.Repeat("a", 64), 1, false),
		al.Inputs{"id": "private-cohort-marker", "tick": int64(1), "event": nil},
		al.Inputs{"id": "private-cohort-marker", "tick": int64(1), "event": "false"},
		al.Inputs{"id": "private-cohort-marker", "tick": "1", "event": false},
		al.Inputs{"id": "private-cohort-marker", "tick": int64(1)},
		al.Inputs{"id": "private-cohort-marker", "tick": int64(1), "event": false, "extra": "not accepted"},
	} {
		check(t.Context(), []any{obs("dup", 1, true), bad}, al.Invalid)
	}
	check(t.Context(), []any{obs("dup", 1, true), obs("dup", 2, false)}, al.Invalid)
	large := make([]any, kaplanMeierMaxRows)
	for i := range large {
		large[i] = obs(fmt.Sprintf("test-%d", i), int64(i), i%2 == 0)
	}
	got, err := call(t.Context(), large)
	if err != nil || len(got.([]any)) != kaplanMeierMaxRows {
		t.Fatalf("max rows: %v", err)
	}
	check(t.Context(), append(large, obs("overflow", 0, false)), al.Limit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check(ctx, large, al.Canceled)
}
