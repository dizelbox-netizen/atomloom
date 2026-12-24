package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"os"
	"testing"
)

func TestDecisionWave74ExactExample(t *testing.T) {
	read := func(p string) al.Inputs {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/decision-wave74/input.json")
	want := read("../examples/decision-wave74/expected.json")
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"hypervolume", d74HV, []string{"points", "reference_point"}}, {"epsilon", d74Epsilon, []string{"approximation", "reference"}}, {"igd", d74IGD, []string{"approximation", "reference"}}, {"attainment", d74Attainment, []string{"runs", "queries"}}, {"chebyshev", d74Cheb, []string{"costs", "weights", "ideal"}}, {"topsis", d74TOPSIS, []string{"costs", "weights"}}, {"promethee", d74Prom, []string{"costs", "weights", "indifference", "preference"}}, {"electre", d74Electre, []string{"costs", "weights", "veto", "concordance_numerator", "concordance_denominator"}}, {"weight_grid", d74Grid, []string{"costs", "units"}}, {"evsi", d74EVSI, []string{"payoffs", "prior_weights", "signal_weights", "scale", "information_cost"}}, {"profiles", d74Profiles, []string{"costs", "thresholds"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if c.name == "profiles" && k == "costs" {
					v = "performance_costs"
				}
				in[k] = d[v]
			}
			got, e := c.fn(t.Context(), in)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want[c.name])
			if e != nil || !bytes.Equal(a, b) {
				t.Fatal(e, string(a), string(b))
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := c.fn(ctx, in); v != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancel", v, e)
			}
		})
	}
}
func TestDecisionWave74Boundaries(t *testing.T) {
	ints := func(x ...int64) []any {
		a := []any{}
		for _, v := range x {
			a = append(a, v)
		}
		return a
	}
	reject := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, code al.Code) {
		t.Helper()
		if v, e := f(t.Context(), in); v != nil || !al.Is(e, code) {
			t.Fatal(v, e)
		}
	}
	check := func(f func(context.Context, al.Inputs) (any, error), in al.Inputs, w any) {
		t.Helper()
		v, e := f(t.Context(), in)
		a, _ := json.Marshal(v)
		b, _ := json.Marshal(w)
		if e != nil || !bytes.Equal(a, b) {
			t.Fatal(e, string(a), string(b))
		}
	}
	check(d74HV, al.Inputs{"points": []any{ints(math.MinInt64, math.MinInt64), ints(math.MinInt64, math.MinInt64)}, "reference_point": ints(math.MaxInt64, math.MaxInt64)}, al.Inputs{"hypervolume": "340282366920938463426481119284349108225", "contributions": []any{al.Inputs{"ordinal": int64(0), "exclusive_volume": "0"}, al.Inputs{"ordinal": int64(1), "exclusive_volume": "0"}}})
	check(d74Epsilon, al.Inputs{"approximation": []any{ints(math.MinInt64)}, "reference": []any{ints(math.MaxInt64)}}, al.Inputs{"additive_epsilon": "-18446744073709551615", "reference_ordinal": int64(0), "approximation_ordinal": int64(0)})
	reject(d74IGD, al.Inputs{"approximation": []any{}, "reference": []any{ints(1)}}, al.Invalid)
	check(d74Attainment, al.Inputs{"runs": []any{[]any{}, []any{}}, "queries": []any{ints(0)}}, []any{al.Inputs{"query_ordinal": int64(0), "attaining_runs": []any{}, "attainment_fraction": "0"}})
	reject(d74Cheb, al.Inputs{"costs": []any{ints(0)}, "weights": ints(1), "ideal": ints(1)}, al.Invalid)
	check(d74TOPSIS, al.Inputs{"costs": []any{ints(0, 1), ints(0, 1)}, "weights": ints(1, 1)}, []any{al.Inputs{"ordinal": int64(0), "ideal_distance_squared": "0", "nadir_distance_squared": "0", "ranking_ratio": nil, "dense_rank": nil}, al.Inputs{"ordinal": int64(1), "ideal_distance_squared": "0", "nadir_distance_squared": "0", "ranking_ratio": nil, "dense_rank": nil}})
	reject(d74Prom, al.Inputs{"costs": []any{ints(0), ints(1)}, "weights": ints(1), "indifference": ints(1), "preference": ints(1)}, al.Invalid)
	check(d74Electre, al.Inputs{"costs": []any{ints(0), ints(1)}, "weights": ints(1), "veto": ints(1), "concordance_numerator": int64(0), "concordance_denominator": int64(1)}, []any{al.Inputs{"from": int64(0), "to": int64(1), "concordance": "1", "veto_criteria": []any{}, "outranks": true}, al.Inputs{"from": int64(1), "to": int64(0), "concordance": "0", "veto_criteria": []any{}, "outranks": true}})
	check(d74Grid, al.Inputs{"costs": []any{ints(1, 1), ints(1, 1)}, "units": int64(2)}, al.Inputs{"weight_vectors": int64(3), "alternatives": []any{al.Inputs{"ordinal": int64(0), "strict_wins": int64(0), "possible_wins": int64(3), "tie_split_win_fraction": "1/2"}, al.Inputs{"ordinal": int64(1), "strict_wins": int64(0), "possible_wins": int64(3), "tie_split_win_fraction": "1/2"}}})
	check(d74EVSI, al.Inputs{"payoffs": []any{ints(4, 0), ints(0, 4)}, "prior_weights": ints(1, 1), "signal_weights": []any{ints(1, 0, 0), ints(0, 1, 0)}, "scale": int64(1), "information_cost": int64(1)}, al.Inputs{"baseline_action": int64(0), "baseline_value": "2", "value_with_sample_information": "4", "evsi": "2", "net_evsi": "1", "signals": []any{al.Inputs{"signal_ordinal": int64(0), "probability": "1/2", "best_action": int64(0), "conditional_value": "4"}, al.Inputs{"signal_ordinal": int64(1), "probability": "1/2", "best_action": int64(1), "conditional_value": "4"}, al.Inputs{"signal_ordinal": int64(2), "probability": "0", "best_action": nil, "conditional_value": nil}}})
	reject(d74Profiles, al.Inputs{"costs": []any{ints(0, 1)}, "thresholds": []any{al.Inputs{"numerator": int64(1), "denominator": int64(1)}}}, al.Invalid)
}
