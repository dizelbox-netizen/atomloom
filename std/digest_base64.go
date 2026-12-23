package std

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"

	al "github.com/dizelbox-netizen/atomloom"
)

const digestBase64MaxBytes = 256 << 10

func registerDigestBase64(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "digest.sha256_base64", Version: "1.0.0",
			Inputs: al.Ports{"data": al.String}, Output: al.Object, Effect: al.Pure},
		Apply: digestBase64,
	})
}

func digestBase64(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	wire := in["data"].(string)
	// Reuse the bounded strict decoder: encoded cap, padding-adjusted decoded
	// cap, strict pad bits and no CR/LF, before allocating the decoded bytes.
	raw, err := gzipStrictBase64(wire, digestBase64MaxBytes)
	if err != nil {
		return nil, err
	}
	// The exact canonical wire is required, not merely a decodable string.
	if len(raw) > digestBase64MaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if base64.StdEncoding.EncodeToString(raw) != wire {
		return nil, al.Reject(al.Invalid)
	}
	sum := sha256.Sum256(raw)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"bytes": int64(len(raw)),
		"sha256": hex.EncodeToString(sum[:]), "sha256_base64": base64.StdEncoding.EncodeToString(sum[:])}, nil
}
