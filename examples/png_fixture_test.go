package main

import (
	"bytes"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"testing"
)

func TestNamedRasterFixtureSemanticOnly(t *testing.T) {
	raw, e := os.ReadFile("raster-pixel-resize/expected.json")
	if e != nil {
		t.Fatal(e)
	}
	v, e := al.Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	want := v.(al.Inputs)
	// Independent classic Go1.25 PNG bytes; source expected fixture is unchanged.
	alternate := "iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAYAAAD0In+KAAAAFUlEQVR4nGJ6yCDXwMDAwAAIAAD//wpXAYJOs4/7AAAAAElFTkSuQmCC"
	got := maps.Clone(want)
	got["thumbnail"] = alternate
	if alternate == want["thumbnail"] || !equalNamedExampleFixture("raster-pixel-resize", want, got) || equalNamedExampleFixture("other", want, got) {
		t.Fatal("fixture-specific equivalence failed")
	}
	// New encoding but changed pixel must still fail. Encode directly, independent
	// of the resize atom and its own encoder. Wrong dimensions fail before decode.
	encode := func(w, h int) string {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		img.SetNRGBA(0, 0, color.NRGBA{R: 224, B: 30, A: 128})
		var b bytes.Buffer
		if e := png.Encode(&b, img); e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	for _, bad := range []string{encode(2, 1), encode(3, 1), alternate + "\n", "bad", base64.StdEncoding.EncodeToString(append(mustFixturePNG(t, alternate), 0))} {
		got["thumbnail"] = bad
		if equalNamedExampleFixture("raster-pixel-resize", want, got) {
			t.Fatal("accepted malformed/different pixels")
		}
	}
	got["thumbnail"] = alternate
	got["dimensions"] = al.Inputs{"width": int64(9)}
	if equalNamedExampleFixture("raster-pixel-resize", want, got) {
		t.Fatal("ignored metadata")
	}
	got = maps.Clone(want)
	got["extra"] = true
	if equalNamedExampleFixture("raster-pixel-resize", want, got) {
		t.Fatal("ignored output")
	}
}
func mustFixturePNG(t *testing.T, s string) []byte {
	t.Helper()
	b, e := base64.StdEncoding.DecodeString(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
