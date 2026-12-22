package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/examples/address-key-review"
)

func TestRunStatsAcceptsEditableAndPortableBundle(t *testing.T) {
	dir := t.TempDir()
	write := func(name, value string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, []byte(value), 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	invoke := func(args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		if code := execute(context.Background(), args, &out, &diag); code != 0 {
			t.Fatalf("%s: %d %s", args[0], code, diag.String())
		}
		return out.String()
	}
	source, data := addresskeyreview.PairFixture()
	text, in := write("pair.loom", source), write("in.json", data)
	portable := write("pair.loom.json", invoke("compile-text", text))
	first := invoke("run-stats", text, "--input", in)
	second := invoke("run-stats", portable, "--input", in)
	var stats struct {
		Schema int
		al.RunStats
	}
	if first != second || json.Unmarshal([]byte(first), &stats) != nil || stats.Schema != 1 ||
		stats.NativeCalls <= 0 || strings.Contains(first, "listing_a") {
		t.Fatalf("bundle counters: %q vs %q", first, second)
	}
}
