package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactTransformsSurvival(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	obs := func(t int64, e bool) al.Inputs { return al.Inputs{"time": t, "event": e} }
	scored := func(t int64, e bool, s int64) al.Inputs { return al.Inputs{"time": t, "event": e, "score": s} }
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"ntt", transform33NTT, al.Inputs{"values": ints(1, 2, 3, 4), "prime": int64(17), "root": int64(4), "inverse": false}, ints(10, 7, 15, 6)},
		{"ntt_inverse", transform33NTT, al.Inputs{"values": ints(10, 7, 15, 6), "prime": int64(17), "root": int64(4), "inverse": true}, ints(1, 2, 3, 4)},
		{"binomial", transform33Binomial, al.Inputs{"values": ints(1, 2, 3), "inverse": false}, []any{"1", "3", "8"}},
		{"binomial_inverse", transform33Binomial, al.Inputs{"values": []any{"1", "3", "8"}, "inverse": true}, []any{"1", "2", "3"}},
		{"partitions", transform33Partitions, al.Inputs{"elements": int64(5)}, []any{"0", "1", "15", "25", "10", "1"}},
		{"partitions_empty", transform33Partitions, al.Inputs{"elements": int64(0)}, []any{"1"}},
		{"dirichlet", transform33Dirichlet, al.Inputs{"rows": []any{al.Inputs{"alpha": int64(2), "count": int64(1)}, al.Inputs{"alpha": int64(1), "count": int64(2)}}}, al.Inputs{"trials": int64(3), "categories": int64(2), "probability": rat("1", "5")}},
		{"hazard", transform33Hazard, al.Inputs{"observations": []any{obs(1, true), obs(1, false), obs(2, true)}}, []any{al.Inputs{"time": int64(1), "at_risk": int64(3), "events": int64(1), "censored": int64(1), "increment": rat("1", "3"), "cumulative_hazard": rat("1", "3"), "variance_estimate": rat("1", "9")}, al.Inputs{"time": int64(2), "at_risk": int64(1), "events": int64(1), "censored": int64(0), "increment": rat("1", "1"), "cumulative_hazard": rat("4", "3"), "variance_estimate": rat("10", "9")}}},
		{"concordance", transform33Concordance, al.Inputs{"observations": []any{scored(1, true, 4), scored(2, false, 2), scored(3, true, 4)}}, al.Inputs{"comparable_pairs": int64(2), "concordant": int64(1), "discordant": int64(0), "tied_score": int64(1), "concordance": rat("3", "4")}},
		{"concordance_null", transform33Concordance, al.Inputs{"observations": []any{scored(1, true, 4), scored(1, false, 2)}}, al.Inputs{"comparable_pairs": int64(0), "concordant": int64(0), "discordant": int64(0), "tied_score": int64(0), "concordance": nil}},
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
		{transform33NTT, al.Inputs{"values": ints(1, 2), "prime": int64(15), "root": int64(14), "inverse": false}, al.Invalid},
		{transform33NTT, al.Inputs{"values": ints(1, 2), "prime": int64(17), "root": int64(1), "inverse": false}, al.Invalid},
		{transform33Binomial, al.Inputs{"values": []any{"01"}, "inverse": false}, al.Invalid},
		{transform33Partitions, al.Inputs{"elements": int64(65)}, al.Limit},
		{transform33Dirichlet, al.Inputs{"rows": []any{al.Inputs{"alpha": int64(0), "count": int64(1)}}}, al.Invalid},
		{transform33Hazard, al.Inputs{"observations": []any{obs(-1, true)}}, al.Invalid},
		{transform33Concordance, al.Inputs{"observations": []any{obs(1, true)}}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
