package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSequenceReconciliation(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(n int64, p any) any { return al.Inputs{"sequence": n, "payload": p} }
	run := func(l, r []any, first, last, limit int64) (any, error) {
		return c.Invoke(t.Context(), "records.audit_sequence_reconciliation@1.0.0", al.Inputs{"left": l, "right": r, "first": first, "last": last, "witness_limit": limit}, al.Limits{})
	}
	left := []any{row(math.MaxInt64, []any{false, int64(0)}), row(0, al.Inputs{"value": nil}), row(-1, "left"), row(math.MinInt64, nil), row(4, al.Inputs{"v": int64(9007199254740993)})}
	right := []any{row(4, al.Inputs{"v": int64(9007199254740992)}), row(math.MinInt64, nil), row(1, "right"), row(0, al.Inputs{}), row(math.MaxInt64, []any{int64(0), false})}
	wit := func(n int64, status string) any { return al.Inputs{"sequence": n, "status": status} }
	want := al.Inputs{"same": int64(1), "changed": int64(3), "left_only": int64(1), "right_only": int64(1), "truncated": true,
		"witnesses": []any{wit(-1, "left_only"), wit(0, "changed"), wit(1, "right_only")}}
	got, err := run(left, right, math.MinInt64, math.MaxInt64, 3)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("comparison mismatch: %v / %v", got, err)
	}
	want["witnesses"] = []any{}
	got, err = run(left, right, math.MinInt64, math.MaxInt64, 0)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("zero witnesses must still count: %v / %v", got, err)
	}
	for _, tcase := range []struct {
		tail any
		code al.Code
	}{
		{row(4, nil), al.Conflict}, {al.Inputs{"sequence": int64(5)}, al.Invalid},
		{al.Inputs{"sequence": int64(5), "payload": nil, "extra": false}, al.Invalid},
		{row(5, strings.Repeat("a", sequenceReconBytes)), al.Limit},
		{al.Inputs{"sequence": false, "payload": nil}, al.Invalid},
	} {
		if got, err := run(left, append(right[:len(right):len(right)], tcase.tail), math.MinInt64, math.MaxInt64, 0); got != nil || !al.Is(err, tcase.code) {
			t.Fatalf("wrong late refusal: %v / %v", got, err)
		}
	}
	if got, err := run(left, right, -1, 1, 0); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("range refusal: %v / %v", got, err)
	}
	if got, err := run(left, right, math.MinInt64, math.MaxInt64, 65); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("witness cap: %v / %v", got, err)
	}
	rows := make([]any, sequenceReconRows+1)
	for i := range rows {
		rows[i] = row(int64(i), nil)
	}
	if got, err := run(rows[:sequenceReconRows], []any{}, 0, math.MaxInt64, 64); err != nil || len(got.(al.Inputs)["witnesses"].([]any)) != 64 {
		t.Fatalf("dense at cap: %v", err)
	}
	if got, err := run(rows, []any{}, 0, math.MaxInt64, 64); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("over row cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := auditSequenceReconciliation(ctx, al.Inputs{"left": left, "right": right, "first": int64(-1), "last": int64(1), "witness_limit": int64(0)}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("canceled: %v / %v", got, err)
	}
}
