//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// The file remains after release. The kernel drops ownership on process exit.
func lockOptimizerFile(root, name string, create bool, busy error) (*os.File, error) {
	path, err := optimizerPath(root, name)
	if err != nil {
		return nil, err
	}
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if create {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		flags = os.O_RDWR | os.O_CREATE | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	named, nameErr := os.Lstat(path)
	if err != nil || nameErr != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, named) {
		f.Close()
		return nil, fmt.Errorf("optimizer lock identity changed")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, busy
		}
		return nil, err
	}
	return f, nil
}
