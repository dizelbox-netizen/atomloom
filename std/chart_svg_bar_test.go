package std

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSVGBarInt(t *testing.T) {
	r := new(al.Registry)
	if e := registerSVGBar(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(rows []any, w, h int64, title string) (any, error) {
		return c.Invoke(context.Background(), "chart.svg_bar_int@1.0.0",
			al.Inputs{"rows": rows, "width": w, "height": h, "title": title, "label": "name", "value": "n"}, al.Limits{})
	}
	row := func(name string, n any) al.Inputs { return al.Inputs{"name": name, "n": n} }
	input := []any{row("Поступление", int64(1<<63-1)), row("<b>отток</b>", int64(-1<<63)), row("zero", int64(0))}
	v, e := call(input, 640, 180, "Review & exact")
	if e != nil {
		t.Fatal(e)
	}
	s := v.(string)
	if again, e := call(input, 640, 180, "Review & exact"); e != nil || again != v {
		t.Fatalf("nondeterminism %v", e)
	}
	for _, token := range []string{`x1="348"`, `width="132"`, `width="0"`, `>9223372036854775807<`, `>-9223372036854775808<`, `&lt;b&gt;отток&lt;/b&gt;`, `Review &amp; exact`} {
		if !strings.Contains(s, token) {
			t.Fatalf("missing %q in controlled SVG", token)
		}
	}
	for _, tc := range []struct {
		n    int64
		axis string
	}{
		{0, `x1="348"`}, {7, `x1="216"`}, {-7, `x1="480"`},
	} {
		v, e := call([]any{row("only", tc.n)}, 640, 120, "Only")
		if e != nil || !strings.Contains(v.(string), tc.axis) {
			t.Fatalf("constant %d axis: %v", tc.n, e)
		}
	}
	reject := func(want al.Code, rows []any, w, h int64, title string) {
		t.Helper()
		if v, e := call(rows, w, h, title); v != nil || !al.Is(e, want) {
			t.Fatalf("wanted %s: %v / %v", want, v, e)
		}
	}
	reject(al.Invalid, []any{}, 640, 120, "Empty")
	reject(al.Invalid, input, 400, 120, "Small")
	reject(al.Limit, input, 1601, 120, "Large")
	reject(al.Invalid, []any{row("a", int64(1)), row("b", int64(1)), row("c", int64(1))}, 640, 120, "No vertical room")
	reject(al.Invalid, input, 640, 180, "title\nbreak")
	for _, bad := range []any{row("wrong", "7"), row("\u202ea", int64(1)), row("a\x00", int64(1)), row("bad\uffff", int64(2)), row(strings.Repeat("a", 25), int64(1)), al.Inputs{"name": "missing"}} {
		reject(al.Invalid, append(append([]any{}, input...), bad), 640, 240, "Invalid tail")
	}
	many := make([]any, 65)
	for i := range many {
		many[i] = row("a", int64(1))
	}
	reject(al.Limit, many, 640, 1600, "Too many")
}
