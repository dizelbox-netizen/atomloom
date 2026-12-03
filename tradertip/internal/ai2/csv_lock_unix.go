//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package ai2

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// A local cooperating publisher owns the entire CSV read/merge/write cycle.
// The empty lock file persists; kernel ownership ends on process death.
func csvExportLock(dir string) (func(), error) {
	path := filepath.Join(dir, "csv-export.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	named, ne := os.Lstat(path)
	if err != nil || ne != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, named) {
		f.Close()
		return nil, fmt.Errorf("CSV lock identity invalid")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("CSV publisher busy")
	}
	var once sync.Once
	return func() { once.Do(func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }) }, nil
}
