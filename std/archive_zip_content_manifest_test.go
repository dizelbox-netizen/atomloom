package std

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type zipManifestFixtureMember struct {
	name string
	data []byte
	mode fs.FileMode
}

func manifestFixtureZIP(t *testing.T, members []zipManifestFixtureMember, method uint16) string {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, member := range members {
		h := &zip.FileHeader{Name: member.name, Method: method}
		if member.mode != 0 {
			h.SetMode(member.mode)
		}
		if strings.HasSuffix(member.name, "/") {
			h.Method = zip.Store
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(member.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func manifestFixtureRaw(t *testing.T, h zip.FileHeader, data []byte) string {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.CreateRaw(&h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func manifestExpectedFile(path string, raw []byte) al.Inputs {
	sum := sha256.Sum256(raw)
	return al.Inputs{"path": path, "kind": "file", "bytes": int64(len(raw)), "sha256": hex.EncodeToString(sum[:])}
}

func TestZIPContentManifestExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(data string) (any, error) {
		return c.Invoke(t.Context(), "archive.zip_content_manifest@1.0.0", al.Inputs{"data": data}, al.Limits{})
	}
	raw := []byte{0xff, 0, 0x80, 0x01}
	text := []byte("готово\n")
	members := []zipManifestFixtureMember{
		{"report/", nil, fs.ModeDir | 0o755}, {"data.bin", raw, 0}, {"report/note.txt", text, 0}, {"empty.bin", nil, 0},
	}
	reordered := []zipManifestFixtureMember{members[3], members[2], members[1], members[0]}
	want := []any{manifestExpectedFile("data.bin", raw), manifestExpectedFile("empty.bin", nil),
		al.Inputs{"path": "report/", "kind": "directory", "bytes": int64(0), "sha256": nil},
		manifestExpectedFile("report/note.txt", text)}
	for _, archive := range []string{manifestFixtureZIP(t, members, zip.Store), manifestFixtureZIP(t, reordered, zip.Deflate)} {
		got, err := invoke(archive)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("expected raw content manifest, got %v (%v)", got, err)
		}
	}
	got, err := invoke(manifestFixtureZIP(t, nil, zip.Store))
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty zip: %v %v", got, err)
	}
	// Fixed fictional, equal-length pair with identical CRC32 but different
	// actual bytes. Metadata comparison alone cannot detect the change.
	a, _ := hex.DecodeString("081b6c7a34b79b41")
	b, _ := hex.DecodeString("12748e1b724c496b")
	if bytes.Equal(a, b) || len(a) != len(b) || crc32.ChecksumIEEE(a) != crc32.ChecksumIEEE(b) {
		t.Fatal("bad collision fixture")
	}
	before := manifestFixtureZIP(t, []zipManifestFixtureMember{{"changed.bin", a, 0}}, zip.Store)
	after := manifestFixtureZIP(t, []zipManifestFixtureMember{{"changed.bin", b, 0}}, zip.Deflate)
	meta, err := c.Invoke(t.Context(), "archive.zip_metadata_changes@1.0.0", al.Inputs{"before": before, "after": after}, al.Limits{})
	if err != nil || !reflect.DeepEqual(meta, []any{}) {
		t.Fatalf("expected metadata equality: %v %v", meta, err)
	}
	left, err := invoke(before)
	if err != nil || !reflect.DeepEqual(left, []any{manifestExpectedFile("changed.bin", a)}) {
		t.Fatal("before manifest", err)
	}
	right, err := invoke(after)
	if err != nil || !reflect.DeepEqual(right, []any{manifestExpectedFile("changed.bin", b)}) || reflect.DeepEqual(left, right) {
		t.Fatal("content change not detected", err)
	}
}

func TestZIPContentManifestRefusals(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(data string) (any, error) {
		return c.Invoke(t.Context(), "archive.zip_content_manifest@1.0.0", al.Inputs{"data": data}, al.Limits{})
	}
	refuse := func(name, archive string, code al.Code) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			got, err := invoke(archive)
			if got != nil || !al.Is(err, code) {
				t.Fatalf("expected %s and no manifest, got %v (%v)", code, got, err)
			}
		})
	}
	// Raw header fields deliberately disagree with actual bytes; listing
	// reads metadata only and is allowed to succeed for the corrupt file.
	corrupt := manifestFixtureRaw(t, zip.FileHeader{Name: "bad.bin", Method: zip.Store,
		CompressedSize64: 1, UncompressedSize64: 1, CRC32: crc32.ChecksumIEEE([]byte{1})}, []byte{2})
	if listed, err := c.Invoke(t.Context(), "archive.zip_list@1.0.0", al.Inputs{"data": corrupt}, al.Limits{}); err != nil || len(listed.([]any)) != 1 {
		t.Fatalf("metadata-only list should succeed: %v", err)
	}
	refuse("corrupt bytes", corrupt, al.Invalid)
	refuse("declared zero CRC mismatch", manifestFixtureRaw(t, zip.FileHeader{Name: "bad.bin", Method: zip.Store,
		CompressedSize64: 1, UncompressedSize64: 1}, []byte{255}), al.Invalid)
	refuse("declared zero size with data", manifestFixtureRaw(t, zip.FileHeader{Name: "bad.bin", Method: zip.Store,
		CompressedSize64: 1, UncompressedSize64: 0, CRC32: crc32.ChecksumIEEE([]byte{255})}, []byte{255}), al.Invalid)
	refuse("dishonest declared size", manifestFixtureRaw(t, zip.FileHeader{Name: "bad.bin", Method: zip.Store,
		CompressedSize64: 2, UncompressedSize64: 1, CRC32: crc32.ChecksumIEEE([]byte{1, 2})}, []byte{1, 2}), al.Invalid)
	refuse("invalid deflate stream", manifestFixtureRaw(t, zip.FileHeader{Name: "bad.bin", Method: zip.Deflate,
		CompressedSize64: 1, UncompressedSize64: 1}, []byte{255}), al.Invalid)
	refuse("encrypted flag", manifestFixtureRaw(t, zip.FileHeader{Name: "bad.bin", Method: zip.Store, Flags: 1,
		CompressedSize64: 1, UncompressedSize64: 1, CRC32: crc32.ChecksumIEEE([]byte{0})}, []byte{0}), al.Invalid)
	refuse("unsupported method", manifestFixtureRaw(t, zip.FileHeader{Name: "bad.bin", Method: 99,
		CompressedSize64: 1, UncompressedSize64: 1, CRC32: crc32.ChecksumIEEE([]byte{0})}, []byte{0}), al.Invalid)
	refuse("symlink", manifestFixtureZIP(t, []zipManifestFixtureMember{{"link", []byte("target"), fs.ModeSymlink | 0o777}}, zip.Store), al.Invalid)
	dir := zip.FileHeader{Name: "bad/", Method: zip.Deflate}
	dir.SetMode(fs.ModeDir | 0o755)
	refuse("non-store directory", manifestFixtureRaw(t, dir, nil), al.Invalid)
	dir.Method, dir.CRC32 = zip.Store, 1
	refuse("directory with nonzero CRC", manifestFixtureRaw(t, dir, nil), al.Invalid)
	dir.CRC32, dir.CompressedSize64 = 0, 1
	refuse("directory with nonzero compressed bytes", manifestFixtureRaw(t, dir, nil), al.Invalid)
	refuse("duplicate path", manifestFixtureZIP(t, []zipManifestFixtureMember{{"x", nil, 0}, {"x", nil, 0}}, zip.Store), al.Conflict)
	refuse("unsafe path", manifestFixtureZIP(t, []zipManifestFixtureMember{{"../x", nil, 0}}, zip.Store), al.Invalid)
	refuse("malformed base64", "not an archive", al.Invalid)
	// A valid member must not become partial output when a second member fails.
	refuse("late oversized member", manifestFixtureZIP(t, []zipManifestFixtureMember{{"a", []byte{1}, 0}, {"z", bytes.Repeat([]byte{0}, zipMaxMember+1), 0}}, zip.Deflate), al.Limit)
	maxMember := bytes.Repeat([]byte{0}, zipMaxMember)
	members := make([]zipManifestFixtureMember, zipContentTotalBytes/zipMaxMember)
	for i := range members {
		members[i] = zipManifestFixtureMember{fmt.Sprintf("member-%02d.bin", i), maxMember, 0}
	}
	got, err := invoke(manifestFixtureZIP(t, members, zip.Deflate))
	if err != nil || len(got.([]any)) != len(members) {
		t.Fatalf("exact aggregate cap: %v", err)
	}
	for _, row := range got.([]any) {
		if row.(al.Inputs)["bytes"] != int64(zipMaxMember) {
			t.Fatal("wrong exact member cap")
		}
	}
	refuse("aggregate cap", manifestFixtureZIP(t, append(members, zipManifestFixtureMember{"extra.bin", []byte{1}, 0}), zip.Deflate), al.Limit)
	tooMany := make([]zipManifestFixtureMember, zipMaxEntries+1)
	for i := range tooMany {
		tooMany[i] = zipManifestFixtureMember{fmt.Sprintf("m%d", i), nil, 0}
	}
	refuse("entry cap", manifestFixtureZIP(t, tooMany, zip.Store), al.Limit)
	long := make([]zipManifestFixtureMember, 600)
	for i := range long {
		long[i] = zipManifestFixtureMember{fmt.Sprintf("%s%04d", strings.Repeat("n", 775), i), nil, 0}
	}
	longArchive := manifestFixtureZIP(t, long, zip.Store)
	decoded, err := base64.StdEncoding.DecodeString(longArchive)
	if err != nil || len(decoded) > zipMaxArchive {
		t.Fatal("output-cap fixture exceeds archive cap")
	}
	refuse("output cap", longArchive, al.Limit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := zipContentManifest(ctx, al.Inputs{"data": corrupt}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v %v", got, err)
	}
}

// This is a logical central-directory content manifest, not an independent
// ZIP structure parser. Mutate the known synthetic first local header only;
// Go's ZIP reader still selects the original central-directory path and bytes.
// A caller must not interpret this successful manifest as extractor safety.
func TestZIPContentManifestCentralDirectoryView(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(data string) (any, error) {
		return c.Invoke(t.Context(), "archive.zip_content_manifest@1.0.0", al.Inputs{"data": data}, al.Limits{})
	}
	payload := []byte{0xff, 0, 1}
	file := manifestFixtureZIP(t, []zipManifestFixtureMember{{"central.bin", payload, 0}}, zip.Store)
	raw, err := base64.StdEncoding.DecodeString(file)
	if err != nil || binary.LittleEndian.Uint32(raw[:4]) != 0x04034b50 || string(raw[30:41]) != "central.bin" {
		t.Fatal("unexpected synthetic local header", err)
	}
	// Disagree with the central name, method and flags without touching
	// the actual stored bytes or central-directory record.
	raw[30] = 'x'
	binary.LittleEndian.PutUint16(raw[8:10], 99)
	raw[6] |= 1
	got, err := invoke(base64.StdEncoding.EncodeToString(raw))
	if err != nil || !reflect.DeepEqual(got, []any{manifestExpectedFile("central.bin", payload)}) {
		t.Fatalf("logical central-directory view changed: %v %v", got, err)
	}
	directory := manifestFixtureZIP(t, []zipManifestFixtureMember{{"report/", nil, fs.ModeDir | 0o755}}, zip.Store)
	raw, err = base64.StdEncoding.DecodeString(directory)
	if err != nil || binary.LittleEndian.Uint32(raw[:4]) != 0x04034b50 || string(raw[30:37]) != "report/" {
		t.Fatal("unexpected synthetic directory header", err)
	}
	binary.LittleEndian.PutUint32(raw[14:18], 1)
	binary.LittleEndian.PutUint32(raw[18:22], 1)
	binary.LittleEndian.PutUint32(raw[22:26], 1)
	got, err = invoke(base64.StdEncoding.EncodeToString(raw))
	want := []any{al.Inputs{"path": "report/", "kind": "directory", "bytes": int64(0), "sha256": nil}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("logical central-directory empty directory changed: %v %v", got, err)
	}
}
