package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"tradertip/internal/release"
)

func sourceCheckFixture(t *testing.T, dir string) ([]string, string) {
	t.Helper()
	files := map[string][]byte{"go.mod": []byte("module fixture\n\ngo 1.21\n"), "go.sum": {}, "main.go": []byte("package main\nfunc main() {}\n")}
	return sourceBundleFixture(t, dir, files)
}

func sourceBundleFixture(t *testing.T, dir string, files map[string][]byte) ([]string, string) {
	t.Helper()
	table := map[string]string{}
	var names []string
	for name, raw := range files {
		table[name] = release.Hash(raw)
		names = append(names, name)
	}
	sort.Strings(names)
	manifest, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range names {
		raw := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(raw))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{"source.json": manifest, "source.tar.gz": buf.Bytes()} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return []string{"--source-manifest", filepath.Join(dir, "source.json"), "--source-archive", filepath.Join(dir, "source.tar.gz")}, release.Hash(manifest)
}

func TestReleaseSourceOnlyChecksExactBytesWithoutAuthority(t *testing.T) {
	dir := t.TempDir()
	args, id := sourceCheckFixture(t, dir)
	args = append(args, "--source-only", "--expected-code-sha256", id)
	var out, errs bytes.Buffer
	if err := run(args, &out, &errs); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if json.Unmarshal(out.Bytes(), &result) != nil || result["status"] != "VERIFIED_DECLARED_SOURCE" || result["scope"] != "source_bundle_only" || result["codeSHA256"] != id || result["sourceFiles"] != float64(3) {
		t.Fatal("incorrect source-only scope", out.String())
	}
	for _, key := range []string{"runtimeConfigured", "liveAuthorized", "fullProfileReady", "sourceInventoryAttested", "binaryLinked"} {
		if result[key] != false {
			t.Fatal("source check claimed unsupported authority", key)
		}
	}
	if result["releaseID"] != nil {
		t.Fatal("source check invented a release")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatal("source-only check wrote output into inputs")
	}
	archive := filepath.Join(dir, "source.tar.gz")
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-5] ^= 1
	if err := os.WriteFile(archive, raw, 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(args, &out, &errs); err == nil || out.Len() != 0 {
		t.Fatal("corrupt archive left a successful partial report")
	}
}

func TestReleaseSourceCheckRequiresIndependentIdentityAndUnmixedMode(t *testing.T) {
	args, id := sourceCheckFixture(t, t.TempDir())
	for _, extra := range [][]string{
		{"--source-only"},
		{"--source-only", "--expected-code-sha256", release.Hash([]byte("other"))},
		{"--source-only", "--expected-code-sha256", id, "--trusted-public-key", strings.Repeat("a", 64)},
		{"--source-only", "--expected-code-sha256", id, "--binding", "unused.json"},
		{"--source-only", "--expected-code-sha256", id, "unexpected"},
	} {
		var out, errs bytes.Buffer
		if err := run(append(append([]string{}, args...), extra...), &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("ambiguous/unpinned verification accepted")
		}
	}
}

func TestReleaseSourceCheckRejectsSymbolicInputs(t *testing.T) {
	dir := t.TempDir()
	args, id := sourceCheckFixture(t, dir)
	for _, which := range []int{1, 3} {
		path := filepath.Join(dir, "link")
		if err := os.Symlink(args[which], path); err != nil {
			t.Fatal(err)
		}
		bad := append([]string{}, args...)
		bad[which] = path
		bad = append(bad, "--source-only", "--expected-code-sha256", id)
		var out, errs bytes.Buffer
		if err := run(bad, &out, &errs); err == nil || out.Len() != 0 {
			t.Fatal("symlinked input accepted")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}
