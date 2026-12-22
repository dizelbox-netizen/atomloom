package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"hash/crc32"
	"io"
	"io/fs"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	zipMaxArchive = 1 << 20
	zipMaxEntries = 1024
	zipMaxName    = 1024
	zipMaxMember  = 256 << 10
	zipMaxListing = 512 << 10
)

func registerZIP(r *al.Registry) error {
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "archive.zip_list", Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: al.Records, Effect: al.Pure},
		Apply:      func(ctx context.Context, in al.Inputs) (any, error) { return zipInventory(ctx, in["data"].(string)) },
	}); err != nil {
		return err
	}
	if err := r.Register(al.Func{
		Descriptor: al.Spec{Name: "archive.zip_read_text", Version: "1.0.0", Inputs: al.Ports{"data": al.String, "path": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			return zipReadText(ctx, in["data"].(string), in["path"].(string))
		},
	}); err != nil {
		return err
	}
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "archive.zip_read_bytes", Version: "1.0.0", Inputs: al.Ports{"data": al.String, "path": al.String}, Output: al.String, Effect: al.Pure},
		Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			raw, err := zipReadMember(ctx, in["data"].(string), in["path"].(string))
			if err != nil {
				return nil, err
			}
			wire := base64.StdEncoding.EncodeToString(raw)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return wire, nil
		},
	})
}

// Veto ambiguous paths rather than cleaning them. The returned key strips
// the directory slash solely for detecting file/directory name collisions.
func zipPath(name string) (string, error) {
	if len(name) > zipMaxName {
		return "", al.Reject(al.Limit)
	}
	if name == "" || !utf8.ValidString(name) || strings.ContainsAny(name, "\\:") ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", al.Reject(al.Invalid)
	}
	key := strings.TrimSuffix(name, "/")
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return "", al.Reject(al.Invalid)
		}
	}
	return key, nil
}

func zipOpen(ctx context.Context, data string) (*zip.Reader, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	enc := base64.StdEncoding.Strict()
	if len(data) > enc.EncodedLen(zipMaxArchive) {
		return nil, al.Reject(al.Limit)
	}
	raw, err := enc.DecodeString(data)
	if err != nil || enc.EncodeToString(raw) != data {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > zipMaxArchive {
		return nil, al.Reject(al.Limit)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(z.File) > zipMaxEntries {
		return nil, al.Reject(al.Limit)
	}
	seen := make(map[string]bool, len(z.File))
	for _, f := range z.File {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		key, err := zipPath(f.Name)
		if err != nil {
			return nil, err
		}
		if f.NonUTF8 {
			return nil, al.Reject(al.Invalid)
		}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		if f.UncompressedSize64 > math.MaxInt64 {
			return nil, al.Reject(al.Limit)
		}
		// DataOffset verifies a local record header exists without opening
		// or decompressing an entry. Size addition cannot wrap here.
		offset, err := f.DataOffset()
		if err != nil || offset < 0 || offset > int64(len(raw)) ||
			f.CompressedSize64 > uint64(int64(len(raw))-offset) {
			return nil, al.Reject(al.Invalid)
		}
	}
	return z, nil
}

func zipKind(f *zip.File) string {
	mode := f.Mode()
	isDirPath := strings.HasSuffix(f.Name, "/")
	if f.Flags&(1|1<<6) != 0 {
		return "unsupported"
	}
	if isDirPath && mode.Type() == fs.ModeDir && f.UncompressedSize64 == 0 {
		return "directory"
	}
	if !isDirPath && mode.IsRegular() && (f.Method == zip.Store || f.Method == zip.Deflate) {
		return "file"
	}
	return "unsupported"
}

func zipInventory(ctx context.Context, data string) (any, error) {
	z, err := zipOpen(ctx, data)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(z.File))
	size := 2
	for _, f := range z.File {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := al.Inputs{"path": f.Name, "kind": zipKind(f), "compressed_bytes": int64(f.CompressedSize64), "uncompressed_bytes": int64(f.UncompressedSize64)}
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(raw)
		if len(out) > 0 {
			size++
		}
		if size > zipMaxListing {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}

type zipContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r zipContextReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, r.ctx.Err()
	}
	return r.r.Read(p)
}

func zipReadText(ctx context.Context, data, path string) (any, error) {
	raw, err := zipReadMember(ctx, data, path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) {
		return nil, al.Reject(al.Invalid)
	}
	return string(raw), nil
}

func zipReadMember(ctx context.Context, data, path string) ([]byte, error) {
	key, err := zipPath(path)
	if err != nil {
		return nil, err
	}
	if key != path {
		return nil, al.Reject(al.Invalid)
	}
	z, err := zipOpen(ctx, data)
	if err != nil {
		return nil, err
	}
	for _, f := range z.File {
		if f.Name != path {
			continue
		}
		if zipKind(f) != "file" {
			return nil, al.Reject(al.Invalid)
		}
		if f.UncompressedSize64 > zipMaxMember {
			return nil, al.Reject(al.Limit)
		}
		r, err := f.Open()
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		raw, err := io.ReadAll(io.LimitReader(zipContextReader{ctx, r}, zipMaxMember+1))
		closeErr := r.Close()
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(raw) > zipMaxMember {
			return nil, al.Reject(al.Limit)
		}
		// Also verify a declared zero CRC: archive/zip does not always
		// compare zero if the entry lacks a trailing data descriptor.
		if err != nil || closeErr != nil || uint64(len(raw)) != f.UncompressedSize64 ||
			crc32.ChecksumIEEE(raw) != f.CRC32 {
			return nil, al.Reject(al.Invalid)
		}
		return raw, nil
	}
	return nil, al.Reject(al.Invalid)
}
