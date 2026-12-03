// Package researchstore preserves local BACKTEST evidence. It has no broker,
// trading authorization, strategy selection or automatic resume interface.
package researchstore

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const ObjectMaxBytes = 64 << 20

func safePath(name string) (string, error) {
	if name == "" || len(name) > 2048 || filepath.Clean(name) != name {
		return "", fmt.Errorf("noncanonical research path")
	}
	for _, p := range strings.Split(name, string(filepath.Separator)) {
		if strings.HasPrefix(p, ".") || p == "Library" {
			return "", fmt.Errorf("restricted research path")
		}
	}
	path, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	for p := path; ; p = filepath.Dir(p) {
		info, e := os.Lstat(p)
		if e != nil && !os.IsNotExist(e) {
			return "", e
		}
		if e == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("linked research path")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return path, nil
}
func syncDirectory(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func directory(path string) error {
	if _, e := safePath(path); e != nil {
		return e
	}
	if e := os.MkdirAll(path, 0700); e != nil {
		return e
	}
	i, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("invalid research directory")
	}
	return syncDirectory(filepath.Dir(path))
}

// ReadFile opens only an explicitly named regular research file, within budget.
func ReadFile(name string, max int) ([]byte, error) {
	path, e := safePath(name)
	if e != nil {
		return nil, e
	}
	i, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || i.Size() < 0 || i.Size() > int64(max) {
		return nil, fmt.Errorf("invalid or oversized research file")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if e != nil {
		return nil, e
	}
	if len(raw) > max {
		return nil, fmt.Errorf("research file exceeded budget")
	}
	return raw, nil
}

// WriteNew durably installs a bounded evidence file without replacing it.
func WriteNew(name string, raw []byte) error {
	path, err := safePath(name)
	if err != nil {
		return err
	}
	if len(raw) == 0 || len(raw) > ObjectMaxBytes {
		return fmt.Errorf("invalid research file size")
	}
	if err := directory(filepath.Dir(path)); err != nil {
		return err
	}
	return publish(path, raw)
}

// Link publishes a completely synced file without replacing any prior name.
// Failed temporary files belong to this invocation only; final evidence is kept.
func publish(path string, raw []byte) error {
	if _, e := safePath(path); e != nil {
		return e
	}
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, "research-pending-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = f.Chmod(0600); e != nil {
		return e
	}
	n, e := f.Write(raw)
	if e != nil {
		return e
	}
	if n != len(raw) {
		return io.ErrShortWrite
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Link(f.Name(), path); e != nil {
		return e
	}
	return syncDirectory(dir)
}
