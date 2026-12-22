package std

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestBivariateIntAtoms(t *testing.T) {
	var r al.Registry
	if e := registerBivariateInt(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, rows []any, mode, x, y string) (any, error) {
		in := al.Inputs{"rows": rows, "x": x, "y": y}
		if op == "covariance_int" {
			in["mode"] = mode
		}
		return c.Invoke(context.Background(), "metrics."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	p := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	rat := func(a, b string) al.Inputs { return al.Inputs{"numerator": a, "denominator": b} }
	fit := func(n int64, slope, intercept al.Inputs) al.Inputs {
		return al.Inputs{"count": n, "slope": slope, "intercept": intercept}
	}
	points := []any{p(1, 2), p(2, 4), p(3, 5)}
	extremes := []any{p(math.MinInt64, math.MinInt64), p(math.MaxInt64, math.MaxInt64)}
	const hugeVariance = "340282366920938463426481119284349108225"
	for _, tc := range []struct {
		op, mode string
		rows     []any
		want     al.Inputs
		code     al.Code
	}{
		{"covariance_int", "population", points, rat("1", "1"), ""},
		{"covariance_int", "sample", points, rat("3", "2"), ""},
		{"covariance_int", "sample", []any{p(1, 9), p(3, 4)}, rat("-5", "1"), ""},
		{"covariance_int", "population", []any{p(5, -7)}, rat("0", "1"), ""},
		{"covariance_int", "sample", []any{p(5, -7)}, nil, al.Invalid},
		{"covariance_int", "population", []any{}, nil, al.Invalid},
		{"covariance_int", "unqualified", points, nil, al.Invalid},
		{"covariance_int", "population", extremes, rat(hugeVariance, "4"), ""},
		{"covariance_int", "sample", extremes, rat(hugeVariance, "2"), ""},
		{"linear_fit_int", "", points, fit(3, rat("3", "2"), rat("2", "3")), ""},
		{"linear_fit_int", "", []any{p(1, 2), p(3, 1)}, fit(2, rat("-1", "2"), rat("5", "2")), ""},
		{"linear_fit_int", "", []any{p(1, -9), p(3, -9)}, fit(2, rat("0", "1"), rat("-9", "1")), ""},
		{"linear_fit_int", "", extremes, fit(2, rat("1", "1"), rat("0", "1")), ""},
		{"linear_fit_int", "", []any{p(1, 1), p(1, 2)}, nil, al.Invalid},
		{"linear_fit_int", "", []any{p(1, 1)}, nil, al.Invalid},
		{"linear_fit_int", "", []any{al.Inputs{"x": int64(1), "y": "2"}, p(3, 4)}, nil, al.Invalid},
		{"linear_fit_int", "", []any{al.Inputs{"x": int64(1), "y": nil}, p(3, 4)}, nil, al.Invalid},
		{"linear_fit_int", "", []any{al.Inputs{"x": int64(1)}, p(3, 4)}, nil, al.Invalid},
		{"linear_fit_int", "", slices.Repeat([]any{p(0, 0)}, bivariateMaxRows+1), nil, al.Limit},
	} {
		got, e := call(tc.op, tc.rows, tc.mode, "x", "y")
		if tc.code != "" {
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("%s want %s got %v (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	got, e := call("linear_fit_int", []any{points[2], points[1], points[0]}, "", "x", "y")
	if e != nil || !reflect.DeepEqual(got, fit(3, rat("3", "2"), rat("2", "3"))) {
		t.Fatal(got, e)
	}
	got, e = call("linear_fit_int", points, "", "x", "x")
	if e != nil || !reflect.DeepEqual(got, fit(3, rat("1", "1"), rat("0", "1"))) {
		t.Fatal(got, e)
	}
	for _, tc := range []struct {
		field string
		code  al.Code
	}{{"", al.Invalid}, {strings.Repeat("x", 257), al.Limit}} {
		if out, e := call("linear_fit_int", points, "", tc.field, "y"); out != nil || !al.Is(e, tc.code) {
			t.Fatal(out, e)
		}
	}
}
