package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	netpbmMaxBytes  = 1 << 20
	netpbmMaxSide   = 2048
	netpbmMaxPixels = 256 << 10
	// Match the admission budget shared by stock PNG manipulation atoms.
	netpbmMaxPNG    = rasterHeaderBytes
	netpbmMaxHeader = 64
)

func registerNetpbmPNG(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "image.netpbm_to_png", Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.Object, Effect: al.Pure},
		Apply:      func(ctx context.Context, in al.Inputs) (any, error) { return netpbmToPNG(ctx, in["data"].(string)) },
	})
}

func netpbmToPNG(ctx context.Context, data string) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	enc := base64.StdEncoding.Strict()
	if len(data) > enc.EncodedLen(netpbmMaxBytes) {
		return nil, al.Reject(al.Limit)
	}
	raw, err := enc.DecodeString(data)
	if err != nil || enc.EncodeToString(raw) != data {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > netpbmMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) < 3 || raw[0] != 'P' || raw[2] != '\n' {
		return nil, al.Reject(al.Invalid)
	}
	var format string
	var channels int
	switch raw[1] {
	case '5':
		format, channels = "pgm", 1
	case '6':
		format, channels = "ppm", 3
	default:
		return nil, al.Reject(al.Invalid)
	}
	header := raw[:min(len(raw), netpbmMaxHeader)]
	split := bytes.IndexByte(header[3:], '\n')
	if split < 0 {
		return nil, al.Reject(al.Invalid)
	}
	endDims := 3 + split
	left, right, ok := bytes.Cut(header[3:endDims], []byte{' '})
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	w, err := netpbmDimension(left)
	if err != nil {
		return nil, err
	}
	h, err := netpbmDimension(right)
	if err != nil {
		return nil, err
	}
	if w > netpbmMaxPixels/h {
		return nil, al.Reject(al.Limit)
	}
	after := raw[endDims+1:]
	sampleBytes := 0
	switch {
	case bytes.HasPrefix(after, []byte("255\n")):
		after = after[4:]
		sampleBytes = 1
	case bytes.HasPrefix(after, []byte("65535\n")):
		after = after[6:]
		sampleBytes = 2
	default:
		return nil, al.Reject(al.Invalid)
	}
	// Width, height and product are already bounded; no raster byte is skipped.
	if len(after) != w*h*channels*sampleBytes {
		return nil, al.Reject(al.Invalid)
	}
	bounds := image.Rect(0, 0, w, h)
	var raster image.Image
	if channels == 1 {
		if sampleBytes == 1 {
			raster = &image.Gray{Pix: after, Stride: w, Rect: bounds}
		} else {
			raster = &image.Gray16{Pix: after, Stride: 2 * w, Rect: bounds}
		}
	} else {
		// PNG's Go encoder writes opaque RGBA as RGB, retaining 8/16-bit samples.
		alphaWidth := sampleBytes
		inStride, outStride := 3*sampleBytes, 4*sampleBytes
		pix := make([]byte, w*h*outStride)
		for y := 0; y < h; y++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for x := 0; x < w; x++ {
				p := y*w + x
				a, b := p*inStride, p*outStride
				copy(pix[b:b+inStride], after[a:a+inStride])
				for j := 0; j < alphaWidth; j++ {
					pix[b+inStride+j] = 0xff
				}
			}
		}
		if sampleBytes == 1 {
			raster = &image.RGBA{Pix: pix, Stride: w * outStride, Rect: bounds}
		} else {
			raster = &image.RGBA64{Pix: pix, Stride: w * outStride, Rect: bounds}
		}
	}
	out := netpbmPNGWriter{ctx: ctx}
	if err := png.Encode(&out, raster); err != nil {
		if al.Is(err, al.Canceled) || al.Is(err, al.Limit) {
			return nil, err
		}
		return nil, al.Reject(al.Failed)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"source_format": format, "width": int64(w), "height": int64(h), "sample_bits": int64(sampleBytes * 8), "png_base64": base64.StdEncoding.EncodeToString(out.Bytes())}, nil
}

func netpbmDimension(s []byte) (int, error) {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return 0, al.Reject(al.Invalid)
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, al.Reject(al.Invalid)
		}
	}
	n, err := strconv.ParseUint(string(s), 10, 64)
	if err != nil || n > netpbmMaxSide {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}

type netpbmPNGWriter struct {
	bytes.Buffer
	ctx context.Context
}

func (w *netpbmPNGWriter) Write(p []byte) (int, error) {
	if w.ctx.Err() != nil {
		return 0, al.Reject(al.Canceled)
	}
	if len(p) > netpbmMaxPNG-w.Len() {
		return 0, al.Reject(al.Limit)
	}
	return w.Buffer.Write(p)
}
