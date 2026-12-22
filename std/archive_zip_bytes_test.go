package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestZIPBytes(t *testing.T) {
	ctx := context.Background()
	r := new(al.Registry)
	for _, reg := range []func(*al.Registry) error{registerZIP, registerZIPCreate} {
		if err := reg(r); err != nil {
			t.Fatal(err)
		}
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(name string, args al.Inputs) (any, error) {
		return c.Invoke(ctx, name+"@1.0.0", args, al.Limits{})
	}
	entry := func(name, data string) al.Inputs { return al.Inputs{"name": name, "data": data} }
	create := func(rows ...any) (any, error) {
		return call("archive.zip_create_bytes", al.Inputs{"entries": rows})
	}
	rows := []any{entry("data/pixel.bin", "AP8="), entry("empty.bin", "")}
	z, e := create(rows...)
	if e != nil {
		t.Fatal(e)
	}
	if other, err := create(rows...); err != nil || z != other {
		t.Fatalf("archive not deterministic: %v", err)
	}
	for path, expected := range map[string]string{"data/pixel.bin": "AP8=", "empty.bin": ""} {
		got, err := call("archive.zip_read_bytes", al.Inputs{"data": z, "path": path})
		if err != nil || got != expected {
			t.Errorf("%s: %v / %v", path, got, err)
		}
	}
	for _, pair := range [][2]string{{"zip_read_text", "data/pixel.bin"}, {"zip_read_bytes", "missing.bin"}} {
		got, err := call("archive."+pair[0], al.Inputs{"data": z, "path": pair[1]})
		if got != nil || !al.Is(err, al.Invalid) {
			t.Errorf("expected no result: %v / %v", got, err)
		}
	}
	text := "Ё\n"
	asBytes, err := create(entry("one.txt", base64.StdEncoding.EncodeToString([]byte(text))))
	if err != nil {
		t.Fatal(err)
	}
	asText, err := call("archive.zip_create_text", al.Inputs{"entries": []any{al.Inputs{"name": "one.txt", "text": text}}})
	if err != nil || asText != asBytes {
		t.Fatalf("legacy UTF-8 bytes differ: %v", err)
	}
	for _, tc := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{entry("valid", ""), entry("invalid", "Zh==")}, al.Invalid},
		{[]any{entry("a", ""), entry("a", "")}, al.Conflict},
		{[]any{entry("a", ""), entry("a/nested", "")}, al.Conflict},
		{[]any{entry("a/nested", ""), entry("a", "")}, al.Conflict},
		{[]any{entry("../a", "")}, al.Invalid},
		{[]any{al.Inputs{"name": "a", "data": "", "extra": false}}, al.Invalid},
	} {
		if got, err := create(tc.rows...); got != nil || !al.Is(err, tc.code) {
			t.Errorf("expected %s and no archive: %v / %v", tc.code, got, err)
		}
	}

	// CreateRaw can write a deliberately incorrect declared zero CRC with
	// no data descriptor. Ensure the shared selected-member guard checks it.
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: "bad.bin", Method: zip.Store, CompressedSize64: 1, UncompressedSize64: 1}
	body, e := w.CreateRaw(h)
	if e != nil {
		t.Fatal(e)
	}
	if _, err := body.Write([]byte{0xff}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got, e := call("archive.zip_read_bytes", al.Inputs{"data": base64.StdEncoding.EncodeToString(buf.Bytes()), "path": "bad.bin"}); got != nil || !al.Is(e, al.Invalid) {
		t.Fatalf("selected zero CRC mismatch returned output: %v / %v", got, e)
	}
	for _, n := range []int{zipMaxMember, zipMaxMember + 1} {
		data := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", n)))
		out, err := createZIPEntries(ctx, al.Inputs{"entries": []any{entry("bound.bin", data)}}, "data", true)
		if n == zipMaxMember && (err != nil || out == nil) || n > zipMaxMember && (out != nil || !al.Is(err, al.Limit)) {
			t.Errorf("wrong bounded member result for %d: present=%t / %v", n, out != nil, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := zipReadMember(cancelled, z.(string), "data/pixel.bin"); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("canceled read returned output: %v / %v", got, err)
	}
	if got, err := createZIPEntries(cancelled, al.Inputs{"entries": rows}, "data", true); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("canceled create returned output: %v / %v", got, err)
	}
}
