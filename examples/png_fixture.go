package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

// Only this named saved fixture has a standard-library encoder-dependent
// PNG payload. All other values, including every other example, stay exact.
func equalNamedExampleFixture(name string, want, got any) bool {
	if name != "raster-pixel-resize" {
		return reflect.DeepEqual(want, got)
	}
	a, ok := want.(al.Inputs)
	b, ok2 := got.(al.Inputs)
	if !ok || !ok2 || len(a) != 2 || len(b) != 2 || !reflect.DeepEqual(a["dimensions"], b["dimensions"]) {
		return false
	}
	decode := func(v any) (image.Image, bool) {
		encoded, ok := v.(string)
		if !ok || len(encoded) > base64.StdEncoding.EncodedLen(512<<10) {
			return nil, false
		}
		raw, e := base64.StdEncoding.Strict().DecodeString(encoded)
		if e != nil || base64.StdEncoding.EncodeToString(raw) != encoded {
			return nil, false
		}
		cfg, e := png.DecodeConfig(bytes.NewReader(raw))
		if e != nil || cfg.Width != 2 || cfg.Height != 1 {
			return nil, false
		}
		reader := bytes.NewReader(raw)
		img, e := png.Decode(reader)
		if e != nil || reader.Len() != 0 || img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
			return nil, false
		}
		return img, true
	}
	expected, ok := decode(a["thumbnail"])
	actual, ok2 := decode(b["thumbnail"])
	if !ok || !ok2 {
		return false
	}
	for x := 0; x < 2; x++ {
		if color.NRGBAModel.Convert(expected.At(expected.Bounds().Min.X+x, expected.Bounds().Min.Y)) != color.NRGBAModel.Convert(actual.At(actual.Bounds().Min.X+x, actual.Bounds().Min.Y)) {
			return false
		}
	}
	return true
}
