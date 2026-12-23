package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactStudyDiagnostics(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	did := func(g, p, y int64) al.Inputs { return al.Inputs{"group": g, "post": p, "outcome": y} }
	cell := func(g, p, c int64, n, d string) al.Inputs {
		return al.Inputs{"group": g, "post": p, "count": c, "mean": rat(n, d)}
	}
	propensity := func(t bool, y, n, d int64) al.Inputs {
		return al.Inputs{"treated": t, "outcome": y, "propensity_numerator": n, "propensity_denominator": d}
	}
	arm := func(t bool, c int64, wn, wd, mn, md, en, ed string) al.Inputs {
		return al.Inputs{"treated": t, "count": c, "weight_sum": rat(wn, wd), "weighted_mean": rat(mn, md), "effective_sample_size": rat(en, ed)}
	}
	synth := func(a, d []any, p, g int64) al.Inputs {
		return al.Inputs{"targets": a, "donors": d, "pre_count": p, "grid_total": g}
	}
	forecast := func(j int64, pre bool, pn, pd, rn, rd string) al.Inputs {
		return al.Inputs{"ordinal": j, "pre": pre, "prediction": rat(pn, pd), "residual": rat(rn, rd)}
	}
	datum := func(x, y int64) al.Inputs { return al.Inputs{"running": x, "outcome": y} }
	line := func(in, id, sn, sd string) al.Inputs {
		return al.Inputs{"intercept": rat(in, id), "slope": rat(sn, sd)}
	}
	cluster := func(g, y int64) al.Inputs { return al.Inputs{"cluster": g, "outcome": y} }
	receipt := func(g, c int64, n, d string) al.Inputs {
		return al.Inputs{"cluster": g, "count": c, "residual_sum": rat(n, d)}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"did", study31DID, al.Inputs{"rows": []any{did(0, 0, 1), did(0, 1, 2), did(1, 0, 1), did(1, 1, 3)}}, al.Inputs{"control_change": rat("1", "1"), "treatment_change": rat("2", "1"), "contrast": rat("1", "1"), "cells": []any{cell(0, 0, 1, "1", "1"), cell(0, 1, 1, "2", "1"), cell(1, 0, 1, "1", "1"), cell(1, 1, 1, "3", "1")}}},
		{"smd", study31SMD, al.Inputs{"left": ints(0, 2), "right": ints(2, 4)}, al.Inputs{"left_mean": rat("1", "1"), "right_mean": rat("3", "1"), "left_variance": rat("1", "1"), "right_variance": rat("1", "1"), "pooled_variance": rat("1", "1"), "direction": i(-1), "smd_squared": rat("4", "1")}},
		{"smd_null", study31SMD, al.Inputs{"left": ints(lo), "right": ints(hi)}, al.Inputs{"left_mean": rat("-9223372036854775808", "1"), "right_mean": rat("9223372036854775807", "1"), "left_variance": rat("0", "1"), "right_variance": rat("0", "1"), "pooled_variance": rat("0", "1"), "direction": i(-1), "smd_squared": nil}},
		{"ipw", study31IPW, al.Inputs{"rows": []any{propensity(false, 1, 1, 2), propensity(true, 3, 1, 2)}}, al.Inputs{"horvitz_thompson": rat("2", "1"), "hajek": rat("2", "1"), "groups": []any{arm(false, 1, "2", "1", "1", "1", "1", "1"), arm(true, 1, "2", "1", "3", "1", "1", "1")}}},
		{"synth", study31Synthetic, synth(ints(1, 4), []any{ints(0, 2), ints(2, 4)}, 1, 2), al.Inputs{"weight_counts": ints(1, 1), "grid_total": i(2), "pre_mse": rat("0", "1"), "rows": []any{forecast(0, true, "1", "1", "0", "1"), forecast(1, false, "3", "1", "1", "1")}}},
		{"synth_tie", study31Synthetic, synth(ints(1), []any{ints(1, 1)}, 1, 2), al.Inputs{"weight_counts": ints(0, 2), "grid_total": i(2), "pre_mse": rat("0", "1"), "rows": []any{forecast(0, true, "1", "1", "0", "1")}}},
		{"rdd", study31RDD, al.Inputs{"rows": []any{datum(-2, 0), datum(-1, 1), datum(0, 4), datum(1, 5)}, "threshold": i(0), "bandwidth": i(2)}, al.Inputs{"defined": true, "left_count": i(2), "right_count": i(2), "left": line("2", "1", "1", "1"), "right": line("4", "1", "1", "1"), "jump": rat("2", "1")}},
		{"rdd_partial", study31RDD, al.Inputs{"rows": []any{datum(lo, 0), datum(0, 4), datum(1, 5)}, "threshold": i(0), "bandwidth": hi}, al.Inputs{"defined": false, "left_count": i(0), "right_count": i(2), "left": nil, "right": line("4", "1", "1", "1"), "jump": nil}},
		{"cluster", study31Cluster, al.Inputs{"rows": []any{cluster(1, 3), cluster(0, 1)}}, al.Inputs{"mean": rat("2", "1"), "cluster_count": i(2), "variance": rat("1", "1"), "clusters": []any{receipt(0, 1, "-1", "1"), receipt(1, 1, "1", "1")}}},
		{"cluster_one", study31Cluster, al.Inputs{"rows": []any{cluster(1, 3), cluster(1, 1)}}, al.Inputs{"mean": rat("2", "1"), "cluster_count": i(1), "variance": nil, "clusters": []any{receipt(1, 2, "0", "1")}}},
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
		{study31DID, al.Inputs{"rows": []any{did(0, 0, 1)}}, al.Invalid},
		{study31DID, al.Inputs{"rows": make([]any, 1025)}, al.Limit},
		{study31SMD, al.Inputs{"left": ints(), "right": ints(1)}, al.Invalid},
		{study31SMD, al.Inputs{"left": make([]any, 1025), "right": ints(1)}, al.Limit},
		{study31IPW, al.Inputs{"rows": []any{propensity(true, 1, 0, 1)}}, al.Invalid},
		{study31IPW, al.Inputs{"rows": make([]any, 129)}, al.Limit},
		{study31Synthetic, synth(ints(1), []any{ints(1)}, 1, 13), al.Limit},
		{study31Synthetic, synth(ints(1, 2), []any{ints(1)}, 1, 2), al.Invalid},
		{study31RDD, al.Inputs{"rows": []any{datum(0, 1)}, "threshold": i(0), "bandwidth": i(0)}, al.Invalid},
		{study31RDD, al.Inputs{"rows": make([]any, 1025), "threshold": i(0), "bandwidth": i(1)}, al.Limit},
		{study31Cluster, al.Inputs{"rows": []any{al.Inputs{"outcome": i(1)}}}, al.Invalid},
		{study31Cluster, al.Inputs{"rows": make([]any, 1025)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
