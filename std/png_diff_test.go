package std

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func pngDiffTestInput(w, h int, pixels map[image.Point]color.NRGBA) string {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for p, c := range pixels {
		img.SetNRGBA(p.X, p.Y, c)
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(raw.Bytes())
}

func TestPNGRGBA8Diff(t *testing.T) {
	before := pngDiffTestInput(5, 4, nil)
	after := pngDiffTestInput(5, 4, map[image.Point]color.NRGBA{
		image.Pt(1, 0): {R: 40}, // Hidden red must affect the exact sample comparison.
		image.Pt(3, 2): {A: 255},
	})
	want := al.Inputs{"width": int64(5), "height": int64(4), "total": int64(20), "changed": int64(2),
		"box": al.Inputs{"x": int64(1), "y": int64(0), "width": int64(3), "height": int64(3)}}
	in := al.Inputs{"before": before, "after": after}
	got, err := pngRGBA8Diff(in)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("diff = %#v, %v", got, err)
	}
	first, err := pngRGBA8Mask(in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pngRGBA8Mask(al.Inputs{"before": after, "after": before})
	if err != nil || first != second {
		t.Fatal("mask is not symmetric and deterministic", err)
	}
	raw, _ := base64.StdEncoding.DecodeString(first.(string))
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	gray, ok := img.(*image.Gray)
	if !ok || gray.Rect != image.Rect(0, 0, 5, 4) {
		t.Fatal("not the exact gray mask")
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 5; x++ {
			expected := byte(0)
			if x == 1 && y == 0 || x == 3 && y == 2 {
				expected = 255
			}
			if gray.GrayAt(x, y).Y != expected {
				t.Fatalf("wrong pixel at %d,%d", x, y)
			}
		}
	}
	self, err := pngRGBA8Diff(al.Inputs{"before": before, "after": before})
	if err != nil || self.(al.Inputs)["box"] != nil || self.(al.Inputs)["changed"] != int64(0) {
		t.Fatal("unchanged = ", self, err)
	}
}

func TestPNGRGBA8DiffRejects(t *testing.T) {
	before := pngDiffTestInput(3, 2, nil)
	var deep bytes.Buffer
	if err := png.Encode(&deep, image.NewNRGBA64(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	rgb := image.NewRGBA(image.Rect(0, 0, 1, 1))
	rgb.SetRGBA(0, 0, color.RGBA{A: 255})
	var opaque bytes.Buffer
	if err := png.Encode(&opaque, rgb); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, after string
		want        al.Code
	}{
		{"size mismatch", pngDiffTestInput(4, 2, nil), al.Invalid},
		{"trailing bytes", base64.StdEncoding.EncodeToString(append(mustPNGDiffInput(before), 0)), al.Invalid},
		{"base64 whitespace", before + "\n", al.Invalid},
		{"16 bit", base64.StdEncoding.EncodeToString(deep.Bytes()), al.Invalid},
		{"rgb", base64.StdEncoding.EncodeToString(opaque.Bytes()), al.Invalid},
		{"pixel limit", pngDiffTestInput(1025, 1024, nil), al.Limit},
		{"side limit", pngDiffTestInput(2049, 1, nil), al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, fn := range []func(al.Inputs) (any, error){pngRGBA8Diff, pngRGBA8Mask} {
				got, err := fn(al.Inputs{"before": before, "after": tc.after})
				if got != nil || al.CodeOf(err) != tc.want {
					t.Fatal(got, err, tc.want)
				}
			}
		})
	}
	// Exact total pixel boundary is admitted by the decoder.
	if _, err := decodePNGDiffImage(pngDiffTestInput(2048, 512, nil)); err != nil {
		t.Fatal(err)
	}
}

func mustPNGDiffInput(s string) []byte {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return raw
}
