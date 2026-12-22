package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWordTextAtoms(t *testing.T) {
	var r al.Registry
	if e := registerWordText(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	invoke := func(op, text string, width int64) (any, error) {
		in := al.Inputs{"text": text}
		if op == "word_windows" {
			in["width"] = width
		}
		return c.Invoke(context.Background(), "text."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	const text = "\u0301É-té! a\u0301 中٣ É"
	span := func(word string, start, end int64) al.Inputs {
		return al.Inputs{"word": word, "start_byte": start, "end_byte": end}
	}
	window := func(body string, start, end int64) al.Inputs {
		return al.Inputs{"text": body, "start_byte": start, "end_byte": end}
	}
	frequency := func(word string, count int64) al.Inputs { return al.Inputs{"word": word, "count": count} }
	for _, tc := range []struct {
		op, text string
		width    int64
		want     []any
		code     al.Code
	}{
		{"word_spans", text, 0, []any{span("É", 2, 4), span("té", 5, 8), span("a\u0301", 10, 13), span("中٣", 14, 19), span("É", 20, 22)}, ""},
		{"word_frequency", text, 0, []any{frequency("a\u0301", 1), frequency("té", 1), frequency("É", 2), frequency("中٣", 1)}, ""},
		{"word_frequency", "é e\u0301 É é", 0, []any{frequency("e\u0301", 1), frequency("É", 1), frequency("é", 2)}, ""},
		{"word_frequency", "Ёж Ёж ёж", 0, []any{frequency("Ёж", 2), frequency("ёж", 1)}, ""},
		{"word_windows", text, 2, []any{window("É-té", 2, 8), window("té! a\u0301", 5, 13), window("a\u0301 中٣", 10, 19), window("中٣ É", 14, 22)}, ""},
		{"word_windows", "prefix -A\r\nB! suffix", 2, []any{window("prefix -A", 0, 9), window("A\r\nB", 8, 12), window("B! suffix", 11, 20)}, ""},
		{"word_windows", "A", 2, []any{}, ""},
		{"word_spans", "🧪-\u0301", 0, []any{}, ""},
		{"word_frequency", "", 0, []any{}, ""},
		{"word_windows", "x", 0, nil, al.Invalid},
		{"word_windows", "x", 65, nil, al.Invalid},
		{"word_frequency", strings.Repeat("X ", wordTextMaxWords+1), 0, nil, al.Limit},
		{"word_spans", strings.Repeat("x", wordTextInputBytes+1), 0, nil, al.Limit},
		{"word_windows", strings.Repeat(strings.Repeat("a", 50)+" ", 2000), 64, nil, al.Limit},
	} {
		got, e := invoke(tc.op, tc.text, tc.width)
		if tc.code != "" {
			if !al.Is(e, tc.code) || got != nil {
				t.Fatalf("%s: want %s got %T %v", tc.op, tc.code, got, e)
			}
			continue
		}
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: want %v; got %v (%v)", tc.op, tc.want, got, e)
		}
	}
}
