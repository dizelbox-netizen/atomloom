package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedEntityTags(t *testing.T) {
	ctx := context.Background()
	r := new(al.Registry)
	if err := registerSavedEntityTags(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(ctx, "http."+op+"@1.0.0", in, al.Limits{})
	}
	for _, tc := range []struct {
		wire, opaque string
		weak         bool
	}{
		{` "" `, "", false},
		{` W/"v,2\z" `, `v,2\z`, true},
		{`"A%2Cb"`, "A%2Cb", false},
		{`"` + strings.Repeat("x", 255) + `"`, strings.Repeat("x", 255), false},
	} {
		out, err := call("decode_etag", al.Inputs{"values": []any{tc.wire}})
		if err != nil || !reflect.DeepEqual(out, al.Inputs{"weak": tc.weak, "opaque": tc.opaque}) {
			t.Errorf("%q: %v / %v", tc.wire, out, err)
		}
	}
	for _, invalid := range []string{"*", `"a","b"`, `w/"x"`, `W/ "x"`, `" a"`, `"ñ"`, "\"" + string(rune(127)) + "\"", `"a\"b"`} {
		if out, err := call("decode_etag", al.Inputs{"values": []any{invalid}}); out != nil || !al.Is(err, al.Invalid) {
			t.Errorf("%q expected invalid/no output, got %v / %v", invalid, out, err)
		}
	}
	for _, tc := range []struct {
		request, current string
		exists, matched  bool
		basis            string
	}{
		{` W/"v,2\z", "other" `, `"v,2\z"`, true, true, "weak"},
		{`"alpha"`, `W/"Alpha"`, true, false, "none"},
		{`""`, `W/""`, true, true, "weak"},
		{`"x"`, "", true, false, "none"},
		{"*", "", true, true, "wildcard"},
		{"*", "", false, false, "none"},
		{`"x"`, "", false, false, "none"},
		{strings.Repeat(`"x",`, 31) + `"x"`, `"x"`, true, true, "weak"},
	} {
		current := []any{}
		if tc.current != "" {
			current = append(current, tc.current)
		}
		out, err := call("match_if_none_match", al.Inputs{"request_values": []any{tc.request}, "current_values": current, "exists": tc.exists})
		if err != nil || !reflect.DeepEqual(out, al.Inputs{"matched": tc.matched, "basis": tc.basis}) {
			t.Errorf("%q expected %t/%s, got %v / %v", tc.request, tc.matched, tc.basis, out, err)
		}
	}
	for _, tc := range []struct {
		request, current []any
		exists           bool
		code             al.Code
	}{
		{[]any{`W/"x",?`}, []any{`"x"`}, true, al.Invalid},
		{[]any{`"x",`}, []any{`"x"`}, true, al.Invalid},
		{[]any{`"x", , "y"`}, []any{}, true, al.Invalid},
		{[]any{`*,"x"`}, []any{}, true, al.Invalid},
		{[]any{`"x",*`}, []any{}, true, al.Invalid},
		{[]any{"*"}, []any{`"tag"`}, false, al.Invalid},
		{[]any{"*", `"x"`}, []any{}, true, al.Invalid},
		{[]any{"*"}, []any{`"x"`, `"y"`}, true, al.Invalid},
		{[]any{}, []any{}, true, al.Invalid},
		{[]any{false}, []any{}, true, al.Invalid},
		{[]any{"*"}, []any{`"` + strings.Repeat("x", 256) + `"`}, true, al.Limit},
		{[]any{strings.Repeat(`"x",`, 32) + `"x"`}, []any{`"x"`}, true, al.Limit},
		{[]any{strings.Repeat(" ", 8193)}, []any{}, true, al.Limit},
	} {
		got, err := call("match_if_none_match", al.Inputs{"request_values": tc.request, "current_values": tc.current, "exists": tc.exists})
		if got != nil || !al.Is(err, tc.code) {
			t.Errorf("expected %s without result: %v / %v", tc.code, got, err)
		}
	}
}
