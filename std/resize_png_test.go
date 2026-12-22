package std

import (
	"bytes"
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestResizePNGContain(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	makePNG := func(w, h int) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		img.SetNRGBA(1, 1, color.NRGBA{R: 225, B: 30, A: 128})
		var b bytes.Buffer
		if e := png.Encode(&b, img); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	call := func(raw []byte, w, h int64, up bool) (any, error) {
		return c.Invoke(context.Background(), "image.resize_png_contain@1.0.0", al.Inputs{
			"data": base64.StdEncoding.EncodeToString(raw), "box_width": w, "box_height": h, "upscale": up}, al.Limits{})
	}
	src := makePNG(4, 2)
	for _, tc := range []struct {
		w, h, x, y int
		up         bool
	}{
		{2, 2, 2, 1, false}, {8, 8, 4, 2, false}, {8, 8, 8, 4, true},
	} {
		got, e := call(src, int64(tc.w), int64(tc.h), tc.up)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := base64.StdEncoding.DecodeString(got.(string))
		if e != nil {
			t.Fatal(e)
		}
		dst, e := png.Decode(bytes.NewReader(raw))
		if e != nil || dst.Bounds().Dx() != tc.x || dst.Bounds().Dy() != tc.y {
			t.Fatal(tc, dst, e)
		}
		if tc.x == 2 {
			if p := color.NRGBAModel.Convert(dst.At(0, 0)); p != (color.NRGBA{R: 225, B: 30, A: 128}) {
				t.Fatal(p)
			}
			if p := color.NRGBAModel.Convert(dst.At(1, 0)).(color.NRGBA); p.A != 0 {
				t.Fatal(p)
			}
		}
	}
	for _, badPNG := range [][]byte{[]byte("not a PNG"), src[:len(src)-2], append(bytes.Clone(src), 1)} {
		if v, e := call(badPNG, 2, 2, false); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := call(makePNG(2049, 1), 2, 2, false); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := call(src, 2048, 2048, true); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
