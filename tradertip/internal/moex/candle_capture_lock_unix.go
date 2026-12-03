//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package moex

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func captureLock(root string) (func(), error) {
	if err := captureSafeDirectory(root); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(root, "writer.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	st, e := f.Stat()
	named, n := os.Lstat(path)
	if e != nil || n != nil || !st.Mode().IsRegular() || !os.SameFile(st, named) {
		f.Close()
		return nil, fmt.Errorf("candle capture lock identity changed")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("candle capture busy: %w", err)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}
