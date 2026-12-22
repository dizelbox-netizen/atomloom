package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestFreshnessSeparatesExpiredFromNeverObserved(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(time, value int64) al.Inputs { return al.Inputs{"time": time, "value": value} }
	in := al.Inputs{"start": int64(0), "end": int64(12), "max_age": int64(3), "samples": []any{row(2, 17), row(8, 22), row(9, 23), row(12, 999)}}
	segment := func(start, end int64, state string, time, value any) al.Inputs {
		return al.Inputs{"start": start, "end": end, "state": state, "sample_time": time, "value": value}
	}
	want := []any{
		segment(0, 2, "unobserved", nil, nil), segment(2, 5, "fresh", int64(2), int64(17)),
		segment(5, 8, "stale", nil, nil), segment(8, 9, "fresh", int64(8), int64(22)), segment(9, 12, "fresh", int64(9), int64(23)),
	}
	native := func(name string) (any, error) { return c.Invoke(context.Background(), name+"@1.0.0", in, al.Limits{}) }
	got, err := native("metrics.freshness_profile_int")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("timeline: %#v %v", got, err)
	}
	got, err = native("metrics.freshness_summary")
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"fresh_ticks": "7", "stale_ticks": "3", "unobserved_ticks": "2"}) {
		t.Fatalf("summary: %#v %v", got, err)
	}
	in["start"], in["end"] = int64(6), int64(8)
	got, err = native("metrics.freshness_profile_int")
	if err != nil || !reflect.DeepEqual(got, []any{segment(6, 8, "stale", nil, nil)}) {
		t.Fatalf("preceding record expiration: %#v %v", got, err)
	}
	in["samples"] = []any{row(9, 1), row(9, 2)}
	if got, err = native("metrics.freshness_summary"); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("duplicate future timestamps accepted: %#v %v", got, err)
	}
}

func TestFreshnessUsesExactDurationAndSaturatesExpiry(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const lo, hi = int64(math.MinInt64), int64(math.MaxInt64)
	in := al.Inputs{"start": lo, "end": hi, "max_age": int64(10), "samples": []any{}}
	call := func() (any, error) {
		return c.Invoke(context.Background(), "metrics.freshness_summary@1.0.0", in, al.Limits{})
	}
	got, err := call()
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"fresh_ticks": "0", "stale_ticks": "0", "unobserved_ticks": "18446744073709551615"}) {
		t.Fatalf("unobserved full range: %#v %v", got, err)
	}
	in["samples"] = []any{al.Inputs{"time": hi - 3, "value": lo}}
	got, err = call()
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"fresh_ticks": "3", "stale_ticks": "0", "unobserved_ticks": "18446744073709551612"}) {
		t.Fatalf("expiry saturation: %#v %v", got, err)
	}
	in["max_age"] = int64(0)
	if got, err = call(); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("zero max age: %#v %v", got, err)
	}
}
