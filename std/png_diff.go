package std

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerPNGDiff(r *al.Registry) error {
	ports := al.Ports{"before": al.String, "after": al.String}
	if err := add(r, "image.diff_png_rgba8", ports, al.Object, pngRGBA8Diff); err != nil {
		return err
	}
	return add(r, "image.diff_mask_png_rgba8", ports, al.String, pngRGBA8Mask)
}

// Both operands have closed, canonical Base64, finite stock image limits, and
// explicit eight-bit straight RGBA samples, including under zero alpha.
func decodePNGDiffImage(data string) (*image.NRGBA, error) {
	if len(data) > base64.StdEncoding.EncodedLen(rasterHeaderBytes) {
		return nil, al.Reject(al.Limit)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(data)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != data {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > rasterHeaderBytes {
		return nil, al.Reject(al.Limit)
	}
	// IHDR must be first, size 13. Color type 6, depth 8, no interlace.
	if len(raw) < 33 || string(raw[:16]) != "\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR" ||
		raw[24] != 8 || raw[25] != 6 || raw[26] != 0 || raw[27] != 0 || raw[28] != 0 {
		return nil, al.Reject(al.Invalid)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if cfg.Width > resizePNGSide || cfg.Height > resizePNGSide || cfg.Width*cfg.Height > resizePNGPixels {
		return nil, al.Reject(al.Limit)
	}
	reader := bytes.NewReader(raw)
	decoded, err := png.Decode(reader)
	pixels, ok := decoded.(*image.NRGBA)
	if err != nil || !ok || reader.Len() != 0 || pixels.Bounds() != image.Rect(0, 0, cfg.Width, cfg.Height) {
		return nil, al.Reject(al.Invalid)
	}
	return pixels, nil
}

type pngDiffReport struct {
	count int
	box   image.Rectangle
	frame image.Rectangle
	mask  *image.Gray
}

func scanPNGDiff(in al.Inputs, withMask bool) (pngDiffReport, error) {
	var out pngDiffReport
	before, err := decodePNGDiffImage(in["before"].(string))
	if err != nil {
		return out, err
	}
	after, err := decodePNGDiffImage(in["after"].(string))
	if err != nil {
		return out, err
	}
	if before.Rect != after.Rect {
		return out, al.Reject(al.Invalid)
	}
	out.frame = before.Rect
	if withMask {
		out.mask = image.NewGray(out.frame)
	}
	for y := 0; y < out.frame.Dy(); y++ {
		for x := 0; x < out.frame.Dx(); x++ {
			if before.NRGBAAt(x, y) == after.NRGBAAt(x, y) {
				continue
			}
			out.count++
			out.box = out.box.Union(image.Rect(x, y, x+1, y+1))
			if withMask {
				out.mask.Pix[y*out.mask.Stride+x] = 255
			}
		}
	}
	return out, nil
}

func pngRGBA8Diff(in al.Inputs) (any, error) {
	r, err := scanPNGDiff(in, false)
	if err != nil {
		return nil, err
	}
	var box any
	if r.count > 0 {
		box = al.Inputs{"x": int64(r.box.Min.X), "y": int64(r.box.Min.Y),
			"width": int64(r.box.Dx()), "height": int64(r.box.Dy())}
	}
	return al.Inputs{"width": int64(r.frame.Dx()), "height": int64(r.frame.Dy()),
		"changed": int64(r.count), "total": int64(r.frame.Dx() * r.frame.Dy()), "box": box}, nil
}

func pngRGBA8Mask(in al.Inputs) (any, error) {
	r, err := scanPNGDiff(in, true)
	if err != nil {
		return nil, err
	}
	var out resizePNGBuffer
	if err = png.Encode(&out, r.mask); err != nil {
		return nil, err
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
