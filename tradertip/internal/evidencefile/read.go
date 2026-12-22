// Package evidencefile reads bounded, local evidence without importing the
// backtest store. Calendar publication must build with an empty module cache.
package evidencefile

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Hash returns the digest used for pinned files and their declarations.
func Hash(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

// SafePath checks canonical spelling and rejects linked path components.
func SafePath(name string) (string, error) {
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

// ReadFile opens only an explicitly named regular research file, within budget.
func ReadFile(name string, max int) ([]byte, error) {
	path, e := SafePath(name)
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
