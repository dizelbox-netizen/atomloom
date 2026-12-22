package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTilePNG(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	encode := func(img image.Image) string {
		var b bytes.Buffer
		if e := png.Encode(&b, img); e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	call := func(tiles []any, cols int64) (any, error) {
		return c.Invoke(context.Background(), "image.tile_png@1.0.0", al.Inputs{"tiles": tiles, "columns": cols}, al.Limits{})
	}
	hidden := color.NRGBA{R: 213, G: 50, B: 88, A: 0}
	first := image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{hidden})
	second := image.NewNRGBA64(image.Rect(0, 0, 1, 1))
	partial := color.NRGBA64{R: 42, G: 65002, B: 754, A: 127}
	second.SetNRGBA64(0, 0, partial)
	third := image.NewGray16(image.Rect(0, 0, 1, 1))
	third.SetGray16(0, 0, color.Gray16{Y: 31001})
	v, e := call([]any{encode(first), encode(second), encode(third)}, 2)
	if e != nil {
		t.Fatal(e)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(v.(string))
	if e != nil {
		t.Fatal(e)
	}
	reader := bytes.NewReader(b)
	out, e := png.Decode(reader)
	if e != nil || reader.Len() != 0 || out.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatal(out, e)
	}
	for i, want := range []color.NRGBA64{
		{R: 213 * 257, G: 50 * 257, B: 88 * 257, A: 0}, partial, {R: 31001, G: 31001, B: 31001, A: 65535}, {},
	} {
		if p := out.At(i%2, i/2); p != want {
			t.Fatal(i, p, want)
		}
	}
	src := encode(first)
	raw, _ := base64.StdEncoding.DecodeString(src)
	trailing := base64.StdEncoding.EncodeToString(append(raw, 1))
	wide := encode(image.NewGray(image.Rect(0, 0, 1025, 1)))
	var tooMany []any
	for len(tooMany) <= tilePNGCount {
		tooMany = append(tooMany, src)
	}
	for _, tc := range []struct {
		tiles []any
		cols  int64
		code  al.Code
	}{
		{nil, 1, al.Invalid}, {[]any{src}, 0, al.Invalid}, {[]any{src}, 2, al.Invalid},
		{[]any{src, true}, 1, al.Invalid}, {[]any{src, wide}, 1, al.Invalid},
		{[]any{src, trailing}, 1, al.Invalid}, {[]any{src, "AAAA"}, 1, al.Invalid},
		{[]any{src, src + "\n"}, 1, al.Invalid}, {[]any{wide, wide}, 2, al.Limit},
		{tooMany, 1, al.Limit},
	} {
		if v, e := call(tc.tiles, tc.cols); v != nil || !al.Is(e, tc.code) {
			t.Fatal(v, e, tc.code)
		}
	}
}
