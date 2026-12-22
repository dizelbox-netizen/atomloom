package std

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerRotatePNG(r *al.Registry) error {
	return add(r, "image.rotate_png", al.Ports{"data": al.String, "clockwise_degrees": al.Int}, al.String, rotatePNG)
}

func rotatePNG(in al.Inputs) (any, error) {
	angle := in["clockwise_degrees"].(int64)
	if angle != 90 && angle != 180 && angle != 270 {
		return bad()
	}
	data := in["data"].(string)
	if len(data) > base64.StdEncoding.EncodedLen(rasterHeaderBytes) {
		return nil, al.Reject(al.Limit)
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(data)
	if e != nil || base64.StdEncoding.EncodeToString(raw) != data {
		return bad()
	}
	if len(raw) > rasterHeaderBytes {
		return nil, al.Reject(al.Limit)
	}
	config, e := png.DecodeConfig(bytes.NewReader(raw))
	if e != nil || config.Width < 1 || config.Height < 1 {
		return bad()
	}
	w, h := config.Width, config.Height
	if w > resizePNGSide || h > resizePNGSide || w*h > resizePNGPixels {
		return nil, al.Reject(al.Limit)
	}
	reader := bytes.NewReader(raw)
	source, e := png.Decode(reader)
	if e != nil || reader.Len() != 0 || source.Bounds() != image.Rect(0, 0, w, h) {
		return bad()
	}

	box := image.Rect(0, 0, h, w)
	if angle == 180 {
		box = source.Bounds()
	}
	dst, to, from, sample := rotatePNGStorage(source, box)
	if dst == nil {
		return bad()
	}
	// PNG decoder concrete images are tightly packed, and both bounds start at zero.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a, b := h-1-y, x
			switch angle {
			case 180:
				a, b = w-1-x, h-1-y
			case 270:
				a, b = y, w-1-x
			}
			i, j := sample*(y*w+x), sample*(b*box.Dx()+a)
			copy(to[j:j+sample], from[i:i+sample])
		}
	}
	var out resizePNGBuffer
	if e = png.Encode(&out, dst); e != nil {
		return nil, e
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

func rotatePNGStorage(src image.Image, box image.Rectangle) (image.Image, []byte, []byte, int) {
	switch s := src.(type) {
	case *image.Gray:
		d := image.NewGray(box)
		return d, d.Pix, s.Pix, 1
	case *image.Gray16:
		d := image.NewGray16(box)
		return d, d.Pix, s.Pix, 2
	case *image.RGBA:
		d := image.NewRGBA(box)
		return d, d.Pix, s.Pix, 4
	case *image.RGBA64:
		d := image.NewRGBA64(box)
		return d, d.Pix, s.Pix, 8
	case *image.NRGBA:
		d := image.NewNRGBA(box)
		return d, d.Pix, s.Pix, 4
	case *image.NRGBA64:
		d := image.NewNRGBA64(box)
		return d, d.Pix, s.Pix, 8
	case *image.Paletted:
		d := image.NewPaletted(box, s.Palette)
		return d, d.Pix, s.Pix, 1
	default:
		return nil, nil, nil, 0
	}
}
