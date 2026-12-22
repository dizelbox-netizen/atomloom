package textdsl

import (
	"strings"
	"testing"
)

func TestRewireLetReferenceExactToken(t *testing.T) {
	const src = "loom 1;\r\nformula wire;\r\ninput left: int64;\r\ninput backup: int64;\r\n" +
		"let calculate = integer.add@1.0.0( # $inputs.left Русский\r\n  left = # $inputs.left\r\n  $inputs.left, right = -9223372036854775808\r\n); # $inputs.left\r\n" +
		"output result = $steps.calculate;\r\noutput literal = \"$inputs.left\";\r\n"
	got, e := RewireLetReference([]byte(src), "calculate", "left", "$inputs.left", "$inputs.backup")
	want := strings.Replace(src, "  $inputs.left, right", "  $inputs.backup, right", 1)
	if e != nil || string(got) != want {
		t.Fatalf("%v\n%q\nwant %q", e, got, want)
	}
	for _, x := range []struct{ step, port, old, next string }{
		{"calculate", "right", "$inputs.left", "$inputs.backup"},
		{"calculate", "left", "$inputs.backup", "$inputs.left"},
		{"calculate", "left", "$inputs.left", "$steps.calculate # injected comment"},
		{"calculate", "left", "$inputs.left", "$inputs.left"},
		{"result", "left", "$inputs.left", "$inputs.backup"},
	} {
		if _, e := RewireLetReference([]byte(src), x.step, x.port, x.old, x.next); e == nil {
			t.Fatal("accepted", x)
		}
	}
}
