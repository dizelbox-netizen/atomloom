package webdata

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDecodeCacheControlRegistrationAndGolden(t *testing.T) {
	var r al.Registry
	if err := Register(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	src, err := os.ReadFile("../examples/saved-cache-control/input.json")
	if err != nil {
		t.Fatal(err)
	}
	in, err := al.Decode(src)
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Invoke(t.Context(), "http.decode_cache_control@1.0.0", in.(al.Inputs), al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("../examples/saved-cache-control/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := al.Decode(golden)
	if err != nil || !reflect.DeepEqual(out, want.(al.Inputs)["directives"]) {
		t.Fatalf("golden mismatch: %v, %v", out, err)
	}
	for _, tc := range []struct {
		lines []any
		want  string
	}{
		{nil, `[]`},
		{[]any{"x=\"\\z\\ \", Y=A!#$%&'*+-.^_|~"}, `[{"kind":"quoted","name":"x","value":"z "},{"kind":"token","name":"y","value":"A!#$%&'*+-.^_|~"}]`},
	} {
		out, err := decodeCacheControl(t.Context(), tc.lines)
		// Compare normalized JSON to avoid encoder HTML escaping differences.
		wire, e := json.Marshal(out)
		got, e2 := al.Decode(wire)
		want, e3 := al.Decode([]byte(tc.want))
		if err != nil || e != nil || e2 != nil || e3 != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("exact shape: %v %v", out, err)
		}
	}
}

func TestDecodeCacheControlStrictLimitsAndCancellation(t *testing.T) {
	mk := func(n int) []any {
		a := make([]any, n)
		for i := range a {
			a[i] = "x"
		}
		return a
	}
	for _, tc := range []struct {
		lines []any
		code  al.Code
	}{
		{[]any{"valid", ""}, al.Invalid}, {[]any{" "}, al.Invalid},
		{[]any{"x,"}, al.Invalid}, {[]any{",x"}, al.Invalid}, {[]any{"x,,y"}, al.Invalid},
		{[]any{"x y"}, al.Invalid}, {[]any{"x =v"}, al.Invalid}, {[]any{"x= v"}, al.Invalid}, {[]any{"x="}, al.Invalid},
		{[]any{"x=\"open"}, al.Invalid}, {[]any{"x=\"unfinished\\"}, al.Invalid}, {[]any{"x=\"\"junk"}, al.Invalid},
		{[]any{"x=\"bad\t\""}, al.Invalid}, {[]any{"x=\"bad\\\t\""}, al.Invalid}, {[]any{"x=é"}, al.Invalid},
		{[]any{"x=\"é\""}, al.Invalid}, {[]any{"x\r\ny"}, al.Invalid}, {[]any{"x\x00"}, al.Invalid}, {[]any{"x\x7f"}, al.Invalid},
		{[]any{true}, al.Invalid}, {[]any{"valid", int64(2)}, al.Invalid}, {[]any{nil}, al.Invalid},
		{mk(17), al.Limit}, {[]any{strings.Repeat("x,", 64) + "x"}, al.Limit},
		{[]any{strings.Repeat("x", 8192), "y"}, al.Limit},
	} {
		if out, e := decodeCacheControl(t.Context(), tc.lines); out != nil || !al.Is(e, tc.code) {
			t.Fatalf("%q: out=%v code=%v, want %v", tc.lines, out, e, tc.code)
		}
	}
	for _, tc := range []struct {
		lines []any
		n     int
	}{
		{mk(16), 16}, {[]any{strings.Repeat("x,", 63) + "x"}, 64}, {[]any{strings.Repeat("a", 8191), "b"}, 2},
	} {
		out, err := decodeCacheControl(t.Context(), tc.lines)
		rows, ok := out.([]any)
		if err != nil || !ok || len(rows) != tc.n {
			t.Fatalf("boundary refused: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, e := decodeCacheControl(ctx, []any{"x"}); out != nil || !al.Is(e, al.Canceled) {
		t.Fatalf("canceled returned value/error %v/%v", out, e)
	}
}
