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

func TestRecordGroupStatsAtoms(t *testing.T) {
	var r al.Registry
	if e := registerRecordGroupStats(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op, key, field string, rows []any, p int64) (any, error) {
		in := al.Inputs{"rows": rows, "key": key, "field": field}
		if op == "group_percentile_int" {
			in["percentile"] = p
		}
		return c.Invoke(context.Background(), "records."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	row := func(g, n any) al.Inputs { return al.Inputs{"group": g, "latency": n} }
	stats := func(g any, n, sum, min, max int64) al.Inputs {
		return al.Inputs{"key": g, "count": n, "sum": sum, "min": min, "max": max}
	}
	pct := func(g any, n, p int64) al.Inputs { return al.Inputs{"key": g, "count": n, "p": p} }
	const max = int64(math.MaxInt64)
	input := []any{row("1", max), row(int64(1), int64(-5)), row(nil, int64(7)), row("1", int64(1)), row(false, int64(4)), row("1", int64(-1)), row(int64(1), int64(9))}
	tooManyGroups := make([]any, recordGroupCount+1)
	for i := range tooManyGroups {
		tooManyGroups[i] = row(int64(i), int64(1))
	}
	tooManyRows := make([]any, recordGroupRows+1)
	for i := range tooManyRows {
		tooManyRows[i] = row("one", int64(1))
	}
	wideOutput := make([]any, recordGroupCount)
	for i := range wideOutput {
		wideOutput[i] = row(fmt.Sprintf("%04d", i)+strings.Repeat("x", 250), int64(1))
	}
	for _, tc := range []struct {
		op, key, field string
		rows           []any
		p              int64
		want           []any
		code           al.Code
	}{
		{"group_stats_int", "group", "latency", input, 0, []any{stats("1", 3, max, -1, max), stats(int64(1), 2, 4, -5, 9), stats(nil, 1, 7, 7, 7), stats(false, 1, 4, 4, 4)}, ""},
		{"group_percentile_int", "group", "latency", input, 50, []any{pct("1", 3, 1), pct(int64(1), 2, -5), pct(nil, 1, 7), pct(false, 1, 4)}, ""},
		{"group_percentile_int", "group", "latency", input, 100, []any{pct("1", 3, max), pct(int64(1), 2, 9), pct(nil, 1, 7), pct(false, 1, 4)}, ""},
		{"group_percentile_int", "group", "latency", []any{row("x", max), row("x", max)}, 100, []any{pct("x", 2, max)}, ""},
		{"group_stats_int", "group", "latency", []any{row("x", max), row("x", int64(1))}, 0, nil, al.Invalid},
		{"group_stats_int", "group", "latency", []any{row("x", int64(math.MinInt64)), row("x", int64(-1))}, 0, nil, al.Invalid},
		{"group_stats_int", "group", "latency", []any{}, 0, []any{}, ""},
		{"group_percentile_int", "group", "latency", []any{}, 1, []any{}, ""},
		{"group_percentile_int", "group", "latency", []any{}, 101, nil, al.Invalid},
		{"group_stats_int", "", "latency", []any{}, 0, nil, al.Invalid},
		{"group_stats_int", "group", "latency", []any{al.Inputs{"latency": int64(9)}}, 0, nil, al.Invalid},
		{"group_stats_int", "group", "latency", []any{row([]any{}, int64(3))}, 0, nil, al.Invalid},
		{"group_stats_int", "group", "latency", []any{row("x", "8")}, 0, nil, al.Invalid},
		{"group_stats_int", "group", "latency", tooManyGroups, 0, nil, al.Limit},
		{"group_stats_int", "group", "latency", tooManyRows, 0, nil, al.Limit},
		{"group_stats_int", "group", "latency", wideOutput, 0, nil, al.Limit},
	} {
		got, e := call(tc.op, tc.key, tc.field, tc.rows, tc.p)
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s wanted %s got %T %v", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s wanted %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	if input[0].(al.Inputs)["latency"] != max || input[3].(al.Inputs)["latency"] != int64(1) {
		t.Fatal("input mutated")
	}
}
