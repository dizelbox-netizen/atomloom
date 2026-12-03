package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"tradertip/internal/durablefile"
	"tradertip/internal/strictjson"
)

const wireBodyMax = 4 << 20
const captureFileMax = 6 << 20

func hash(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func digest(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == 32 && hex.EncodeToString(raw) == s
}
func encode(v any) ([]byte, error) { return json.Marshal(v) }
func decode(raw []byte, out any) error {
	if err := strictjson.Check(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(out)
}

func lexicalPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for _, part := range strings.Split(filepath.Clean(path), string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") || part == "Library" {
			return "", fmt.Errorf("restricted capture path")
		}
	}
	return path, nil
}

func safeDirectory(path string) error {
	path, err := lexicalPath(path)
	if err != nil {
		return err
	}
	var parents []string
	for p := path; ; p = filepath.Dir(p) {
		parents = append(parents, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	// Inspect root to leaf: never observe a child through a parent symlink.
	for i := len(parents) - 1; i >= 0; i-- {
		st, err := os.Lstat(parents[i])
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !st.IsDir() {
			return fmt.Errorf("capture directory contains a link or non-directory")
		}
		if os.IsNotExist(err) {
			return nil
		}
	}
	return nil
}

func readFile(path string, maximum int64) ([]byte, error) {
	var err error
	path, err = lexicalPath(path)
	if err != nil || maximum < 0 {
		return nil, fmt.Errorf("invalid capture input path or boundary")
	}
	if err := safeDirectory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maximum {
		return nil, fmt.Errorf("capture input is nonregular or too large")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return nil, fmt.Errorf("capture input changed on open")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maximum+1))
	if err != nil {
		return nil, err
	}
	end, e := f.Stat()
	named, n := os.Lstat(path)
	if e != nil || n != nil || !os.SameFile(st, named) || !os.SameFile(st, end) || end.Size() != st.Size() || !end.ModTime().Equal(st.ModTime()) || int64(len(raw)) != st.Size() {
		return nil, fmt.Errorf("capture input changed during read")
	}
	return raw, nil
}

func writeFile(path string, raw []byte, immutable bool) error {
	var err error
	path, err = lexicalPath(path)
	if err != nil {
		return err
	}
	if len(raw) > captureFileMax {
		return fmt.Errorf("capture record exceeds size boundary")
	}
	if err := safeDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	prior, err := readFile(path, captureFileMax)
	if err == nil && immutable {
		if !bytes.Equal(prior, raw) {
			return fmt.Errorf("immutable capture record already differs")
		}
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return durablefile.Write(path, raw, 0600)
}

func executableHash() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
