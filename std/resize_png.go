package std

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

const resizePNGSide = 2048
const resizePNGPixels = 1 << 20
const resizePNGOutputBytes = 512 << 10

func registerResizePNG(r *al.Registry) error {
	return add(r, "image.resize_png_contain", al.Ports{"data": al.String, "box_width": al.Int, "box_height": al.Int, "upscale": al.Bool}, al.String, resizePNGContain)
}

type resizePNGBuffer struct{ bytes.Buffer }

func (w *resizePNGBuffer) Write(p []byte) (int, error) {
	if len(p) > resizePNGOutputBytes-w.Len() {
		return 0, al.Reject(al.Limit)
	}
	return w.Buffer.Write(p)
}

func resizePNGContain(in al.Inputs) (any, error) {
	data := in["data"].(string)
	bw, bh := in["box_width"].(int64), in["box_height"].(int64)
	if bw <= 0 || bh <= 0 {
		return bad()
	}
	if bw > resizePNGSide || bh > resizePNGSide || bw*bh > resizePNGPixels {
		return nil, al.Reject(al.Limit)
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
	reader := bytes.NewReader(raw)
	source, e := png.Decode(reader)
	if e != nil || reader.Len() != 0 || source.Bounds().Dx() != cfg.Width || source.Bounds().Dy() != cfg.Height {
		return bad()
	}
	size, e := imageContainDimensions(al.Inputs{"width": int64(cfg.Width), "height": int64(cfg.Height), "box_width": bw, "box_height": bh, "upscale": in["upscale"]})
	if e != nil {
		return nil, e
	}
	dims := size.(al.Inputs)
	w, h := int(dims["width"].(int64)), int(dims["height"].(int64))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	bounds := source.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Nearest neighbor at the center of each destination pixel.
			sx, sy := (2*x+1)*cfg.Width/(2*w), (2*y+1)*cfg.Height/(2*h)
			p := color.NRGBAModel.Convert(source.At(bounds.Min.X+sx, bounds.Min.Y+sy)).(color.NRGBA)
			dst.SetNRGBA(x, y, p)
		}
	}
	var out resizePNGBuffer
	if e := png.Encode(&out, dst); e != nil {
		return nil, e
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
