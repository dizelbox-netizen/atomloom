package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func strictFixtureImageBase64(t *testing.T, v any, max int) []byte {
	t.Helper()
	text, ok := v.(string)
	if !ok || len(text) > base64.StdEncoding.EncodedLen(max) {
		t.Fatal("bad fixture image encoding")
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(text)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != text || len(raw) > max {
		t.Fatal("noncanonical fixture image", e)
	}
	return raw
}
func strictFixturePNG(t *testing.T, v any, w, h int) (image.Image, []byte) {
	t.Helper()
	raw := strictFixtureImageBase64(t, v, 512<<10)
	cfg, e := png.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width != w || cfg.Height != h {
		t.Fatal("unexpected fixture PNG dimensions", cfg, e)
	}
	reader := bytes.NewReader(raw)
	img, e := png.Decode(reader)
	if e != nil || reader.Len() != 0 || img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		t.Fatal("invalid fixture PNG", e)
	}
	return img, raw
}
func fixturePixel(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(img.Bounds().Min.X+x, img.Bounds().Min.Y+y)).(color.NRGBA)
}
func assertFixedPNGFixturePixels(t *testing.T, actual, expected any, w, h int) {
	t.Helper()
	got, _ := strictFixturePNG(t, actual, w, h)
	want, _ := strictFixturePNG(t, expected, w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if fixturePixel(got, x, y) != fixturePixel(want, x, y) {
				t.Fatalf("fixture pixel differs at (%d,%d)", x, y)
			}
		}
	}
}

// Oracle uses the original public synthetic JPEG fixture and computes the
// clockwise rotation directly. The named fixture has stored 18x10 pixels,
// display 10x18 pixels, no resampling. It does not call any AtomLoom image atom.
func assertFixedJPEGOrientation6Thumbnail(t *testing.T, inputs any, receipt al.Inputs) {
	t.Helper()
	text, ok := inputs.(string)
	if !ok {
		t.Fatal("fixture inputs missing")
	}
	v, e := al.Decode([]byte(text))
	if e != nil {
		t.Fatal(e)
	}
	m, ok := v.(al.Inputs)
	if !ok {
		t.Fatal("fixture inputs object missing")
	}
	src := strictFixtureImageBase64(t, m["jpeg_data"], 256<<10)
	sourceHash := fmt.Sprintf("%x", sha256.Sum256(src))
	if sourceHash != "e37fbac77bdcaf323f88d249a3c2255c0d4f3aaeee973b75ce929eada3e2ffa7" || receipt["source_sha256"] != sourceHash || len(receipt) != 8 || receipt["stored_width"] != int64(18) || receipt["stored_height"] != int64(10) || receipt["exif_orientation"] != int64(6) {
		t.Fatal("unexpected fixture source or orientation")
	}
	original, e := jpeg.Decode(bytes.NewReader(src))
	if e != nil || original.Bounds().Dx() != 18 || original.Bounds().Dy() != 10 {
		t.Fatal("invalid JPEG source", e)
	}
	got, raw := strictFixturePNG(t, receipt["png"], 10, 18)
	if receipt["png_sha256"] != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		t.Fatal("PNG receipt does not bind returned bytes")
	}
	for y := 0; y < 18; y++ {
		for x := 0; x < 10; x++ {
			want := fixturePixel(original, y, 9-x)
			want.A = 255
			if fixturePixel(got, x, y) != want {
				t.Fatalf("rotated JPEG pixel differs at (%d,%d)", x, y)
			}
		}
	}
}
