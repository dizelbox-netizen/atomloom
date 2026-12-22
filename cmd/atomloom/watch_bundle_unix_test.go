//go:build darwin || linux || freebsd

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestWatchReopensBundleWithoutNewSlotOnFormatChange(t *testing.T) {
	dir := t.TempDir()
	root := "../../examples/scheduled-counter"
	loom, err := os.ReadFile(filepath.Join(root, "bundle.loom"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := textdsl.CompileWorkflowDocument(loom, al.Compiler{Atoms: std.Registry().Snapshot()})
	if err != nil {
		t.Fatal(err)
	}
	document, err := plan.PortableJSON()
	if err != nil {
		t.Fatal(err)
	}
	put := func(name string, data []byte) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	s := put("source.loom", loom)
	j := put("portable.json", document)
	mutated := strings.Replace(string(loom), "right = $steps.step", "right = 2", 1)
	if mutated == string(loom) {
		t.Fatal("no test mutation")
	}
	bad := put("drift.loom", []byte(mutated))
	store := filepath.Join(dir, "store")
	call := func(file, mode string, code al.Code, options ...string) al.Inputs {
		t.Helper()
		var out bytes.Buffer
		args := []string{"watch", file, mode, "--state-dir", store, "--every", "24h",
			"--config", filepath.Join(root, "config.json"), "--initial", filepath.Join(root, "initial.json")}
		err := watch(context.Background(), append(args, options...), &out)
		if code != "" {
			if !al.Is(err, code) || out.Len() != 0 {
				t.Fatalf("%s: %v %s", mode, err, out.Bytes())
			}
			return nil
		}
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		val, err := al.Decode(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return val.(al.Inputs)
	}
	call(s, "--once", al.Invalid, "--expect-plan", "invalid")
	call(s, "--once", al.Version, "--expect-plan", strings.Repeat("0", 64))
	call(s, "--status", al.Unavailable, "--expect-plan", plan.Hash())
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatalf("status made state: %v", err)
	}
	first := call(s, "--once", "", "--expect-plan", plan.Hash())
	record := first["record"].(al.Inputs)
	if first["ran"] != true || record["last_result"] != int64(1) {
		t.Fatal(first)
	}
	if err := os.Remove(s); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(store, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	call(bad, "--once", al.Version, "--expect-plan", plan.Hash())
	call(bad, "--once", al.Conflict)
	second := call(j, "--once", "", "--expect-plan", plan.Hash())
	if second["ran"] != false || !reflect.DeepEqual(second["record"], record) ||
		!reflect.DeepEqual(call(j, "--status", "", "--expect-plan", plan.Hash()), record) {
		t.Fatalf("resumed schedule changed: %#v %#v", first, second)
	}
	after, err := os.ReadFile(filepath.Join(store, "state.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("state changed: %v", err)
	}
}
