package evidencefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBoundedPinnedEvidence(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "market.source")
	if err := os.WriteFile(file, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := ReadFile(file, 3)
	if err != nil || Hash(raw) != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal(err, "digest or boundary changed")
	}
	for _, limit := range []int{-1, 0, 2} {
		if _, err := ReadFile(file, limit); err == nil {
			t.Fatal("ignored budget", limit)
		}
	}
	if _, err := ReadFile(dir, 1024); err == nil {
		t.Fatal("accepted directory")
	}
	for _, path := range []string{"", dir + "//market.source", filepath.Join(dir, ".internal", "market.source")} {
		if _, err := SafePath(path); err == nil {
			t.Fatal("accepted noncanonical path")
		}
	}
}
func TestLinkedEvidenceRejected(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "item")
	if err := os.WriteFile(file, []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"alias": file, "linked": dir} {
		path := filepath.Join(dir, name)
		if err := os.Symlink(target, path); err != nil {
			t.Skip(err)
		}
		if name == "linked" {
			path = filepath.Join(path, "item")
		}
		if _, err := ReadFile(path, 4); err == nil {
			t.Fatal("accepted linked input")
		}
	}
}
