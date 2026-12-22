package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestTextParallelCLI(t *testing.T) {
	dir := "../../examples/text-parallel"
	text := filepath.Join(dir, "flow.loom")
	raw, e := os.ReadFile(text)
	if e != nil {
		t.Fatal(e)
	}
	formula := filepath.Join(dir, "flow.loom.json")
	input := filepath.Join(dir, "input.json")
	ctx := context.Background()
	invoke := func(args ...string) []byte {
		t.Helper()
		var out, err bytes.Buffer
		if code := execute(ctx, args, &out, &err); code != 0 {
			t.Fatalf("%s: %s", args[0], err.String())
		}
		return bytes.TrimSpace(out.Bytes())
	}
	canon := invoke("compile-text", text)
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	textPlan, e := c.CompileJSON(canon)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(formula)
	if e != nil {
		t.Fatal(e)
	}
	jsonPlan, e := c.CompileJSON(b)
	if e != nil {
		t.Fatal(e)
	}
	if textPlan.Hash() != jsonPlan.Hash() || !bytes.Equal(textPlan.Canonical(), jsonPlan.Canonical()) {
		t.Fatal("text and JSON plans differed")
	}
	textOut := invoke("run-text", text, "--input", input)
	jsonOut := invoke("run", formula, "--input", input)
	if !bytes.Equal(textOut, jsonOut) || string(textOut) != `{"math":{"main":13,"product":42}}` {
		t.Fatalf("text=%s JSON=%s", textOut, jsonOut)
	}
	for _, tc := range []struct {
		name, old, replacement string
		code                   al.Code
	}{
		{"incorrect shared input", "left = $inputs.left", "bogus = $inputs.left", al.Invalid},
		{"mismatched case signature", "integer.multiply@1.0.0", "text.trim@1.0.0", al.Invalid},
		{"missing exact branch version", "integer.multiply@1.0.0", "integer.multiply@2.0.0", al.Version},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTextSource(t, strings.Replace(string(raw), tc.old, tc.replacement, 1))
			var out, stderr bytes.Buffer
			if exit := execute(ctx, []string{"compile-text", path}, &out, &stderr); exit == 0 || out.Len() != 0 {
				t.Fatalf("unexpected success: %s", out.Bytes())
			}
			v, e := al.Decode(stderr.Bytes())
			if e != nil || v.(al.Inputs)["code"] != string(tc.code) {
				t.Fatalf("error=%s; want %s", stderr.Bytes(), tc.code)
			}
		})
	}
}
