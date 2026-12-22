package connectors

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestBoundJSONWriterChecksExactPayloadAndConfirmsReplay(t *testing.T) {
	dir := t.TempDir()
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	doc := al.Inputs{"rows": []any{al.Inputs{"price": int64(9223372036854775807)}}}
	writer, e := NewBoundJSONWriter(Files{Root: root, Overwrite: true}, "registry.json", doc)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	if rec, e := writer.Lookup(ctx, "operation"); e != nil || rec.Confirmed {
		t.Fatal(rec, e)
	}
	if _, e = writer.Apply(ctx, "operation", al.Inputs{"document": doc, "path": "outside"}); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(dir, "registry.json")); !os.IsNotExist(e) {
		t.Fatal("rejected call created a file", e)
	}
	rec, e := writer.Apply(ctx, "operation", al.Inputs{"document": doc})
	if e != nil || !rec.Confirmed || rec.Value != true {
		t.Fatal(rec, e)
	}
	writer, e = NewBoundJSONWriter(Files{Root: root, Overwrite: true}, "registry.json", doc)
	if e != nil {
		t.Fatal(e)
	}
	rec, e = writer.Lookup(ctx, "operation")
	if e != nil || !rec.Confirmed {
		t.Fatal(rec, e)
	}
	if _, e = writer.Apply(ctx, "operation", al.Inputs{"document": al.Inputs{"rows": []any{}}}); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	saved, e := os.ReadFile(filepath.Join(dir, "registry.json"))
	if e != nil || string(saved) != "{\"rows\":[{\"price\":9223372036854775807}]}" {
		t.Fatal(string(saved), e)
	}
}
