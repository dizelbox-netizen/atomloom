package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPNGAlphaPad(t *testing.T) {
	ctx := context.Background()
	r := new(al.Registry)
	if err := registerPNGAlphaPad(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	src := image.NewNRGBA64(image.Rect(0, 0, 3, 2))
	src.SetNRGBA64(0, 0, color.NRGBA64{R: 0x12ab, G: 11, B: 33})
	src.SetNRGBA64(2, 0, color.NRGBA64{R: 7, A: 1})
	src.SetNRGBA64(1, 1, color.NRGBA64{G: 9, A: 32768})
	wire := func(src image.Image) string {
		var buf bytes.Buffer
		if err := png.Encode(&buf, src); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	srcWire := wire(src)
	bbox := func(found bool, x, y, w, h int64) al.Inputs {
		return al.Inputs{"found": found, "x": x, "y": y, "width": w, "height": h}
	}
	for _, tc := range []struct {
		alpha int64
		want  al.Inputs
	}{{1, bbox(true, 1, 0, 2, 2)}, {32768, bbox(true, 1, 1, 1, 1)}, {32769, bbox(false, 0, 0, 0, 0)}} {
		got, err := c.Invoke(ctx, "image.png_alpha_bounds@1.0.0",
			al.Inputs{"data": srcWire, "min_alpha_u16": tc.alpha}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("threshold %d: %v / %v, want %v", tc.alpha, got, err, tc.want)
		}
	}
	args := al.Inputs{"data": srcWire, "left": int64(1), "top": int64(2), "right": int64(2), "bottom": int64(0)}
	got, err := c.Invoke(ctx, "image.pad_png_transparent@1.0.0", args, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(got.(string))
	if err != nil {
		t.Fatal(err)
	}
	out, err := png.Decode(bytes.NewReader(raw))
	if err != nil || out.Bounds() != image.Rect(0, 0, 6, 4) {
		t.Fatalf("padded image bounds: %v / %v", out, err)
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 6; x++ {
			want := color.NRGBA64{}
			if x >= 1 && x < 4 && y >= 2 {
				want = src.NRGBA64At(x-1, y-2)
			}
			have, ok := out.At(x, y).(color.NRGBA64)
			if !ok || have != want {
				t.Errorf("pixel %d,%d is %v, want %v", x, y, out.At(x, y), want)
			}
		}
	}
	raw, _ = base64.StdEncoding.DecodeString(srcWire)
	tail := base64.StdEncoding.EncodeToString(append(raw, 0))
	for _, inval := range []any{int64(0), int64(65536), int64(-1)} {
		if got, e := pngAlphaBounds(ctx, al.Inputs{"data": srcWire, "min_alpha_u16": inval}); got != nil || !al.Is(e, al.Invalid) {
			t.Errorf("threshold refused incorrectly: %v / %v", got, e)
		}
	}
	args["data"] = tail
	if got, err := padPNGTransparent(ctx, args); got != nil || !al.Is(err, al.Invalid) {
		t.Errorf("trailing bytes returned output: %v / %v", got, err)
	}
	args["data"] = srcWire
	args["left"] = int64(math.MaxInt64)
	if got, err := padPNGTransparent(ctx, args); got != nil || !al.Is(err, al.Limit) {
		t.Errorf("overflowing padding returned output: %v / %v", got, err)
	}
	args["left"] = int64(2048)
	if got, err := padPNGTransparent(ctx, args); got != nil || !al.Is(err, al.Limit) {
		t.Errorf("overflowing axis returned output: %v / %v", got, err)
	}
	args["left"] = int64(1500)
	args["top"] = int64(1500)
	if got, err := padPNGTransparent(ctx, args); got != nil || !al.Is(err, al.Limit) {
		t.Errorf("overflowing area returned output: %v / %v", got, err)
	}
	args["left"] = int64(0)
	args["top"] = int64(0)
	canceled, stop := context.WithCancel(ctx)
	stop()
	if got, e := padPNGTransparent(canceled, args); got != nil || !al.Is(e, al.Canceled) {
		t.Errorf("canceled result: %v / %v", got, e)
	}
}
