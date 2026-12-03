package buildcandidate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeCompiler struct {
	t       *testing.T
	root    string
	mode    string
	calls   []invocation
	outputs []string
	caches  []string
}

func bundleFixture(t *testing.T, root string, files map[string][]byte) (string, string, string) {
	t.Helper()
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	tarw := tar.NewWriter(gz)
	manifest := map[string]string{}
	for name, raw := range files {
		if err := tarw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(raw)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarw.Write(raw); err != nil {
			t.Fatal(err)
		}
		manifest[name] = hash(raw)
	}
	if err := tarw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	m, a := filepath.Join(root, "sources.json"), filepath.Join(root, "sources.tar.gz")
	if err := os.WriteFile(m, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, compressed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return m, a, hash(raw)
}

func buildFixture(t *testing.T) (Options, *fakeCompiler) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tools", "module-cache", "build-cache"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"go", "compile", "link", "asm"} {
		if err := os.WriteFile(filepath.Join(root, "tools", name), []byte("synthetic test tool "+name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	m, a, id := bundleFixture(t, root, map[string][]byte{
		"go.mod": []byte("module tradertip\n\ngo 1.21\n"),
		"go.sum": {}, "main.go": []byte("package main\nfunc main() {}\n"),
	})
	return Options{Manifest: m, Archive: a, ExpectedCodeSHA256: id, Go: filepath.Join(root, "tools/go"),
		ModuleCache: filepath.Join(root, "module-cache"), BuildCache: filepath.Join(root, "build-cache"),
		Output: filepath.Join(root, "result"), Timeout: time.Second}, &fakeCompiler{t: t, root: root}
}

func (f *fakeCompiler) execute(ctx context.Context, c invocation) ([]byte, []byte, error) {
	f.calls = append(f.calls, c)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	env := strings.Join(c.Env, "\n")
	for _, forbidden := range []string{"TRADERTIP_TEST_TOKEN=", "HOME=", "TINKOFF_TOKEN=", "HTTP_PROXY="} {
		if strings.Contains(env, forbidden) {
			f.t.Fatal("compiler inherited an unrelated parent setting", forbidden)
		}
	}
	for _, required := range []string{"GOENV=off", "GOWORK=off", "GOAUTH=off", "GOTOOLCHAIN=local", "GOPROXY=off", "CGO_ENABLED=0"} {
		if !strings.Contains(env, required) {
			f.t.Fatal("compiler isolation setting missing", required)
		}
	}
	encode := func(value any) ([]byte, []byte, error) {
		raw, err := json.Marshal(value)
		return raw, nil, err
	}
	args := strings.Join(c.Args, " ")
	switch {
	case args == "mod edit -json":
		cache := ""
		for _, variable := range c.Env {
			if strings.HasPrefix(variable, "GOCACHE=") {
				cache = strings.TrimPrefix(variable, "GOCACHE=")
			}
		}
		entries, err := os.ReadDir(cache)
		if err != nil || len(entries) != 0 {
			f.t.Fatal("a compiler pass did not begin with its own empty cache", err)
		}
		for _, previous := range f.caches {
			if previous == cache {
				f.t.Fatal("compiler passes reused one cache")
			}
		}
		f.caches = append(f.caches, cache)
		if err := os.WriteFile(filepath.Join(cache, "cache-marker"), []byte("a preceding compiler step ran here"), 0600); err != nil {
			f.t.Fatal(err)
		}
		if f.mode == "replacement" {
			return []byte(`{"Module":{"Path":"tradertip"},"Replace":[{"Old":{"Path":"x"},"New":{"Path":"../outside"}}]}`), nil, nil
		}
		return []byte(`{"Module":{"Path":"tradertip"}}`), nil, nil
	case strings.HasPrefix(args, "env -json "):
		return encode(map[string]string{"GOVERSION": "synthetic-test-go", "GOOS": "darwin", "GOARCH": "arm64", "CGO_ENABLED": "0", "GOROOT": f.root, "GOTOOLDIR": filepath.Join(f.root, "tools"), "GOARM64": "v8.0", "GOAMD64": ""})
	case args == "mod verify":
		if f.mode == "command-error" {
			return nil, []byte("synthetic checksum failure"), fmt.Errorf("synthetic command failure")
		}
		return []byte("all modules verified\n"), nil, nil
	case args == "list -m -json all":
		return []byte(`{"Path":"tradertip","Main":true}`), nil, nil
	case args == "list -deps -json .":
		file := "main.go"
		if f.mode == "undeclared-input" {
			file = "missing.go"
		}
		if f.mode == "escaped-input" {
			file = "../outside.go"
		}
		return encode(map[string]any{"ImportPath": "tradertip", "Name": "main", "Dir": c.Directory,
			"Module": map[string]any{"Path": "tradertip", "Main": true}, "GoFiles": []string{file}})
	case strings.HasPrefix(args, "build "):
		binary := ""
		for i := range c.Args {
			if c.Args[i] == "-o" && i+1 < len(c.Args) {
				binary = c.Args[i+1]
			}
		}
		if binary == "" {
			f.t.Fatal("compiler output not explicit")
		}
		raw := []byte("synthetic bytes; never a market result or executed program")
		if f.mode == "different-binary" && filepath.Base(c.Directory) == "b" {
			raw = append(raw, '!')
		}
		if err := os.WriteFile(binary, raw, 0700); err != nil {
			return nil, nil, err
		}
		f.outputs = append(f.outputs, binary)
		switch f.mode {
		case "modified-source":
			return nil, nil, os.WriteFile(filepath.Join(c.Directory, "main.go"), []byte("changed"), 0600)
		case "extra-source":
			return nil, nil, os.WriteFile(filepath.Join(c.Directory, "extra.go"), []byte("package main"), 0600)
		case "extra-directory":
			return nil, nil, os.Mkdir(filepath.Join(c.Directory, "undeclared"), 0700)
		case "changed-tools":
			return nil, nil, os.WriteFile(filepath.Join(f.root, "tools/compile"), []byte("changed compiler"), 0700)
		}
		return nil, nil, nil
	default:
		f.t.Fatal("unexpected compiler operation", c.Args)
		return nil, nil, fmt.Errorf("unexpected operation")
	}
}

func TestBuildCandidateReproducibleRecordIsOwnedAndHasNoAuthority(t *testing.T) {
	o, compiler := buildFixture(t)
	t.Setenv("TRADERTIP_TEST_TOKEN", "synthetic-secret-must-not-reach-child")
	r, err := run(context.Background(), o, compiler.execute)
	if err != nil || !r.Reproducible || r.Status != "REPRODUCIBLE_DECLARED_BUILD" || len(r.Builds) != 2 || len(r.Commands) != 14 || r.FullProfileReady || r.ExecutionAuthorized || r.LiveAuthorized || r.SourceInventoryAttested || r.ToolchainAttested {
		t.Fatal("invalid successful build record", err)
	}
	if compiler.calls[0].Directory == compiler.calls[7].Directory {
		t.Fatal("both builds reused the same source tree")
	}
	for _, call := range compiler.calls {
		if call.Executable != r.GoExecutable || len(call.Args) == 0 || strings.Contains(call.Executable, "candidate.bin") {
			t.Fatal("built candidate was executed")
		}
	}
	for _, path := range compiler.outputs {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("temporary compiler artifacts leaked")
		}
	}
	if len(compiler.caches) != 2 || compiler.caches[0] == compiler.caches[1] {
		t.Fatal("compiler cache isolation was not recorded")
	}
	for _, path := range compiler.caches {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("isolated compiler cache was not cleaned up")
		}
	}
	raw, err := ReadRegular(filepath.Join(o.Output, "report.json"), ReportMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := Inspect(o.Output, hash(raw))
	if err != nil || inspection.BinarySHA256 != r.BinarySHA256 || inspection.CheckedLogs != 28 || inspection.ExecutionAuthorized || inspection.FullProfileReady {
		t.Fatal("independent artifact check failed", err)
	}
	info, err := os.Stat(filepath.Join(o.Output, "candidate.bin"))
	if err != nil || info.Mode().Perm()&0111 != 0 {
		t.Fatal("review artifact unexpectedly executable")
	}
}

func TestBuildCandidateFailuresAreRetainedAndNeverPublish(t *testing.T) {
	for _, mode := range []string{"replacement", "command-error", "undeclared-input", "escaped-input", "different-binary", "modified-source", "extra-source", "extra-directory", "changed-tools"} {
		t.Run(mode, func(t *testing.T) {
			o, compiler := buildFixture(t)
			compiler.mode = mode
			r, err := run(context.Background(), o, compiler.execute)
			if err == nil || r.Reproducible || r.Status != "FAILED" || r.Issue == "" {
				t.Fatal("failed build reported success", mode, err)
			}
			raw, err := ReadRegular(filepath.Join(o.Output, "report.json"), ReportMaxBytes)
			if err != nil || !bytes.Contains(raw, []byte(`"status": "FAILED"`)) {
				t.Fatal("failure report not retained", err)
			}
			if _, err := Inspect(o.Output, hash(raw)); err == nil {
				t.Fatal("failed candidate passed artifact inspection")
			}
			if _, err := os.Stat(filepath.Join(o.Output, "candidate.bin")); !os.IsNotExist(err) {
				t.Fatal("failed candidate was published")
			}
			if mode == "replacement" && len(compiler.calls) != 1 {
				t.Fatal("replacement reached dependency loading")
			}
		})
	}
}

func TestBuildCandidateRejectsInvalidSourceBeforeCompiler(t *testing.T) {
	for _, mode := range []string{"identity", "archive", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			o, compiler := buildFixture(t)
			switch mode {
			case "identity":
				o.ExpectedCodeSHA256 = strings.Repeat("0", 64)
			case "archive":
				if err := os.WriteFile(o.Archive, []byte("bad archive"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				link := filepath.Join(compiler.root, "link.json")
				if err := os.Symlink(o.Manifest, link); err != nil {
					t.Fatal(err)
				}
				o.Manifest = link
			}
			r, err := run(context.Background(), o, compiler.execute)
			if err == nil || r.Reproducible || len(compiler.calls) != 0 {
				t.Fatal("invalid source reached compiler")
			}
			if _, err := os.Stat(filepath.Join(o.Output, "report.json")); err != nil {
				t.Fatal("source rejection was not recorded")
			}
		})
	}
}

func TestBuildCandidateNeverOverwritesExistingResult(t *testing.T) {
	o, compiler := buildFixture(t)
	if err := os.Mkdir(o.Output, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(o.Output, "report.json")
	if err := os.WriteFile(path, []byte("retained"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(context.Background(), o, compiler.execute); err == nil || len(compiler.calls) != 0 {
		t.Fatal("existing output accepted")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "retained" {
		t.Fatal("existing evidence overwritten")
	}
}

func TestBuildCandidateCanceledContextCannotStartCompiler(t *testing.T) {
	o, compiler := buildFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := run(ctx, o, compiler.execute)
	if err == nil || r.Reproducible || len(compiler.calls) != 0 {
		t.Fatal("canceled research started a compiler")
	}
}

func TestBuildCandidateInspectionRejectsTamperingAndUnknownAuthority(t *testing.T) {
	for _, mode := range []string{"binary", "log", "sources", "report-pin", "authority", "null-authority", "unknown-exit", "recipe", "tool", "missing-build", "shared-cache", "unknown-cache-origin"} {
		t.Run(mode, func(t *testing.T) {
			o, compiler := buildFixture(t)
			if _, err := run(context.Background(), o, compiler.execute); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(o.Output, "report.json")
			raw, _ := os.ReadFile(path)
			expected := hash(raw)
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "binary":
				path = filepath.Join(o.Output, "candidate.bin")
			case "log":
				path = filepath.Join(o.Output, "step-01.stdout.log")
			case "sources":
				path = filepath.Join(o.Output, "sources.tar.gz")
			case "report-pin":
				doc["status"] = "a different report"
			case "authority":
				doc["executionAuthorized"] = true
			case "null-authority":
				doc["executionAuthorized"] = nil
			case "unknown-exit":
				doc["commands"].([]any)[0].(map[string]any)["exit"] = nil
			case "recipe":
				doc["commands"].([]any)[5].(map[string]any)["args"] = []string{"run", "."}
			case "tool":
				doc["builds"].([]any)[0].(map[string]any)["toolSHA256"] = nil
			case "missing-build":
				doc["builds"] = doc["builds"].([]any)[:1]
			case "shared-cache":
				builds := doc["builds"].([]any)
				builds[1].(map[string]any)["buildCache"] = builds[0].(map[string]any)["buildCache"]
			case "unknown-cache-origin":
				doc["builds"].([]any)[0].(map[string]any)["cacheWasEmpty"] = nil
			}
			if filepath.Base(path) == "report.json" {
				raw, _ = json.Marshal(doc)
				if mode != "report-pin" {
					expected = hash(raw) // Structural failures also reject a newly pinned malformed record.
				}
			} else {
				raw = []byte("tampered retained bytes")
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Inspect(o.Output, expected); err == nil {
				t.Fatal("tampered record passed inspection", mode)
			}
		})
	}
}
