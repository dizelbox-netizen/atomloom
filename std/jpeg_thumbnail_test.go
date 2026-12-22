package std

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

const jpegThumbAtom = "image.jpeg_thumbnail_png@1.0.0"

func jpegThumbTestBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if e := jpeg.Encode(&out, img, &jpeg.Options{Quality: 96}); e != nil {
		t.Fatal(e)
	}
	return out.Bytes()
}

func jpegThumbInsert(raw []byte, markers ...[]byte) []byte {
	p := append([]byte{}, raw[:2]...)
	for _, m := range markers {
		p = append(p, m...)
	}
	return append(p, raw[2:]...)
}

func jpegThumbInput(raw []byte, w, h int64) al.Inputs {
	return al.Inputs{"data": base64.StdEncoding.EncodeToString(raw), "box_width": w, "box_height": h}
}

func jpegThumbOutput(t *testing.T, raw []byte, got any, e error) (al.Inputs, image.Image) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
	out := got.(al.Inputs)
	p, e := base64.StdEncoding.Strict().DecodeString(out["png"].(string))
	if e != nil {
		t.Fatal(e)
	}
	if out["source_sha256"] != fmt.Sprintf("%x", sha256.Sum256(raw)) || out["png_sha256"] != fmt.Sprintf("%x", sha256.Sum256(p)) {
		t.Fatal("provenance doesn't match exact input and exported bytes")
	}
	br := bytes.NewReader(p)
	img, e := png.Decode(br)
	if e != nil || br.Len() != 0 {
		t.Fatalf("output isn't an exact single PNG: %v", e)
	}
	if len(out) != 8 || out["width"] != int64(img.Bounds().Dx()) || out["height"] != int64(img.Bounds().Dy()) {
		t.Fatalf("closed result/dimensions: %#v", out)
	}
	for at := 8; at < len(p); {
		n := int(binary.BigEndian.Uint32(p[at:]))
		tag := string(p[at+4 : at+8])
		if tag != "IHDR" && tag != "IDAT" && tag != "IEND" {
			t.Fatalf("metadata was copied: %s", tag)
		}
		at += 12 + n
	}
	return out, img
}

func TestJPEGThumbnailOrientationsAndProvenance(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(jpegThumbAtom)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Object ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"data": al.String, "box_width": al.Int, "box_height": al.Int}) {
		t.Fatal("unexpected thumbnail contract")
	}
	const w, h = 9, 5
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(17*x + 9*y), G: uint8(2*x + 39*y), B: uint8(251 - 5*x - 22*y), A: 255})
		}
	}
	fixture := jpegThumbTestBytes(t, src)
	decoded, e := jpeg.Decode(bytes.NewReader(fixture))
	if e != nil {
		t.Fatal(e)
	}
	call := func(data []byte, bw, bh int64) (al.Inputs, image.Image) {
		t.Helper()
		g, e := c.Invoke(context.Background(), jpegThumbAtom, jpegThumbInput(data, bw, bh), al.Limits{})
		return jpegThumbOutput(t, data, g, e)
	}
	plain, _ := call(fixture, 240, 240)
	if plain["exif_orientation"] != nil {
		t.Fatal("missing orientation was invented")
	}
	meta := jpegThumbInsert(fixture, jpegOrientTestMarker(0xe1, []byte("opaque-xmp-not-copied")),
		jpegOrientTestMarker(0xe2, []byte("opaque-icc-not-copied")), jpegOrientTestMarker(0xfe, []byte("opaque-comment-not-copied")))
	provenance, _ := call(meta, 240, 240)
	if provenance["png"] != plain["png"] || provenance["png_sha256"] != plain["png_sha256"] ||
		provenance["source_sha256"] == plain["source_sha256"] {
		t.Fatal("expected same pixel PNG and changed hash for original metadata")
	}
	// Forward coordinates, independent from the implementation's inverse table.
	for v := uint16(1); v <= 8; v++ {
		for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
			data := jpegThumbInsert(fixture, jpegOrientTestMarker(0xe1, jpegOrientTestExif(order, v)))
			out, thumb := call(data, 240, 240)
			wantW, wantH := w, h
			if v >= 5 {
				wantW, wantH = h, w
			}
			if out["stored_width"] != int64(w) || out["stored_height"] != int64(h) ||
				out["exif_orientation"] != int64(v) || thumb.Bounds() != image.Rect(0, 0, wantW, wantH) {
				t.Fatalf("orientation %d wrong output contract", v)
			}
			for sy := range h {
				for sx := range w {
					dx, dy := sx, sy
					switch v {
					case 2:
						dx = w - 1 - sx
					case 3:
						dx, dy = w-1-sx, h-1-sy
					case 4:
						dy = h - 1 - sy
					case 5:
						dx, dy = sy, sx
					case 6:
						dx, dy = h-1-sy, sx
					case 7:
						dx, dy = h-1-sy, w-1-sx
					case 8:
						dx, dy = sy, w-1-sx
					}
					original := color.NRGBAModel.Convert(decoded.At(sx, sy)).(color.NRGBA)
					got := color.NRGBAModel.Convert(thumb.At(dx, dy)).(color.NRGBA)
					if original != got || got.A != 255 {
						t.Fatalf("orientation %d source(%d,%d) vs display(%d,%d): %#v != %#v", v, sx, sy, dx, dy, original, got)
					}
				}
			}
		}
	}
	data := jpegThumbInsert(fixture, jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.BigEndian, 6)))
	_, down := call(data, 4, 4)
	if b := down.Bounds(); b != image.Rect(0, 0, 2, 4) {
		t.Fatalf("oriented fit got %v", b)
	}
	for y := range 4 {
		for x := range 2 {
			displayX := (2*x + 1) * 5 / 4
			displayY := (2*y + 1) * 9 / 8
			oriented := color.NRGBAModel.Convert(decoded.At(displayY, h-1-displayX))
			if got := color.NRGBAModel.Convert(down.At(x, y)); got != oriented {
				t.Fatalf("center sample (%d,%d): %#v != %#v", x, y, got, oriented)
			}
		}
	}
	gray := jpegThumbTestBytes(t, image.NewGray(image.Rect(0, 0, 3, 6)))
	_, mono := call(gray, 240, 240)
	if mono.Bounds() != image.Rect(0, 0, 3, 6) {
		t.Fatal("grayscale baseline changed dimensions")
	}
}

func TestJPEGThumbnailPreflightAndMalformed(t *testing.T) {
	plain := jpegThumbTestBytes(t, image.NewNRGBA(image.Rect(0, 0, 24, 16)))
	sof := bytes.Index(plain, []byte{0xff, 0xc0})
	sos := bytes.Index(plain, []byte{0xff, 0xda})
	if sof < 0 || sos < 0 {
		t.Fatal("missing synthetic baseline markers")
	}
	tweak := func(at int, b byte) []byte { q := bytes.Clone(plain); q[at] = b; return q }
	large := func(w, h uint16) []byte {
		q := bytes.Clone(plain)
		binary.BigEndian.PutUint16(q[sof+5:], h)
		binary.BigEndian.PutUint16(q[sof+7:], w)
		return q
	}
	endOfScanHeader := sos + 2 + int(binary.BigEndian.Uint16(plain[sos+2:]))
	shortScan := append(bytes.Clone(plain[:endOfScanHeader]), 0x11, 0xff, 0xd9) // right envelope, insufficient coefficients
	if _, _, e := jpegThumbnailFrame(shortScan); e != nil {
		t.Fatalf("expected short data to pass marker envelope only: %v", e)
	}
	exif := jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.LittleEndian, 6))
	for name, test := range map[string]struct {
		raw  []byte
		code al.Code
	}{
		"progressive process style":  {tweak(sof+1, 0xc2), al.Invalid},
		"extended sequential":        {tweak(sof+1, 0xc1), al.Invalid},
		"arithmetic coding":          {tweak(sof+1, 0xc9), al.Invalid},
		"precision":                  {tweak(sof+4, 12), al.Invalid},
		"unsupported components":     {tweak(sof+9, 4), al.Invalid},
		"unsupported multiple scans": {append(bytes.Clone(plain[:len(plain)-2]), plain[sos:]...), al.Invalid},
		"zero dimension":             {large(0, 16), al.Invalid},
		"dimension limit":            {large(2049, 1), al.Limit},
		"pixel limit":                {large(2048, 513), al.Limit},
		"missing EOI":                {plain[:len(plain)-2], al.Invalid},
		"post-EOI":                   {append(bytes.Clone(plain), 0), al.Invalid},
		"two images":                 {append(bytes.Clone(plain), plain...), al.Invalid},
		"scan truncation":            {shortScan, al.Invalid},
		"bad scan lengths":           {tweak(sos+3, 0), al.Invalid},
		"duplicate EXIF":             {jpegThumbInsert(plain, exif, exif), al.Invalid},
		"invalid EXIF value":         {jpegThumbInsert(plain, jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.BigEndian, 9))), al.Invalid},
		"not JPEG":                   {[]byte("png or arbitrary source bytes"), al.Invalid},
	} {
		t.Run(name, func(t *testing.T) {
			out, e := jpegThumbnailPNG(jpegThumbInput(test.raw, 50, 50))
			if out != nil || !al.Is(e, test.code) {
				t.Fatalf("nil=%v error=%v want=%s", out == nil, e, test.code)
			}
		})
	}
	base := jpegThumbInput(plain, 50, 50)
	for _, tc := range []struct {
		key   string
		value any
		code  al.Code
	}{
		{"box_width", int64(0), al.Invalid}, {"box_height", int64(-1), al.Invalid},
		{"box_width", int64(241), al.Limit}, {"box_height", int64(241), al.Limit},
		{"data", base["data"].(string) + "\n", al.Invalid}, {"data", "", al.Invalid},
	} {
		in := jpegThumbInput(plain, 50, 50)
		in[tc.key] = tc.value
		if got, e := jpegThumbnailPNG(in); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("%s nil=%v error=%v", tc.key, got == nil, e)
		}
	}
}

func TestJPEGThumbnailInputAndOutputLimits(t *testing.T) {
	tiny := jpegThumbTestBytes(t, image.NewGray(image.Rect(0, 0, 9, 9)))
	padded := func(total int) []byte {
		t.Helper()
		left := total - len(tiny)
		var markers [][]byte
		for left > 0 {
			n := min(left, 65500)
			if left-n > 0 && left-n < 4 {
				n -= 4
			}
			if n < 4 {
				t.Fatal("need at least length overhead")
			}
			markers = append(markers, jpegOrientTestMarker(0xe3, bytes.Repeat([]byte{'x'}, n-4)))
			left -= n
		}
		raw := jpegThumbInsert(tiny, markers...)
		if len(raw) != total {
			t.Fatal("broken cap witness")
		}
		return raw
	}
	g, e := jpegThumbnailPNG(jpegThumbInput(padded(jpegThumbnailMaxInput), 9, 9))
	if g == nil || e != nil {
		t.Fatalf("input cap refused: %v", e)
	}
	if bad, e := jpegThumbnailPNG(jpegThumbInput(padded(jpegThumbnailMaxInput+1), 9, 9)); bad != nil || !al.Is(e, al.Limit) {
		t.Fatalf("input cap+1 nil=%v / %v", bad == nil, e)
	}
	max := jpegThumbTestBytes(t, image.NewGray(image.Rect(0, 0, 2048, 512)))
	got, e := jpegThumbnailPNG(jpegThumbInput(max, 240, 240))
	o, _ := jpegThumbOutput(t, max, got, e)
	if o["width"] != int64(240) || o["height"] != int64(60) {
		t.Fatal("fit at stored pixels cap")
	}
	// Deterministic high-entropy synthetic RGB remains small as JPEG but
	// exceeds the separate PNG write budget without unbounded buffering.
	noise := image.NewNRGBA(image.Rect(0, 0, 240, 240))
	var seed uint32 = 1
	for y := range 240 {
		for x := range 240 {
			next := func() uint8 { seed = seed*1664525 + 1013904223; return uint8(seed >> 24) }
			noise.SetNRGBA(x, y, color.NRGBA{R: next(), G: next(), B: next(), A: 255})
		}
	}
	raw := jpegThumbTestBytes(t, noise)
	if len(raw) > jpegThumbnailMaxInput {
		t.Fatal("broken PNG limit witness")
	}
	if bad, e := jpegThumbnailPNG(jpegThumbInput(raw, 240, 240)); bad != nil || !al.Is(e, al.Limit) {
		t.Fatalf("PNG size cap nil=%v / %v", bad == nil, e)
	}
	small, e := jpegThumbnailPNG(jpegThumbInput(raw, 64, 64))
	if small == nil || e != nil {
		t.Fatalf("smaller thumbnail should fit: %v", e)
	}
	if strings.Contains(small.(al.Inputs)["png"].(string), "\n") {
		t.Fatal("noncanonical PNG base64")
	}
}
