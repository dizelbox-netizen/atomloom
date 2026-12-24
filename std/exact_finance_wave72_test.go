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

func TestFinanceWave72ExactExample(t *testing.T) {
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
	d := read("../examples/finance-wave72/input.json")
	want := read("../examples/finance-wave72/expected.json")
	cases := []struct {
		name  string
		fn    func(context.Context, al.Inputs) (any, error)
		keys  []string
		alias string
	}{
		{"twr", f72TWR, []string{"periods"}, ""}, {"dietz", f72Dietz, []string{"initial", "final", "horizon", "flows"}, ""}, {"brinson", f72Brinson, []string{"rows", "scale"}, ""}, {"variance", f72Variance, []string{"returns", "weights", "scale"}, "portfolio_weights"}, {"shortfall", f72ES, []string{"losses", "weights", "tail_numerator", "tail_denominator"}, "scenario_weights"}, {"tracking", f72Tracking, []string{"portfolio", "benchmark"}, ""}, {"moments", f72Moments, []string{"samples", "target"}, ""}, {"cashflow", f72DCF, []string{"cashflows", "yield_numerator", "yield_denominator"}, ""}, {"execution", f72Execution, []string{"side", "planned_quantity", "decision_price", "final_price", "fills"}, ""}, {"turnover", f72Turnover, []string{"weights", "gross_returns", "target_weights", "scale", "cost_numerator", "cost_denominator"}, "starting_weights"}, {"grid", f72Grid, []string{"returns", "units", "minimum_mean"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if k == "weights" && c.alias != "" {
					v = c.alias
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
func TestFinanceWave72Boundaries(t *testing.T) {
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
	reject(f72TWR, al.Inputs{"periods": []any{al.Inputs{"begin": int64(1), "end": int64(0), "flow": int64(1)}}}, al.Invalid)
	reject(f72Dietz, al.Inputs{"initial": int64(10), "final": int64(1), "horizon": int64(2), "flows": []any{al.Inputs{"tick": int64(0), "amount": int64(-10)}}}, al.Invalid)
	reject(f72Brinson, al.Inputs{"rows": []any{al.Inputs{"portfolio_weight": int64(9), "benchmark_weight": int64(10), "portfolio_return": int64(1), "benchmark_return": int64(1)}}, "scale": int64(10)}, al.Invalid)
	check(f72Variance, al.Inputs{"returns": []any{ints(1, 2), ints(1, 2)}, "weights": ints(1, 1), "scale": int64(2)}, al.Inputs{"portfolio_mean": "3/2", "sample_variance": "0", "assets": []any{al.Inputs{"ordinal": int64(0), "asset_mean": "1", "covariance_with_portfolio": "0", "variance_contribution": "0", "variance_share": nil}, al.Inputs{"ordinal": int64(1), "asset_mean": "2", "covariance_with_portfolio": "0", "variance_contribution": "0", "variance_share": nil}}})
	check(f72ES, al.Inputs{"losses": []any{ints(3, 1), ints(1, 3), ints(0, 0)}, "weights": ints(1, 1, 1), "tail_numerator": int64(1), "tail_denominator": int64(2)}, al.Inputs{"boundary_loss": "4", "boundary_group_fraction": "3/4", "expected_shortfall": "4", "components": []any{al.Inputs{"ordinal": int64(0), "expected_tail_loss_contribution": "2"}, al.Inputs{"ordinal": int64(1), "expected_tail_loss_contribution": "2"}}})
	check(f72Tracking, al.Inputs{"portfolio": ints(1, 1), "benchmark": ints(0, 0)}, al.Inputs{"mean_active_return": "1", "tracking_error_squared": "0", "information_ratio_squared": nil, "information_ratio_sign": nil})
	check(f72Moments, al.Inputs{"samples": ints(1, 1), "target": int64(0)}, al.Inputs{"below": int64(0), "equal": int64(0), "above": int64(2), "lower_first": "0", "lower_second": "0", "upper_first": "1", "upper_second": "1", "omega": nil})
	reject(f72DCF, al.Inputs{"cashflows": []any{al.Inputs{"tick": int64(1), "amount": int64(1)}}, "yield_numerator": int64(-1), "yield_denominator": int64(1)}, al.Invalid)
	check(f72Execution, al.Inputs{"side": "sell", "planned_quantity": int64(math.MaxInt64), "decision_price": int64(math.MaxInt64), "final_price": int64(0), "fills": []any{}}, al.Inputs{"filled_quantity": int64(0), "unfilled_quantity": int64(math.MaxInt64), "fill_slippage": "0", "opportunity_cost": "85070591730234615847396907784232501249", "fees": "0", "total_shortfall": "85070591730234615847396907784232501249", "shortfall_fraction": "1"})
	reject(f72Turnover, al.Inputs{"weights": ints(1), "gross_returns": ints(0), "target_weights": ints(1), "scale": int64(1), "cost_numerator": int64(0), "cost_denominator": int64(1)}, al.Invalid)
	check(f72Grid, al.Inputs{"returns": []any{ints(1, 1), ints(1, 1)}, "units": int64(3), "minimum_mean": int64(1)}, al.Inputs{"candidate_count": int64(4), "feasible_count": int64(4), "weights_units": ints(0, 3), "sample_mean": "1", "sample_variance": "0"})
	check(f72Grid, al.Inputs{"returns": []any{ints(1, 1), ints(1, 1)}, "units": int64(3), "minimum_mean": int64(2)}, al.Inputs{"candidate_count": int64(4), "feasible_count": int64(0), "weights_units": nil, "sample_mean": nil, "sample_variance": nil})
}
