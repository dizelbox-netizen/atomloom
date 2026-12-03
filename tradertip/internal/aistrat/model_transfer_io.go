package aistrat

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Only explicitly recognized model-store members can be read/copied. In
// particular, a raw history tree or unrelated config/credentials is not walked.
func modelTransferMember(name string) bool {
	if name == "" || filepath.IsAbs(name) || filepath.ToSlash(filepath.Clean(name)) != name || strings.Contains(name, "\\") {
		return false
	}
	p := strings.Split(name, "/")
	if len(p) == 2 && (p[0] == "training-store" || p[0] == "forecast-store") {
		return p[1] == "current.json" || p[1] == "activated.json"
	}
	if len(p) == 4 && (p[0] == "training-store" || p[0] == "forecast-store") && p[1] == "objects" {
		return trainingDigest(p[3]) && p[2] == p[3][:2]
	}
	if p[0] == "labeled" {
		return trainingKey(strings.TrimPrefix(name, "labeled/"))
	}
	if len(p) == 2 && p[0] == "models" {
		return p[1] == "model.json" || p[1] == forecastModelFile || p[1] == "forecast_calib.json" || p[1] == "shape_calib.json"
	}
	return false
}
func modelTransferInfo(root, name string, missing bool) (os.FileInfo, error) {
	_, base, err := configSafePath(root, false)
	if err != nil || !base.IsDir() {
		return nil, fmt.Errorf("UNSAFE_ROOT")
	}
	if !modelTransferMember(name) && !modelTransferDirectory(name) && name != "manifest.json" {
		return nil, fmt.Errorf("UNRECOGNIZED_MEMBER")
	}
	p := root
	parts := strings.Split(name, "/")
	for i, part := range parts {
		p = filepath.Join(p, part)
		info, err := os.Lstat(p)
		if err != nil {
			if missing && os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || i < len(parts)-1 && !info.IsDir() {
			return nil, fmt.Errorf("UNSAFE_MEMBER")
		}
		if i == len(parts)-1 {
			return info, nil
		}
	}
	return nil, fmt.Errorf("UNRECOGNIZED_MEMBER")
}
func modelTransferRead(root, name string, maximum int64) (raw []byte, err error) {
	before, err := modelTransferInfo(root, name, false)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > maximum {
		return nil, fmt.Errorf("MEMBER_SIZE_OR_TYPE")
	}
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	defer func() {
		if e := f.Close(); err == nil && e != nil {
			err = e
		}
	}()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, fmt.Errorf("MEMBER_CHANGED")
	}
	raw, err = io.ReadAll(io.LimitReader(f, maximum+1))
	if err != nil || int64(len(raw)) > maximum {
		return nil, fmt.Errorf("MEMBER_READ")
	}
	after, e := f.Stat()
	named, e2 := modelTransferInfo(root, name, false)
	if e != nil || e2 != nil || !os.SameFile(before, after) || !os.SameFile(before, named) || before.Size() != int64(len(raw)) || before.Size() != after.Size() || before.Size() != named.Size() || !before.ModTime().Equal(after.ModTime()) || !before.ModTime().Equal(named.ModTime()) {
		return nil, fmt.Errorf("MEMBER_CHANGED")
	}
	return raw, nil
}
func modelTransferWrite(root, name string, raw []byte) error {
	if !modelTransferMember(name) && name != "manifest.json" {
		return fmt.Errorf("UNRECOGNIZED_MEMBER")
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	parent := filepath.Dir(path)
	if err := trainingMkdir(parent); err != nil {
		return err
	}
	if _, err := modelTransferInfo(root, name, true); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, writeErr := f.Write(raw)
	var syncErr error
	if writeErr == nil && n == len(raw) {
		syncErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil || n != len(raw) || syncErr != nil || closeErr != nil {
		return fmt.Errorf("MEMBER_WRITE_SYNC_OR_CLOSE")
	}
	d, err := os.Open(parent)
	if err != nil {
		return err
	}
	syncErr = d.Sync()
	closeErr = d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
func modelTransferDisjoint(a, b string) bool {
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err != nil || rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return false
		}
	}
	return true
}
