package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactCorrelationDecisions(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	pair := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	tri := func(x, y, z int64) al.Inputs { return al.Inputs{"x": x, "y": y, "control": z} }
	r := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	loo := func(k int64, p, res, sq any) al.Inputs {
		return al.Inputs{"omitted_ordinal": k, "prediction": p, "residual": res, "squared_error": sq}
	}
	labeling := func(em, tr, ini, term []any) al.Inputs {
		return al.Inputs{"emission_costs": em, "transition_costs": tr, "initial_costs": ini, "terminal_costs": term}
	}
	regret := func(a int64, v string, scenario int64) al.Inputs {
		return al.Inputs{"action": a, "max_regret": v, "worst_scenario": scenario}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	zero := ints(0, 0)
	tr := []any{ints(0, 0), ints(0, 0)}
	line := []any{pair(0, 1), pair(1, 3), pair(2, 5)}
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"permutation", corr19Permutation, al.Inputs{"rows": line}, al.Inputs{"direction": i(1), "r_squared": r("1", "1"), "extreme_permutations": i(2), "permutations": i(6), "p_value": r("1", "3")}},
		{"permutation_wide", corr19Permutation, al.Inputs{"rows": []any{pair(lo, hi), pair(hi, lo)}}, al.Inputs{"direction": i(-1), "r_squared": r("1", "1"), "extreme_permutations": i(2), "permutations": i(2), "p_value": r("1", "1")}},
		{"partial", corr19Partial, al.Inputs{"rows": []any{tri(0, 1, 0), tri(1, 3, 1), tri(2, 5, 0)}}, al.Inputs{"direction": i(1), "partial_r_squared": r("1", "1")}},
		{"partial_zero", corr19Partial, al.Inputs{"rows": []any{tri(1, 0, 0), tri(-1, 0, 0), tri(0, 1, 1), tri(0, -1, 1)}}, al.Inputs{"direction": i(0), "partial_r_squared": r("0", "1")}},
		{"loo", corr19LOO, al.Inputs{"rows": line}, al.Inputs{"valid_predictions": i(3), "mean_squared_error": r("0", "1"), "rows": []any{loo(0, r("1", "1"), r("0", "1"), r("0", "1")), loo(1, r("3", "1"), r("0", "1"), r("0", "1")), loo(2, r("5", "1"), r("0", "1"), r("0", "1"))}}},
		{"loo_partial", corr19LOO, al.Inputs{"rows": []any{pair(0, 0), pair(0, 2), pair(1, 1)}}, al.Inputs{"valid_predictions": i(2), "mean_squared_error": r("4", "1"), "rows": []any{loo(0, r("2", "1"), r("-2", "1"), r("4", "1")), loo(1, r("0", "1"), r("2", "1"), r("4", "1")), loo(2, nil, nil, nil)}}},
		{"kendall", corr19Kendall, al.Inputs{"ratings": []any{ints(1, 1, 2), ints(1, 1, 2)}}, al.Inputs{"rater_count": i(2), "item_count": i(3), "concordance": r("1", "1")}},
		{"kendall_opposite", corr19Kendall, al.Inputs{"ratings": []any{ints(0, 1, 2), ints(2, 1, 0)}}, al.Inputs{"rater_count": i(2), "item_count": i(3), "concordance": r("0", "1")}},
		{"kendall_all_ties", corr19Kendall, al.Inputs{"ratings": []any{ints(1, 1), ints(2, 2)}}, al.Inputs{"rater_count": i(2), "item_count": i(2), "concordance": nil}},
		{"labeling", corr19Labeling, labeling([]any{ints(0, 4), ints(3, 0)}, []any{ints(0, 10), ints(10, 0)}, zero, zero), al.Inputs{"cost": "3", "states": ints(0, 0)}},
		{"labeling_tie", corr19Labeling, labeling([]any{zero, zero}, tr, zero, zero), al.Inputs{"cost": "0", "states": ints(0, 0)}},
		{"labeling_wide", corr19Labeling, labeling([]any{ints(lo)}, []any{ints(0)}, ints(lo), ints(lo)), al.Inputs{"cost": "-27670116110564327424", "states": ints(0)}},
		{"regret", corr19Regret, al.Inputs{"costs": []any{ints(0, 2), ints(3, 0)}}, al.Inputs{"action": i(1), "max_regret": "2", "actions": []any{regret(0, "3", 1), regret(1, "2", 0)}}},
		{"regret_wide", corr19Regret, al.Inputs{"costs": []any{ints(lo, hi), ints(hi, lo)}}, al.Inputs{"action": i(0), "max_regret": "18446744073709551615", "actions": []any{regret(0, "18446744073709551615", 1), regret(1, "18446744073709551615", 0)}}},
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
		{corr19Permutation, al.Inputs{"rows": []any{pair(0, 1), pair(0, 2)}}, al.Invalid},
		{corr19Permutation, al.Inputs{"rows": make([]any, 9)}, al.Limit},
		{corr19Partial, al.Inputs{"rows": []any{tri(0, 1, 0), tri(1, 2, 1), tri(2, 4, 2)}}, al.Invalid},
		{corr19Partial, al.Inputs{"rows": make([]any, 1025)}, al.Limit},
		{corr19LOO, al.Inputs{"rows": []any{pair(0, 1), pair(1, 2)}}, al.Invalid},
		{corr19Kendall, al.Inputs{"ratings": []any{ints(1, 2)}}, al.Invalid},
		{corr19Kendall, al.Inputs{"ratings": make([]any, 65)}, al.Limit},
		{corr19Labeling, labeling([]any{ints(1, 2)}, []any{ints(0)}, zero, zero), al.Invalid},
		{corr19Regret, al.Inputs{"costs": []any{ints(1), ints(1, 2)}}, al.Invalid},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
