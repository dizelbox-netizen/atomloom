package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestBucketRegularEdgesInt(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(name string, a, b int64, list ...any) (any, error) {
		return c.Invoke(context.Background(), name+"@1.0.0", al.Inputs{"start": a, "end": b, "step": int64(2), "width": int64(4), "samples": list}, al.Limits{})
	}
	sample := func(at, value int64) al.Inputs { return al.Inputs{"time": at, "value": value} }
	const edges = "metrics.bucket_regular_edges_int"
	const sums = "metrics.bucket_regular_int"
	for _, a := range []int64{math.MinInt64, math.MaxInt64 - 4} {
		v, e := call(edges, a, a+4, sample(a+2, math.MaxInt64-1), sample(a, math.MaxInt64))
		wanted := []any{al.Inputs{"start": a, "end": a + 4, "status": "complete", "expected": int64(2), "observed": int64(2),
			"stats": al.Inputs{"first": int64(math.MaxInt64), "last": int64(math.MaxInt64 - 1), "min": int64(math.MaxInt64 - 1), "max": int64(math.MaxInt64)}}}
		if e != nil || !reflect.DeepEqual(v, wanted) {
			t.Fatal(v, e, wanted)
		}
		if v, e := call(sums, a, a+4, sample(a+2, math.MaxInt64-1), sample(a, math.MaxInt64)); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	v, e := call(edges, 0, 7, sample(4, 3), sample(6, 4), sample(0, 5))
	wanted := []any{
		al.Inputs{"start": int64(0), "end": int64(4), "status": "gap", "expected": int64(2), "observed": int64(1), "stats": nil},
		al.Inputs{"start": int64(4), "end": int64(7), "status": "partial", "expected": int64(2), "observed": int64(2), "stats": nil},
	}
	if e != nil || !reflect.DeepEqual(v, wanted) {
		t.Fatal(v, e, wanted)
	}
	if v, e := call(edges, 0, 4, sample(2, 1), sample(2, 2)); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	if v, e := call(edges, 0, 4, sample(1, 1)); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}
