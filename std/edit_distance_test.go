package std

import (
	"context"
	"errors"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTextEditDistanceUnicode(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		d    int64
	}{
		{"", "", 0}, {"", "😀𐍈", 2}, {"abc", "acb", 2}, {"kitten", "sitting", 3},
		{"ё", "е\u0308", 2}, {"é", "e\u0301", 2}, {"a\u0301a", "aa\u0301", 2},
		{"👩‍💻", "👩💻", 1}, {"a", "A", 1}, {" a", "a", 1}, {"�", "😀", 1},
		{strings.Repeat("a", 1024), strings.Repeat("b", 1024), 1024},
		{strings.Repeat("😀", 2048), "", 2048},
	} {
		for _, v := range [][2]string{{tc.a, tc.b}, {tc.b, tc.a}} {
			o, e := textEditDistance(context.Background(), al.Inputs{"left": v[0], "right": v[1]})
			if e != nil || o != tc.d {
				t.Fatalf("%q / %q: %v,%v want %v", v[0], v[1], o, e, tc.d)
			}
		}
	}
}
func TestTextEditDistanceLimits(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		code al.Code
	}{
		{"\xf0\x9f", "a", al.Invalid},
		{strings.Repeat("😀", 2048) + "x", "", al.Limit},
		{strings.Repeat("a", 2049), "", al.Limit},
		{strings.Repeat("a", 1025), strings.Repeat("b", 1024), al.Limit},
		{strings.Repeat("a", 1025), strings.Repeat("a", 1025), al.Limit},
	} {
		o, e := textEditDistance(context.Background(), al.Inputs{"left": tc.a, "right": tc.b})
		if o != nil || al.CodeOf(e) != tc.code {
			t.Fatal(o, e, tc.code)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if o, e := textEditDistance(ctx, al.Inputs{"left": "a", "right": "a"}); o != nil || !errors.Is(e, context.Canceled) {
		t.Fatal(o, e)
	}
}
