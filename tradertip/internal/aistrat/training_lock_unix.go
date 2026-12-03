//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package aistrat

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Kernel locks disappear on process exit; a leftover filename is not a lease.
func lockTrainingStore(root string) (func(), error) {
	if err := trainingMkdir(root); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(root, "writer.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("training store busy: %w", err)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}
