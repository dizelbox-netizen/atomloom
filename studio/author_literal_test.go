package studio

import (
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestAuthorExactScalarBindings(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
		kind            al.Kind
		code            al.Code
	}{
		{"max", "9223372036854775807", `{"value":9223372036854775807}`, al.Int, ""},
		{"min", "-9223372036854775808", `{"value":-9223372036854775808}`, al.Int, ""},
		{"zero", "0", `{"value":0}`, al.Int, ""},
		{"empty-string", `""`, `{"value":""}`, al.String, ""},
		{"literal-false", "false", `{"value":false}`, al.Bool, ""},
		{"null", "null", `{"value":null}`, al.Null, ""},
		{"overflow", "9223372036854775808", "", al.Int, al.Invalid},
		{"fraction", "1.5", "", al.Int, al.Invalid},
		{"number-string", `"0"`, "", al.Int, al.Invalid},
		{"only-composites-through-refs", "[]", "", al.Array, al.Invalid},
		{"trailing-input", "true false", "", al.Bool, al.Invalid},
		{"size", `"` + strings.Repeat("x", authorLiteralMaxBytes) + `"`, "", al.String, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expr, e := authorLiteral(al.Inputs{"literal": tc.raw}, tc.kind)
			if tc.code != "" {
				if !al.Is(e, tc.code) {
					t.Fatalf("%v; want %s", e, tc.code)
				}
				return
			}
			b, marshal := json.Marshal(expr)
			if e != nil || marshal != nil || string(b) != tc.want {
				t.Fatalf("%s %v %v; want %s", b, e, marshal, tc.want)
			}
		})
	}
}
