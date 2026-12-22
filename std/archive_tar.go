package std

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxTarBytes = 1 << 20
const maxTarEntries = 1024
const maxTarText = 256 << 10

func registerTAR(r *al.Registry) error {
	spec := func(name string, ports al.Ports, kind al.Kind, fn func(context.Context, al.Inputs) (any, error)) error {
		return r.Register(al.Func{Descriptor: al.Spec{Name: name, Version: "1.0.0", Inputs: ports, Output: kind, Effect: al.Pure}, Apply: fn})
	}
	if e := spec("archive.tar_list", al.Ports{"data": al.String}, al.Records, tarList); e != nil {
		return e
	}
	if e := spec("archive.tar_read_text", al.Ports{"data": al.String, "path": al.String}, al.String, tarReadText); e != nil {
		return e
	}
	if e := spec("archive.tar_read_bytes", al.Ports{"data": al.String, "path": al.String}, al.String, tarReadBytes); e != nil {
		return e
	}
	return spec("archive.tar_create_bytes", al.Ports{"entries": al.Records}, al.String, tarCreateBytes)
}

func tarScan(ctx context.Context, data string, visit func(*tar.Header, string, io.Reader) error) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	enc := base64.StdEncoding.Strict()
	if len(data) > enc.EncodedLen(maxTarBytes) {
		return al.Reject(al.Limit)
	}
	b, e := enc.DecodeString(data)
	if e != nil || enc.EncodeToString(b) != data {
		return al.Reject(al.Invalid)
	}
	if len(b) > maxTarBytes {
		return al.Reject(al.Limit)
	}
	if len(b) < 1024 || len(b)%512 != 0 {
		return al.Reject(al.Invalid)
	}
	memory := bytes.NewReader(b)
	reader := tar.NewReader(zipContextReader{ctx: ctx, r: memory})
	seen := map[string]bool{}
	padding := int64(0)
	for {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		before := memory.Len()
		h, e := reader.Next()
		if e == io.EOF {
			// Require the two zero end blocks, not merely EOF at a header or
			// a concatenated archive after the logical end.
			if int64(before-memory.Len()) < padding+1024 {
				return al.Reject(al.Invalid)
			}
			for _, v := range b[len(b)-memory.Len():] {
				if v != 0 {
					return al.Reject(al.Invalid)
				}
			}
			return nil
		}
		if e != nil {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			return al.Reject(al.Invalid)
		}
		if len(seen) == maxTarEntries {
			return al.Reject(al.Limit)
		}
		key, e := zipPath(h.Name)
		if e != nil {
			return e
		}
		if seen[key] {
			return al.Reject(al.Conflict)
		}
		seen[key] = true
		if h.Format != tar.FormatUSTAR || h.Size < 0 || h.Size > maxTarBytes || h.Linkname != "" {
			return al.Reject(al.Invalid)
		}
		kind := ""
		switch {
		case h.Typeflag == tar.TypeReg && !strings.HasSuffix(h.Name, "/"):
			kind = "file"
		case h.Typeflag == tar.TypeDir && h.Size == 0:
			kind = "directory"
		default:
			return al.Reject(al.Invalid)
		}
		if e = visit(h, kind, reader); e != nil {
			return e
		}
		if _, e = io.Copy(io.Discard, reader); e != nil {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			return al.Reject(al.Invalid)
		}
		padding = (512 - h.Size%512) % 512
	}
}

func tarList(ctx context.Context, in al.Inputs) (any, error) {
	rows := []any{}
	size := 2
	e := tarScan(ctx, in["data"].(string), func(h *tar.Header, kind string, _ io.Reader) error {
		row := al.Inputs{"path": h.Name, "kind": kind, "bytes": h.Size}
		wire, err := json.Marshal(row)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		size += len(wire) + 1
		if size > 512<<10 {
			return al.Reject(al.Limit)
		}
		rows = append(rows, row)
		return nil
	})
	if e != nil {
		return nil, e
	}
	return rows, nil
}

func tarReadText(ctx context.Context, in al.Inputs) (any, error) {
	raw, err := tarReadMember(ctx, in, true)
	if err != nil {
		return nil, err
	}
	return string(raw), nil
}

func tarReadMember(ctx context.Context, in al.Inputs, requireUTF8 bool) ([]byte, error) {
	path := in["path"].(string)
	if _, e := zipPath(path); e != nil {
		return nil, e
	}
	if strings.HasSuffix(path, "/") {
		return nil, al.Reject(al.Invalid)
	}
	var selected []byte
	found := false
	e := tarScan(ctx, in["data"].(string), func(h *tar.Header, kind string, r io.Reader) error {
		if h.Name != path {
			return nil
		}
		if kind != "file" {
			return al.Reject(al.Invalid)
		}
		if h.Size > maxTarText {
			return al.Reject(al.Limit)
		}
		raw, e := io.ReadAll(io.LimitReader(r, maxTarText+1))
		if e != nil || int64(len(raw)) != h.Size || (requireUTF8 && !utf8.Valid(raw)) {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			return al.Reject(al.Invalid)
		}
		found = true
		selected = raw
		return nil
	})
	if e != nil {
		return nil, e
	}
	if !found {
		return nil, al.Reject(al.Unavailable)
	}
	return selected, nil
}
