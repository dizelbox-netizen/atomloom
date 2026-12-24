package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactResearchWave44(t *testing.T) {
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		want any
	}{
		{research44Poisson, al.Inputs{"sample": []any{al.Inputs{"value": int64(6), "p_numerator": int64(1), "p_denominator": int64(2)}, al.Inputs{"value": int64(-3), "p_numerator": int64(1), "p_denominator": int64(1)}}}, al.Inputs{"sample_count": int64(2), "total_estimate": al.Inputs{"numerator": "9", "denominator": "1"}, "variance_estimate": al.Inputs{"numerator": "72", "denominator": "1"}}},
		{research44Cox, al.Inputs{"rows": []any{al.Inputs{"time": int64(1), "covariate": int64(0), "event": true}, al.Inputs{"time": int64(1), "covariate": int64(2), "event": true}, al.Inputs{"time": int64(1), "covariate": int64(1), "event": false}, al.Inputs{"time": int64(3), "covariate": int64(3), "event": true}}}, al.Inputs{"event_count": int64(3), "score": al.Inputs{"numerator": "-1", "denominator": "1"}, "information": al.Inputs{"numerator": "5", "denominator": "2"}, "event_times": []any{al.Inputs{"time": int64(1), "risk_count": int64(4), "event_count": int64(2), "score": al.Inputs{"numerator": "-1", "denominator": "1"}, "information": al.Inputs{"numerator": "5", "denominator": "2"}}, al.Inputs{"time": int64(3), "risk_count": int64(1), "event_count": int64(1), "score": al.Inputs{"numerator": "0", "denominator": "1"}, "information": al.Inputs{"numerator": "0", "denominator": "1"}}}}},
		{research44Dirichlet, al.Inputs{"prior": []any{int64(1), int64(2)}, "counts": []any{int64(2), int64(1)}}, al.Inputs{"posterior_parameters": []any{"3", "3"}, "posterior_total": "6", "means": []any{al.Inputs{"numerator": "1", "denominator": "2"}, al.Inputs{"numerator": "1", "denominator": "2"}}, "covariance": []any{[]any{al.Inputs{"numerator": "1", "denominator": "28"}, al.Inputs{"numerator": "-1", "denominator": "28"}}, []any{al.Inputs{"numerator": "-1", "denominator": "28"}, al.Inputs{"numerator": "1", "denominator": "28"}}}}},
		{research44Gini, al.Inputs{"cells": []any{al.Inputs{"partition": int64(0), "class": int64(0), "count": int64(3)}, al.Inputs{"partition": int64(0), "class": int64(1), "count": int64(1)}, al.Inputs{"partition": int64(1), "class": int64(0), "count": int64(1)}, al.Inputs{"partition": int64(1), "class": int64(1), "count": int64(3)}}}, al.Inputs{"total_count": "8", "parent_gini": al.Inputs{"numerator": "1", "denominator": "2"}, "weighted_child_gini": al.Inputs{"numerator": "3", "denominator": "8"}, "gain": al.Inputs{"numerator": "1", "denominator": "8"}, "partitions": []any{al.Inputs{"partition": int64(0), "count": "4", "gini": al.Inputs{"numerator": "3", "denominator": "8"}}, al.Inputs{"partition": int64(1), "count": "4", "gini": al.Inputs{"numerator": "3", "denominator": "8"}}}}},
		{research44Brier, al.Inputs{"observations": []any{al.Inputs{"time": int64(2), "event": true, "survival_numerator": int64(1), "survival_denominator": int64(2), "censor_numerator": int64(1), "censor_denominator": int64(2)}, al.Inputs{"time": int64(2), "event": false, "survival_numerator": int64(1), "survival_denominator": int64(2), "censor_numerator": int64(1), "censor_denominator": int64(2)}, al.Inputs{"time": int64(4), "event": false, "survival_numerator": int64(3), "survival_denominator": int64(4), "censor_numerator": int64(1), "censor_denominator": int64(2)}}, "horizon": int64(2)}, al.Inputs{"count": int64(3), "eligible_count": int64(2), "excluded_count": int64(1), "weighted_sum": al.Inputs{"numerator": "5", "denominator": "8"}, "weight_sum": al.Inputs{"numerator": "4", "denominator": "1"}, "ipcw_brier": al.Inputs{"numerator": "5", "denominator": "24"}}},
		{research44Cluster, al.Inputs{"sizes": []any{int64(2), int64(4)}, "rho_numerator": int64(1), "rho_denominator": int64(2)}, al.Inputs{"cluster_count": int64(2), "individual_count": "6", "size_weighted_cluster_mean": al.Inputs{"numerator": "10", "denominator": "3"}, "design_effect": al.Inputs{"numerator": "13", "denominator": "6"}, "effective_sample_size": al.Inputs{"numerator": "36", "denominator": "13"}}},
	} {
		got, e := tt.f(t.Context(), tt.in)
		if e != nil || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tt.want)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if value, e := tt.f(ctx, tt.in); value != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel %v %v", value, e)
		}
	}
	for _, tt := range []struct {
		f  fn
		in al.Inputs
	}{
		{research44Poisson, al.Inputs{"sample": []any{al.Inputs{"value": int64(1), "p_numerator": int64(0), "p_denominator": int64(1)}}}},
		{research44Cox, al.Inputs{"rows": []any{al.Inputs{"time": int64(-1), "covariate": int64(0), "event": true}}}},
		{research44Dirichlet, al.Inputs{"prior": []any{int64(0), int64(1)}, "counts": []any{int64(1), int64(2)}}},
		{research44Dirichlet, al.Inputs{"prior": []any{int64(1), int64(1)}, "counts": []any{int64(1)}}},
		{research44Gini, al.Inputs{"cells": []any{al.Inputs{"partition": int64(0), "class": int64(0), "count": int64(1)}, al.Inputs{"partition": int64(0), "class": int64(0), "count": int64(2)}, al.Inputs{"partition": int64(1), "class": int64(1), "count": int64(3)}}}},
		{research44Gini, al.Inputs{"cells": []any{al.Inputs{"partition": int64(0), "class": int64(0), "count": int64(1)}}}},
		{research44Brier, al.Inputs{"observations": []any{al.Inputs{"time": int64(2), "event": true, "survival_numerator": int64(1), "survival_denominator": int64(2), "censor_numerator": int64(0), "censor_denominator": int64(1)}}, "horizon": int64(2)}},
		{research44Brier, al.Inputs{"observations": []any{al.Inputs{"time": int64(2), "event": true, "survival_numerator": int64(3), "survival_denominator": int64(2), "censor_numerator": int64(1), "censor_denominator": int64(1)}}, "horizon": int64(2)}},
		{research44Cluster, al.Inputs{"sizes": []any{int64(0), int64(1)}, "rho_numerator": int64(1), "rho_denominator": int64(2)}},
		{research44Cluster, al.Inputs{"sizes": []any{int64(1)}, "rho_numerator": int64(-1), "rho_denominator": int64(2)}},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || e == nil {
			t.Fatalf("expected atomic refusal; got %#v %v", got, e)
		}
	}
}
