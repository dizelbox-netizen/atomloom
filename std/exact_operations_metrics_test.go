package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactOperationsMetrics(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-operations-metrics/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	sample, want := read("input.json"), read("expected.json")
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, x := range []struct {
		name, atom string
		keys       []string
	}{
		{"budget", "request_error_budget_exact", []string{"total", "failed", "target_basis_points"}},
		{"apdex", "apdex_exact_int", []string{"samples", "satisfied_max", "tolerated_max"}},
		{"bounds", "rank_bucket_bounds_int", []string{"buckets", "rank"}},
		{"concurrency", "weighted_concurrency_duration_histogram_int", []string{"intervals"}},
		{"retries", "retry_amplification_exact", []string{"attempts"}},
		{"deadlines", "audit_deadline_outcomes_int", []string{"rows", "as_of"}},
	} {
		t.Run(x.atom, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range x.keys {
				in[k] = sample[k]
			}
			run := func(ctx context.Context) (any, error) {
				return c.Invoke(ctx, "metrics."+x.atom+"@1.0.0", in, al.Limits{Steps: 2, Bytes: 2 << 20})
			}
			v, e := run(t.Context())
			a, ae := json.Marshal(v)
			b, be := json.Marshal(want[x.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := run(ctx); v != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("canceled: %v %v", v, e)
			}
		})
	}
}

func TestWeightedConcurrencyRejectsZeroUnits(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	in := al.Inputs{"intervals": []any{al.Inputs{"start": int64(0), "end": int64(1), "units": int64(0)}}}
	if got, e := c.Invoke(t.Context(), "metrics.weighted_concurrency_duration_histogram_int@1.0.0", in, al.Limits{}); got != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("zero units: %v %v", got, e)
	}
}
