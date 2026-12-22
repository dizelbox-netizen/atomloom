package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type zipFixtureMember struct {
	name, text string
	mode       fs.FileMode
	method     uint16
}

func makeZIPFixture(t *testing.T, members ...zipFixtureMember) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, m := range members {
		h := &zip.FileHeader{Name: m.name, Method: m.method}
		if m.mode != 0 {
			h.SetMode(m.mode)
		}
		entry, e := w.CreateHeader(h)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = entry.Write([]byte(m.text)); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestZIPInventoryAndReadText(t *testing.T) {
	var r al.Registry
	if e := registerZIP(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	ctx := context.Background()
	raw := makeZIPFixture(t,
		zipFixtureMember{name: "docs/", mode: fs.ModeDir | 0755},
		zipFixtureMember{name: "docs/notice.txt", text: "Проверка\r\n"},
		zipFixtureMember{name: "notes.txt", text: "Greetings", method: zip.Deflate},
		zipFixtureMember{name: "empty.txt"},
		zipFixtureMember{name: "docs/link", text: "notice.txt", mode: fs.ModeSymlink | 0777},
	)
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	in := al.Inputs{"data": base64.StdEncoding.EncodeToString(raw)}
	got, e := c.Invoke(ctx, "archive.zip_list@1.0.0", in, al.Limits{})
	kinds := []string{"directory", "file", "file", "file", "unsupported"}
	want := make([]any, 0, len(z.File))
	for i, f := range z.File {
		want = append(want, al.Inputs{"path": f.Name, "kind": kinds[i], "compressed_bytes": int64(f.CompressedSize64), "uncompressed_bytes": int64(f.UncompressedSize64)})
	}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v %v, want %#v", got, e, want)
	}
	for _, tc := range []struct {
		path, text string
		valid      bool
	}{
		{"docs/notice.txt", "Проверка\r\n", true}, {"notes.txt", "Greetings", true}, {"empty.txt", "", true},
		{"docs/link", "", false}, {"docs/", "", false}, {"absent.txt", "", false}, {"Notes.txt", "", false},
		{"docs//notice.txt", "", false}, {"./notes.txt", "", false}, {"/notes.txt", "", false}, {"docs\\notice.txt", "", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			got, e := c.Invoke(ctx, "archive.zip_read_text@1.0.0", al.Inputs{"data": in["data"], "path": tc.path}, al.Limits{})
			if tc.valid {
				if e != nil || got != tc.text {
					t.Fatalf("got %#v %v", got, e)
				}
			} else if got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("wanted invalid; got %#v %v", got, e)
			}
		})
	}
	empty := base64.StdEncoding.EncodeToString(makeZIPFixture(t))
	got, e = c.Invoke(ctx, "archive.zip_list@1.0.0", al.Inputs{"data": empty}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty: %#v %v", got, e)
	}
}

func TestZIPRejectsBadBoundsAndInvalidData(t *testing.T) {
	var r al.Registry
	if e := registerZIP(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	ctx := context.Background()
	enc := base64.StdEncoding.EncodeToString
	raw := makeZIPFixture(t, zipFixtureMember{name: "notes.txt", text: "notes"})
	for _, tc := range []struct {
		name, data string
		code       al.Code
	}{
		{"empty", "", al.Invalid}, {"noncanonical_newline", enc(raw) + "\n", al.Invalid},
		{"truncated", enc(raw[:len(raw)-10]), al.Invalid},
		{"too_large", enc(make([]byte, zipMaxArchive+1)), al.Limit},
		{"duplicate", enc(makeZIPFixture(t, zipFixtureMember{name: "notes.txt"}, zipFixtureMember{name: "notes.txt"})), al.Conflict},
		{"file-directory collision", enc(makeZIPFixture(t, zipFixtureMember{name: "docs"}, zipFixtureMember{name: "docs/"})), al.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, e := c.Invoke(ctx, "archive.zip_list@1.0.0", al.Inputs{"data": tc.data}, al.Limits{})
			if v != nil || !al.Is(e, tc.code) {
				t.Fatalf("%T %v", v, e)
			}
		})
	}
	for _, name := range []string{"abs/../docs", "a//b", "../docs", "/docs", "C:/docs", "docs\\memo"} {
		if _, e := zipPath(name); !al.Is(e, al.Invalid) {
			t.Fatalf("path %q: %v", name, e)
		}
	}
	many := make([]zipFixtureMember, zipMaxEntries+1)
	for i := range many {
		many[i].name = fmt.Sprintf("entry-%d", i)
	}
	if _, e := c.Invoke(ctx, "archive.zip_list@1.0.0", al.Inputs{"data": enc(makeZIPFixture(t, many...))}, al.Limits{}); !al.Is(e, al.Limit) {
		t.Fatalf("directory cap: %v", e)
	}
	for _, tc := range []struct {
		text string
		code al.Code
	}{
		{strings.Repeat("a", zipMaxMember+1), al.Limit},
		{string([]byte{255}), al.Invalid},
	} {
		in := al.Inputs{"data": enc(makeZIPFixture(t, zipFixtureMember{name: "notes.txt", text: tc.text, method: zip.Deflate})), "path": "notes.txt"}
		if _, e := c.Invoke(ctx, "archive.zip_read_text@1.0.0", in, al.Limits{}); !al.Is(e, tc.code) {
			t.Fatalf("read code %s: %v", tc.code, e)
		}
	}
	// Corrupt the payload of an ordinary stored UTF-8 file without
	// changing its recorded checksum. Listing remains metadata-only.
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	offset, e := z.File[0].DataOffset()
	if e != nil {
		t.Fatal(e)
	}
	raw[offset] = 'N'
	in := al.Inputs{"data": enc(raw), "path": "notes.txt"}
	if _, e := c.Invoke(ctx, "archive.zip_read_text@1.0.0", in, al.Limits{}); !al.Is(e, al.Invalid) {
		t.Fatalf("CRC: %v", e)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := zipInventory(ctx, enc(raw)); !al.Is(e, al.Canceled) {
		t.Fatalf("canceled: %v", e)
	}
}
