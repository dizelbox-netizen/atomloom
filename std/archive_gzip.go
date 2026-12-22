package std

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"io"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const gzipTextMaxBytes = 256 << 10
const gzipCompressedMaxBytes = 512 << 10

func registerGZIP(r *al.Registry) error {
	if e := add(r, "archive.gzip_encode_text", al.Ports{"text": al.String}, al.String, gzipEncodeText); e != nil {
		return e
	}
	if e := add(r, "archive.gzip_decode_text", al.Ports{"data": al.String}, al.String, gzipDecodeText); e != nil {
		return e
	}
	return registerGZIPBytes(r)
}

func gzipEncodeText(in al.Inputs) (any, error) {
	s := in["text"].(string)
	if len(s) > gzipTextMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if !utf8.ValidString(s) {
		return nil, al.Reject(al.Invalid)
	}
	return gzipEncodePayload(context.Background(), []byte(s), gzipCompressedMaxBytes)
}

func gzipEncodePayload(ctx context.Context, payload []byte, compressedLimit int) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	// Default zero modification time, empty name/comment/extra, and unknown OS.
	if _, e := w.Write(payload); e != nil {
		return nil, al.Reject(al.Failed)
	}
	if e := w.Close(); e != nil {
		return nil, al.Reject(al.Failed)
	}
	if buf.Len() > compressedLimit {
		return nil, al.Reject(al.Limit)
	}
	wire := base64.StdEncoding.EncodeToString(buf.Bytes())
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return wire, nil
}

func gzipDecodeText(in al.Inputs) (any, error) {
	raw, err := gzipDecodePayload(context.Background(), in["data"].(string), gzipCompressedMaxBytes, gzipTextMaxBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) {
		return nil, al.Reject(al.Invalid)
	}
	return string(raw), nil
}

func gzipStrictBase64(s string, limit int) ([]byte, error) {
	if len(s) > base64.StdEncoding.EncodedLen(limit) {
		return nil, al.Reject(al.Limit)
	}
	// Strict checks trailing padding bits; Base64's newline exemption is not canonical.
	if len(s)%4 != 0 || strings.ContainsAny(s, "\r\n") {
		return nil, al.Reject(al.Invalid)
	}
	padding := 0
	if strings.HasSuffix(s, "==") {
		padding = 2
	} else if strings.HasSuffix(s, "=") {
		padding = 1
	}
	if base64.StdEncoding.DecodedLen(len(s))-padding > limit {
		return nil, al.Reject(al.Limit)
	}
	compressed, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	return compressed, nil
}

func gzipDecodePayload(ctx context.Context, wire string, compressedLimit, payloadLimit int) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	compressed, e := gzipStrictBase64(wire, compressedLimit)
	if e != nil {
		return nil, e
	}
	// A bytes.Reader implements io.ByteReader. When multistream is disabled, the
	// gzip reader leaves it exactly at the next byte after the first trailer.
	raw := bytes.NewReader(compressed)
	z, e := gzip.NewReader(raw)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	defer z.Close()
	z.Multistream(false)
	text, e := io.ReadAll(io.LimitReader(zipContextReader{ctx, z}, int64(payloadLimit)+1))
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(text) > payloadLimit {
		return nil, al.Reject(al.Limit)
	}
	if e != nil || raw.Len() != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return text, nil
}
