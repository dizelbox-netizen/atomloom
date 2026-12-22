package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPinnedFormulaPacksCLI(t *testing.T) {
	dir := "../../examples/pinned-map"
	file := func(name string) string { return filepath.Join(dir, name) }
	read := func(path string) []byte {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	put := func(name string, b []byte) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		if e := os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	pack := func(name string) []string {
		path := file(name)
		return []string{"--pack", path, fmt.Sprintf("%x", sha256.Sum256(read(path)))}
	}
	a, b := pack("lookup.pack.json"), pack("mapper.pack.json")
	with := func(args []string, packs ...[]string) []string {
		out := append([]string{}, args...)
		for _, p := range packs {
			out = append(out, p...)
		}
		return out
	}
	ctx := context.Background()
	invoke := func(args ...string) []byte {
		t.Helper()
		var out, err bytes.Buffer
		if code := execute(ctx, args, &out, &err); code != 0 {
			t.Fatalf("%s: %s", args[0], err.String())
		}
		return bytes.TrimSpace(out.Bytes())
	}
	decode := func(raw []byte) any {
		t.Helper()
		v, e := al.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	text, source, input := file("flow.loom"), file("flow.loom.json"), file("input.json")
	generated := put("canonical.json", invoke(with([]string{"compile-text", text}, a, b)...))
	src, err := al.Parse(read(source))
	if err != nil {
		t.Fatal(err)
	}
	gen, err := al.Parse(read(generated))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(src, gen) {
		t.Fatal("text compiled into a different formula")
	}
	vv := func(path string) al.Inputs {
		return decode(invoke(with([]string{"validate", path, "--input", input}, a, b)...)).(al.Inputs)
	}
	v1, v2 := vv(source), vv(generated)
	if v1["inputs_checked"] != true || v1["hash"] == "" || !reflect.DeepEqual(v1, v2) {
		t.Fatalf("validation hashes differ: %v and %v", v1, v2)
	}
	e1, e2 := invoke(with([]string{"explain", source}, a, b)...), invoke(with([]string{"explain", generated}, a, b)...)
	if !bytes.Equal(e1, e2) {
		t.Fatalf("explanations differ: %s and %s", e1, e2)
	}
	want := decode(read(file("expected.json")))
	for _, cmd := range [][]string{{"run-text", text}, {"run", source}, {"run", generated}} {
		got := decode(invoke(with(append(cmd, "--input", input), a, b)...))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%v: %v != %v", cmd, got, want)
		}
	}
	original := read(a[1])
	altered := bytes.Replace(original, []byte("read-amount"), []byte("read-amounT"), 1)
	if bytes.Equal(original, altered) || len(original) != len(altered) {
		t.Fatal("bad tampering fixture")
	}
	wrong := []string{"--pack", put("tampered.pack.json", altered), a[2]}
	for _, tc := range []struct {
		name string
		args []string
		code al.Code
	}{
		{"missing", with([]string{"compile-text", text}), al.Version},
		{"only_dependency_missing", with([]string{"compile-text", text}, b), al.Version},
		{"reversed", with([]string{"run-text", text, "--input", input}, b, a), al.Version},
		{"same_size_tamper", with([]string{"explain", source}, wrong, b), al.Conflict},
		{"duplicate_input", with([]string{"run", source, "--input", input, "--input", input}, a, b), al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, err bytes.Buffer
			if e := execute(ctx, tc.args, &out, &err); e == 0 || out.Len() != 0 {
				t.Fatalf("unexpected result %d: %s", e, out.String())
			}
			if v := decode(err.Bytes()).(al.Inputs); v["code"] != string(tc.code) {
				t.Fatalf("got %s, want %s", err.String(), tc.code)
			}
		})
	}
}
