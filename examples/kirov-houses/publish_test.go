package kirovhouses

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRegistryPublishRetainsSnapshotOnReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.json")
	document := al.Inputs{"scope": scope, "saved_at": int64(1), "listings": []any{}, "changes": []any{}}
	if e := publishRegistry(ctx, path, publishFormula, document); e != nil {
		t.Fatal(e)
	}
	prior, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = publishRegistry(ctx, path, publishFormula, document); e != nil {
		t.Fatal(e)
	}
	after, e := os.Stat(path)
	if e != nil || !os.SameFile(prior, after) {
		t.Fatal("confirmed replay rewrote the file", e)
	}
	edited := strings.Replace(publishFormula, "output saved = $steps.saved;", "output saved = false;", 1)
	if e = publishRegistry(ctx, path, edited, document); !al.Is(e, al.Denied) {
		t.Fatal(e)
	}
	current, e := Saved(path)
	if e != nil || current["saved_at"] != int64(1) {
		t.Fatal(current, e)
	}
}
