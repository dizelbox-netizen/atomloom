package std

import (
	"bytes"
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"image"
	"image/jpeg"
	"image/png"
	"reflect"
	"strings"
	"testing"
)

func TestRasterHeader(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(s string) (any, error) {
		return c.Invoke(context.Background(), "image.raster_header@1.0.0", al.Inputs{"data": s}, al.Limits{})
	}
	encode := func(w, h int, format string) string {
		t.Helper()
		var b bytes.Buffer
		img := image.NewGray(image.Rect(0, 0, w, h))
		var e error
		if format == "png" {
			e = png.Encode(&b, img)
		} else {
			e = jpeg.Encode(&b, img, nil)
		}
		if e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	for _, kind := range []string{"png", "jpeg"} {
		input := encode(3, 2, kind)
		got, e := call(input)
		if e != nil || !reflect.DeepEqual(got, al.Inputs{"format": kind, "width": int64(3), "height": int64(2), "pixels": int64(6)}) {
			t.Fatal(got, e)
		}
		if v, e := call(input + "\n"); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	for _, data := range []string{"", "R0lGODlh", "iVBORw0KGgo=", "/9g="} {
		if v, e := call(data); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	for _, data := range []string{encode(16385, 1, "png"), strings.Repeat("A", base64.StdEncoding.EncodedLen(rasterHeaderBytes)+4)} {
		if v, e := call(data); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
}
