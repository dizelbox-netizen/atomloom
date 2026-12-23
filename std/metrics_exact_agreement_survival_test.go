package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactAgreementSurvival(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	cls := func(a, b int64) al.Inputs { return al.Inputs{"actual": a, "predicted": b} }
	pair := func(a, b int64) al.Inputs { return al.Inputs{"left": a, "right": b} }
	categories := func(k int64, rows ...any) al.Inputs { return al.Inputs{"class_count": k, "rows": rows} }
	unit := func(r ...any) al.Inputs { return al.Inputs{"ratings": r} }
	observation := func(t, g int64, e bool) al.Inputs { return al.Inputs{"time": t, "group": g, "event": e} }
	cause := func(t, c int64) al.Inputs { return al.Inputs{"time": t, "cause": c} }
	step := func(t, r0, r1, e0, e1, c0, c1 int64, en, ed, vn, vd string) al.Inputs {
		return al.Inputs{"time": t, "risk_0": r0, "risk_1": r1, "events_0": e0, "events_1": e1, "censored_0": c0, "censored_1": c1, "expected_1": rat(en, ed), "variance": rat(vn, vd)}
	}
	risk := func(t, n, c int64, events []any, sn, sd string, inc ...any) al.Inputs {
		return al.Inputs{"time": t, "risk": n, "events": events, "censored": c, "survival": rat(sn, sd), "incidence": inc}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"mcc", stats30MCC, categories(2, cls(0, 0), cls(1, 1)), al.Inputs{"direction": i(1), "mcc_squared": rat("1", "1")}},
		{"mcc_negative", stats30MCC, categories(2, cls(0, 1), cls(1, 0)), al.Inputs{"direction": i(-1), "mcc_squared": rat("1", "1")}},
		{"mcc_null", stats30MCC, categories(2, cls(0, 0), cls(1, 0)), al.Inputs{"direction": nil, "mcc_squared": nil}},
		{"kappa", stats30Kappa, categories(3, pair(0, 0), pair(2, 1)), al.Inputs{"observed_disagreement": rat("1", "2"), "expected_disagreement": rat("3", "2"), "kappa": rat("2", "3")}},
		{"kappa_null", stats30Kappa, categories(2, pair(1, 1)), al.Inputs{"observed_disagreement": rat("0", "1"), "expected_disagreement": rat("0", "1"), "kappa": nil}},
		{"icc", stats30ICC, al.Inputs{"ratings": []any{ints(1, 1), ints(3, 3)}}, al.Inputs{"subject_count": i(2), "rater_count": i(2), "ms_subject": rat("4", "1"), "ms_rater": rat("0", "1"), "ms_error": rat("0", "1"), "icc": rat("1", "1")}},
		{"icc_offset", stats30ICC, al.Inputs{"ratings": []any{ints(1, 3), ints(3, 5)}}, al.Inputs{"subject_count": i(2), "rater_count": i(2), "ms_subject": rat("4", "1"), "ms_rater": rat("4", "1"), "ms_error": rat("0", "1"), "icc": rat("1", "2")}},
		{"alpha", stats30Alpha, al.Inputs{"units": []any{unit(i(0), i(2)), unit(i(0), nil, i(2)), unit(i(99))}}, al.Inputs{"used_units": i(2), "used_ratings": i(4), "observed_disagreement": rat("4", "1"), "expected_disagreement": rat("8", "3"), "alpha": rat("-1", "2")}},
		{"alpha_wide", stats30Alpha, al.Inputs{"units": []any{unit(lo, hi)}}, al.Inputs{"used_units": i(1), "used_ratings": i(2), "observed_disagreement": rat("340282366920938463426481119284349108225", "1"), "expected_disagreement": rat("340282366920938463426481119284349108225", "1"), "alpha": rat("0", "1")}},
		{"alpha_none", stats30Alpha, al.Inputs{"units": []any{unit(nil, i(1))}}, al.Inputs{"used_units": i(0), "used_ratings": i(0), "observed_disagreement": nil, "expected_disagreement": nil, "alpha": nil}},
		{"logrank", stats30Logrank, al.Inputs{"observations": []any{observation(1, 1, true), observation(2, 0, true)}}, al.Inputs{"observed_1": i(1), "expected_1": rat("1", "2"), "observed_minus_expected_1": rat("1", "2"), "variance": rat("1", "4"), "chi_squared": rat("1", "1"), "rows": []any{step(1, 1, 1, 0, 1, 0, 0, "1", "2", "1", "4"), step(2, 1, 0, 1, 0, 0, 0, "0", "1", "0", "1")}}},
		{"logrank_censored", stats30Logrank, al.Inputs{"observations": []any{observation(1, 1, false), observation(1, 0, false)}}, al.Inputs{"observed_1": i(0), "expected_1": rat("0", "1"), "observed_minus_expected_1": rat("0", "1"), "variance": rat("0", "1"), "chi_squared": nil, "rows": []any{step(1, 1, 1, 0, 0, 1, 1, "0", "1", "0", "1")}}},
		{"competing", stats30Competing, al.Inputs{"cause_count": i(2), "observations": []any{cause(1, 1), cause(2, 2), cause(2, 0)}}, []any{risk(1, 3, 0, ints(1, 0), "2", "3", rat("1", "3"), rat("0", "1")), risk(2, 2, 1, ints(0, 1), "1", "3", rat("1", "3"), rat("1", "3"))}},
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
		{stats30MCC, categories(2, cls(0, 2)), al.Invalid},
		{stats30Kappa, categories(1, pair(0, 0)), al.Invalid},
		{stats30ICC, al.Inputs{"ratings": []any{ints(1, 2)}}, al.Invalid},
		{stats30ICC, al.Inputs{"ratings": make([]any, 65)}, al.Limit},
		{stats30Alpha, al.Inputs{"units": []any{unit("x", i(1))}}, al.Invalid},
		{stats30Alpha, al.Inputs{"units": make([]any, 513)}, al.Limit},
		{stats30Logrank, al.Inputs{"observations": []any{observation(1, 1, true)}}, al.Invalid},
		{stats30Logrank, al.Inputs{"observations": make([]any, 257)}, al.Limit},
		{stats30Competing, al.Inputs{"cause_count": i(2), "observations": []any{cause(1, 3)}}, al.Invalid},
		{stats30Competing, al.Inputs{"cause_count": i(2), "observations": make([]any, 129)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
