package std

import (
	"archive/tar"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"io"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

const savedFormatBytes = 256 << 10
const savedFormatEntries = 1024

func registerSavedFormatBatch(r *al.Registry) error {
	for _, x := range []struct {
		name string
		out  al.Kind
		fn   func(context.Context, al.Inputs) (any, error)
	}{
		{"archive.tar_content_manifest", al.Records, savedTarManifest},
		{"archive.zlib_decode_bytes", al.String, savedZlib},
		{"image.inspect_png_chunks", al.Records, savedPNGChunks},
		{"file.inspect_sqlite_header", al.Object, savedSQLiteHeader},
		{"file.inspect_riff_chunks", al.Object, savedRIFFChunks},
		{"file.inspect_sfnt_tables", al.Object, savedSFNTTables},
	} {
		if err := r.Register(al.Func{Descriptor: al.Spec{Name: x.name, Version: "1.0.0", Inputs: al.Ports{"data": al.String}, Output: x.out, Effect: al.Pure}, Apply: x.fn}); err != nil {
			return err
		}
	}
	return nil
}
func savedFormatData(ctx context.Context, in al.Inputs) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	s, ok := in["data"].(string)
	if !ok || len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > base64.StdEncoding.EncodedLen(savedFormatBytes) {
		return nil, al.Reject(al.Limit)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > savedFormatBytes {
		return nil, al.Reject(al.Limit)
	}
	return b, nil
}
func savedFormatOutput(ctx context.Context, out any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > 1<<20 {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
func savedTarManifest(ctx context.Context, in al.Inputs) (any, error) {
	data, ok := in["data"].(string)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	e := tarScan(ctx, data, func(h *tar.Header, kind string, r io.Reader) error {
		row := al.Inputs{"path": h.Name, "kind": kind, "bytes": h.Size, "sha256": nil}
		if kind == "file" {
			sum := sha256.New()
			n, e := io.Copy(sum, r)
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			if e != nil || n != h.Size {
				return al.Reject(al.Invalid)
			}
			row["sha256"] = hex.EncodeToString(sum.Sum(nil))
		}
		out = append(out, row)
		return nil
	})
	if e != nil {
		return nil, e
	}
	sort.Slice(out, func(i, j int) bool { return out[i].(al.Inputs)["path"].(string) < out[j].(al.Inputs)["path"].(string) })
	return savedFormatOutput(ctx, out)
}
func savedZlib(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatData(ctx, in)
	if e != nil {
		return nil, e
	}
	// bytes.Reader implements io.ByteReader, so zlib does not consume bytes
	// following the exact stream through a prefetching internal buffer.
	r := bytes.NewReader(b)
	z, e := zlib.NewReader(r)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	raw, re := io.ReadAll(io.LimitReader(zipContextReader{ctx: ctx, r: z}, savedFormatBytes+1))
	ce := z.Close()
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(raw) > savedFormatBytes {
		return nil, al.Reject(al.Limit)
	}
	if re != nil || ce != nil || r.Len() != 0 {
		return nil, al.Reject(al.Invalid)
	}
	return savedFormatOutput(ctx, base64.StdEncoding.EncodeToString(raw))
}
func savedPNGChunks(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatData(ctx, in)
	if e != nil {
		return nil, e
	}
	if !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	off := 8
	idat, afterIDAT, end := false, false, false
	for off < len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= savedFormatEntries {
			return nil, al.Reject(al.Limit)
		}
		if len(b)-off < 12 {
			return nil, al.Reject(al.Invalid)
		}
		n := int64(binary.BigEndian.Uint32(b[off : off+4]))
		if n > int64(len(b)-off-12) {
			return nil, al.Reject(al.Invalid)
		}
		p := b[off+4 : off+8]
		for _, c := range p {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
				return nil, al.Reject(al.Invalid)
			}
		}
		if p[2] < 'A' || p[2] > 'Z' {
			return nil, al.Reject(al.Invalid)
		}
		name := string(p)
		last := off + 8 + int(n)
		crc := binary.BigEndian.Uint32(b[last : last+4])
		if crc32.ChecksumIEEE(b[off+4:last]) != crc {
			return nil, al.Reject(al.Invalid)
		}
		if len(out) == 0 {
			if name != "IHDR" || n != 13 {
				return nil, al.Reject(al.Invalid)
			}
		} else if name == "IHDR" {
			return nil, al.Reject(al.Invalid)
		}
		if name == "IDAT" {
			if afterIDAT {
				return nil, al.Reject(al.Invalid)
			}
			idat = true
		} else if idat {
			afterIDAT = true
		}
		if name == "IEND" {
			if n != 0 || !idat || last+4 != len(b) {
				return nil, al.Reject(al.Invalid)
			}
			end = true
		}
		out = append(out, al.Inputs{"type": name, "offset": int64(off), "bytes": n, "crc32": int64(crc)})
		off = last + 4
	}
	if !end {
		return nil, al.Reject(al.Invalid)
	}
	return savedFormatOutput(ctx, out)
}
func savedSQLiteHeader(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatData(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(b) < 100 || string(b[:16]) != "SQLite format 3\x00" {
		return nil, al.Reject(al.Invalid)
	}
	be := binary.BigEndian
	page := int(be.Uint16(b[16:18]))
	if page == 1 {
		page = 65536
	}
	if page < 512 || page > 65536 || page&(page-1) != 0 || len(b)%page != 0 {
		return nil, al.Reject(al.Invalid)
	}
	if b[18] < 1 || b[18] > 2 || b[19] < 1 || b[19] > 2 || page-int(b[20]) < 480 || !bytes.Equal(b[21:24], []byte{64, 32, 32}) {
		return nil, al.Reject(al.Invalid)
	}
	actual := int64(len(b) / page)
	change := be.Uint32(b[24:28])
	declared := be.Uint32(b[28:32])
	validFor := be.Uint32(b[92:96])
	sizeCurrent := declared != 0 && change == validFor
	if sizeCurrent && int64(declared) != actual {
		return nil, al.Reject(al.Invalid)
	}
	schema := be.Uint32(b[44:48])
	encoding := be.Uint32(b[56:60])
	if schema > 4 || encoding > 3 {
		return nil, al.Reject(al.Invalid)
	}
	return savedFormatOutput(ctx, al.Inputs{"page_size": int64(page), "actual_pages": actual, "declared_pages": int64(declared), "declared_size_current": sizeCurrent, "write_version": int64(b[18]), "read_version": int64(b[19]), "reserved_bytes": int64(b[20]), "schema_format": int64(schema), "text_encoding": int64(encoding), "user_version": int64(be.Uint32(b[60:64])), "application_id": int64(be.Uint32(b[68:72]))})
}
func savedFourCC(p []byte) bool {
	if len(p) != 4 {
		return false
	}
	for _, c := range p {
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}
func savedRIFFChunks(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatData(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(b) < 12 || string(b[:4]) != "RIFF" || int64(binary.LittleEndian.Uint32(b[4:8]))+8 != int64(len(b)) || !savedFourCC(b[8:12]) {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	for off := 12; off < len(b); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(out) >= savedFormatEntries {
			return nil, al.Reject(al.Limit)
		}
		if len(b)-off < 8 || !savedFourCC(b[off:off+4]) {
			return nil, al.Reject(al.Invalid)
		}
		n := int64(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		if n > int64(len(b)-off-8) {
			return nil, al.Reject(al.Invalid)
		}
		end := off + 8 + int(n)
		pad := int(n % 2)
		if pad == 1 && (end >= len(b) || b[end] != 0) {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, al.Inputs{"id": string(b[off : off+4]), "offset": int64(off), "bytes": n, "padding": int64(pad)})
		off = end + pad
	}
	return savedFormatOutput(ctx, al.Inputs{"form": string(b[8:12]), "bytes": int64(len(b)), "chunks": out})
}
func savedSFNTTables(ctx context.Context, in al.Inputs) (any, error) {
	b, e := savedFormatData(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(b) < 12 {
		return nil, al.Reject(al.Invalid)
	}
	format := ""
	switch string(b[:4]) {
	case "\x00\x01\x00\x00":
		format = "truetype"
	case "OTTO":
		format = "opentype"
	default:
		return nil, al.Reject(al.Invalid)
	}
	be := binary.BigEndian
	num := int(be.Uint16(b[4:6]))
	if num < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if num > 128 {
		return nil, al.Reject(al.Limit)
	}
	directory := 12 + 16*num
	if directory > len(b) {
		return nil, al.Reject(al.Invalid)
	}
	power, selector := 1, 0
	for power*2 <= num {
		power *= 2
		selector++
	}
	if int(be.Uint16(b[6:8])) != 16*power || int(be.Uint16(b[8:10])) != selector || int(be.Uint16(b[10:12])) != 16*num-16*power {
		return nil, al.Reject(al.Invalid)
	}
	type entry struct {
		tag      string
		off, n   int
		declared uint32
	}
	entries := make([]entry, 0, num)
	seen := map[string]bool{}
	for i := 0; i < num; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := b[12+i*16 : 28+i*16]
		tag := string(r[:4])
		off, n := int64(be.Uint32(r[8:12])), int64(be.Uint32(r[12:16]))
		if !savedFourCC(r[:4]) || seen[tag] || off%4 != 0 || off < int64(directory) || off > int64(len(b)) || n > int64(len(b))-off || n == 0 {
			return nil, al.Reject(al.Invalid)
		}
		if tag == "head" && n < 12 {
			return nil, al.Reject(al.Invalid)
		}
		seen[tag] = true
		entries = append(entries, entry{tag, int(off), int(n), be.Uint32(r[4:8])})
	}
	byOffset := append([]entry(nil), entries...)
	sort.Slice(byOffset, func(i, j int) bool { return byOffset[i].off < byOffset[j].off })
	for i, x := range byOffset {
		end := x.off + (x.n+3)&^3
		// Padding bytes, including last table's padding, belong to the supplied file.
		if end > len(b) || i+1 < len(byOffset) && end > byOffset[i+1].off {
			return nil, al.Reject(al.Invalid)
		}
		for _, p := range b[x.off+x.n : end] {
			if p != 0 {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	out := make([]any, 0, num)
	for _, x := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var sum uint32
		for i := 0; i < x.n; i += 4 {
			if i%4096 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if x.tag == "head" && i == 8 {
				continue
			}
			var word [4]byte
			copy(word[:], b[x.off+i:x.off+min(x.n, i+4)])
			sum += be.Uint32(word[:])
		}
		out = append(out, al.Inputs{"tag": x.tag, "offset": int64(x.off), "bytes": int64(x.n), "declared_checksum": int64(x.declared), "computed_checksum": int64(sum), "matches": sum == x.declared})
	}
	return savedFormatOutput(ctx, al.Inputs{"format": format, "tables": out})
}
