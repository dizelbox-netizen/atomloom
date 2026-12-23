package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactExperimentOptimization(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		out := make([]any, len(v))
		for j, x := range v {
			out[j] = x
		}
		return out
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	factor := func(levels []any, y int64) al.Inputs { return al.Inputs{"levels": levels, "response": y} }
	effect := func(indices []any, n, d string) al.Inputs { return al.Inputs{"factors": indices, "effect": rat(n, d)} }
	block := func(b, t, y int64) al.Inputs { return al.Inputs{"block": b, "treatment": t, "response": y} }
	residual := func(g, a, p int64) al.Inputs { return al.Inputs{"group": g, "actual": a, "predicted": p} }
	ratio := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	rep := func(o int64, n, d string) al.Inputs { return al.Inputs{"omitted_ordinal": o, "estimate": rat(n, d)} }
	resGroup := func(g, c int64, mn, md, vn, vd, sn, sd string) al.Inputs {
		return al.Inputs{"group": g, "count": c, "mean_residual": rat(mn, md), "variance": rat(vn, vd), "mean_squared_error": rat(sn, sd)}
	}
	transport := func(s, d, c []any) al.Inputs { return al.Inputs{"supply": s, "demand": d, "costs": c} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"factor", exp17Factorial, al.Inputs{"rows": []any{factor(ints(-1, -1), 0), factor(ints(1, -1), 2), factor(ints(-1, 1), 4), factor(ints(1, 1), 10)}}, al.Inputs{"factor_count": i(2), "replicates_per_cell": i(1), "grand_mean": rat("4", "1"), "effects": []any{effect(ints(0), "4", "1"), effect(ints(1), "6", "1"), effect(ints(0, 1), "2", "1")}}},
		{"factor_wide", exp17Factorial, al.Inputs{"rows": []any{factor(ints(-1), lo), factor(ints(1), hi)}}, al.Inputs{"factor_count": i(1), "replicates_per_cell": i(1), "grand_mean": rat("-1", "2"), "effects": []any{effect(ints(0), "18446744073709551615", "1")}}},
		{"block", exp17Blocked, al.Inputs{"rows": []any{block(2, 1, 6), block(1, 0, 1), block(1, 1, 2), block(1, 1, 4), block(2, 0, 2)}}, al.Inputs{"effect": rat("3", "1"), "blocks": []any{al.Inputs{"block": i(1), "control_count": i(1), "treatment_count": i(2), "control_mean": rat("1", "1"), "treatment_mean": rat("3", "1"), "effect": rat("2", "1")}, al.Inputs{"block": i(2), "control_count": i(1), "treatment_count": i(1), "control_mean": rat("2", "1"), "treatment_mean": rat("6", "1"), "effect": rat("4", "1")}}}},
		{"jackknife", exp17Jackknife, al.Inputs{"rows": []any{ratio(1, 1), ratio(3, 1)}}, al.Inputs{"estimate": rat("2", "1"), "replicate_mean": rat("2", "1"), "bias_estimate": rat("0", "1"), "variance_estimate": rat("1", "1"), "replicates": []any{rep(0, "3", "1"), rep(1, "1", "1")}}},
		{"residual", exp17Residual, al.Inputs{"rows": []any{residual(0, 0, 1), residual(0, 0, 3), residual(1, 0, 4), residual(1, 0, 4)}}, al.Inputs{"mean_residual": rat("3", "1"), "mean_squared_error": rat("21", "2"), "within_variance": rat("1", "2"), "between_variance": rat("1", "1"), "squared_bias": rat("9", "1"), "groups": []any{resGroup(0, 2, "2", "1", "1", "1", "5", "1"), resGroup(1, 2, "4", "1", "0", "1", "16", "1")}}},
		{"transport_reroute", exp17Transport, transport(ints(1, 1), ints(1, 1), []any{ints(0, 1), ints(1, 100)}), al.Inputs{"cost": "2", "flows": []any{ints(0, 1), ints(1, 0)}}},
		{"transport_wide", exp17Transport, transport(ints(2), ints(2), []any{ints(lo)}), al.Inputs{"cost": "-18446744073709551616", "flows": []any{ints(2)}}},
		{"transport_empty_mass", exp17Transport, transport(ints(0), ints(0), []any{ints(2)}), al.Inputs{"cost": "0", "flows": []any{ints(0)}}},
		{"machines", exp17Machines, al.Inputs{"durations": ints(3, 2, 2), "machines": i(2)}, al.Inputs{"makespan": "4", "machines": ints(0, 1, 1)}},
		{"machines_wide", exp17Machines, al.Inputs{"durations": ints(hi, hi), "machines": i(1)}, al.Inputs{"makespan": "18446744073709551614", "machines": ints(0, 0)}},
		{"machines_zero", exp17Machines, al.Inputs{"durations": ints(0, 0), "machines": i(4)}, al.Inputs{"makespan": "0", "machines": ints(0, 0)}},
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
		{exp17Factorial, al.Inputs{"rows": []any{factor(ints(-1), 1)}}, al.Invalid},
		{exp17Factorial, al.Inputs{"rows": make([]any, 257)}, al.Limit},
		{exp17Blocked, al.Inputs{"rows": []any{block(1, 0, 3)}}, al.Invalid},
		{exp17Blocked, al.Inputs{"rows": make([]any, 1025)}, al.Limit},
		{exp17Jackknife, al.Inputs{"rows": []any{ratio(1, 0), ratio(2, 1)}}, al.Invalid},
		{exp17Jackknife, al.Inputs{"rows": make([]any, 129)}, al.Limit},
		{exp17Residual, al.Inputs{"rows": []any{al.Inputs{"group": i(1)}}}, al.Invalid},
		{exp17Residual, al.Inputs{"rows": make([]any, 1025)}, al.Limit},
		{exp17Transport, transport(ints(1), ints(2), []any{ints(1)}), al.Invalid},
		{exp17Transport, transport(ints(257), ints(257), []any{ints(1)}), al.Limit},
		{exp17Machines, al.Inputs{"durations": ints(-1), "machines": i(2)}, al.Invalid},
		{exp17Machines, al.Inputs{"durations": make([]any, 11), "machines": i(2)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
