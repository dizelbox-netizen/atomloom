package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExactProbabilitySeries(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for k, x := range v {
			a[k] = x
		}
		return a
	}
	row := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	pr := func(k int64, n, d string) al.Inputs { return al.Inputs{"successes": k, "probability": rat(n, d)} }
	mr := func(k int64, n, d string) al.Inputs { return al.Inputs{"state": k, "probability": rat(n, d)} }
	hit := func(k int64, fn, fd, cn, cd string) al.Inputs {
		return al.Inputs{"step": k, "first_hit": rat(fn, fd), "cumulative_hit": rat(cn, cd)}
	}
	pair := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	beta := func(s, e int64, b, c any) al.Inputs {
		return al.Inputs{"start": s, "end": e, "beta": b, "intercept": c}
	}
	drop := func(p, q int64, recovery any, pv, qv int64, d string) al.Inputs {
		return al.Inputs{"peak_ordinal": p, "trough_ordinal": q, "recovery_ordinal": recovery, "peak_value": pv, "trough_value": qv, "depth": d}
	}
	markov := func(w, m []any, k int64) al.Inputs {
		return al.Inputs{"initial_weights": w, "transition_weights": m, "steps": k}
	}
	targeted := func(w, m []any, k int64, target []any) al.Inputs {
		a := markov(w, m, k)
		a["targets"] = target
		return a
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	m := []any{ints(1, 1), ints(1, 1)}
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"poisson", prob15PoissonBinomial, al.Inputs{"trials": []any{row(1, 2), row(1, 3)}}, []any{pr(0, "1", "3"), pr(1, "1", "2"), pr(2, "1", "6")}},
		{"poisson_certain", prob15PoissonBinomial, al.Inputs{"trials": []any{row(0, hi), row(hi, hi)}}, []any{pr(0, "0", "1"), pr(1, "1", "1"), pr(2, "0", "1")}},
		{"hyper", prob15Hypergeometric, al.Inputs{"population": i(4), "successes": i(2), "draws": i(2)}, []any{pr(0, "1", "6"), pr(1, "2", "3"), pr(2, "1", "6")}},
		{"hyper_empty", prob15Hypergeometric, al.Inputs{"population": i(0), "successes": i(0), "draws": i(0)}, []any{pr(0, "1", "1")}},
		{"markov", prob15MarkovSteps, markov(ints(1, 0), m, 2), []any{mr(0, "1", "2"), mr(1, "1", "2")}},
		{"markov_wide", prob15MarkovSteps, markov(ints(hi, hi), m, 0), []any{mr(0, "1", "2"), mr(1, "1", "2")}},
		{"first_hit", prob15FirstHit, targeted(ints(1, 0), m, 2, ints(1)), []any{hit(0, "0", "1", "0", "1"), hit(1, "1", "2", "1", "2"), hit(2, "1", "4", "3", "4")}},
		{"initial_hit", prob15FirstHit, targeted(ints(1, 1), m, 1, ints(0, 1)), []any{hit(0, "1", "1", "1", "1"), hit(1, "0", "1", "1", "1")}},
		{"beta", prob15RollingBeta, al.Inputs{"rows": []any{pair(0, 1), pair(1, 3), pair(1, 4)}, "window": i(2)}, []any{beta(0, 2, rat("2", "1"), rat("1", "1")), beta(1, 3, nil, nil)}},
		{"beta_wide", prob15RollingBeta, al.Inputs{"rows": []any{pair(lo, hi), pair(hi, lo)}, "window": i(2)}, []any{beta(0, 2, rat("-1", "1"), rat("-1", "1"))}},
		{"drawdown", prob15Drawdowns, al.Inputs{"samples": ints(4, 4, 3, 1, 1, 4, 2, 3)}, []any{drop(1, 3, i(5), 4, 1, "3"), drop(5, 6, nil, 4, 2, "2")}},
		{"drawdown_wide", prob15Drawdowns, al.Inputs{"samples": ints(hi, lo)}, []any{drop(0, 1, nil, hi, lo, "18446744073709551615")}},
		{"drawdown_up", prob15Drawdowns, al.Inputs{"samples": ints(-2, -2, 1)}, []any{}},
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
	for k, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{prob15PoissonBinomial, al.Inputs{"trials": []any{row(2, 1)}}, al.Invalid},
		{prob15PoissonBinomial, al.Inputs{"trials": make([]any, 65)}, al.Limit},
		{prob15Hypergeometric, al.Inputs{"population": i(2), "successes": i(3), "draws": i(1)}, al.Invalid},
		{prob15Hypergeometric, al.Inputs{"population": i(513), "successes": i(1), "draws": i(1)}, al.Limit},
		{prob15MarkovSteps, markov(ints(0, 0), m, 2), al.Invalid},
		{prob15MarkovSteps, markov(ints(1, 0), []any{ints(1, 0), ints(0, 0)}, 2), al.Invalid},
		{prob15MarkovSteps, markov(ints(1, 0), m, 17), al.Limit},
		{prob15FirstHit, targeted(ints(1, 0), m, 2, ints(1, 1)), al.Conflict},
		{prob15FirstHit, targeted(ints(1, 0), m, 2, ints(2)), al.Invalid},
		{prob15RollingBeta, al.Inputs{"rows": []any{pair(1, 2)}, "window": i(1)}, al.Invalid},
		{prob15RollingBeta, al.Inputs{"rows": make([]any, 1025), "window": i(2)}, al.Limit},
		{prob15Drawdowns, al.Inputs{"samples": ints()}, al.Invalid},
		{prob15Drawdowns, al.Inputs{"samples": make([]any, 2049)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", k, got, e)
		}
	}
}
