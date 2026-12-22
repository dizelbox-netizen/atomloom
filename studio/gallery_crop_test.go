package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"image/png"
	"os"
	"testing"
)

func assertGalleryPNGPixels(t *testing.T, fixture, outputs string) {
	t.Helper()
	var result struct {
		PNG string `json:"png"`
	}
	if e := json.Unmarshal([]byte(outputs), &result); e != nil || result.PNG == "" {
		t.Fatal(e)
	}
	data, e := base64.StdEncoding.Strict().DecodeString(result.PNG)
	if e != nil {
		t.Fatal(e)
	}
	img, e := png.Decode(bytes.NewReader(data))
	if e != nil {
		t.Fatal(e)
	}
	golden, e := os.ReadFile("../examples/" + fixture + "/expected-pixels.json")
	if e != nil {
		t.Fatal(e)
	}
	var want struct {
		Width, Height int
		RGBA          [][4]uint16 `json:"rgba"`
	}
	if e = json.Unmarshal(golden, &want); e != nil {
		t.Fatal(e)
	}
	if img.Bounds().Dx() != want.Width || img.Bounds().Dy() != want.Height || len(want.RGBA) != want.Width*want.Height {
		t.Fatal("crop dimensions do not match", img.Bounds(), want)
	}
	for y := 0; y < want.Height; y++ {
		for x := 0; x < want.Width; x++ {
			pixel := img.At(x+img.Bounds().Min.X, y+img.Bounds().Min.Y)
			var got [4]uint16
			if fixture == "png-contact-sheet" {
				c, ok := pixel.(color.NRGBA64)
				if !ok {
					t.Fatalf("expected RGBA16 pixel, got %T", pixel)
				}
				got = [4]uint16{c.R, c.G, c.B, c.A}
			} else {
				c := color.NRGBAModel.Convert(pixel).(color.NRGBA)
				got = [4]uint16{uint16(c.R), uint16(c.G), uint16(c.B), uint16(c.A)}
			}
			if got != want.RGBA[y*want.Width+x] {
				t.Fatalf("(%d,%d): %v", x, y, got)
			}
		}
	}
}
