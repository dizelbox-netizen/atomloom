package std

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	tarCreateEntryCap   = 128
	tarCreatePayloadCap = 768 << 10
	tarCreatePathCap    = 100 // Explicit narrow profile: no USTAR prefix field needed.
)

type boundedTarCreateBuffer struct{ bytes.Buffer }

func (b *boundedTarCreateBuffer) Write(p []byte) (int, error) {
	if len(p) > maxTarBytes-b.Len() {
		return 0, al.Reject(al.Limit)
	}
	return b.Buffer.Write(p)
}

func tarReadBytes(ctx context.Context, in al.Inputs) (any, error) {
	raw, err := tarReadMember(ctx, in, false)
	if err != nil {
		return nil, err
	}
	wire := base64.StdEncoding.EncodeToString(raw)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return wire, nil
}

func tarCreateBytes(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["entries"].([]any)
	if len(raw) == 0 {
		return bad()
	}
	if len(raw) > tarCreateEntryCap {
		return nil, al.Reject(al.Limit)
	}
	type entry struct {
		name  string
		bytes []byte
	}
	entries := make([]entry, 0, len(raw))
	files, dirs := make(map[string]bool, len(raw)), make(map[string]bool)
	total := 0
	enc := base64.StdEncoding.Strict()
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		name, nameOK := r["name"].(string)
		wire, wireOK := r["data"].(string)
		if len(r) != 2 || !nameOK || !wireOK {
			return bad()
		}
		if len(name) > tarCreatePathCap || len(wire) > enc.EncodedLen(maxTarText) {
			return nil, al.Reject(al.Limit)
		}
		if err := zipCreateName(name); err != nil {
			return nil, err
		}
		if files[name] || dirs[name] {
			return nil, al.Reject(al.Conflict)
		}
		for i := 0; i < len(name); i++ {
			if name[i] != '/' {
				continue
			}
			if files[name[:i]] {
				return nil, al.Reject(al.Conflict)
			}
			dirs[name[:i]] = true
		}
		files[name] = true
		payload, err := enc.DecodeString(wire)
		if err != nil || enc.EncodeToString(payload) != wire {
			return bad()
		}
		if len(payload) > maxTarText || len(payload) > tarCreatePayloadCap-total {
			return nil, al.Reject(al.Limit)
		}
		total += len(payload)
		entries = append(entries, entry{name, payload})
	}
	var buf boundedTarCreateBuffer
	w := tar.NewWriter(&buf)
	for _, e := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		header := &tar.Header{Name: e.name, Mode: 0644, Size: int64(len(e.bytes)), Typeflag: tar.TypeReg,
			Format: tar.FormatUSTAR, ModTime: time.Unix(0, 0).UTC()}
		if err := w.WriteHeader(header); err != nil {
			return nil, err
		}
		if _, err := w.Write(e.bytes); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	wire := enc.EncodeToString(buf.Bytes())
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return wire, nil
}
