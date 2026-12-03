//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package candlevolume

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func lockStore(root string) (func(), error) {
	path := filepath.Join(root, "owner.lock")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	st, e := file.Stat()
	named, ne := os.Lstat(path)
	if e != nil || ne != nil || !st.Mode().IsRegular() || !os.SameFile(st, named) {
		file.Close()
		return nil, fmt.Errorf("volume store lock invalid")
	}
	if err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, fmt.Errorf("volume store already owned")
	}
	return func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN); _ = file.Close() }, nil
}
