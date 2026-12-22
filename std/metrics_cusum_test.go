package std_test

import (
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestMetricsCUSUMFirstSignal(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	invoke := func(rows []any, target, allowance, threshold int64) (any, error) {
		return c.Invoke(t.Context(), "metrics.cusum_first_signal_int@1.0.0", al.Inputs{
			"samples": rows, "target": target, "allowance": allowance, "threshold": threshold,
		}, al.Limits{})
	}
	row := func(at, v int64) al.Inputs { return al.Inputs{"at": at, "value": v} }
	signal := func(dir string, at, index int64) al.Inputs {
		return al.Inputs{"signal": al.Inputs{"direction": dir, "at": at, "index": index}}
	}
	none := al.Inputs{"signal": nil}
	for _, tc := range []struct {
		name         string
		rows         []any
		target, k, h int64
		want         al.Inputs
	}{
		{"up-equality", []any{row(1, 12), row(4, 13), row(7, 12)}, 10, 1, 4, signal("up", 7, 2)},
		{"down-equality", []any{row(-10, 8), row(-3, 7), row(2, 8)}, 10, 1, 4, signal("down", 2, 2)},
		{"reset-noise", []any{row(1, 13), row(2, 8), row(3, 13), row(4, 8)}, 10, 1, 3, none},
		{"both-directions-earliest", []any{row(1, 12), row(4, 7), row(8, 30)}, 10, 0, 3, signal("down", 4, 1)},
		{"positive-extreme", []any{row(math.MinInt64, math.MaxInt64)}, math.MinInt64, math.MaxInt64, math.MaxInt64, signal("up", math.MinInt64, 0)},
		{"negative-extreme", []any{row(math.MaxInt64, math.MinInt64)}, math.MaxInt64, math.MaxInt64, math.MaxInt64, signal("down", math.MaxInt64, 0)},
		{"wide-score", []any{row(0, math.MaxInt64-1), row(1, math.MaxInt64-1)}, 0, 0, math.MaxInt64, signal("up", 1, 1)},
		{"neutral-signed-ticks", []any{row(math.MinInt64, 10), row(math.MaxInt64, 10)}, 10, 0, 1, none},
		{"empty", []any{}, 10, 0, 1, none},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := invoke(tc.rows, tc.target, tc.k, tc.h)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("wrong first signal: %v %v", got, err)
			}
		})
	}
	many := make([]any, 16385)
	for i := range many {
		many[i] = row(int64(i), 1)
	}
	for _, tc := range []struct {
		rows []any
		k, h int64
		code al.Code
	}{
		{[]any{row(1, 12), row(1, 12)}, 0, 1, al.Invalid},
		{[]any{row(1, 12), row(0, 12)}, 0, 1, al.Invalid},
		{[]any{row(1, 12), al.Inputs{"at": int64(2), "value": "never-echo"}}, 0, 1, al.Invalid},
		{[]any{row(1, 12), al.Inputs{"at": int64(2), "value": int64(1), "other": nil}}, 0, 1, al.Invalid},
		{[]any{}, -1, 1, al.Invalid},
		{[]any{}, 0, 0, al.Invalid},
		{many, 0, 1, al.Limit},
	} {
		got, err := invoke(tc.rows, 10, tc.k, tc.h)
		if got != nil || !al.Is(err, tc.code) {
			t.Fatal("malformed/surplus tail was not refused", tc.code, err)
		}
	}
}
