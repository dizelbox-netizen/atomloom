package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestArrayMatrixAtoms(t *testing.T) {
	var r al.Registry
	if e := registerArrayMatrix(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, rows, cols []any) (any, error) {
		in := al.Inputs{"rows": rows}
		if op == "matrix_columns" {
			in["columns"] = cols
		}
		return c.Invoke(context.Background(), "array."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	nested := al.Inputs{"n": int64(math.MinInt64)}
	values := []any{[]any{nil, "a", int64(math.MaxInt64)}, []any{false, nested, []any{"z"}}}
	transposed := []any{[]any{nil, false}, []any{"a", nested}, []any{int64(math.MaxInt64), []any{"z"}}}
	empty := []any{}
	tooTall := make([]any, arrayMatrixSideLimit+1)
	for i := range tooTall {
		tooTall[i] = []any{nil}
	}
	excess := make([]any, 33)
	for i := range excess {
		excess[i] = make([]any, 512)
	}
	limit := excess[:32]
	for _, tc := range []struct {
		op         string
		rows, cols []any
		want       any
		code       al.Code
	}{
		{"matrix_shape", values, nil, al.Inputs{"rows": int64(2), "columns": int64(3)}, ""},
		{"matrix_shape", empty, nil, al.Inputs{"rows": int64(0), "columns": int64(0)}, ""},
		{"matrix_shape", limit, nil, al.Inputs{"rows": int64(32), "columns": int64(512)}, ""},
		{"matrix_transpose", values, nil, transposed, ""},
		{"matrix_transpose", transposed, nil, values, ""},
		{"matrix_transpose", empty, nil, empty, ""},
		{"matrix_columns", values, []any{int64(2), int64(0)}, []any{[]any{int64(math.MaxInt64), nil}, []any{[]any{"z"}, false}}, ""},
		{"matrix_columns", empty, []any{int64(0)}, nil, al.Invalid},
		{"matrix_columns", values, empty, nil, al.Invalid},
		{"matrix_columns", values, []any{int64(0), int64(0)}, nil, al.Invalid},
		{"matrix_columns", values, []any{int64(3)}, nil, al.Invalid},
		{"matrix_columns", values, []any{int64(-1)}, nil, al.Invalid},
		{"matrix_columns", values, []any{"0"}, nil, al.Invalid},
		{"matrix_shape", []any{[]any{1}, []any{1, 2}}, nil, nil, al.Invalid},
		{"matrix_shape", []any{[]any{}}, nil, nil, al.Invalid},
		{"matrix_shape", []any{al.Inputs{}}, nil, nil, al.Invalid},
		{"matrix_shape", tooTall, nil, nil, al.Limit},
		{"matrix_shape", []any{make([]any, arrayMatrixSideLimit+1)}, nil, nil, al.Limit},
		{"matrix_shape", excess, nil, nil, al.Limit},
		{"matrix_shape", []any{[]any{strings.Repeat("x", arrayMatrixByteLimit)}}, nil, nil, al.Limit},
	} {
		got, e := call(tc.op, tc.rows, tc.cols)
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s want %s got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
	// Transposition can introduce additional row delimiters. The output has
	// its own exact encoded cap even though this input fits.
	almost := [][]any{make([]any, arrayMatrixSideLimit)}
	for i := range almost[0] {
		almost[0][i] = ""
	}
	almost[0][0] = strings.Repeat("x", arrayMatrixByteLimit-2048)
	if got, e := call("matrix_transpose", []any{almost[0]}, nil); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
	if values[0].([]any)[0] != nil || values[0].([]any)[2] != int64(math.MaxInt64) {
		t.Fatal("input matrix mutated")
	}
}
