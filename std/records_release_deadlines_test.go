package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestReleaseDeadlineAudit(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(k string, o, s, d int64) any { return al.Inputs{"key": k, "observed": o, "opens": s, "due": d} }
	receipt := func(k string, o, a int64) any { return al.Inputs{"key": k, "observed": o, "available": a} }
	run := func(e, r []any, cut int64) (any, error) {
		return c.Invoke(t.Context(), "records.audit_release_deadlines_int@1.0.0", al.Inputs{"expected": e, "receipts": r, "cutoff": cut}, al.Limits{})
	}
	expected := []any{row("early", math.MinInt64, 0, math.MaxInt64), row("ontime", 0, 6, 8), row("late", 0, 3, 5),
		row("pending", 0, 6, 10), row("missing", 0, 0, 9), row("ontime", 1, 4, 7)}
	receipts := []any{receipt("ontime", 0, 9), receipt("missing", 0, 11), receipt("ontime", 0, 8),
		receipt("late", 0, 6), receipt("early", math.MinInt64, math.MinInt64), receipt("ontime", 1, 4)}
	rec := func(k string, o, s, d int64, f, offset any, status string) any {
		return al.Inputs{"key": k, "observed": o,
			"opens": s, "due": d, "first_available": f, "offset_from_due": offset, "status": status}
	}
	want := []any{rec("early", math.MinInt64, 0, math.MaxInt64, int64(math.MinInt64), "-18446744073709551615", "early"),
		rec("ontime", 0, 6, 8, int64(8), "0", "on_time"), rec("late", 0, 3, 5, int64(6), "1", "late"),
		rec("pending", 0, 6, 10, nil, nil, "pending"), rec("missing", 0, 0, 9, nil, nil, "missing_as_of"),
		rec("ontime", 1, 4, 7, int64(4), "-3", "on_time")}
	if got, err := run(expected, receipts, 9); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong deadline report: %v / %v", got, err)
	}
	var reverse []any
	for i := len(receipts) - 1; i >= 0; i-- {
		reverse = append(reverse, receipts[i])
	}
	if got, err := run(expected, reverse, 9); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("receipt array reordering: %v / %v", got, err)
	}
	for _, tcase := range []struct {
		tail any
		code al.Code
	}{
		{receipts[1], al.Conflict}, {receipt("unknown", 0, 100), al.Invalid},
		{receipt("ontime", 1, 0), al.Invalid}, {al.Inputs{"key": "ontime", "observed": int64(0), "available": false}, al.Invalid},
	} {
		if got, err := run(expected, append(receipts[:len(receipts):len(receipts)], tcase.tail), 9); got != nil || !al.Is(err, tcase.code) {
			t.Fatalf("invalid receipt: %v / %v", got, err)
		}
	}
	if got, err := run(append(expected[:len(expected):len(expected)], row("future", 30, 29, 31)), receipts, 9); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("invalid future schedule: %v / %v", got, err)
	}
	dense := make([]any, releaseDeadlineExpectedCap+1)
	for i := range dense {
		dense[i] = row(fmt.Sprintf("k%d", i), 0, 0, 0)
	}
	if got, err := run(dense[:releaseDeadlineExpectedCap], []any{}, 0); err != nil || len(got.([]any)) != releaseDeadlineExpectedCap {
		t.Fatalf("at schedule cap: %v", err)
	}
	if got, err := run(dense, []any{}, 0); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("above schedule cap: %v / %v", got, err)
	}
	if releaseDeadlineDelta(math.MaxInt64, math.MinInt64) != "18446744073709551615" {
		t.Fatal("full positive signed span")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := auditReleaseDeadlines(ctx, al.Inputs{"expected": expected, "receipts": receipts, "cutoff": int64(9)}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v / %v", got, err)
	}
}
