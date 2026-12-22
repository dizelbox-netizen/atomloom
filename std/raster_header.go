package std

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

const rasterHeaderBytes = 256 << 10
const rasterHeaderPixels = 32 << 20

func registerRasterHeader(r *al.Registry) error {
	return add(r, "image.raster_header", al.Ports{"data": al.String}, al.Object, rasterHeader)
}

func rasterHeader(in al.Inputs) (any, error) {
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
	var config image.Config
	var format string
	switch {
	case bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")):
		format = "png"
		config, e = png.DecodeConfig(bytes.NewReader(raw))
	case bytes.HasPrefix(raw, []byte("\xff\xd8")):
		format = "jpeg"
		config, e = jpeg.DecodeConfig(bytes.NewReader(raw))
	default:
		return bad()
	}
	if e != nil || config.Width <= 0 || config.Height <= 0 {
		return bad()
	}
	if config.Width > 16384 || config.Height > 16384 || config.Width > rasterHeaderPixels/config.Height {
		return nil, al.Reject(al.Limit)
	}
	w, h := int64(config.Width), int64(config.Height)
	return al.Inputs{"format": format, "width": w, "height": h, "pixels": w * h}, nil
}
