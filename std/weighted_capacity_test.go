package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func weightedCapacityTestCompiler(t *testing.T) al.Compiler {
	t.Helper()
	var r al.Registry
	if e := registerWeightedCapacity(&r); e != nil {
		t.Fatal(e)
	}
	return al.Compiler{Atoms: r.Snapshot()}
}

func wcWindow(start, end int64) al.Inputs { return al.Inputs{"start": start, "end": end} }
func wcDemand(start, end, units int64) al.Inputs {
	return al.Inputs{"start": start, "end": end, "units": units}
}
func wcSpan(start, end, demand int64) al.Inputs {
	return al.Inputs{"start": start, "end": end, "demand": demand}
}

func TestWeightedCapacityGapsClippingAndEquality(t *testing.T) {
	ctx := context.Background()
	c := weightedCapacityTestCompiler(t)
	// Synthetic loading slots competing for shared warehouse handling units.
	w := wcWindow(0, 10)
	r := []any{wcDemand(7, 12, 1), wcDemand(3, 5, 2), wcDemand(-3, 3, 2), wcDemand(1, 5, 4),
		wcDemand(10, 16, 99), wcDemand(-3, 0, 99), wcDemand(3, 9, 0)}
	in := al.Inputs{"window": w, "demands": r}
	got, e := c.Invoke(ctx, "time.weighted_overlap_profile@1.0.0", in, al.Limits{})
	want := []any{wcSpan(0, 1, 2), wcSpan(1, 5, 6), wcSpan(5, 7, 0), wcSpan(7, 10, 1)}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("profile %#v %v", got, e)
	}
	in["capacity"] = int64(2)
	got, e = c.Invoke(ctx, "time.capacity_violations@1.0.0", in, al.Limits{})
	want = []any{al.Inputs{"start": int64(1), "end": int64(5), "demand": int64(6), "capacity": int64(2), "excess": int64(4)}}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("violations %#v %v", got, e)
	}
	in["capacity"] = int64(6)
	got, e = c.Invoke(ctx, "time.capacity_violations@1.0.0", in, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("equality counted as excess %#v %v", got, e)
	}
}

func TestWeightedCapacityExactEndpointsAndOverflow(t *testing.T) {
	ctx := context.Background()
	c := weightedCapacityTestCompiler(t)
	const lo, hi = int64(math.MinInt64), int64(math.MaxInt64)
	w := wcWindow(lo, hi)
	for _, intervals := range [][]any{
		{wcDemand(0, hi, hi), wcDemand(lo, 0, hi)}, // a MaxInt64 ending and starting together
		{wcDemand(lo, 0, hi), wcDemand(0, hi, hi)},
	} {
		got, e := c.Invoke(ctx, "time.weighted_overlap_profile@1.0.0", al.Inputs{"window": w, "demands": intervals}, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, []any{wcSpan(lo, hi, hi)}) {
			t.Fatalf("exact coincident switch %#v %v", got, e)
		}
	}
	got, e := c.Invoke(ctx, "time.weighted_overlap_profile@1.0.0", al.Inputs{"window": w, "demands": []any{}}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, []any{wcSpan(lo, hi, 0)}) {
		t.Fatalf("empty full signed window %#v %v", got, e)
	}
	for _, name := range []string{"time.weighted_overlap_profile", "time.capacity_violations"} {
		in := al.Inputs{"window": w, "demands": []any{wcDemand(lo, 1, hi), wcDemand(0, hi, 1)}}
		if name == "time.capacity_violations" {
			in["capacity"] = int64(hi)
		}
		got, e = c.Invoke(ctx, name+"@1.0.0", in, al.Limits{})
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("simultaneous int64 overflow %T %v", got, e)
		}
	}
}

func TestWeightedCapacityBoundsAndMalformedInputs(t *testing.T) {
	ctx := context.Background()
	c := weightedCapacityTestCompiler(t)
	for _, in := range []al.Inputs{
		{"window": wcWindow(1, 1), "demands": []any{}},
		{"window": wcWindow(0, 2), "demands": []any{wcDemand(10, 12, -1)}},
		{"window": wcWindow(0, 2), "demands": []any{wcDemand(1, 1, 1)}},
		{"window": wcWindow(0, 2), "demands": []any{al.Inputs{"start": int64(0), "end": int64(1), "units": "1"}}},
		{"window": wcWindow(0, 2), "demands": []any{al.Inputs{"start": int64(0), "end": int64(1), "units": int64(1), "extra": nil}}},
	} {
		if got, e := c.Invoke(ctx, "time.weighted_overlap_profile@1.0.0", in, al.Limits{}); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("invalid demand got %T %v", got, e)
		}
	}
	if out, e := c.Invoke(ctx, "time.capacity_violations@1.0.0", al.Inputs{"window": wcWindow(0, 2), "demands": []any{}, "capacity": int64(-1)}, al.Limits{}); out != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("negative capacity %T %v", out, e)
	}
	rows := make([]any, weightedCapacityMaxDemands+1)
	for i := range rows {
		rows[i] = wcDemand(int64(2*i+1), int64(2*i+2), 1)
	}
	in := al.Inputs{"window": wcWindow(0, 8193), "demands": rows[:weightedCapacityMaxDemands]}
	got, e := c.Invoke(ctx, "time.weighted_overlap_profile@1.0.0", in, al.Limits{})
	if out, ok := got.([]any); e != nil || !ok || len(out) != weightedCapacityMaxSegments {
		t.Fatalf("maximum segment boundary %T %v", got, e)
	}
	in["demands"] = rows
	if got, e = c.Invoke(ctx, "time.weighted_overlap_profile@1.0.0", in, al.Limits{}); got != nil || !al.Is(e, al.Limit) {
		t.Fatalf("demand count limit %T %v", got, e)
	}
}
