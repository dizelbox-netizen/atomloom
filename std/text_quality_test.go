package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTextQualityContracts(t *testing.T) {
	r := new(al.Registry)
	if err := registerTextQuality(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	textIn := func(s string) al.Inputs { return al.Inputs{"text": s} }
	sliceIn := func(start, end int64) al.Inputs {
		return al.Inputs{"text": "A\u0301🧪", "start": start, "end": end}
	}
	tests := []struct {
		name, op string
		in       al.Inputs
		want     any
		invalid  bool
	}{
		{"count code points, not bytes or clusters", "rune_count", textIn("A\u0301🧪"), int64(3), false},
		{"slice multibyte point", "rune_slice", sliceIn(2, 3), "🧪", false},
		{"slice final boundary", "rune_slice", sliceIn(3, 3), "", false},
		{"slice internal position", "rune_slice", sliceIn(1, 2), "\u0301", false},
		{"reject past point count", "rune_slice", sliceIn(3, 4), nil, true},
		{"reject reversed range", "rune_slice", sliceIn(2, 1), nil, true},
		{"reject negative index", "rune_slice", sliceIn(-1, 1), nil, true},
		{"reject oversized offset", "rune_slice", sliceIn(0, math.MaxInt64), nil, true},
		{"normalize mixed breaks", "normalize_newlines", textIn("a\r\nb\rc\u0085d\u2028e\u2029"), "a\nb\nc\nd\ne\n", false},
		{"collapse Unicode whitespace", "collapse_space", textIn("\tfoo\u2003 \u00a0bar\n baz "), "foo bar baz", false},
		{"ignore phantom line after final delimiter", "line_metrics", textIn("привет\r\n \u2003\rapple\n"), al.Inputs{"lines": int64(3), "nonblank": int64(2), "longest_runes": int64(6)}, false},
		{"count an empty terminated line", "line_metrics", textIn("\r\n"), al.Inputs{"lines": int64(1), "nonblank": int64(0), "longest_runes": int64(0)}, false},
		{"empty document has zero lines", "line_metrics", textIn(""), al.Inputs{"lines": int64(0), "nonblank": int64(0), "longest_runes": int64(0)}, false},
		{"remove ASCII and C1 controls, preserve tab and line endings", "strip_controls", textIn("\u0000a\x1b\u0080\tб\r\n"), "a\tб\r\n", false},
		{"remove bidi controls but preserve ZWJ and Arabic letters", "strip_bidi_controls", textIn("\u061c\u202eع\u200dر\u2069"), "ع\u200dر", false},
		{"dedent shared literal prefix", "strip_common_indent", textIn("\t  a\r\n\t    б\n \t\n"), "a\n  б\n\n", false},
		{"do not equate tabs to spaces", "strip_common_indent", textIn("\ta\n  b"), "\ta\n  b", false},
		{"reject missing input", "normalize_newlines", al.Inputs{}, nil, true},
		{"reject wrongly typed input", "line_metrics", al.Inputs{"text": false}, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Invoke(context.Background(), "text."+tc.op+"@1.0.0", tc.in, al.Limits{})
			if tc.invalid {
				if !al.Is(err, al.Invalid) {
					t.Fatalf("wanted invalid_input, got %v", err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v (%v), wanted %#v", got, err, tc.want)
			}
		})
	}
}
