package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCropPNG(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	pngBytes := func(src image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, src); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	call := func(data string, x, y, w, h int64) (any, error) {
		return c.Invoke(context.Background(), "image.crop_png@1.0.0", al.Inputs{"data": data, "x": x, "y": y, "width": w, "height": h}, al.Limits{})
	}
	enc := base64.StdEncoding.EncodeToString
	dst := func(v any, err error) image.Image {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(v.(string))
		if err != nil {
			t.Fatal(err)
		}
		br := bytes.NewReader(raw)
		image, err := png.Decode(br)
		if err != nil || br.Len() != 0 {
			t.Fatal(err, br.Len())
		}
		return image
	}
	src := image.NewNRGBA64(image.Rect(0, 0, 3, 2))
	zero := color.NRGBA64{R: 40514, G: 700, B: 222, A: 0}
	partial := color.NRGBA64{R: 11111, G: 33333, B: 55555, A: 23009}
	src.SetNRGBA64(1, 1, zero)
	src.SetNRGBA64(2, 1, partial)
	raw := pngBytes(src)
	v := dst(call(enc(raw), 1, 1, 2, 1))
	if v.Bounds() != image.Rect(0, 0, 2, 1) || v.At(0, 0) != zero || v.At(1, 0) != partial {
		t.Fatal(v.Bounds(), v.At(0, 0), v.At(1, 0))
	}

	indexedColor := color.NRGBA{R: 5, G: 213, B: 99, A: 0}
	indexed := image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{color.Black, indexedColor})
	indexed.SetColorIndex(1, 0, 1)
	if p := dst(call(enc(pngBytes(indexed)), 1, 0, 1, 1)).At(0, 0); p != indexedColor {
		t.Fatal(p)
	}

	for _, tc := range []struct{ x, y, w, h int64 }{
		{-1, 0, 1, 1}, {0, -1, 1, 1}, {1, 0, 0, 1}, {0, 0, 1, 0}, {2, 0, 2, 1}, {0, 1, 1, 2}, {math.MaxInt64, 0, 1, 1}, {0, 0, math.MaxInt64, 1},
	} {
		if v, e := call(enc(raw), tc.x, tc.y, tc.w, tc.h); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(tc, v, e)
		}
	}
	for _, s := range []string{enc(raw) + "\n", enc(raw[:len(raw)-1]), enc(append(bytes.Clone(raw), 0)), enc([]byte("not PNG"))} {
		if v, e := call(s, 0, 0, 1, 1); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	wide := enc(pngBytes(image.NewGray(image.Rect(0, 0, resizePNGSide+1, 1))))
	if v, e := call(wide, 0, 0, 1, 1); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
