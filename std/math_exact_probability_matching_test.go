package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactProbabilityMatching(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	bucket := func(w, c int64) al.Inputs { return al.Inputs{"weight": w, "count": c} }
	pmf := func(k int64, n, d string) al.Inputs { return al.Inputs{"successes": k, "probability": rat(n, d)} }
	hit := func(k int64, e any) al.Inputs { return al.Inputs{"state": k, "expected_steps": e} }
	stationary := func(k int64, n, d string) al.Inputs { return al.Inputs{"state": k, "probability": rat(n, d)} }
	edge := func(a, b int64) al.Inputs { return al.Inputs{"left": a, "right": b} }
	hitIn := func(m, t []any) al.Inputs { return al.Inputs{"transition_weights": m, "targets": t} }
	matching := func(l, r int64, e []any) al.Inputs { return al.Inputs{"left_count": l, "right_count": r, "edges": e} }
	hi := int64(math.MaxInt64)
	m := []any{ints(1, 1), ints(1, 1)}
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"multinomial", match20Multinomial, al.Inputs{"rows": []any{bucket(1, 1), bucket(1, 1)}}, al.Inputs{"count": i(2), "probability": rat("1", "2")}},
		{"multinomial_zero", match20Multinomial, al.Inputs{"rows": []any{bucket(0, 1), bucket(1, 1)}}, al.Inputs{"count": i(2), "probability": rat("0", "1")}},
		{"multinomial_empty_counts", match20Multinomial, al.Inputs{"rows": []any{bucket(0, 0), bucket(hi, 0)}}, al.Inputs{"count": i(0), "probability": rat("1", "1")}},
		{"beta_uniform", match20BetaBinomial, al.Inputs{"alpha": i(1), "beta": i(1), "trials": i(2)}, []any{pmf(0, "1", "3"), pmf(1, "1", "3"), pmf(2, "1", "3")}},
		{"beta_skew", match20BetaBinomial, al.Inputs{"alpha": i(2), "beta": i(1), "trials": i(2)}, []any{pmf(0, "1", "6"), pmf(1, "1", "3"), pmf(2, "1", "2")}},
		{"hit", match20ExpectedHit, hitIn(m, ints(1)), []any{hit(0, rat("2", "1")), hit(1, rat("0", "1"))}},
		{"hit_trap", match20ExpectedHit, hitIn([]any{ints(0, 1, 1), ints(0, 1, 0), ints(0, 0, 1)}, ints(1)), []any{hit(0, nil), hit(1, rat("0", "1")), hit(2, nil)}},
		{"hit_chain", match20ExpectedHit, hitIn([]any{ints(0, 1, 0), ints(0, 1, 1), ints(1, 0, 0)}, ints(2)), []any{hit(0, rat("3", "1")), hit(1, rat("2", "1")), hit(2, rat("0", "1"))}},
		{"stationary", match20Stationary, al.Inputs{"transition_weights": []any{ints(1, 1), ints(1, 2)}}, []any{stationary(0, "2", "5"), stationary(1, "3", "5")}},
		{"stationary_period", match20Stationary, al.Inputs{"transition_weights": []any{ints(0, 1), ints(1, 0)}}, []any{stationary(0, "1", "2"), stationary(1, "1", "2")}},
		{"matching_reroute", match20Bipartite, matching(2, 2, []any{edge(0, 0), edge(0, 1), edge(1, 0)}), al.Inputs{"cardinality": i(2), "pairs": []any{edge(0, 1), edge(1, 0)}}},
		{"matching_empty", match20Bipartite, matching(1, 1, []any{}), al.Inputs{"cardinality": i(0), "pairs": []any{}}},
		{"dominate", match20Dominating, al.Inputs{"weights": ints(1, 2, 1)}, al.Inputs{"weight": "2", "ordinals": ints(1)}},
		{"dominate_single", match20Dominating, al.Inputs{"weights": ints(hi)}, al.Inputs{"weight": "9223372036854775807", "ordinals": ints(0)}},
		{"dominate_zero", match20Dominating, al.Inputs{"weights": ints(0, 0, 0, 0)}, al.Inputs{"weight": "0", "ordinals": ints(1, 3)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := tt.fn(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for j, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{match20Multinomial, al.Inputs{"rows": []any{bucket(0, 0)}}, al.Invalid},
		{match20Multinomial, al.Inputs{"rows": []any{bucket(1, 129)}}, al.Limit},
		{match20BetaBinomial, al.Inputs{"alpha": i(0), "beta": i(1), "trials": i(1)}, al.Invalid},
		{match20BetaBinomial, al.Inputs{"alpha": i(1), "beta": i(1), "trials": i(129)}, al.Limit},
		{match20ExpectedHit, hitIn(m, ints(1, 1)), al.Conflict},
		{match20ExpectedHit, hitIn(m, ints(2)), al.Invalid},
		{match20Stationary, al.Inputs{"transition_weights": []any{ints(1, 0), ints(0, 1)}}, al.Invalid},
		{match20Bipartite, matching(1, 1, []any{edge(0, 0), edge(0, 0)}), al.Conflict},
		{match20Bipartite, matching(129, 1, []any{}), al.Limit},
		{match20Dominating, al.Inputs{"weights": ints(-1)}, al.Invalid},
		{match20Dominating, al.Inputs{"weights": make([]any, 4097)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
