package std

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTARInventoryAndTypedText(t *testing.T) {
	type row struct {
		name, data string
		kind       byte
	}
	archive := func(rows ...row) []byte {
		t.Helper()
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		for _, r := range rows {
			header := &tar.Header{Name: r.name, Mode: 0600, Size: int64(len(r.data)), Typeflag: r.kind, Format: tar.FormatUSTAR}
			if r.kind == tar.TypeSymlink {
				header.Linkname = "other"
			}
			if e := w.WriteHeader(header); e != nil {
				t.Fatal(e)
			}
			if _, e := w.Write([]byte(r.data)); e != nil {
				t.Fatal(e)
			}
		}
		if e := w.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	a := archive(row{"reports/", "", tar.TypeDir}, row{"reports/readme.txt", "Обзор", tar.TypeReg}, row{"other", "\xff", tar.TypeReg})
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(op string, data []byte, path string) (any, error) {
		in := al.Inputs{"data": base64.StdEncoding.EncodeToString(data)}
		if op == "tar_read_text" {
			in["path"] = path
		}
		return c.Invoke(context.Background(), "archive."+op+"@1.0.0", in, al.Limits{})
	}
	rows, e := call("tar_list", a, "")
	want := []any{al.Inputs{"path": "reports/", "kind": "directory", "bytes": int64(0)}, al.Inputs{"path": "reports/readme.txt", "kind": "file", "bytes": int64(10)}, al.Inputs{"path": "other", "kind": "file", "bytes": int64(1)}}
	if e != nil || !reflect.DeepEqual(rows, want) {
		t.Fatalf("inventory: %#v %v", rows, e)
	}
	if got, e := call("tar_read_text", a, "reports/readme.txt"); e != nil || got != "Обзор" {
		t.Fatalf("UTF-8: %#v %v", got, e)
	}
	for _, tc := range []struct {
		data []byte
		path string
		code al.Code
	}{
		{a, "missing", al.Unavailable},
		{a, "other", al.Invalid},
		{a, "../reports/readme.txt", al.Invalid},
		{a[:len(a)-512], "reports/readme.txt", al.Invalid},
		{append(bytes.Clone(a), archive(row{"second", "ok", tar.TypeReg})...), "reports/readme.txt", al.Invalid},
		{archive(row{"text", "ok", tar.TypeReg}, row{"text", "duplicate", tar.TypeReg}), "text", al.Conflict},
		{archive(row{"text", "ok", tar.TypeReg}, row{"link", "", tar.TypeSymlink}), "text", al.Invalid},
		{archive(row{"text", strings.Repeat("x", maxTarText+1), tar.TypeReg}), "text", al.Limit},
	} {
		if got, e := call("tar_read_text", tc.data, tc.path); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("path %s expected %s; got %#v %v", tc.path, tc.code, got, e)
		}
	}
}
