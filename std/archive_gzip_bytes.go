package std

import (
	"context"
	"encoding/base64"

	al "github.com/dizelbox-netizen/atomloom"
)

const gzipBinaryMaxBytes = 1 << 20
const gzipBinaryCompressedMax = gzipBinaryMaxBytes + (64 << 10)

func registerGZIPBytes(r *al.Registry) error {
	for _, op := range [...]struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"archive.gzip_encode_bytes", gzipEncodeBytes},
		{"archive.gzip_decode_bytes", gzipDecodeBytes},
	} {
		if err := r.Register(al.Func{
			Descriptor: al.Spec{Name: op.name, Version: "1.0.0",
				Inputs: al.Ports{"data": al.String}, Output: al.String, Effect: al.Pure},
			Apply: op.fn,
		}); err != nil {
			return err
		}
	}
	return nil
}

func gzipEncodeBytes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, err := gzipStrictBase64(in["data"].(string), gzipBinaryMaxBytes)
	if err != nil {
		return nil, err
	}
	return gzipEncodePayload(ctx, raw, gzipBinaryCompressedMax)
}

func gzipDecodeBytes(ctx context.Context, in al.Inputs) (any, error) {
	raw, err := gzipDecodePayload(ctx, in["data"].(string), gzipBinaryCompressedMax, gzipBinaryMaxBytes)
	if err != nil {
		return nil, err
	}
	wire := base64.StdEncoding.EncodeToString(raw)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return wire, nil
}
