package std

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerPNGAlphaPad(r *al.Registry) error {
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "image.png_alpha_bounds", Version: "1.0.0",
			Inputs: al.Ports{"data": al.String, "min_alpha_u16": al.Int}, Output: al.Object, Effect: al.Pure},
		Apply: pngAlphaBounds,
	}); err != nil {
		return err
	}
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "image.pad_png_transparent", Version: "1.0.0",
			Inputs: al.Ports{"data": al.String, "left": al.Int, "top": al.Int, "right": al.Int, "bottom": al.Int}, Output: al.String, Effect: al.Pure},
		Apply: padPNGTransparent,
	})
}

func decodeBoundedPNGForAlpha(ctx context.Context, wire string) (image.Image, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	enc := base64.StdEncoding.Strict()
	if len(wire) > enc.EncodedLen(rasterHeaderBytes) {
		return nil, al.Reject(al.Limit)
	}
	raw, err := enc.DecodeString(wire)
	if err != nil || enc.EncodeToString(raw) != wire {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > rasterHeaderBytes {
		return nil, al.Reject(al.Limit)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if cfg.Width > resizePNGSide || cfg.Height > resizePNGSide || cfg.Width*cfg.Height > resizePNGPixels {
		return nil, al.Reject(al.Limit)
	}
	reader := bytes.NewReader(raw)
	src, err := png.Decode(zipContextReader{ctx, reader})
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if err != nil || reader.Len() != 0 || src.Bounds() != image.Rect(0, 0, cfg.Width, cfg.Height) {
		return nil, al.Reject(al.Invalid)
	}
	return src, nil
}

func pngAlphaBounds(ctx context.Context, in al.Inputs) (any, error) {
	threshold := in["min_alpha_u16"].(int64)
	if threshold < 1 || threshold > 65535 {
		return bad()
	}
	src, err := decodeBoundedPNGForAlpha(ctx, in["data"].(string))
	if err != nil {
		return nil, err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	x1, y1, x2, y2 := w, h, 0, 0
	for y := 0; y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < w; x++ {
			_, _, _, a := src.At(x, y).RGBA()
			if a >= uint32(threshold) {
				x1, y1, x2, y2 = min(x, x1), min(y, y1), max(x+1, x2), max(y+1, y2)
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	found := x2 > x1 && y2 > y1
	if !found {
		x1, y1, x2, y2 = 0, 0, 0, 0
	}
	return al.Inputs{"found": found, "x": int64(x1), "y": int64(y1), "width": int64(x2 - x1), "height": int64(y2 - y1)}, nil
}

func padPNGTransparent(ctx context.Context, in al.Inputs) (any, error) {
	left, top, right, bottom := in["left"].(int64), in["top"].(int64), in["right"].(int64), in["bottom"].(int64)
	if left < 0 || top < 0 || right < 0 || bottom < 0 {
		return bad()
	}
	if left > resizePNGSide || top > resizePNGSide || right > resizePNGSide || bottom > resizePNGSide {
		return nil, al.Reject(al.Limit)
	}
	src, err := decodeBoundedPNGForAlpha(ctx, in["data"].(string))
	if err != nil {
		return nil, err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	// Each term is already capped, so neither axis nor the guarded product can overflow.
	dstW, dstH := w+int(left)+int(right), h+int(top)+int(bottom)
	if dstW > resizePNGSide || dstH > resizePNGSide || dstW*dstH > resizePNGPixels {
		return nil, al.Reject(al.Limit)
	}
	dst := image.NewNRGBA64(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for x := 0; x < w; x++ {
			c, ok := tilePNGColor(src.At(x, y))
			if !ok {
				return bad()
			}
			dst.SetNRGBA64(x+int(left), y+int(top), c)
		}
	}
	var out resizePNGBuffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	wire := base64.StdEncoding.EncodeToString(out.Bytes())
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return wire, nil
}
