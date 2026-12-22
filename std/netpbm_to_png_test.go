package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestNetpbmToPNG(t *testing.T) {
	const name = "image.netpbm_to_png@1.0.0"
	r := new(al.Registry)
	if err := registerNetpbmPNG(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || spec.Output != al.Object || len(spec.Capabilities) != 0 || !reflect.DeepEqual(spec.Inputs, al.Ports{"data": al.String}) {
		t.Fatal("unexpected contract")
	}
	call := func(raw string) (any, error) {
		return c.Invoke(t.Context(), name, al.Inputs{"data": base64.StdEncoding.EncodeToString([]byte(raw))}, al.Limits{})
	}
	for _, tc := range []struct {
		raw, kind string
		bits, typ byte
		r, g, b   uint32
	}{
		{"P5\n1 1\n255\n\n", "pgm", 8, 0, 0x0a0a, 0x0a0a, 0x0a0a},
		{"P5\n1 1\n65535\n#\x00", "pgm", 16, 0, 0x2300, 0x2300, 0x2300},
		{"P6\n1 1\n255\n #\x00", "ppm", 8, 2, 0x2020, 0x2323, 0},
		{"P6\n1 1\n65535\n\x0a\x01\x00\x00\xff\xff", "ppm", 16, 2, 0x0a01, 0, 0xffff},
	} {
		v, e := call(tc.raw)
		if e != nil {
			t.Fatal(e)
		}
		out := v.(al.Inputs)
		if out["source_format"] != tc.kind || out["sample_bits"] != int64(tc.bits) || out["width"] != int64(1) || out["height"] != int64(1) {
			t.Fatal("wrong metadata")
		}
		decoded, e := base64.StdEncoding.DecodeString(out["png_base64"].(string))
		if e != nil || len(decoded) < 26 || decoded[24] != tc.bits || decoded[25] != tc.typ {
			t.Fatal("incorrect PNG header", e)
		}
		raster, e := png.Decode(bytes.NewReader(decoded))
		if e != nil {
			t.Fatal(e)
		}
		r, g, b, a := raster.At(0, 0).RGBA()
		if r != tc.r || g != tc.g || b != tc.b || a != 0xffff {
			t.Fatalf("got channels %x %x %x %x", r, g, b, a)
		}
	}
	refuse := func(raw string, code al.Code) {
		t.Helper()
		got, e := call(raw)
		if got != nil || !al.Is(e, code) || strings.Contains(e.Error(), "private-marker") {
			t.Fatalf("expected %s, got %v %v", code, got, e)
		}
	}
	for _, v := range []string{"", "P7\n1 1\n255\n0", "P5\r\n1 1\n255\n0", "P6\n#private-marker\n1 1\n255\n000", "P6\n1\t1\n255\n000", "P5\n01 1\n255\n0", "P5\n1  1\n255\n0", "P5\n0 1\n255\n0", "P5\n1 1\n9\n0", "P5\n1 1\n255\n", "P5\n1 1\n255\n0\n", "P5\n1 1\n255\n0P5\n1 1\n255\n0", "P5\n1 1\n65535\n0"} {
		refuse(v, al.Invalid)
	}
	refuse("P5\n2049 1\n255\n", al.Limit)
	refuse("P5\n2048 129\n255\n", al.Limit)
	if _, e := call("P5\n2048 128\n255\n" + strings.Repeat("\x00", netpbmMaxPixels)); e != nil {
		t.Fatal("pixel boundary", e)
	}
	refuse(strings.Repeat(" ", netpbmMaxBytes+1), al.Limit)
	noise := make([]byte, netpbmMaxPixels*2)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range noise {
		noise[i] = byte(rng.Uint64())
	}
	refuse("P5\n2048 128\n65535\n"+string(noise), al.Limit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := netpbmToPNG(ctx, ""); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal("expected cancellation", e)
	}
	if got, e := netpbmToPNG(t.Context(), "UDUKMSAxCjI1NQoK\n"); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal("expected strict base64", e)
	}
}
