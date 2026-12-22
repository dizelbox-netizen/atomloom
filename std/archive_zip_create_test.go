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

func TestZIPCreateText(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(entries []any) (any, error) {
		return c.Invoke(context.Background(), "archive.zip_create_text@1.0.0", al.Inputs{"entries": entries}, al.Limits{})
	}
	row := func(name, text string) al.Inputs { return al.Inputs{"name": name, "text": text} }
	fixture := []any{row("z/note.txt", "Киров\x00🚦\r\n"), row("a.dat", "")}
	v, e := call(fixture)
	if e != nil {
		t.Fatal(e)
	}
	if repeat, e := call(fixture); e != nil || repeat != v {
		t.Fatal(repeat, e)
	}
	raw, e := base64.StdEncoding.Strict().DecodeString(v.(string))
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(z.File) != 2 || z.File[0].Name != "z/note.txt" || z.File[1].Name != "a.dat" {
		t.Fatal(z, e)
	}
	if f := z.File[0]; f.Method != zip.Store || f.Mode() != 0644 || f.Flags != 0 || f.ModifiedDate != 33 || f.ModifiedTime != 0 || len(f.Extra) != 0 {
		t.Fatal(f)
	}
	text, e := c.Invoke(context.Background(), "archive.zip_read_text@1.0.0", al.Inputs{"data": v, "path": "z/note.txt"}, al.Limits{})
	if e != nil || text != "Киров\x00🚦\r\n" {
		t.Fatal(text, e)
	}
	for _, name := range []string{"", "../a", "x/../a", "/x", "x/", "x//y", "x\\y", "c:a", "a. ", ".a", "a.", "A.txt", "con.txt", "sub/lpt9.data", "nul/a", "a🧩"} {
		if v, e := call([]any{row(name, "")}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(name, v, e)
		}
	}
	for _, input := range [][]any{{row("a", ""), row("a", "")}, {row("a", ""), row("a/b", "")}, {row("a/b", ""), row("a", "")}} {
		if v, e := call(input); v != nil || !al.Is(e, al.Conflict) {
			t.Fatal(input, v, e)
		}
	}
	for _, input := range [][]any{nil, {al.Inputs{"name": "x", "text": 2}}, {al.Inputs{"name": "x", "text": "", "extra": true}}} {
		if v, e := call(input); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(input, v, e)
		}
	}
	large := strings.Repeat("a", zipMaxMember)
	for _, input := range [][]any{
		{row("a", large+"b")}, {row("a", large), row("b", large), row("c", large), row("d", "b")},
		{row(strings.Repeat("x", 65), "")}, {row("a/a/a/a/a/a/a/a/a", "")},
	} {
		if v, e := call(input); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
}
