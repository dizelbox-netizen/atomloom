package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONIntakeAtoms(t *testing.T) {
	var r al.Registry
	if e := registerJSONIntake(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op, text string) (any, error) {
		return c.Invoke(context.Background(), "json."+op+"@1.0.0", al.Inputs{"text": text}, al.Limits{Bytes: 4 << 20})
	}
	shape := func(k string, d, o, a, s int64) al.Inputs {
		return al.Inputs{"kind": k, "depth": d, "objects": o, "arrays": a, "scalars": s}
	}
	canonical := []any{al.Inputs{"n": int64(math.MaxInt64), "child": []any{nil, "好"}}, int64(math.MinInt64), false}
	deep := func(n int) string { return strings.Repeat("[", n) + "null" + strings.Repeat("]", n) }
	for _, tc := range []struct {
		op, text string
		want     any
		code     al.Code
	}{
		{"decode_array", `[{"n":9223372036854775807,"child":[null,"好"]},-9223372036854775808,false]`, canonical, ""},
		{"decode_records", `[{"n":9223372036854775807},{"n":null}]`, []any{al.Inputs{"n": int64(math.MaxInt64)}, al.Inputs{"n": nil}}, ""},
		{"decode_records", `[]`, []any{}, ""},
		{"decode_array", `{}`, nil, al.Invalid},
		{"decode_records", `[[{"n":1}]]`, nil, al.Invalid},
		{"decode_records", `[{},null]`, nil, al.Invalid},
		{"decode_array", `[{"x":1,"x":2}]`, nil, al.Invalid},
		{"decode_array", `[9223372036854775808]`, nil, al.Invalid},
		{"decode_array", `[1.0]`, nil, al.Invalid},
		{"decode_array", `[1e0]`, nil, al.Invalid},
		{"decode_array", `[] []`, nil, al.Invalid},
		{"inspect_document", `{"keyNamesDoNotCount":[{"x":null},[true,42],{},[]],"another":"private"}`, shape("object", 4, 3, 3, 4), ""},
		{"inspect_document", `[{},{}]`, shape("array", 2, 2, 1, 0), ""},
		{"inspect_document", `null`, shape("null", 1, 0, 0, 1), ""},
		{"inspect_document", `"private"`, shape("string", 1, 0, 0, 1), ""},
		{"inspect_document", deep(47), shape("array", 48, 0, 47, 1), ""},
		{"inspect_document", deep(48), nil, al.Limit},
		{"inspect_document", "[" + strings.Repeat("0,", jsonIntakeMaxNodes-1) + "0]", nil, al.Limit},
		{"inspect_document", strings.Repeat(" ", jsonIntakeMaxInput+1), nil, al.Limit},
		{"decode_array", `["` + strings.Repeat("<", jsonIntakeMaxOutput/6+1) + `"]`, nil, al.Limit},
	} {
		got, e := call(tc.op, tc.text)
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s want %s got %T (%v)", tc.op, tc.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s want %v got %v (%v)", tc.op, tc.want, got, e)
		}
	}
}
