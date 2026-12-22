//go:build darwin || linux || freebsd

package atomloom

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func newPrivateReadTestDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private-store")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	return dir
}

func TestReadExistingFileStoreDoesNotInitialize(t *testing.T) {
	dir := newPrivateReadTestDir(t)
	missing := filepath.Join(dir, "not-created")
	if _, e := ReadExistingFileStore(missing); !Is(e, Unavailable) {
		t.Fatal(e)
	}
	if _, e := os.Lstat(missing); !os.IsNotExist(e) {
		t.Fatalf("reader created directory: %v", e)
	}
	if _, e := ReadExistingFileStore(dir); !Is(e, Unavailable) {
		t.Fatal(e)
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
		t.Fatalf("reader created files: %v %v", entries, e)
	}
}

func TestReadExistingFileStoreDuringWriterAndAfterClose(t *testing.T) {
	dir := newPrivateReadTestDir(t)
	writer, e := OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer writer.Close()
	if e = writer.Update(func(s *State) error {
		s.Data["value"] = json.RawMessage("9223372036854775807")
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	for _, closeBeforeRead := range []bool{false, true} {
		if closeBeforeRead {
			if e = writer.Close(); e != nil {
				t.Fatal(e)
			}
			// An observer must not need to create a new coordination lock.
			if e = os.Remove(filepath.Join(dir, "store.lock")); e != nil {
				t.Fatal(e)
			}
		}
		got, e := ReadExistingFileStore(dir)
		if e != nil || got.Revision != 1 || string(got.Data["value"]) != "9223372036854775807" {
			t.Fatalf("invalid state: revision=%d, err=%v", got.Revision, e)
		}
	}
	if _, e = os.Lstat(filepath.Join(dir, "store.lock")); !os.IsNotExist(e) {
		t.Fatalf("reader created lock: %v", e)
	}
}

func TestReadExistingFileStoreRejectsNonPrivateOrInvalidFile(t *testing.T) {
	dir := newPrivateReadTestDir(t)
	writer, e := OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	if e = writer.Close(); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "state.json")
	if e = os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = ReadExistingFileStore(dir); !Is(e, Conflict) {
		t.Fatal(e)
	}
	if e = os.Rename(path, filepath.Join(dir, "moved")); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink("moved", path); e != nil {
		t.Fatal(e)
	}
	if _, e = ReadExistingFileStore(dir); !Is(e, Conflict) {
		t.Fatal(e)
	}
	if e = os.Remove(path); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ReadExistingFileStore(dir); !Is(e, Conflict) {
		t.Fatal(e)
	}
}

func TestOpenExistingFileStoreNeedsExistingStateAndExclusiveLock(t *testing.T) {
	dir := newPrivateReadTestDir(t)
	lockName := filepath.Join(dir, "store.lock")
	statePath := filepath.Join(dir, "state.json")
	without := filepath.Join(dir, "missing-directory")
	if _, e := OpenExistingFileStore(without); !Is(e, Unavailable) {
		t.Fatal(e)
	}
	if _, e := os.Lstat(without); !os.IsNotExist(e) {
		t.Fatal("open created missing directory")
	}
	if _, e := OpenExistingFileStore(dir); !Is(e, Unavailable) {
		t.Fatal(e)
	}
	if _, e := os.Lstat(lockName); !os.IsNotExist(e) {
		t.Fatal("open created missing lock")
	}
	if e := os.WriteFile(lockName, nil, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := OpenExistingFileStore(dir); !Is(e, Unavailable) {
		t.Fatal(e)
	}
	if _, e := os.Lstat(statePath); !os.IsNotExist(e) {
		t.Fatal("open created missing state")
	}
	first, e := OpenFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	if _, e = OpenExistingFileStore(dir); !Is(e, Conflict) {
		t.Fatalf("opened while exclusive lock is held: %v", e)
	}
	if e = first.Close(); e != nil {
		t.Fatal(e)
	}
	second, e := OpenExistingFileStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer second.Close()
	if e = second.Update(func(s *State) error {
		s.Data["value"] = json.RawMessage("17")
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	s, e := ReadExistingFileStore(dir)
	if e != nil || string(s.Data["value"]) != "17" || s.Revision != 1 {
		t.Fatalf("existing open did not retain state: revision=%d err=%v", s.Revision, e)
	}
}
