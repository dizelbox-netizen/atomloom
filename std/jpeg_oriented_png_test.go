package std

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJPEGOrientedPNGFullAndBounded(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(raw []byte) (any, error) {
		return c.Invoke(t.Context(), "image.jpeg_oriented_png@1.0.0", al.Inputs{"data": base64.StdEncoding.EncodeToString(raw)}, al.Limits{})
	}
	const w, h = 320, 160
	gray := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			gray.SetGray(x, y, color.Gray{Y: uint8((11*x + 3*y) % 251)})
		}
	}
	raw := jpegThumbTestBytes(t, gray)
	ref, e := jpeg.Decode(bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	for orientation := uint16(0); orientation <= 8; orientation++ {
		p := raw
		if orientation > 0 {
			p = jpegThumbInsert(raw, jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.BigEndian, orientation)), jpegOrientTestMarker(0xfe, []byte("not copied")))
		}
		out, e := invoke(p)
		if e != nil {
			t.Fatal(e)
		}
		data, e := base64.StdEncoding.DecodeString(out.(string))
		if e != nil {
			t.Fatal(e)
		}
		reader := bytes.NewReader(data)
		im, e := png.Decode(reader)
		if e != nil || reader.Len() != 0 {
			t.Fatal(e)
		}
		ow, oh := w, h
		if orientation >= 5 {
			ow, oh = h, w
		}
		if im.Bounds() != image.Rect(0, 0, ow, oh) || data[24] != 8 || data[25] != 2 {
			t.Fatal(im.Bounds(), "expected opaque RGB8")
		}
		for at := 8; at < len(data); {
			n := int(binary.BigEndian.Uint32(data[at:]))
			tag := string(data[at+4 : at+8])
			if tag != "IHDR" && tag != "IDAT" && tag != "IEND" {
				t.Fatal(tag)
			}
			at += 12 + n
		}
		for y := range h {
			for x := range w {
				dx, dy := x, y
				switch orientation {
				case 2:
					dx = w - 1 - x
				case 3:
					dx, dy = w-1-x, h-1-y
				case 4:
					dy = h - 1 - y
				case 5:
					dx, dy = y, x
				case 6:
					dx, dy = h-1-y, x
				case 7:
					dx, dy = h-1-y, w-1-x
				case 8:
					dx, dy = y, w-1-x
				}
				if color.NRGBAModel.Convert(im.At(dx, dy)) != color.NRGBAModel.Convert(ref.At(x, y)) {
					t.Fatalf("orientation %d, coordinate %d,%d", orientation, x, y)
				}
			}
		}
	}
	dup := jpegOrientTestMarker(0xe1, jpegOrientTestExif(binary.LittleEndian, 1))
	badFrame := bytes.Clone(raw)
	at := bytes.Index(badFrame, []byte{0xff, 0xc0})
	if at < 0 {
		t.Fatal("no baseline frame")
	}
	badFrame[at+1] = 0xc2
	for _, p := range [][]byte{jpegThumbInsert(raw, dup, dup), append(bytes.Clone(raw), 0), badFrame} {
		if v, e := invoke(p); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal("invalid JPEG accepted", e)
		}
	}
	noise := image.NewNRGBA(image.Rect(0, 0, 768, 512))
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < len(noise.Pix); i += 4 {
		noise.Pix[i], noise.Pix[i+1], noise.Pix[i+2], noise.Pix[i+3] = byte(rng.Intn(256)), byte(rng.Intn(256)), byte(rng.Intn(256)), 255
	}
	var compressed bytes.Buffer
	if e := jpeg.Encode(&compressed, noise, &jpeg.Options{Quality: 45}); e != nil || compressed.Len() > jpegThumbnailMaxInput {
		t.Fatal(compressed.Len(), e)
	}
	if v, e := invoke(compressed.Bytes()); v != nil || !al.Is(e, al.Limit) {
		t.Fatal("expected output limit", e)
	}
}
