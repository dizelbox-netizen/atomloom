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

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestDefinitionDraftCLI(t *testing.T) {
	const selected = "local.atom@1.0.0"
	source := []byte(`loom bundle 1;
def local.atom@1.0.0 { loom 1; formula chosen; output n=9223372036854775807; }
def local.unused@1.0.0 { loom 1; formula sibling; output label="DROP_MARKER"; }
entry { loom 1; formula entry_root; let value=local.atom@1.0.0(); output n=$steps.value; }
`)
	path := filepath.Join(t.TempDir(), "bundle.loom")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	b, err := textdsl.ParseBundle(source)
	if err != nil {
		t.Fatal(err)
	}
	base := al.Compiler{Atoms: std.Registry().Snapshot()}
	p, err := b.Compile(base)
	if err != nil {
		t.Fatal(err)
	}
	q, err := base.Compile(b.Definitions[selected])
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"definition-draft", "--profile", "v1", "--source", path,
		fmt.Sprintf("%x", sha256.Sum256(source)), "--entry-plan", p.Hash(), "--operation", selected,
		"--definition-plan", q.Hash()}
	var stdout, stderr bytes.Buffer
	rc := execute(t.Context(), args, &stdout, &stderr)
	if rc != 0 || stderr.Len() != 0 {
		t.Fatalf("CLI rejected reviewed bundle: %s", stderr.Bytes())
	}
	var wire struct {
		Schema int    `json:"schema"`
		Status string `json:"status"`
		textdsl.DefinitionDraft
	}
	if err := json.Unmarshal(stdout.Bytes(), &wire); err != nil || wire.Schema != 1 ||
		wire.Status != "draft" || wire.DefinitionPlan != q.Hash() || wire.EntryPlan != p.Hash() ||
		wire.SourceSHA256 != args[5] || wire.Operation != selected ||
		strings.Contains(wire.Formula, "DROP_MARKER") || textdsl.IsBundle([]byte(wire.Formula)) {
		t.Fatalf("unexpected exact draft envelope: %v", err)
	}
	for _, index := range []int{5, 7, 11} {
		altered := append([]string(nil), args...)
		altered[index] = strings.Repeat("0", 64)
		stdout.Reset()
		stderr.Reset()
		rc := execute(t.Context(), altered, &stdout, &stderr)
		if rc != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), `"code":"conflict"`) {
			t.Fatalf("pin %d: expected conflict without output", index)
		}
	}
}
