package std

import (
	"archive/tar"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	al "github.com/dizelbox-netizen/atomloom"
	"hash/crc32"
	"reflect"
	"testing"
)

func formatData(b []byte) al.Inputs { return al.Inputs{"data": base64.StdEncoding.EncodeToString(b)} }
func formatTar(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, n := range []string{"z", "a"} {
		if e := w.WriteHeader(&tar.Header{Name: n, Mode: 0600, Size: 1, Format: tar.FormatUSTAR}); e != nil {
			t.Fatal(e)
		}
		if _, e := w.Write([]byte("x")); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func formatZlib(t *testing.T, raw []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	if _, e := w.Write(raw); e != nil {
		t.Fatal(e)
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func formatPNGChunk(name string, raw []byte) []byte {
	b := make([]byte, 12+len(raw))
	binary.BigEndian.PutUint32(b, uint32(len(raw)))
	copy(b[4:8], name)
	copy(b[8:], raw)
	binary.BigEndian.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[4:len(b)-4]))
	return b
}
func formatPNG(t *testing.T) []byte {
	h := []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 0, 0, 0, 0}
	b := []byte("\x89PNG\r\n\x1a\n")
	b = append(b, formatPNGChunk("IHDR", h)...)
	b = append(b, formatPNGChunk("IDAT", formatZlib(t, []byte{0, 0}))...)
	return append(b, formatPNGChunk("IEND", nil)...)
}
func formatSQLite() []byte {
	b := make([]byte, 512)
	copy(b, "SQLite format 3\x00")
	copy(b[16:], []byte{2, 0, 1, 1, 0, 64, 32, 32})
	binary.BigEndian.PutUint32(b[24:28], 7)
	binary.BigEndian.PutUint32(b[28:32], 1)
	binary.BigEndian.PutUint32(b[92:96], 7)
	return b
}
func formatSFNT() []byte {
	b := make([]byte, 36)
	copy(b, "OTTO")
	copy(b[4:], []byte{0, 1, 0, 16, 0, 0, 0, 0})
	copy(b[12:], "name")
	binary.BigEndian.PutUint32(b[16:20], 0x01020300)
	binary.BigEndian.PutUint32(b[20:24], 32)
	binary.BigEndian.PutUint32(b[24:28], 3)
	copy(b[32:], []byte{1, 2, 3, 0})
	return b
}
func TestSavedFormatBatch(t *testing.T) {
	tarBytes := formatTar(t)
	z := formatZlib(t, []byte{0, 255})
	png := formatPNG(t)
	sq := formatSQLite()
	riff := []byte("RIFF\x0e\x00\x00\x00WAVEJUNK\x01\x00\x00\x00a\x00")
	sf := formatSFNT()
	pngWant := make([]any, 0)
	for off := 8; off < len(png); {
		n := int(binary.BigEndian.Uint32(png[off:]))
		pngWant = append(pngWant, al.Inputs{"type": string(png[off+4 : off+8]), "offset": int64(off), "bytes": int64(n), "crc32": int64(binary.BigEndian.Uint32(png[off+8+n:]))})
		off += 12 + n
	}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("x")))
	badCRC := bytes.Clone(png)
	badCRC[len(badCRC)-1] ^= 1
	badSQ := bytes.Clone(sq)
	badSQ[31] = 2
	badSF := bytes.Clone(sf)
	badSF[len(badSF)-1] = 1
	badZ := bytes.Clone(z)
	badZ[len(badZ)-1] ^= 1
	cases := []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
		raw  []byte
		want any
		bad  [][]byte
	}{
		{"tar", savedTarManifest, tarBytes, []any{al.Inputs{"path": "a", "kind": "file", "bytes": int64(1), "sha256": sum}, al.Inputs{"path": "z", "kind": "file", "bytes": int64(1), "sha256": sum}}, [][]byte{tarBytes[:len(tarBytes)-512], append(bytes.Clone(tarBytes), bytes.Repeat([]byte{1}, 512)...)}},
		{"zlib", savedZlib, z, "AP8=", [][]byte{badZ, append(bytes.Clone(z), 0), formatZlib(t, make([]byte, savedFormatBytes+1))}},
		{"png", savedPNGChunks, png, pngWant, [][]byte{badCRC, png[:len(png)-12], append(bytes.Clone(png), 0)}},
		{"sqlite", savedSQLiteHeader, sq, al.Inputs{"page_size": int64(512), "actual_pages": int64(1), "declared_pages": int64(1), "declared_size_current": true, "write_version": int64(1), "read_version": int64(1), "reserved_bytes": int64(0), "schema_format": int64(0), "text_encoding": int64(0), "user_version": int64(0), "application_id": int64(0)}, [][]byte{badSQ, sq[:100]}},
		{"riff", savedRIFFChunks, riff, al.Inputs{"form": "WAVE", "bytes": int64(22), "chunks": []any{al.Inputs{"id": "JUNK", "offset": int64(12), "bytes": int64(1), "padding": int64(1)}}}, [][]byte{riff[:len(riff)-1], append(bytes.Clone(riff[:len(riff)-1]), 1)}},
		{"sfnt", savedSFNTTables, sf, al.Inputs{"format": "opentype", "tables": []any{al.Inputs{"tag": "name", "offset": int64(32), "bytes": int64(3), "declared_checksum": int64(0x01020300), "computed_checksum": int64(0x01020300), "matches": true}}}, [][]byte{badSF, sf[:28]}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.f(t.Context(), formatData(tc.raw))
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v err %v; want %#v", v, e, tc.want)
			}
			for _, b := range tc.bad {
				if v, e := tc.f(t.Context(), formatData(b)); e == nil || v != nil {
					t.Fatalf("bad accepted: %#v", v)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.f(ctx, formatData(tc.raw)); e == nil || v != nil {
				t.Fatal("cancel accepted")
			}
		})
	}
	// Mismatch is an audit result, not malformed framing.
	changed := bytes.Clone(sf)
	changed[32] = 2
	v, e := savedSFNTTables(t.Context(), formatData(changed))
	if e != nil || v.(al.Inputs)["tables"].([]any)[0].(al.Inputs)["matches"] != false {
		t.Fatal(v, e)
	}
	// Stale page count is observable but not asserted current.
	stale := bytes.Clone(badSQ)
	stale[95] = 8
	v, e = savedSQLiteHeader(t.Context(), formatData(stale))
	if e != nil || v.(al.Inputs)["declared_size_current"] != false {
		t.Fatal(v, e)
	}
}
