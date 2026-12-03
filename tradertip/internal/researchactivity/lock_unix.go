//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package researchactivity

import (
	"fmt"
	"os"
	"syscall"
)

func writerLock(path string) (func(), error) {
	if st, e := os.Lstat(path); e == nil && (!st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0) {
		return nil, fmt.Errorf("activity writer lock invalid")
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	opened, e := f.Stat()
	named, ne := os.Lstat(path)
	if e != nil || ne != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, named) {
		f.Close()
		return nil, fmt.Errorf("activity writer lock changed")
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, fmt.Errorf("activity publisher busy")
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}
