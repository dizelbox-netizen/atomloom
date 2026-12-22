package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestDefinitionImportCLI(t *testing.T) {
	target := "loom bundle 1; entry { loom 1; formula root; output result=4; }"
	source := "loom 1; formula selected; output n=-9223372036854775808;"
	dir := t.TempDir()
	write := func(name, value string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	call := func(args ...string) (int, string, string) {
		var out, diag bytes.Buffer
		rc := execute(t.Context(), args, &out, &diag)
		return rc, out.String(), diag.String()
	}
	contract := func(path string) string {
		t.Helper()
		var c struct{ Plan string `json:"plan_hash"` }
		rc, out, diag := call("contract-text", path)
		if rc != 0 || diag != "" || json.Unmarshal([]byte(out), &c) != nil || c.Plan == "" {
			t.Fatalf("contract-text failed (%d): %s", rc, diag)
		}
		return c.Plan
	}
	a, b := write("target.loom", target), write("flat.loom", source)
	hash := func(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }
	entry, def := contract(a), contract(b)
	args := []string{"definition-import", "--profile", "v1", "--bundle", a, hash(target), "--entry-plan", entry,
		"--definition", b, hash(source), "--definition-plan", def, "--operation", "local.reuse@1.0.0"}
	rc, out, diag := call(args...)
	var wire struct {
		Schema int    `json:"schema"`
		Status string `json:"status"`
		textdsl.DefinitionImport
	}
	var shape map[string]json.RawMessage
	if rc != 0 || diag != "" || json.Unmarshal([]byte(out), &wire) != nil ||
		json.Unmarshal([]byte(out), &shape) != nil || len(shape) != 8 || wire.Schema != 1 || wire.Status != "draft" ||
		wire.Operation != args[14] || wire.EntryPlan != entry || wire.DefinitionPlan != def ||
		wire.BundleSHA256 != args[5] || wire.SourceSHA256 != args[10] ||
		wire.Formula != target+"\ndef local.reuse@1.0.0 {\n"+source+"\n}\n" {
		t.Fatalf("unexpected closed receipt: %d %s", rc, diag)
	}
	items, err := os.ReadDir(dir)
	if err != nil || len(items) != 2 {
		t.Fatal("import produced a file or changed caller files")
	}
	for _, index := range []int{5, 7, 10, 12} {
		x := append([]string(nil), args...)
		x[index] = strings.Repeat("0", 64)
		rc, out, diag := call(x...)
		if rc != 1 || out != "" || !strings.Contains(diag, `"code":"conflict"`) {
			t.Fatalf("stale pin %d did not refuse without stdout", index)
		}
	}
}
