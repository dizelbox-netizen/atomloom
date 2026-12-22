package std

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestIntegerSeriesRecords(t *testing.T) {
	var r al.Registry
	if e := registerIntegerSeries(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, tc := range []struct {
		start, step, count int64
		seq                []int64
		code               al.Code
	}{
		{2, 3, 3, []int64{2, 5, 8}, ""},
		{1, -2, 3, []int64{1, -1, -3}, ""},
		{math.MinInt64, 0, 2, []int64{math.MinInt64, math.MinInt64}, ""},
		{math.MaxInt64, 1, 1, []int64{math.MaxInt64}, ""},
		{math.MaxInt64, math.MinInt64, 2, []int64{math.MaxInt64, -1}, ""},
		{math.MinInt64, math.MinInt64, 0, []int64{}, ""},
		{math.MaxInt64, 1, 2, nil, al.Invalid},
		{-1, math.MinInt64, 2, nil, al.Invalid},
		{1, 1, -1, nil, al.Invalid},
		{1, 1, integerSeriesMaxCount + 1, nil, al.Limit},
	} {
		value, e := c.Invoke(context.Background(), "integer.series_records@1.0.0", al.Inputs{"start": tc.start, "step": tc.step, "count": tc.count}, al.Limits{})
		if tc.code != "" {
			if value != nil || !al.Is(e, tc.code) {
				t.Fatalf("%+v: got %v %v", tc, value, e)
			}
			continue
		}
		want := make([]any, len(tc.seq))
		for i, x := range tc.seq {
			want[i] = al.Inputs{"id": strconv.Itoa(i), "index": int64(i), "value": x}
		}
		if e != nil || !reflect.DeepEqual(want, value) {
			t.Fatalf("%+v: got %v %v", tc, value, e)
		}
	}
}
