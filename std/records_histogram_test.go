package std

import (
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHistogramExactEdges(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(edges, rows []any) (any, error) {
		return c.Invoke(t.Context(), "records.histogram_int@1.0.0", al.Inputs{"field": "n", "edges": edges, "rows": rows}, al.Limits{})
	}
	row := func(n int64) any { return al.Inputs{"n": n} }
	bin := func(lo, hi, n int64) any { return al.Inputs{"from": lo, "until": hi, "count": n} }
	edges := []any{int64(math.MinInt64 + 1), int64(0), int64(5), int64(math.MaxInt64)}
	data := []any{row(math.MinInt64), row(math.MinInt64 + 1), row(-1), row(0), row(5), row(math.MaxInt64)}
	want := al.Inputs{"below": int64(1), "at_or_above": int64(1), "total": int64(6),
		"bins": []any{bin(math.MinInt64+1, 0, 2), bin(0, 5, 1), bin(5, math.MaxInt64, 1)}}
	if got, err := run(edges, data); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v / %v", got, err)
	}
	for _, malformed := range [][]any{{int64(8), int64(8)}, {int64(9), int64(1)}, {"0", int64(7)}, {int64(1)}} {
		if got, err := run(malformed, data); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("bad edge %v accepted: %v %v", malformed, got, err)
		}
	}
	if got, err := run(edges, []any{row(0), al.Inputs{"n": nil}}); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("bad row accepted: %v %v", got, err)
	}
	if got, err := run(make([]any, 130), data); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("too many edges accepted: %v %v", got, err)
	}
}
