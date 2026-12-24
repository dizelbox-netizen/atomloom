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

func TestMLWave70ExactExample(t *testing.T) {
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
	d := read("../examples/ml-wave70/input.json")
	want := read("../examples/ml-wave70/expected.json")
	cases := []struct {
		name  string
		fn    func(context.Context, al.Inputs) (any, error)
		keys  []string
		alias map[string]string
	}{
		{"kmeans", m70KMeans, []string{"points", "seeds", "iterations"}, nil}, {"medoids", m70Medoids, []string{"points", "k"}, nil}, {"ch", m70CH, []string{"points", "labels"}, nil}, {"dunn", m70Dunn, []string{"points", "labels"}, nil}, {"bcubed", m70BCubed, []string{"rows"}, map[string]string{"rows": "agreement_rows"}}, {"silhouette", m70Silhouette, []string{"points", "labels"}, nil}, {"stump", m70Stump, []string{"rows"}, map[string]string{"rows": "stump_rows"}}, {"nb", m70NB, []string{"training", "queries", "pseudocount"}, map[string]string{"training": "nb_training", "queries": "nb_queries"}}, {"lda", m70LDA, []string{"training", "queries"}, map[string]string{"training": "lda_training", "queries": "lda_queries"}}, {"conformal", m70Conformal, []string{"calibration", "probabilities", "scale", "alpha_numerator", "alpha_denominator"}, nil}, {"importance", m70Importance, []string{"rows", "coefficients", "intercept", "features"}, map[string]string{"rows": "importance_rows"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				v := k
				if a := c.alias[k]; a != "" {
					v = a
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
func TestMLWave70Boundaries(t *testing.T) {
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
	reject(m70KMeans, al.Inputs{"points": []any{ints(0), ints(1)}, "seeds": ints(0, 0), "iterations": int64(2)}, al.Invalid)
	check(m70KMeans, al.Inputs{"points": []any{ints(5), ints(5)}, "seeds": ints(0, 1), "iterations": int64(2)}, al.Inputs{"assignments": ints(0, 0), "clusters": []any{al.Inputs{"cluster": int64(0), "center": []any{"5"}, "count": int64(2)}, al.Inputs{"cluster": int64(1), "center": []any{"5"}, "count": int64(0)}}, "objective_sse": "0", "iterations": int64(2), "converged": true})
	check(m70Medoids, al.Inputs{"points": []any{ints(0), ints(0), ints(1)}, "k": int64(2)}, al.Inputs{"medoids": ints(0, 2), "assignments": ints(0, 0, 2), "objective_squared": "0"})
	check(m70CH, al.Inputs{"points": []any{ints(0), ints(0), ints(1), ints(1)}, "labels": ints(0, 0, 1, 1)}, al.Inputs{"within_scatter": "0", "between_scatter": "1", "index": nil})
	check(m70Dunn, al.Inputs{"points": []any{ints(math.MinInt64), ints(math.MaxInt64)}, "labels": ints(0, 1)}, al.Inputs{"minimum_cross_squared": "340282366920938463426481119284349108225", "maximum_within_squared": "0", "dunn_squared": nil})
	reject(m70BCubed, al.Inputs{"rows": []any{al.Inputs{"reference": int64(0), "predicted": true}}}, al.Invalid)
	reject(m70Silhouette, al.Inputs{"points": []any{ints(0), ints(1)}, "labels": ints(0)}, al.Invalid)
	reject(m70Stump, al.Inputs{"rows": []any{al.Inputs{"features": ints(0), "label": int64(0), "weight": int64(0)}, al.Inputs{"features": ints(1), "label": int64(1), "weight": int64(1)}}}, al.Invalid)
	reject(m70NB, al.Inputs{"training": []any{al.Inputs{"features": ints(0), "label": int64(0)}, al.Inputs{"features": ints(2), "label": int64(1)}}, "queries": []any{ints(0)}, "pseudocount": int64(1)}, al.Invalid)
	reject(m70LDA, al.Inputs{"training": []any{al.Inputs{"features": ints(0), "label": int64(0)}, al.Inputs{"features": ints(0), "label": int64(0)}, al.Inputs{"features": ints(1), "label": int64(1)}, al.Inputs{"features": ints(1), "label": int64(1)}}, "queries": []any{ints(0)}}, al.Invalid)
	check(m70Conformal, al.Inputs{"calibration": []any{al.Inputs{"probabilities": ints(math.MaxInt64, 0), "actual": int64(0)}}, "probabilities": ints(0, math.MaxInt64), "scale": int64(math.MaxInt64), "alpha_numerator": int64(1), "alpha_denominator": int64(math.MaxInt64)}, al.Inputs{"rank": int64(2), "threshold_nonconformity": int64(math.MaxInt64), "classes": ints(0, 1)})
	reject(m70Importance, al.Inputs{"rows": []any{al.Inputs{"features": ints(0), "target": int64(0)}, al.Inputs{"features": ints(1), "target": int64(1)}}, "coefficients": ints(1), "intercept": int64(0), "features": ints(0, 0)}, al.Limit)
	reject(m70Importance, al.Inputs{"rows": []any{al.Inputs{"features": ints(0, 0), "target": int64(0)}, al.Inputs{"features": ints(1, 0), "target": int64(1)}}, "coefficients": ints(1, 0), "intercept": int64(0), "features": ints(0, 0)}, al.Invalid)
}
