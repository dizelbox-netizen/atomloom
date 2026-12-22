package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestWordMLTextDOCX(t *testing.T) {
	r := new(al.Registry)
	if e := registerWordMLTextDOCX(r); e != nil {
		t.Fatal(e)
	}
	if e := registerWordML(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(p []any) (any, error) {
		return c.Invoke(context.Background(), "wordml.encode_docx_text@1.0.0", al.Inputs{"paragraphs": p}, al.Limits{})
	}
	roundtrip := func(p []any) {
		t.Helper()
		got, e := call(p)
		if e != nil {
			t.Fatal(e)
		}
		same, e := call(p)
		if e != nil || same != got {
			t.Fatalf("different ZIP bytes / %v", e)
		}
		raw, e := base64.StdEncoding.DecodeString(got.(string))
		if e != nil {
			t.Fatal(e)
		}
		z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if e != nil {
			t.Fatal(e)
		}
		for i, n := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml"} {
			if len(z.File) != 3 || z.File[i].Name != n || z.File[i].Method != zip.Store {
				t.Fatal("unexpected OPC structure")
			}
		}
		f, e := z.Open("word/document.xml")
		if e != nil {
			t.Fatal(e)
		}
		x, e := io.ReadAll(f)
		f.Close()
		if e != nil {
			t.Fatal(e)
		}
		compiled, e := c.Invoke(context.Background(), "wordml.direct_body_paragraphs@1.0.0", al.Inputs{"text": string(x)}, al.Limits{})
		want := []any{}
		for i, p := range p {
			want = append(want, al.Inputs{"index": int64(i), "text": p})
		}
		if e != nil || !reflect.DeepEqual(compiled, want) {
			t.Fatalf("existing reader did not return original paragraphs: %v", e)
		}
	}
	roundtrip([]any{"  Отчёт & <one>  ", "", "line1\tvalue\nline2\n", "=1+2", "https://example.invalid/example"})
	roundtrip([]any{strings.Repeat("\t", 16379)})
	refuse := func(code al.Code, p []any) {
		t.Helper()
		v, e := call(p)
		if v != nil || !al.Is(e, code) {
			t.Fatalf("want %s got result=%v/%v", code, v != nil, e)
		}
	}
	for _, p := range [][]any{{}, {nil}, {true}, {"a", "bad\r"}, {"a", "bad\x00"}, {"a", "bad\x7f"}, {"a", "bad\uFFFE"}} {
		refuse(al.Invalid, p)
	}
	for _, p := range [][]any{{strings.Repeat("a", 16385)}, {strings.Repeat("\t", 16380)}} {
		refuse(al.Limit, p)
	}
	over := make([]any, 2049)
	for i := range over {
		over[i] = ""
	}
	refuse(al.Limit, over)
	expanded := make([]any, 4)
	for i := range expanded {
		expanded[i] = strings.Repeat("&", 16000)
	}
	refuse(al.Limit, expanded)
}
