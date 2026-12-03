package buildcandidate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/sourcebundle"
)

const binaryMaxBytes = 256 << 20

func hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func regularPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil || path == "" {
		return "", fmt.Errorf("explicit input path required")
	}
	for p := abs; ; p = filepath.Dir(p) {
		if strings.HasPrefix(filepath.Base(p), ".") {
			return "", fmt.Errorf("hidden input paths are unsupported")
		}
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("input path missing or contains a symbolic link")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return abs, nil
}

// ReadRegular is bounded and never follows a caller-supplied symbolic path.
// Empty sources/logs are legitimate; their consumers validate required content.
func ReadRegular(path string, limit int64) ([]byte, error) {
	path, err := regularPath(path)
	if err != nil {
		return nil, err
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() < 0 || before.Size() > limit {
		return nil, fmt.Errorf("input is not a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, fmt.Errorf("input changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	after, statErr := f.Stat()
	if err != nil || statErr != nil || int64(len(raw)) != opened.Size() || int64(len(raw)) > limit || after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return nil, fmt.Errorf("input changed while reading or exceeded its budget")
	}
	return raw, nil
}

func directory(path string) (string, error) {
	path, err := regularPath(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("explicit existing directory required")
	}
	return path, nil
}

func saveNew(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(raw); err != nil {
		return err
	}
	return f.Sync()
}

// Verify has already checked every member, all budgets and archive framing.
// This reader only materializes those exact owned bytes into a new private tree.
func materialize(root string, archive []byte, expected map[string]string) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for {
		entry, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || entry == nil || expected[entry.Name] == "" || seen[entry.Name] || !entry.FileInfo().Mode().IsRegular() {
			return fmt.Errorf("verified archive changed during materialization")
		}
		raw, err := io.ReadAll(io.LimitReader(tr, sourcebundle.FileMaxBytes+1))
		if err != nil || hash(raw) != expected[entry.Name] {
			return fmt.Errorf("source bytes changed during materialization")
		}
		path := filepath.Join(root, filepath.FromSlash(entry.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := saveNew(path, raw); err != nil {
			return err
		}
		seen[entry.Name] = true
	}
	if len(seen) != len(expected) {
		return fmt.Errorf("incomplete materialized source")
	}
	return nil
}

func unchanged(root string, expected map[string]string) error {
	seen := 0
	directories := map[string]bool{".": true}
	for name := range expected {
		for dir := filepath.Dir(filepath.FromSlash(name)); dir != "."; dir = filepath.Dir(dir) {
			directories[dir] = true
		}
	}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(entry.Name(), ".") || entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("build created a hidden or symbolic source entry")
		}
		if entry.IsDir() {
			if !directories[name] {
				return fmt.Errorf("build created an undeclared source directory")
			}
			return nil
		}
		name = filepath.ToSlash(name)
		if expected[name] == "" || entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("build created an undeclared source entry")
		}
		raw, err := ReadRegular(path, sourcebundle.FileMaxBytes)
		if err != nil || hash(raw) != expected[name] {
			return fmt.Errorf("build modified declared source bytes")
		}
		seen++
		return nil
	})
	if err != nil {
		return err
	}
	if seen != len(expected) {
		return fmt.Errorf("build removed declared source bytes")
	}
	return nil
}

func equalFiles(a, b string) (bool, error) {
	x, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer x.Close()
	y, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer y.Close()
	xbuf, ybuf := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		xn, xe := io.ReadFull(x, xbuf)
		yn, ye := io.ReadFull(y, ybuf)
		if xn != yn || !bytes.Equal(xbuf[:xn], ybuf[:yn]) {
			return false, nil
		}
		if xe != nil || ye != nil {
			if xe == ye && (xe == io.EOF || xe == io.ErrUnexpectedEOF) {
				return true, nil
			}
			return false, fmt.Errorf("binary comparison read failed")
		}
	}
}

func decodeOne(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(target); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("unexpected JSON trailing data")
	}
	return nil
}
