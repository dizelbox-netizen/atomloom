package std

import (
	"context"
	"math"
	"math/big"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func w63I(v ...int64) []any {
	a := []any{}
	for _, n := range v {
		a = append(a, n)
	}
	return a
}
func w63M(rows ...[]any) []any {
	out := []any{}
	for _, r := range rows {
		out = append(out, r)
	}
	return out
}
func TestFiniteGameWave63Exact(t *testing.T) {
	a := w63M(w63I(1, -1), w63I(-1, 1))
	b := w63M(w63I(-1, 1), w63I(1, -1))
	got, e := w63ZeroSum(t.Context(), al.Inputs{"payoffs": a})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"value": "0", "row_strategy": []any{"1/2", "1/2"}, "column_strategy": []any{"1/2", "1/2"}}) {
		t.Fatal(got, e)
	}
	got, e = w63Nash(t.Context(), al.Inputs{"row_payoffs": a, "column_payoffs": b})
	if e != nil || len(got.(al.Inputs)["pure_equilibria"].([]any)) != 0 {
		t.Fatal(got, e)
	}
	got, e = w63Regret(t.Context(), al.Inputs{"row_payoffs": a, "column_payoffs": b, "row_weights": w63I(1, 1), "column_weights": w63I(2, 2)})
	if e != nil || got.(al.Inputs)["is_nash"] != true {
		t.Fatal(got, e)
	}
	got, e = w63Correlated(t.Context(), al.Inputs{"row_payoffs": a, "column_payoffs": b})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"joint_strategy": []any{[]any{"1/4", "1/4"}, []any{"1/4", "1/4"}}, "row_payoff": "0", "column_payoff": "0", "welfare": "0"}) {
		t.Fatal(got, e)
	}
	got, e = w63Dominance(t.Context(), al.Inputs{"row_payoffs": w63M(w63I(3, 2), w63I(1, 0)), "column_payoffs": w63M(w63I(1, 4), w63I(2, 5))})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"remaining_rows": w63I(0), "remaining_columns": w63I(1), "rounds": []any{al.Inputs{"rows": []any{al.Inputs{"strategy": int64(1), "dominated_by": int64(0)}}, "columns": []any{al.Inputs{"strategy": int64(0), "dominated_by": int64(1)}}}}}) {
		t.Fatal(got, e)
	}
	got, e = w63Shapley(t.Context(), al.Inputs{"coalition_values": w63I(0, 1, 2, 3, 3, 4, 5, 10)})
	if e != nil || !reflect.DeepEqual(got, al.Inputs{"allocation": []any{"7/3", "10/3", "13/3"}, "grand_value": "10"}) {
		t.Fatal(got, e)
	}
	coalition := w63I(0, 3, 3, 4)
	got, e = w63LeastCore(t.Context(), al.Inputs{"coalition_values": coalition})
	if e != nil {
		t.Fatal(e)
	}
	m := got.(al.Inputs)
	if m["epsilon"] != "1" || !reflect.DeepEqual(m["allocation"], []any{"2", "2"}) {
		t.Fatal(got)
	}
	core, e := w63Core(t.Context(), al.Inputs{"coalition_values": coalition, "allocation": m["allocation"]})
	if e != nil || !reflect.DeepEqual(core, m["core_audit"]) || core.(al.Inputs)["in_core"] != false {
		t.Fatal(core, e)
	}
	got, e = w63LeastCore(t.Context(), al.Inputs{"coalition_values": w63I(0, 0, 0, 1, 0, 1, 1, 1)})
	if e != nil || got.(al.Inputs)["epsilon"] != "1/3" || !reflect.DeepEqual(got.(al.Inputs)["allocation"], []any{"1/3", "1/3", "1/3"}) {
		t.Fatal(got, e)
	}
}

// Direct two-line intersection envelope oracle, not the LP solver.
// Exhaust every 2x2 payoff matrix with entries -1/0/1, validate both minimax
// value and lexicographically smallest exact row and column witnesses.
func TestFiniteGameWave63ZeroSumExhaustive(t *testing.T) {
	direct := func(a, b, c, d int64, maximize bool) (*big.Rat, *big.Rat) {
		p := []*big.Rat{w63R(0), w63R(1)}
		den := a - c - b + d
		if den != 0 {
			x := new(big.Rat).SetFrac64(d-c, den)
			if x.Sign() >= 0 && x.Cmp(w63R(1)) <= 0 {
				p = append(p, x)
			}
		}
		var best, choice *big.Rat
		for _, x := range p {
			u := w63Add(w63R(c), w63Mul(x, w63R(a-c)))
			v := w63Add(w63R(d), w63Mul(x, w63R(b-d)))
			value := u
			if maximize && v.Cmp(u) < 0 || !maximize && v.Cmp(u) > 0 {
				value = v
			}
			if best == nil || maximize && value.Cmp(best) > 0 || !maximize && value.Cmp(best) < 0 || value.Cmp(best) == 0 && x.Cmp(choice) < 0 {
				best, choice = value, x
			}
		}
		return best, choice
	}
	for code := 0; code < 81; code++ {
		x := code
		v := []int64{}
		for j := 0; j < 4; j++ {
			v = append(v, int64(x%3)-1)
			x /= 3
		}
		a, b, c, d := v[0], v[1], v[2], v[3]
		value, p := direct(a, b, c, d, true)
		other, q := direct(a, c, b, d, false)
		if value.Cmp(other) != 0 {
			t.Fatal(v)
		}
		want := al.Inputs{"value": value.RatString(), "row_strategy": []any{p.RatString(), w63Sub(w63R(1), p).RatString()}, "column_strategy": []any{q.RatString(), w63Sub(w63R(1), q).RatString()}}
		got, e := w63ZeroSum(t.Context(), al.Inputs{"payoffs": w63M(w63I(a, b), w63I(c, d))})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(v, got, want, e)
		}
	}
}
func TestFiniteGameWave63RefusalsAndExtremes(t *testing.T) {
	got, e := w63ZeroSum(t.Context(), al.Inputs{"payoffs": w63M(w63I(math.MaxInt64, math.MinInt64), w63I(math.MinInt64, math.MaxInt64))})
	if e != nil || got.(al.Inputs)["value"] != "-1/2" {
		t.Fatal(got, e)
	}
	got, e = w63LeastCore(t.Context(), al.Inputs{"coalition_values": w63I(0, -1, -1, 0)})
	if e != nil || got.(al.Inputs)["epsilon"] != "0" {
		t.Fatal(got, e)
	}
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{w63ZeroSum, al.Inputs{"payoffs": w63M(w63I(1), w63I(1, 2))}, al.Invalid},
		{w63Nash, al.Inputs{"row_payoffs": w63M(w63I(1)), "column_payoffs": w63M(w63I(1), w63I(2))}, al.Invalid},
		{w63Correlated, al.Inputs{"row_payoffs": w63M(w63I(1, 2, 3), w63I(1, 2, 3), w63I(1, 2, 3)), "column_payoffs": w63M(w63I(1, 2, 3), w63I(1, 2, 3), w63I(1, 2, 3))}, al.Limit},
		{w63Regret, al.Inputs{"row_payoffs": w63M(w63I(1)), "column_payoffs": w63M(w63I(1)), "row_weights": w63I(0), "column_weights": w63I(1)}, al.Invalid},
		{w63Shapley, al.Inputs{"coalition_values": w63I(1, 2, 3, 4)}, al.Invalid},
		{w63Core, al.Inputs{"coalition_values": w63I(0, 1, 1, 2), "allocation": []any{"2/2", "1"}}, al.Invalid},
		{w63LeastCore, al.Inputs{"coalition_values": w63I(0, 0, 0, -1)}, al.Invalid},
	} {
		got, e := c.fn(t.Context(), c.in)
		if got != nil || !al.Is(e, c.code) {
			t.Fatal(c.in, got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := w63ZeroSum(ctx, al.Inputs{"payoffs": w63M(w63I(1))}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
