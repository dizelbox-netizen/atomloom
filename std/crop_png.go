package std

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerCropPNG(r *al.Registry) error {
	return add(r, "image.crop_png", al.Ports{"data": al.String, "x": al.Int, "y": al.Int, "width": al.Int, "height": al.Int}, al.String, cropPNG)
}

func cropPNG(in al.Inputs) (any, error) {
	data := in["data"].(string)
	x, y, w, h := in["x"].(int64), in["y"].(int64), in["width"].(int64), in["height"].(int64)
	if x < 0 || y < 0 || w < 1 || h < 1 {
		return bad()
	}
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
	cfg, e := png.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 {
		return bad()
	}
	if cfg.Width > resizePNGSide || cfg.Height > resizePNGSide || cfg.Width*cfg.Height > resizePNGPixels {
		return nil, al.Reject(al.Limit)
	}
	cols, rows := int64(cfg.Width), int64(cfg.Height)
	// Test with subtraction before adding offsets to avoid signed overflow.
	if x >= cols || y >= rows || w > cols-x || h > rows-y {
		return bad()
	}
	reader := bytes.NewReader(raw)
	source, e := png.Decode(reader)
	if e != nil || reader.Len() != 0 || source.Bounds() != image.Rect(0, 0, cfg.Width, cfg.Height) {
		return bad()
	}
	// All image types produced by the standard PNG decoder implement SubImage.
	// Preserve its concrete kind to keep 16-bit and transparent samples exact.
	view, ok := source.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return bad()
	}
	var out resizePNGBuffer
	if e := png.Encode(&out, view.SubImage(image.Rect(int(x), int(y), int(x+w), int(y+h)))); e != nil {
		return nil, e
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
