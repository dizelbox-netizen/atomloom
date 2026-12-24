package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactRankEvidence(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	groups := []any{ints(1, 2), ints(2, 4), ints(3, 5)}
	blocks := []any{ints(1, 2, 3), ints(1, 3, 2)}
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"brunner", rank41Brunner, al.Inputs{"left": ints(1, 2, 4), "right": ints(2, 3, 5)}, al.Inputs{"effect": rat("13", "18"), "direction": int64(1), "left_placement_variance": rat("13", "108"), "right_placement_variance": rat("7", "108"), "standard_error_squared": rat("5", "81"), "statistic_squared": rat("4", "5"), "degrees_freedom": rat("400", "109")}},
		{"kruskal", rank41Kruskal, al.Inputs{"groups": groups}, al.Inputs{"degrees_freedom": int64(2), "tie_correction": rat("34", "35"), "statistic": rat("215", "68"), "groups": []any{al.Inputs{"count": int64(2), "rank_sum": rat("7", "2")}, al.Inputs{"count": int64(2), "rank_sum": rat("15", "2")}, al.Inputs{"count": int64(2), "rank_sum": rat("10", "1")}}}},
		{"fleiss", rank41Fleiss, al.Inputs{"counts": []any{ints(2, 1), ints(0, 3)}}, al.Inputs{"raters_per_item": "3", "item_agreements": []any{rat("1", "3"), rat("1", "1")}, "category_proportions": []any{rat("1", "3"), rat("2", "3")}, "observed_agreement": rat("2", "3"), "expected_agreement": rat("5", "9"), "kappa": rat("1", "4")}},
		{"page", rank41Page, al.Inputs{"blocks": blocks}, al.Inputs{"blocks": int64(2), "treatments": int64(3), "rank_sums": []any{rat("2", "1"), rat("5", "1"), rat("5", "1")}, "statistic": rat("27", "1"), "null_expected": rat("24", "1")}},
		{"jt", rank41Jonckheere, al.Inputs{"groups": groups}, al.Inputs{"concordant": int64(10), "tied": int64(1), "discordant": int64(1), "pairs": int64(12), "statistic": rat("21", "2"), "null_expected": rat("6", "1")}},
		{"quade", rank41Quade, al.Inputs{"blocks": blocks}, al.Inputs{"weighted_rank_sums": []any{rat("-3", "1"), rat("3", "2"), rat("3", "2")}, "ss_total": rat("9", "1"), "ss_treatments": rat("27", "4"), "ss_error": rat("9", "4"), "df_treatment": int64(2), "df_error": int64(2), "statistic": rat("3", "1")}},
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
		{rank41Brunner, al.Inputs{"left": ints(1), "right": ints(2, 3)}, al.Invalid},
		{rank41Kruskal, al.Inputs{"groups": []any{ints(1, 2)}}, al.Invalid},
		{rank41Fleiss, al.Inputs{"counts": []any{ints(1, 1), ints(1, 2)}}, al.Invalid},
		{rank41Page, al.Inputs{"blocks": []any{ints(1, 2), ints(2, 1)}}, al.Invalid},
		{rank41Jonckheere, al.Inputs{"groups": []any{ints(1), ints()}}, al.Invalid},
		{rank41Quade, al.Inputs{"blocks": []any{ints(1, 2, 3), ints(1, 2)}}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
