package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"hash/crc32"
	"io"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const zipCreateMaxEntries = 128
const zipCreateMaxText = 768 << 10
const zipCreateMaxName = 256

func registerZIPCreate(r *al.Registry) error {
	if err := add(r, "archive.zip_create_text", al.Ports{"entries": al.Records}, al.String, createZIPText); err != nil {
		return err
	}
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "archive.zip_create_bytes", Version: "1.0.0", Inputs: al.Ports{"entries": al.Records}, Output: al.String, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return createZIPEntries(ctx, in, "data", true)
		},
	})
}

type zipCreateBuffer struct{ bytes.Buffer }

func (b *zipCreateBuffer) Write(p []byte) (int, error) {
	if len(p) > zipMaxArchive-b.Len() {
		return 0, al.Reject(al.Limit)
	}
	return b.Buffer.Write(p)
}

type zipArchiveEntry struct{ name, data string }

func zipCreateName(name string) error {
	if len(name) > zipCreateMaxName {
		return al.Reject(al.Limit)
	}
	parts := strings.Split(name, "/")
	if len(parts) > 8 {
		return al.Reject(al.Limit)
	}
	for _, p := range parts {
		if len(p) > 64 {
			return al.Reject(al.Limit)
		}
		if p == "" || !zipCreateAlnum(p[0]) || p[len(p)-1] == '.' {
			return al.Reject(al.Invalid)
		}
		for i := 1; i < len(p); i++ {
			if c := p[i]; !zipCreateAlnum(c) && c != '_' && c != '-' && c != '.' {
				return al.Reject(al.Invalid)
			}
		}
		stem, _, _ := strings.Cut(p, ".")
		switch stem {
		case "aux", "con", "nul", "prn":
			return al.Reject(al.Invalid)
		}
		if len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && stem[3] >= '1' && stem[3] <= '9' {
			return al.Reject(al.Invalid)
		}
	}
	return nil
}

func zipCreateAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func createZIPText(in al.Inputs) (any, error) {
	return createZIPEntries(context.Background(), in, "text", false)
}

func createZIPEntries(ctx context.Context, in al.Inputs, field string, binary bool) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["entries"].([]any)
	if len(raw) == 0 {
		return bad()
	}
	if len(raw) > zipCreateMaxEntries {
		return nil, al.Reject(al.Limit)
	}
	entries := make([]zipArchiveEntry, 0, len(raw))
	files, dirs := make(map[string]bool, len(raw)), make(map[string]bool)
	total := 0
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := v.(al.Inputs)
		name, a := row["name"].(string)
		data, b := row[field].(string)
		if len(row) != 2 || !a || !b || (!binary && !utf8.ValidString(data)) {
			return bad()
		}
		if e := zipCreateName(name); e != nil {
			return nil, e
		}
		if files[name] || dirs[name] {
			return nil, al.Reject(al.Conflict)
		}
		for i := 0; i < len(name); i++ {
			if name[i] != '/' {
				continue
			}
			prefix := name[:i]
			if files[prefix] {
				return nil, al.Reject(al.Conflict)
			}
			dirs[prefix] = true
		}
		files[name] = true
		if binary {
			enc := base64.StdEncoding.Strict()
			if len(data) > enc.EncodedLen(zipMaxMember) {
				return nil, al.Reject(al.Limit)
			}
			decoded, err := enc.DecodeString(data)
			if err != nil || enc.EncodeToString(decoded) != data {
				return bad()
			}
			data = string(decoded)
		}
		total += len(data)
		if len(data) > zipMaxMember || total > zipCreateMaxText {
			return nil, al.Reject(al.Limit)
		}
		entries = append(entries, zipArchiveEntry{name, data})
	}
	var buf zipCreateBuffer
	w := zip.NewWriter(&buf)
	for _, entry := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		f := &zip.FileHeader{
			Name: entry.name, CreatorVersion: 20, ReaderVersion: 20, Method: zip.Store,
			ModifiedDate:     33, // DOS date 1980-01-01; no extended timestamp field.
			CRC32:            crc32.ChecksumIEEE([]byte(entry.data)),
			CompressedSize64: uint64(len(entry.data)), UncompressedSize64: uint64(len(entry.data)),
		}
		f.SetMode(0644)
		dst, e := w.CreateRaw(f)
		if e != nil {
			return nil, e
		}
		if _, e = io.WriteString(dst, entry.data); e != nil {
			return nil, e
		}
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	wire := base64.StdEncoding.EncodeToString(buf.Bytes())
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return wire, nil
}
