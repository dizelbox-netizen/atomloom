package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestOptCertWave137Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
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
	d := read("../examples/optcert-wave137/input.json")
	want := read("../examples/optcert-wave137/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"ilp", o137ILP, []string{"lower", "upper", "constraints", "objective"}},
		{"frontier", o137Bi, []string{"lower", "upper", "constraints", "objectives"}},
		{"iis", o137IIS, []string{"lower", "upper", "constraints"}},
		{"farkas", o137Farkas, []string{"constraints", "multipliers"}},
		{"dual", o137Dual, []string{"lower", "upper", "constraints", "objective", "point", "row_dual", "lower_dual", "upper_dual"}},
		{"tu", o137TU, []string{"matrix"}},
		{"circulation", o137Circulate, []string{"balances", "arcs"}},
		{"hoffman", o137Hoffman, []string{"balances", "arcs"}},
		{"assignment", o137Assign, []string{"capacities", "choices"}},
		{"recourse", o137Recourse, []string{"plans", "scenarios"}},
		{"cover", o137Cover, []string{"weights", "capacity", "point"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			before, _ := json.Marshal(in)
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, e := json.Marshal(want[c.name])
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestOptCertWave137Refusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{o137ILP, `{"lower":false,"upper":[3,3],"constraints":[{"coefficients":[1,2],"rhs":4},{"coefficients":[-1,-1],"rhs":-2}],"objective":[-2,1]}`, al.Invalid},
		{o137Bi, `{"lower":false,"upper":[3,3],"constraints":[{"coefficients":[1,1],"rhs":3}],"objectives":[[-1,0],[0,-1]]}`, al.Invalid},
		{o137IIS, `{"lower":false,"upper":[2,2],"constraints":[{"coefficients":[1,0],"rhs":0},{"coefficients":[-1,0],"rhs":-1},{"coefficients":[0,1],"rhs":0},{"coefficients":[0,-1],"rhs":-1}]}`, al.Invalid},
		{o137Farkas, `{"constraints":false,"multipliers":[{"numerator":1,"denominator":1},{"numerator":1,"denominator":1}]}`, al.Invalid},
		{o137Dual, `{"lower":false,"upper":[4,4],"constraints":[{"coefficients":[-1,-1],"rhs":-2}],"objective":[1,2],"point":[{"numerator":2,"denominator":1},{"numerator":0,"denominator":1}],"row_dual":[{"numerator":1,"denominator":1}],"lower_dual":[{"numerator":0,"denominator":1},{"numerator":1,"denominator":1}],"upper_dual":[{"numerator":0,"denominator":1},{"numerator":0,"denominator":1}]}`, al.Invalid},
		{o137TU, `{"matrix":false}`, al.Invalid},
		{o137Circulate, `{"balances":false,"arcs":[{"to":1,"lower":1,"upper":3,"from":0,"cost":2},{"to":2,"lower":0,"upper":3,"from":1,"cost":-4},{"to":0,"lower":0,"upper":3,"from":2,"cost":1},{"to":0,"lower":0,"upper":2,"from":0,"cost":-1}]}`, al.Invalid},
		{o137Hoffman, `{"balances":false,"arcs":[{"to":1,"lower":1,"upper":3,"from":0},{"to":2,"lower":0,"upper":3,"from":1},{"to":0,"lower":0,"upper":3,"from":2},{"to":0,"lower":0,"upper":2,"from":0}]}`, al.Invalid},
		{o137Assign, `{"capacities":false,"choices":[[{"resource":2,"cost":1},{"resource":2,"cost":3}],[{"resource":2,"cost":-1},{"resource":1,"cost":2}],[null,{"resource":2,"cost":1}]]}`, al.Invalid},
		{o137Recourse, `{"plans":false,"scenarios":[{"probability":{"numerator":1,"denominator":3},"options":[{"required":[1,1],"cost":8},{"required":[2,1],"cost":2}]},{"probability":{"numerator":2,"denominator":3},"options":[{"required":[1,2],"cost":8},{"required":[2,2],"cost":0}]}]}`, al.Invalid},
		{o137Cover, `{"weights":false,"capacity":3,"point":[{"numerator":3,"denominator":4},{"numerator":3,"denominator":4},{"numerator":0,"denominator":1}]}`, al.Invalid},
		{o137ILP, `{"lower":[0,0],"upper":[-1,3],"constraints":[{"coefficients":[1,2],"rhs":4},{"coefficients":[-1,-1],"rhs":-2}],"objective":[-2,1]}`, al.Invalid},
		{o137ILP, `{"lower":[0,0],"upper":[1000000,1000000],"constraints":[{"coefficients":[1,2],"rhs":4},{"coefficients":[-1,-1],"rhs":-2}],"objective":[-2,1]}`, al.Limit},
		{o137Farkas, `{"constraints":[{"coefficients":[1],"rhs":0},{"coefficients":[-1],"rhs":-1}],"multipliers":[{"numerator":-1,"denominator":1},{"numerator":1,"denominator":1}]}`, al.Invalid},
		{o137Dual, `{"lower":[0,0],"upper":[4,4],"constraints":[{"coefficients":[-1,-1],"rhs":-2}],"objective":[1,2],"point":[{"numerator":1,"denominator":0},{"numerator":0,"denominator":1}],"row_dual":[{"numerator":1,"denominator":1}],"lower_dual":[{"numerator":0,"denominator":1},{"numerator":1,"denominator":1}],"upper_dual":[{"numerator":0,"denominator":1},{"numerator":0,"denominator":1}]}`, al.Invalid},
		{o137TU, `{"matrix":[[1,1,1,1,1,1,1]]}`, al.Limit},
		{o137Circulate, `{"balances":[0,0,1],"arcs":[{"to":1,"lower":1,"upper":3,"from":0,"cost":2},{"to":2,"lower":0,"upper":3,"from":1,"cost":-4},{"to":0,"lower":0,"upper":3,"from":2,"cost":1},{"to":0,"lower":0,"upper":2,"from":0,"cost":-1}]}`, al.Invalid},
		{o137Hoffman, `{"balances":[1,0,-1],"arcs":[{"to":1,"lower":1,"upper":0,"from":0},{"to":2,"lower":0,"upper":3,"from":1},{"to":0,"lower":0,"upper":3,"from":2},{"to":0,"lower":0,"upper":2,"from":0}]}`, al.Invalid},
		{o137Recourse, `{"plans":[{"capacity":[1,1],"cost":1},{"capacity":[2,1],"cost":3},{"capacity":[2,2],"cost":4}],"scenarios":[{"probability":{"numerator":1,"denominator":2},"options":[{"required":[1,1],"cost":8},{"required":[2,1],"cost":2}]},{"probability":{"numerator":2,"denominator":3},"options":[{"required":[1,2],"cost":8},{"required":[2,2],"cost":0}]}]}`, al.Invalid},
		{o137Cover, `{"weights":[2,2,3],"capacity":3,"point":[{"numerator":1,"denominator":1},{"numerator":3,"denominator":4},{"numerator":0,"denominator":1}]}`, al.Invalid},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.fn(t.Context(), v.(al.Inputs))
		if got != nil || al.CodeOf(e) != c.code {
			t.Fatalf("%s: result=%v got %v want %v", c.raw, got, e, c.code)
		}
	}
}

func TestOptCertWave137AssignmentGlobalChoiceProduct(t *testing.T) {
	caps := []any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0)}
	jobs := []any{}
	for i := 0; i < 6; i++ {
		row := []any{}
		for j := 0; j < 8; j++ {
			row = append(row, al.Inputs{"resource": int64(0), "cost": int64(0)})
		}
		jobs = append(jobs, row)
	}
	empty := make([]any, 8)
	all := append(append([]any{}, jobs...), empty)
	got, e := o137Assign(t.Context(), al.Inputs{"capacities": caps, "choices": all})
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(got)
	if string(b) != `{"assignment":null,"cost":null,"found":false,"resource_used":null}` {
		t.Fatal(string(b))
	}
	invalid := append([]any{}, empty...)
	invalid[0] = false
	all = append(append([]any{}, jobs...), invalid)
	if got, e = o137Assign(t.Context(), al.Inputs{"capacities": caps, "choices": all}); got != nil || al.CodeOf(e) != al.Invalid {
		t.Fatal(got, e)
	}
	if got, e = o137Assign(t.Context(), al.Inputs{"capacities": caps, "choices": jobs}); got != nil || al.CodeOf(e) != al.Limit {
		t.Fatal(got, e)
	}
}
