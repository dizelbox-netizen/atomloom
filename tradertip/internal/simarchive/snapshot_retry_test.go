package simarchive

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSimArchiveReplacementBeforeOpenChoosesCompleteSnapshot(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "selected.json")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	open := func(name string) (*os.File, error) {
		calls++
		if calls == 1 {
			next := filepath.Join(root, "next")
			if err := os.WriteFile(next, []byte("complete-new"), 0600); err != nil {
				return nil, err
			}
			if err := os.Rename(next, name); err != nil {
				return nil, err
			}
		}
		return os.Open(name)
	}
	raw, err := readFileWithOpener(path, 4096, open)
	if err != nil || string(raw) != "complete-new" || calls != 2 {
		t.Fatal("atomic selection change became an unavailable report", string(raw), calls, err)
	}
}

func TestSimArchiveReplacementRetriesAreBounded(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "selected.json")
	os.WriteFile(path, []byte("old"), 0600)
	calls := 0
	open := func(name string) (*os.File, error) {
		calls++
		next := filepath.Join(root, fmt.Sprintf("next-%d", calls))
		if err := os.WriteFile(next, []byte("new"), 0600); err != nil {
			return nil, err
		}
		if err := os.Rename(next, name); err != nil {
			return nil, err
		}
		return os.Open(name)
	}
	raw, err := readFileWithOpener(path, 4096, open)
	if err == nil || raw != nil || calls != 8 {
		t.Fatal("unbounded retry or uncertain snapshot admitted", calls, raw, err)
	}
}

func TestSimArchiveReplacementDoesNotRelaxSourceGuards(t *testing.T) {
	for _, kind := range []string{"oversized", "symlink", "in-place-change"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "selected.json")
			os.WriteFile(path, []byte("old"), 0600)
			calls := 0
			open := func(name string) (*os.File, error) {
				calls++
				if calls == 1 {
					switch kind {
					case "oversized":
						next := filepath.Join(root, "next")
						os.WriteFile(next, make([]byte, 4097), 0600)
						os.Rename(next, name)
					case "symlink":
						target := filepath.Join(root, "target")
						os.WriteFile(target, []byte("target"), 0600)
						os.Remove(name)
						os.Symlink(target, name)
					case "in-place-change":
						if err := os.WriteFile(name, []byte("changed-in-place"), 0600); err != nil {
							return nil, err
						}
					}
				}
				return os.Open(name)
			}
			raw, err := readFileWithOpener(path, 4096, open)
			if err == nil || raw != nil || calls > 2 {
				t.Fatal("replacement retry weakened source guards", kind, calls, string(raw), err)
			}
		})
	}
}
