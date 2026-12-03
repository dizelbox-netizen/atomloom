package proactive

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

type failedRegistryFile struct {
	registryFile
	point string
}

func (f failedRegistryFile) Write(b []byte) (int, error) {
	if f.point == "write" {
		return 0, errors.New("injected write failure")
	}
	if f.point == "short" {
		return f.registryFile.Write(b[:len(b)/2])
	}
	if f.point == "write-after" {
		n, _ := f.registryFile.Write(b)
		return n, errors.New("injected ambiguous full write")
	}
	return f.registryFile.Write(b)
}
func (f failedRegistryFile) Read(b []byte) (int, error) {
	if f.point == "read" {
		return 0, errors.New("injected read failure")
	}
	return f.registryFile.Read(b)
}
func (f failedRegistryFile) Stat() (os.FileInfo, error) {
	if f.point == "stat" {
		return nil, errors.New("injected stat failure")
	}
	return f.registryFile.Stat()
}
func (f failedRegistryFile) Sync() error {
	if f.point == "sync" {
		return errors.New("injected sync failure")
	}
	return f.registryFile.Sync()
}
func (f failedRegistryFile) Close() error {
	err := f.registryFile.Close()
	if f.point == "close" {
		return errors.New("injected close failure")
	}
	return err
}

func TestRegistryWriterIOFailuresAreConservativeAcrossRestart(t *testing.T) {
	cases := []struct{ target, point, reason string }{
		{"pending", "open", "PENDING_CREATE_FAILED"}, {"pending", "write", "PENDING_WRITE_FAILED"},
		{"pending", "short", "PENDING_WRITE_FAILED"}, {"pending", "sync", "PENDING_SYNC_FAILED"},
		{"pending", "close", "PENDING_CLOSE_FAILED"}, {"dir", "first", "PENDING_DIRECTORY_SYNC_FAILED"},
		{"registry", "open", "REGISTRY_OPEN_FAILED"}, {"registry", "read", "REGISTRY_READ_FAILED"},
		{"registry", "stat", "REGISTRY_SOURCE_CHANGED"}, {"registry", "write", "REGISTRY_WRITE_FAILED"},
		{"registry", "short", "REGISTRY_WRITE_FAILED"}, {"registry", "write-after", "REGISTRY_WRITE_FAILED"},
		{"registry", "sync", "REGISTRY_SYNC_FAILED"}, {"registry", "close", "REGISTRY_CLOSE_FAILED"},
		{"dir", "second", "REGISTRY_DIRECTORY_SYNC_FAILED"}, {"pending", "remove", "PENDING_REMOVE_FAILED"},
		{"dir", "third", "PENDING_REMOVAL_SYNC_FAILED"},
	}
	for _, tc := range cases {
		t.Run(tc.target+"-"+tc.point, func(t *testing.T) {
			p := historyWrite(t, historyRow("10", 1))
			before, _ := os.ReadFile(p)
			ops := defaultRegistryIO()
			original := ops.open
			ops.open = func(path string, flags int, mode os.FileMode) (registryFile, error) {
				target := "registry"
				if path == p+".pending" {
					target = "pending"
				}
				if target == tc.target && tc.point == "open" {
					return nil, errors.New("injected open failure")
				}
				f, err := original(path, flags, mode)
				if err != nil {
					return nil, err
				}
				if target == tc.target {
					return failedRegistryFile{f, tc.point}, nil
				}
				return f, nil
			}
			if tc.point == "remove" {
				ops.remove = func(string) error { return errors.New("injected remove failure") }
			}
			dirs := 0
			syncDir := ops.syncDir
			ops.syncDir = func(p string) error {
				dirs++
				if tc.target == "dir" && map[string]int{"first": 1, "second": 2, "third": 3}[tc.point] == dirs {
					return errors.New("injected directory sync failure")
				}
				return syncDir(p)
			}
			if got := appendRegistryOutcome(p, writerRow(), ops); got != tc.reason {
				t.Fatalf("reason %s, expected %s", got, tc.reason)
			}
			after, _ := os.ReadFile(p)
			if tc.point != "third" && tc.reason != "PENDING_CREATE_FAILED" {
				h, err := New(Cfg{RegistryPath: p}).RegistryHistory()
				if err == nil || h.Available || h.Rows != nil || h.PnL != nil {
					t.Fatal("uncertain append became history after restart", h)
				}
				New(Cfg{RegistryPath: p}).appendRegistry(writerRow())
				next, _ := os.ReadFile(p)
				if !bytes.Equal(after, next) {
					t.Fatal("uncertain append was retried")
				}
			}
			if tc.target == "pending" && tc.point != "remove" || tc.target == "registry" && (tc.point == "open" || tc.point == "read" || tc.point == "stat" || tc.point == "write") || tc.point == "first" {
				if !bytes.Equal(before, after) {
					t.Fatal("log changed before successful validation and write")
				}
			}
		})
	}
}

func TestRegistryWriterSuccessfulAppendAndConcurrentReaders(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new", "nested", "branches.jsonl")
	c := New(Cfg{RegistryPath: p})
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.appendRegistry(writerRow())
			h, err := c.RegistryHistory()
			if err != nil || !h.Available {
				t.Error(h, err)
			}
		}()
	}
	wg.Wait()
	h, err := c.RegistryHistory()
	if err != nil || *h.Rows != 12 || *h.PnL != -84 || h.Writer == nil || h.Writer.Status != "SYNCED" || h.Writer.CompletedAppends != 12 {
		t.Fatal(h, err)
	}
	assertHistoryNoAuthority(t, h)
	if _, err = os.Stat(p + ".pending"); !os.IsNotExist(err) {
		t.Fatal("committed append left marker", err)
	}
	for _, name := range []string{p, filepath.Dir(p)} {
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("new persistence is not private", name, err)
		}
	}
	// Identical rows are separate observations, never invented execution IDs.
	if *h.IdenticalValueRows != 11 {
		t.Fatal(h)
	}
}

func TestRegistryWriterFailureDoesNotChangeSettledCashOrReplay(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "not-dir")
	if err := os.WriteFile(parent, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	c := New(Cfg{RegistryPath: filepath.Join(parent, "branches.jsonl")})
	c.BeginSession("2026-01-12")
	c.OnRealized(-2)
	branch := &Branch{ID: "node", Kind: "pullbackLevel", Dir: 1}
	c.OnCloseSettled("SBER", "2026-01-12", -7, -3, branch, 1)
	s := c.Stats()
	if s.DayPnL != -5 || s.ApprovedPL != -7 || s.FullN != 1 || branch.Stats.PnL != -7 {
		t.Fatal("cash or outcome credited incorrectly", s)
	}
	h, err := c.RegistryHistory()
	if err == nil || h.Writer == nil || h.Writer.Status != "REVIEW_REQUIRED" {
		t.Fatal(h, err)
	}
	snap, err := c.TrySnapshotRuntime()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := snap.Restore()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s, restored.Stats()) || restored.regPath != "" || restored.registry.failure != "" {
		t.Fatal("filesystem state leaked into isolated replay")
	}
	copy, err := restored.TrySnapshotRuntime()
	if err != nil || snap.ID() != copy.ID() {
		t.Fatal("diagnostic changed deterministic runtime", err)
	}
	c.BeginDay("2026-01-13")
	h, err = c.RegistryHistory()
	if err == nil || h.Writer.Status != "REVIEW_REQUIRED" {
		t.Fatal("day roll cleared known persistence failure")
	}
	if CheckRuntimeContract() != nil {
		t.Fatal("unclassified runtime field")
	}
}

func TestRegistryWriterRejectsInvalidRowsAndUnsafeSources(t *testing.T) {
	for _, name := range []string{"nan", "infinity", "ticker", "date", "branch", "dir"} {
		t.Run(name, func(t *testing.T) {
			p := historyWrite(t, historyRow("10", 1))
			before, _ := os.ReadFile(p)
			row := writerRow()
			switch name {
			case "nan":
				row.PnL = math.NaN()
			case "infinity":
				row.PnL = math.Inf(1)
			case "ticker":
				row.Ticker = "bad ticker"
			case "date":
				row.Date = "2026-02-30"
			case "branch":
				row.Branch = "\n"
			case "dir":
				row.Dir = 7
			}
			c := New(Cfg{RegistryPath: p})
			c.appendRegistry(row)
			after, _ := os.ReadFile(p)
			h, err := New(Cfg{RegistryPath: p}).RegistryHistory()
			if !bytes.Equal(before, after) || err == nil || h.Available {
				t.Fatal("invalid row changed evidence", h, err)
			}
		})
	}
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	c := New(Cfg{RegistryPath: filepath.Join(link, "branches.jsonl")})
	c.appendRegistry(writerRow())
	entries, err := os.ReadDir(target)
	if err != nil || len(entries) != 0 {
		t.Fatal("writer traversed symlink parent", err)
	}
	h, err := c.RegistryHistory()
	if err == nil || h.Writer.Status != "REVIEW_REQUIRED" {
		t.Fatal(h, err)
	}
	isolated := NewIsolated(Cfg{RegistryPath: filepath.Join(root, "isolated", "branches.jsonl")})
	isolated.appendRegistry(writerRow())
	if _, err = os.Stat(filepath.Join(root, "isolated")); !os.IsNotExist(err) {
		t.Fatal("isolated writer touched disk")
	}
	h, err = isolated.RegistryHistory()
	if err != nil || h.Status != "DISABLED" || h.Writer.Status != "DISABLED" {
		t.Fatal(h, err)
	}
}
