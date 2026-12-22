package std

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestZIPMetadataChanges(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	mk := func(entries [][2]string, method uint16) string {
		t.Helper()
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, entry := range entries {
			w, e := z.CreateHeader(&zip.FileHeader{Name: entry[0], Method: method})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write([]byte(entry[1])); e != nil {
				t.Fatal(e)
			}
		}
		if e := z.Close(); e != nil {
			t.Fatal(e)
		}
		return base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	before := mk([][2]string{{"removed", "a"}, {"reports/", ""}, {"x", "a"}, {"retained", "ok"}}, zip.Store)
	after := mk([][2]string{{"retained", "ok"}, {"added", "new"}, {"reports", ""}, {"x", "b"}}, zip.Deflate)
	invoke := func(a, b string) (any, error) {
		return c.Invoke(context.Background(), "archive.zip_metadata_changes@1.0.0",
			al.Inputs{"before": a, "after": b}, al.Limits{})
	}
	entries := [][2]string{{"added", "added"}, {"removed", "removed"}, {"reports", "changed"}, {"x", "changed"}}
	want := []any{}
	for _, p := range entries {
		want = append(want, al.Inputs{"key": p[0], "change": p[1]})
	}
	got, e := invoke(before, after)
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	got, e = invoke(before, before)
	if e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	if v, e := invoke(before, "broken"); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
	clash := mk([][2]string{{"same", "a"}, {"same", "b"}}, zip.Store)
	if v, e := invoke(before, clash); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
}
