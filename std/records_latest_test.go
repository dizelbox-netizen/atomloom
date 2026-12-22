package std

import (
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestLatestRecordsUsesExactUniqueMaximum(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(data []any) (any, error) {
		t.Helper()
		return c.Invoke(t.Context(), "records.latest_by@1.0.0", al.Inputs{"rows": data, "key": "id", "revision": "version"}, al.Limits{})
	}
	makeRow := func(id any, n int64, status string) al.Inputs {
		return al.Inputs{"id": id, "version": n, "status": status}
	}
	a0, a1 := makeRow("A", math.MinInt64, "hidden"), makeRow("A", math.MaxInt64, "active")
	b, typed := makeRow(int64(1), -5, "down"), makeRow("1", 0, "up")
	for _, input := range [][]any{{a0, b, a0, typed, a1, a0}, {a1, b, a0, typed, a0}} {
		got, err := run(input)
		if err != nil || !reflect.DeepEqual(got, []any{a1, b, typed}) {
			t.Fatal(got, err)
		}
	}
	got, err := run([]any{})
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{a1, a1}, al.Conflict},
		{[]any{a1, a0, makeRow("A", math.MaxInt64, "unknown")}, al.Conflict},
		{[]any{al.Inputs{"id": nil, "version": int64(7)}}, al.Invalid},
		{[]any{al.Inputs{"id": "A", "version": "7"}}, al.Invalid},
		{[]any{makeRow(strings.Repeat("a", 129), 1, "x")}, al.Limit},
	} {
		if got, e := run(tc.rows); !al.Is(e, tc.code) || got != nil {
			t.Fatalf("expected %s, got %v %v", tc.code, got, e)
		}
	}
}
