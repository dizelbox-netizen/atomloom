package std

import (
	"encoding/base64"
	"image"
	"image/color"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

const jpegOrientedMaxPNG = 384 << 10

func registerJPEGOrientedPNG(r *al.Registry) error {
	return add(r, "image.jpeg_oriented_png", al.Ports{"data": al.String}, al.String, jpegOrientedPNG)
}

func jpegOrientedPNG(in al.Inputs) (any, error) {
	_, source, orientation, e := decodeBaselineJPEG(in["data"].(string))
	if e != nil {
		return nil, e
	}
	w, h := source.Bounds().Dx(), source.Bounds().Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	picture := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			sx, sy := jpegThumbnailStoredXY(orientation, x, y, w, h)
			pixel := color.NRGBAModel.Convert(source.At(sx, sy)).(color.NRGBA)
			pixel.A = 255
			picture.SetNRGBA(x, y, pixel)
		}
	}
	out := jpegThumbnailBuffer{max: jpegOrientedMaxPNG}
	if e := png.Encode(&out, picture); e != nil {
		return nil, e
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
