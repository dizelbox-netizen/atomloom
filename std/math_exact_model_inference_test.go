package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactModelInference(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	row := func(w, n, d int64) al.Inputs {
		return al.Inputs{"prior_weight": w, "likelihood_numerator": n, "likelihood_denominator": d}
	}
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"rk4", model38RK4, al.Inputs{"matrix": []any{ints(1)}, "offset": ints(0), "initial": ints(1), "numerator": int64(1), "denominator": int64(2), "steps": int64(1)}, []any{al.Inputs{"step": int64(0), "time": rat("0", "1"), "values": []any{rat("1", "1")}}, al.Inputs{"step": int64(1), "time": rat("1", "2"), "values": []any{rat("211", "128")}}}},
		{"lyapunov", model38Lyapunov, al.Inputs{"matrix": []any{ints(2)}, "rhs": []any{ints(3)}}, al.Inputs{"status": "unique", "solution": []any{[]any{rat("-1", "1")}}}},
		{"lyapunov_impossible", model38Lyapunov, al.Inputs{"matrix": []any{ints(1)}, "rhs": []any{ints(3)}}, al.Inputs{"status": "inconsistent", "solution": nil}},
		{"lyapunov_nonunique", model38Lyapunov, al.Inputs{"matrix": []any{ints(1)}, "rhs": []any{ints(0)}}, al.Inputs{"status": "nonunique", "solution": nil}},
		{"anova", model38ANOVA, al.Inputs{"blocks": []any{ints(1, 2), ints(2, 4)}}, al.Inputs{"blocks": int64(2), "treatments": int64(2), "ss_total": rat("19", "4"), "ss_blocks": rat("9", "4"), "ss_treatments": rat("9", "4"), "ss_error": rat("1", "4"), "df_treatment": int64(1), "df_error": int64(1), "statistic": rat("9", "1")}},
		{"fisher", model38Fisher, al.Inputs{"population": int64(4), "successes": int64(2), "draws": int64(2), "odds_numerator": int64(2), "odds_denominator": int64(1)}, []any{al.Inputs{"successes": int64(0), "probability": rat("1", "13")}, al.Inputs{"successes": int64(1), "probability": rat("8", "13")}, al.Inputs{"successes": int64(2), "probability": rat("4", "13")}}},
		{"bayes", model38Bayes, al.Inputs{"rows": []any{row(1, 1, 2), row(1, 1, 3)}}, al.Inputs{"defined": true, "evidence_probability": rat("5", "12"), "categories": []any{al.Inputs{"category": int64(0), "prior": rat("1", "2"), "joint": rat("1", "4"), "posterior": rat("3", "5")}, al.Inputs{"category": int64(1), "prior": rat("1", "2"), "joint": rat("1", "6"), "posterior": rat("2", "5")}}}},
		{"viterbi", model38Viterbi, al.Inputs{"initial_weights": ints(1, 1), "transition_weights": []any{ints(1, 0), ints(0, 1)}, "emission_weights": []any{ints(1, 1), ints(1, 1)}, "observations": ints(0, 1)}, al.Inputs{"defined": true, "joint_probability": rat("1", "8"), "states": ints(0, 0)}},
		{"viterbi_impossible", model38Viterbi, al.Inputs{"initial_weights": ints(1), "transition_weights": []any{ints(1)}, "emission_weights": []any{ints(1, 0)}, "observations": ints(1)}, al.Inputs{"defined": false, "joint_probability": rat("0", "1"), "states": []any{}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.f(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := tt.f(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		code al.Code
	}{
		{model38RK4, al.Inputs{"matrix": []any{ints(1)}, "offset": ints(0), "initial": ints(0), "numerator": int64(0), "denominator": int64(1), "steps": int64(1)}, al.Invalid},
		{model38Lyapunov, al.Inputs{"matrix": []any{ints(1, 2)}, "rhs": []any{ints(1)}}, al.Invalid},
		{model38ANOVA, al.Inputs{"blocks": []any{ints(1, 2)}}, al.Invalid},
		{model38Fisher, al.Inputs{"population": int64(4), "successes": int64(5), "draws": int64(1), "odds_numerator": int64(1), "odds_denominator": int64(1)}, al.Invalid},
		{model38Bayes, al.Inputs{"rows": []any{row(0, 1, 1)}}, al.Invalid},
		{model38Viterbi, al.Inputs{"initial_weights": ints(1), "transition_weights": []any{ints(1)}, "emission_weights": []any{ints(1)}, "observations": ints(1)}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
