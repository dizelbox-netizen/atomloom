package sourcebundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"sort"
	"strings"
	"testing"
)

type sourceMember struct {
	name, body, link string
	kind             byte
}

func sourceFixture() (map[string]string, []sourceMember) {
	members := []sourceMember{{name: "go.mod", body: "module fixture\n\ngo 1.21\n"}, {name: "go.sum"}, {name: "main.go", body: "package main\nfunc main() {}\n"}}
	files := map[string]string{}
	for _, m := range members {
		files[m.name] = hash([]byte(m.body))
	}
	return files, members
}

func sourceArchive(t *testing.T, members []sourceMember) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, m := range members {
		kind := m.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		h := &tar.Header{Name: m.name, Mode: 0600, Size: int64(len(m.body)), Typeflag: kind, Linkname: m.link}
		if kind != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := io.WriteString(tw, m.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSourceBundleExactInventoryAndIndependentCopies(t *testing.T) {
	files, members := sourceFixture()
	raw, _ := json.Marshal(files)
	archive := sourceArchive(t, members)
	s, err := Verify(raw, archive, hash(raw))
	if err != nil || s.ID() != hash(raw) || s.Files() != 3 || s.ArchiveSHA256() != hash(archive) || s.Bytes() != int64(len(members[0].body)+len(members[2].body)) {
		t.Fatal("source identity differs from exact content", err)
	}
	paths := s.Paths()
	if !sort.StringsAreSorted(paths) || len(paths) != 3 {
		t.Fatal("unstable inventory")
	}
	paths[0] = "changed"
	copy := s.Manifest()
	copy[0] = '!'
	if string(s.Manifest()) != string(raw) || s.Paths()[0] == "changed" || (Identity{}).ID() != "" {
		t.Fatal("identity escaped mutable storage")
	}
}

func TestSourceBundleRejectsIncorrectExpectedIdentity(t *testing.T) {
	files, members := sourceFixture()
	raw, _ := json.Marshal(files)
	archive := sourceArchive(t, members)
	for _, id := range []string{"", hash([]byte("other")), strings.ToUpper(hash(raw)), "not-a-hash"} {
		if s, err := Verify(raw, archive, id); err == nil || s.ID() != "" {
			t.Fatal("untrusted manifest supplied its own identity")
		}
	}
}

func TestSourceBundleRejectsManifestAmbiguityAndInvalidSchema(t *testing.T) {
	files, members := sourceFixture()
	good, _ := json.Marshal(files)
	archive := sourceArchive(t, members)
	for _, raw := range [][]byte{nil, []byte(`null`), []byte(`[]`), []byte(`{}`), []byte(`{} {}`), []byte(strings.Replace(string(good), `"main.go":`, `"MAIN.GO":"`+files["main.go"]+`","main.go":`, 1)), bytes.Repeat([]byte(" "), ManifestMaxBytes+1)} {
		if s, err := Verify(raw, archive, hash(raw)); err == nil || s.ID() != "" {
			t.Fatal("invalid or aliased source manifest accepted")
		}
	}
}

func TestSourceBundleRejectsUnsafeOrUnsupportedNames(t *testing.T) {
	for _, name := range []string{"../escape.go", "/escape.go", "./main.go", "cmd//main.go", "cmd/../main.go", "cmd\\main.go", ".hidden/main.go", "a/.hidden.go", "state.json", "go.mod/child", strings.Repeat("a", 257) + ".go", "модуль.go"} {
		files, members := sourceFixture()
		files[name] = hash(nil)
		raw, _ := json.Marshal(files)
		if s, err := Verify(raw, sourceArchive(t, members), hash(raw)); err == nil || s.ID() != "" {
			t.Fatal("unsafe name accepted")
		}
	}
}

func TestSourceBundleRequiresModuleAndCanonicalFileHashes(t *testing.T) {
	for _, problem := range []string{"go.mod", "go.sum", "main.go", "uppercase", "short"} {
		files, members := sourceFixture()
		if problem == "uppercase" {
			files["main.go"] = strings.ToUpper(files["main.go"])
		} else if problem == "short" {
			files["main.go"] = "abcd"
		} else {
			delete(files, problem)
		}
		raw, _ := json.Marshal(files)
		if s, err := Verify(raw, sourceArchive(t, members), hash(raw)); err == nil || s.ID() != "" {
			t.Fatal("incomplete module or invalid identity accepted", problem)
		}
	}
}

func TestSourceBundleRejectsMissingAlteredUndeclaredOrDuplicateMembers(t *testing.T) {
	for _, problem := range []string{"missing", "altered", "undeclared", "duplicate", "aliased"} {
		files, members := sourceFixture()
		raw, _ := json.Marshal(files)
		switch problem {
		case "missing":
			members = members[:2]
		case "altered":
			members[2].body = "package other\n"
		case "undeclared":
			members = append(members, sourceMember{name: "extra.go", body: "package main\n"})
		case "duplicate":
			members = append(members, members[2])
		case "aliased":
			members[2].name = "./main.go"
		}
		if s, err := Verify(raw, sourceArchive(t, members), hash(raw)); err == nil || s.ID() != "" {
			t.Fatal("archive differs from reviewed inventory", problem)
		}
	}
}

func TestSourceBundleRejectsLinksAndDirectories(t *testing.T) {
	for _, kind := range []byte{tar.TypeSymlink, tar.TypeLink, tar.TypeDir} {
		files, members := sourceFixture()
		raw, _ := json.Marshal(files)
		members[2] = sourceMember{name: "main.go", kind: kind, link: "other.go"}
		if s, err := Verify(raw, sourceArchive(t, members), hash(raw)); err == nil || s.ID() != "" {
			t.Fatal("source archive acquired filesystem semantics")
		}
	}
}

func TestSourceBundleRejectsGzipCorruptionTruncationAndExtraStreams(t *testing.T) {
	files, members := sourceFixture()
	raw, _ := json.Marshal(files)
	good := sourceArchive(t, members)
	corrupt := append([]byte(nil), good...)
	corrupt[len(corrupt)-5] ^= 1
	for _, archive := range [][]byte{nil, []byte("not gzip"), good[:len(good)-1], corrupt, append(append([]byte(nil), good...), good...), append(append([]byte(nil), good...), 0)} {
		if s, err := Verify(raw, archive, hash(raw)); err == nil || s.ID() != "" {
			t.Fatal("incomplete/corrupt or trailing gzip accepted")
		}
	}
}

func TestSourceBundleRejectsDataHiddenAfterTarTerminator(t *testing.T) {
	files, members := sourceFixture()
	raw, _ := json.Marshal(files)
	original := sourceArchive(t, members)
	reader, err := gzip.NewReader(bytes.NewReader(original))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	var buf bytes.Buffer
	writer := gzip.NewWriter(&buf)
	writer.Write(plain)
	writer.Write([]byte("hidden undeclared content"))
	writer.Close()
	if s, err := Verify(raw, buf.Bytes(), hash(raw)); err == nil || s.ID() != "" {
		t.Fatal("tar terminator hid undeclared content")
	}
}

func TestSourceBundleRejectsOversizedHeaderBeforeReadingBody(t *testing.T) {
	files, _ := sourceFixture()
	raw, _ := json.Marshal(files)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "main.go", Mode: 0600, Size: FileMaxBytes + 1}); err != nil {
		t.Fatal(err)
	}
	// Intentionally truncate after the oversized header: validation must reject
	// it before allocating or attempting to read its declared body.
	_ = tw.Close()
	gz.Close()
	if s, err := Verify(raw, buf.Bytes(), hash(raw)); err == nil || s.ID() != "" {
		t.Fatal("oversized declaration accepted")
	}
}

func TestSourceBundleExpandedBudgetCoversZeroPadding(t *testing.T) {
	files, members := sourceFixture()
	raw, _ := json.Marshal(files)
	reader, _ := gzip.NewReader(bytes.NewReader(sourceArchive(t, members)))
	plain, _ := io.ReadAll(reader)
	reader.Close()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	gz.Write(plain)
	zeros := make([]byte, 64<<10)
	for n := 0; n < ExpandedMaxBytes/len(zeros)+1; n++ {
		if _, err := gz.Write(zeros); err != nil {
			t.Fatal(err)
		}
	}
	gz.Close()
	if s, err := Verify(raw, buf.Bytes(), hash(raw)); err == nil || s.ID() != "" {
		t.Fatal("gzip expansion budget omitted tar padding")
	}
}
