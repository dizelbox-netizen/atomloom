package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/packs"
)

func TestHubCLIExactVersion(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "demo.json")
	b := []byte(`{"schema":1,"id":"demo@1.0.0","operations":{"demo.number@1.0.0":{"schema":1,"name":"number","inputs":{},"steps":[],"outputs":{"n":{"value":9223372036854775807}}},"demo.number@2.0.0":{"schema":1,"name":"number","inputs":{},"steps":[],"outputs":{"n":{"value":2}}}}}`)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	pin := fmt.Sprintf("%x", sha256.Sum256(b))
	v, err := command(ctx, []string{"hub-search", "--pack", path, pin, "--query", "number"})
	if err != nil || len(v.([]packs.Match)) != 2 {
		t.Fatalf("search: %v %v", v, err)
	}
	v, err = command(ctx, []string{"hub-run", "demo.number@1.0.0", "--pack", path, pin})
	if err != nil || v.(al.Inputs)["n"] != int64(9223372036854775807) {
		t.Fatalf("run: %v %v", v, err)
	}
	for key, code := range map[string]al.Code{"demo.number": al.Invalid, "demo.number@3.0.0": al.Version} {
		if _, err := command(ctx, []string{"hub-run", key, "--pack", path, pin}); !al.Is(err, code) {
			t.Fatalf("key %s: %v", key, err)
		}
	}
}

func TestHubPackLimitAndFileSizes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	args := []string{"hub-search"}
	for i := 0; i <= maxHubPacks; i++ {
		key := fmt.Sprintf("pack%d", i)
		path := filepath.Join(dir, key)
		b := []byte(fmt.Sprintf(`{"schema":1,"id":"%s@1.0.0","operations":{"%s.number@1.0.0":{"schema":1,"name":"number","inputs":{},"steps":[],"outputs":{"n":{"value":1}}}}}`, key, key))
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--pack", path, fmt.Sprintf("%x", sha256.Sum256(b)))
	}
	if v, err := command(ctx, args[:len(args)-3]); err != nil || len(v.([]packs.Match)) != maxHubPacks {
		t.Fatalf("exact maximum: %v %v", v, err)
	}
	if _, err := command(ctx, args); !al.Is(err, al.Limit) {
		t.Fatalf("maximum exceeded: %v", err)
	}
	if _, err := readHubFile(args[2], 10); !al.Is(err, al.Limit) {
		t.Fatalf("file limit exceeded: %v", err)
	}
	if _, err := readHubFile(dir, al.MaxBytes); !al.Is(err, al.Unavailable) {
		t.Fatalf("directory treated as regular file: %v", err)
	}
}

func TestHubExportRunsWithoutManifestsAndOmitsUnrelatedOperations(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	write := func(name, body string) (string, string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path, fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	}
	base, basePin := write("base.json", `{"schema":1,"id":"base@1.0.0","operations":{"base.limit@1.0.0":{"schema":1,"name":"limit","inputs":{},"steps":[],"outputs":{"value":{"value":-9223372036854775808}}},"base.other@1.0.0":{"schema":1,"name":"other","inputs":{},"steps":[],"outputs":{"value":{"value":"not part of the graph"}}}}}`)
	app, appPin := write("app.json", `{"schema":1,"id":"app@1.0.0","operations":{"app.pick@1.0.0":{"schema":1,"name":"pick","inputs":{},"steps":[{"id":"read","use":"base.limit@1.0.0","with":{}}],"outputs":{"result":{"ref":"steps.read"}}}}}`)
	options := []string{"--pack", app, appPin, "--pack", base, basePin}
	invoke := func(args []string) (string, string, int) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := execute(ctx, args, &stdout, &stderr)
		return stdout.String(), stderr.String(), code
	}
	want, diag, code := invoke(append([]string{"hub-run", "app.pick@1.0.0", "--resolve-order"}, options...))
	if code != 0 || !strings.Contains(want, "-9223372036854775808") {
		t.Fatalf("source hub run: %s %s", want, diag)
	}
	args := append([]string{"hub-export", "app.pick@1.0.0"}, options...)
	artifact, diag, code := invoke(args)
	if code != 0 || !strings.Contains(artifact, "base.limit@1.0.0") || strings.Contains(artifact, "base.other") {
		t.Fatalf("export: %s %s", artifact, diag)
	}
	if other, diag, code := invoke([]string{"hub-export", "app.pick@1.0.0", "--pack", base, basePin, "--pack", app, appPin}); code != 0 || other != artifact {
		t.Fatalf("non-deterministic export: %s %s", other, diag)
	}
	for _, tc := range []struct {
		args []string
		code al.Code
	}{
		{append([]string{"hub-export", "app.pick@2.0.0"}, options...), al.Version},
		{args[:5], al.Version},
		{append(append([]string{}, args...), "--input", "unread.json"), al.Invalid},
		{[]string{"hub-export", "app.pick@1.0.0", "--pack", app, strings.Repeat("0", 64)}, al.Conflict},
	} {
		if out, diag, code := invoke(tc.args); code == 0 || out != "" || !strings.Contains(diag, string(tc.code)) {
			t.Fatalf("expected %s without artifact: %s %s", tc.code, out, diag)
		}
	}
	file, _ := write("portable.json", artifact)
	for _, path := range []string{app, base} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	input, _ := write("input.json", "{}")
	got, diag, code := invoke([]string{"run", file, "--input", input})
	if code != 0 || got != want {
		t.Fatalf("detached run: got %s want %s diagnostic %s", got, want, diag)
	}
}

func TestHubTypedSearchIsPagedAndCompileOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "typed.json")
	body := []byte(`{"schema":1,"id":"typed@1.0.0","operations":{
		"typed.alpha@1.0.0":{"schema":1,"name":"alpha","inputs":{"n":"int64"},"steps":[],"outputs":{"answer":{"ref":"inputs.n"}}},
		"typed.beta@1.0.0":{"schema":1,"name":"beta","inputs":{"n":"int64","note":"string"},"steps":[],"outputs":{"answer":{"ref":"inputs.n"}}},
		"typed.gamma@1.0.0":{"schema":1,"name":"gamma","inputs":{"n":"string"},"steps":[],"outputs":{"answer":{"ref":"inputs.n"}}}
	}}`)
	if e := os.WriteFile(path, body, 0600); e != nil {
		t.Fatal(e)
	}
	pin := fmt.Sprintf("%x", sha256.Sum256(body))
	get := func(extra ...string) (packs.InterfacePage, error) {
		args := []string{"hub-search-typed", "--pack", path, pin}
		v, e := command(ctx, append(args, extra...))
		if e != nil {
			return packs.InterfacePage{}, e
		}
		return v.(packs.InterfacePage), nil
	}
	filters := []string{"--input-port", "n:int64", "--output-port", "answer:int64", "--limit", "1"}
	first, e := get(filters...)
	if e != nil || first.Total != 2 || first.Next != "typed.alpha@1.0.0" || len(first.Operations) != 1 ||
		first.Operations[0].Key != "typed.alpha@1.0.0" || first.Operations[0].ManifestSHA256 != pin {
		t.Fatalf("first page: %+v %v", first, e)
	}
	second, e := get(append(filters, "--after", first.Next)...)
	if e != nil || second.Total != 2 || second.Next != "" || len(second.Operations) != 1 ||
		second.Operations[0].Key != "typed.beta@1.0.0" || second.Operations[0].Inputs["note"] != al.String ||
		second.Operations[0].Outputs["answer"] != al.Int {
		t.Fatalf("second page: %+v %v", second, e)
	}
	for _, extra := range [][]string{
		{"--output-port", "answer:float"}, {"--input-port", "!:int64"}, {"--after", "typed.alpha"},
		{"--limit", "129"}, {"--input-port", "n:int64", "--input-port", "n:string"},
	} {
		if _, e := get(extra...); !al.Is(e, al.Invalid) {
			t.Fatalf("%v: %v", extra, e)
		}
	}
}
