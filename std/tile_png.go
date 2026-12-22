package std

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

const tilePNGCount = 16
const tilePNGInputBytes = 512 << 10

func registerTilePNG(r *al.Registry) error {
	return add(r, "image.tile_png", al.Ports{"tiles": al.Array, "columns": al.Int}, al.String, tilePNG)
}

func tilePNG(in al.Inputs) (any, error) {
	tiles, col := in["tiles"].([]any), in["columns"].(int64)
	if len(tiles) > tilePNGCount {
		return nil, al.Reject(al.Limit)
	}
	if len(tiles) == 0 || col < 1 || col > int64(len(tiles)) {
		return bad()
	}
	cols := int(col)
	raws := make([][]byte, 0, len(tiles))
	total, w, h := 0, 0, 0
	for _, v := range tiles {
		s, ok := v.(string)
		if !ok {
			return bad()
		}
		if len(s) > base64.StdEncoding.EncodedLen(rasterHeaderBytes) {
			return nil, al.Reject(al.Limit)
		}
		raw, e := base64.StdEncoding.Strict().DecodeString(s)
		if e != nil || base64.StdEncoding.EncodeToString(raw) != s {
			return bad()
		}
		total += len(raw)
		if len(raw) > rasterHeaderBytes || total > tilePNGInputBytes {
			return nil, al.Reject(al.Limit)
		}
		cfg, e := png.DecodeConfig(bytes.NewReader(raw))
		if e != nil || cfg.Width < 1 || cfg.Height < 1 {
			return bad()
		}
		if cfg.Width > resizePNGSide || cfg.Height > resizePNGSide || cfg.Width*cfg.Height > resizePNGPixels {
			return nil, al.Reject(al.Limit)
		}
		if w == 0 {
			w, h = cfg.Width, cfg.Height
		} else if w != cfg.Width || h != cfg.Height {
			return bad()
		}
		raws = append(raws, raw)
	}
	width, height := cols*w, ((len(tiles)+cols-1)/cols)*h
	if width > resizePNGSide || height > resizePNGSide || width*height > resizePNGPixels {
		return nil, al.Reject(al.Limit)
	}
	dest := image.NewNRGBA64(image.Rect(0, 0, width, height))
	bounds := image.Rect(0, 0, w, h)
	for i, raw := range raws {
		if e := tilePNGCopy(dest, raw, bounds, i%cols*w, i/cols*h); e != nil {
			return nil, e
		}
	}
	var out resizePNGBuffer
	if e := png.Encode(&out, dest); e != nil {
		return nil, e
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

func tilePNGCopy(dest *image.NRGBA64, raw []byte, bounds image.Rectangle, dx, dy int) error {
	r := bytes.NewReader(raw)
	src, e := png.Decode(r)
	if e != nil || r.Len() != 0 || src.Bounds() != bounds {
		return al.Reject(al.Invalid)
	}
	switch src.(type) {
	case *image.Gray, *image.Gray16, *image.RGBA, *image.RGBA64, *image.NRGBA, *image.NRGBA64, *image.Paletted:
	default:
		return al.Reject(al.Invalid)
	}
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			c, ok := tilePNGColor(src.At(x, y))
			if !ok {
				return al.Reject(al.Invalid)
			}
			dest.SetNRGBA64(dx+x, dy+y, c)
		}
	}
	return nil
}

func tilePNGColor(c color.Color) (color.NRGBA64, bool) {
	// Using Color.RGBA on a straight alpha sample would erase transparent RGB.
	switch c := c.(type) {
	case color.NRGBA64:
		return c, true
	case color.NRGBA:
		return color.NRGBA64{R: uint16(c.R) * 257, G: uint16(c.G) * 257, B: uint16(c.B) * 257, A: uint16(c.A) * 257}, true
	case color.Gray, color.Gray16, color.RGBA, color.RGBA64:
		r, g, b, a := c.RGBA()
		if a == 65535 {
			return color.NRGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: 65535}, true
		}
	}
	return color.NRGBA64{}, false
}
