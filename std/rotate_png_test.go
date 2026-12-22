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

func TestRotatePNG(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	encode := func(img image.Image) string {
		var b bytes.Buffer
		if e := png.Encode(&b, img); e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	call := func(s string, degrees any) (any, error) {
		return c.Invoke(context.Background(), "image.rotate_png@1.0.0", al.Inputs{"data": s, "clockwise_degrees": degrees}, al.Limits{})
	}
	decode := func(out any, e error) image.Image {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
		raw, e := base64.StdEncoding.Strict().DecodeString(out.(string))
		if e != nil {
			t.Fatal(e)
		}
		br := bytes.NewReader(raw)
		result, e := png.Decode(br)
		if e != nil || br.Len() != 0 {
			t.Fatal(e, br.Len())
		}
		return result
	}
	src := image.NewNRGBA64(image.Rect(0, 0, 3, 2))
	samples := [6]color.NRGBA64{
		{R: 10001, B: 62901, A: 65535}, {R: 12345, G: 54321, B: 49199, A: 0}, {B: 17773, A: 65535},
		{G: 20023, A: 65535}, {R: 23456, G: 45678, A: 34567}, {R: 44231, B: 33331, A: 65535},
	}
	for i, p := range samples {
		src.SetNRGBA64(i%3, i/3, p)
	}
	input := encode(src)
	for _, tc := range []struct {
		deg   int64
		w, h  int
		order [6]int
	}{
		{90, 2, 3, [6]int{3, 0, 4, 1, 5, 2}},
		{180, 3, 2, [6]int{5, 4, 3, 2, 1, 0}},
		{270, 2, 3, [6]int{2, 5, 1, 4, 0, 3}},
	} {
		out := decode(call(input, tc.deg))
		if out.Bounds() != image.Rect(0, 0, tc.w, tc.h) {
			t.Fatal(tc.deg, out.Bounds())
		}
		for pos, j := range tc.order {
			if p := out.At(pos%tc.w, pos/tc.w); p != samples[j] {
				t.Fatal(tc.deg, pos, p, samples[j])
			}
		}
	}
	trans := color.NRGBA{R: 57, G: 201, B: 3, A: 0}
	palette := image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{color.White, trans})
	palette.SetColorIndex(0, 0, 1)
	indexed := decode(call(encode(palette), int64(180)))
	if p := indexed.At(1, 0); p != trans {
		t.Fatal(p)
	}
	for _, deg := range []any{int64(0), int64(-90), int64(45), int64(360), "90", 1.5} {
		if v, e := call(input, deg); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(deg, v, e)
		}
	}
	raw, _ := base64.StdEncoding.DecodeString(input)
	for _, s := range []string{input + "\r\n", base64.StdEncoding.EncodeToString(append(bytes.Clone(raw), 1)), base64.StdEncoding.EncodeToString(raw[:len(raw)-3]), "AAAA"} {
		if v, e := call(s, int64(90)); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	oversized := encode(image.NewGray(image.Rect(0, 0, resizePNGSide+1, 1)))
	if v, e := call(oversized, int64(90)); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
