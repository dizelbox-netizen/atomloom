package std

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTARBytes(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	if e := registerTAR(reg); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(ctx, "archive.tar_"+op+"@1.0.0", in, al.Limits{})
	}
	entry := func(name, data string) al.Inputs { return al.Inputs{"name": name, "data": data} }
	enc := base64.StdEncoding
	rows := []any{entry("in/demo.bin", "AP8="), entry("empty.bin", ""), entry("note.txt", "aGVsbG8=")}
	create := func(rows []any) (any, error) { return call("create_bytes", al.Inputs{"entries": rows}) }
	made, err := create(rows)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := create(rows); err != nil || again != made {
		t.Fatalf("determinism: %v", err)
	}
	raw, err := enc.DecodeString(made.(string))
	if err != nil {
		t.Fatal(err)
	}
	rd := tar.NewReader(bytes.NewReader(raw))
	for _, v := range rows {
		r := v.(al.Inputs)
		h, e := rd.Next()
		if e != nil || h.Name != r["name"] || h.Format != tar.FormatUSTAR || h.Typeflag != tar.TypeReg || h.Mode != 0644 || h.ModTime.Unix() != 0 {
			t.Fatalf("unexpected USTAR header: %v/%v", h, e)
		}
		b, e := io.ReadAll(rd)
		if e != nil || enc.EncodeToString(b) != r["data"] {
			t.Fatalf("wrong payload: %v", e)
		}
	}
	if _, err := rd.Next(); err != io.EOF {
		t.Fatalf("end expected: %v", err)
	}
	for name, want := range map[string]string{"in/demo.bin": "AP8=", "empty.bin": ""} {
		got, e := call("read_bytes", al.Inputs{"data": made, "path": name})
		if e != nil || got != want {
			t.Errorf("wrong read %q: %v / %v", name, got, e)
		}
	}
	if got, e := call("read_text", al.Inputs{"data": made, "path": "note.txt"}); e != nil || got != "hello" {
		t.Errorf("old text positive: %v / %v", got, e)
	}
	if got, e := call("read_text", al.Inputs{"data": made, "path": "in/demo.bin"}); got != nil || !al.Is(e, al.Invalid) {
		t.Errorf("old invalid UTF8 behavior: %v / %v", got, e)
	}
	if got, e := call("read_bytes", al.Inputs{"data": made, "path": "absent"}); got != nil || !al.Is(e, al.Unavailable) {
		t.Errorf("missing member: %v / %v", got, e)
	}
	tail := append(append([]byte(nil), raw...), make([]byte, 512)...)
	tail[len(tail)-1] = 1
	if got, e := call("read_bytes", al.Inputs{"data": enc.EncodeToString(tail), "path": "in/demo.bin"}); got != nil || !al.Is(e, al.Invalid) {
		t.Errorf("malformed late tail leaked: %v / %v", got, e)
	}
	for _, tc := range []struct {
		rows []any
		code al.Code
	}{
		{[]any{entry("a", ""), entry("a/b", "")}, al.Conflict},
		{[]any{entry("a/b", ""), entry("a", "")}, al.Conflict},
		{[]any{entry("a", ""), entry("a", "")}, al.Conflict},
		{[]any{entry("../x", "")}, al.Invalid},
		{[]any{entry("a", ""), entry("bad", "Zh==")}, al.Invalid},
		{[]any{entry(strings.Repeat("a", 60)+"/"+strings.Repeat("a", 40), "")}, al.Limit},
	} {
		if got, e := create(tc.rows); got != nil || !al.Is(e, tc.code) {
			t.Errorf("expected %s, got %v/%v", tc.code, got, e)
		}
	}
	limit := enc.EncodeToString(make([]byte, maxTarText))
	if got, e := tarCreateBytes(ctx, al.Inputs{"entries": []any{entry("a", limit), entry("b", limit), entry("c", limit)}}); e != nil || got == nil {
		t.Errorf("exact aggregate cap rejected: %v", e)
	}
	if got, e := tarCreateBytes(ctx, al.Inputs{"entries": []any{entry("a", limit), entry("b", limit), entry("c", limit), entry("d", "AA==")}}); got != nil || !al.Is(e, al.Limit) {
		t.Errorf("over aggregate cap: %t/%v", got != nil, e)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if got, e := tarCreateBytes(canceled, al.Inputs{"entries": rows}); got != nil || !al.Is(e, al.Canceled) {
		t.Errorf("canceled result: %v/%v", got, e)
	}
}
