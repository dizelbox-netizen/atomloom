//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package runtimelease

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"syscall"
)

func defaultRegistry() (string, error) {
	// Keep long-lived ownership out of temporary-directory cleanup. Resolve
	// the OS account instead of selecting a namespace from TMPDIR or CWD.
	owner, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil || owner.HomeDir == "" || !filepath.IsAbs(owner.HomeDir) {
		return "", fmt.Errorf("runtime ownership OS account unavailable")
	}
	parent, err := filepath.EvalSymlinks(owner.HomeDir)
	if err != nil {
		return "", fmt.Errorf("runtime ownership registry unavailable")
	}
	return filepath.Join(parent, ".tradertip-runtime-"+strconv.Itoa(os.Geteuid())), nil
}

func owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && info.Mode().Perm()&0077 == 0
}

func acquireAt(registry string, c Config) (*Lease, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	directory, err := os.Stat(c.Directory)
	if err != nil || !directory.IsDir() {
		return nil, fmt.Errorf("runtime account directory unavailable")
	}
	st, ok := directory.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, fmt.Errorf("runtime directory identity unavailable")
	}
	keys := []string{c.accountKey(), digest(fmt.Sprintf("directory-v1\x00%d:%d", st.Dev, st.Ino))}
	sort.Strings(keys)
	if err := os.Mkdir(registry, 0700); err != nil && !os.IsExist(err) {
		return nil, fmt.Errorf("runtime ownership registry unavailable")
	}
	root, err := os.Lstat(registry)
	if err != nil || !root.IsDir() || !owned(root) {
		return nil, fmt.Errorf("runtime ownership registry must be a private owned directory")
	}
	type ownedFile struct {
		file   *os.File
		locked bool
	}
	var held []ownedFile
	release := func() error {
		var failure error
		for i := len(held) - 1; i >= 0; i-- {
			if held[i].locked {
				if err := syscall.Flock(int(held[i].file.Fd()), syscall.LOCK_UN); err != nil {
					failure = fmt.Errorf("runtime ownership release failed")
				}
			}
			if err := held[i].file.Close(); err != nil {
				failure = fmt.Errorf("runtime ownership close failed")
			}
		}
		return failure
	}
	success := false
	defer func() {
		if !success {
			_ = release()
		}
	}()
	for _, key := range keys {
		path := filepath.Join(registry, key+".lock")
		if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("runtime ownership file must be regular")
		} else if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("runtime ownership file unavailable")
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
		if err != nil {
			return nil, fmt.Errorf("runtime ownership file unavailable")
		}
		held = append(held, ownedFile{file: file})
		opened, err := file.Stat()
		named, namedErr := os.Lstat(path)
		if err != nil || namedErr != nil || !opened.Mode().IsRegular() || !owned(opened) || !os.SameFile(opened, named) {
			return nil, fmt.Errorf("runtime ownership file invalid or changed")
		}
		fileStat, ok := opened.Sys().(*syscall.Stat_t)
		if !ok || fileStat.Nlink != 1 {
			return nil, fmt.Errorf("runtime ownership file has an unsupported identity")
		}
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
				return nil, ErrBusy
			}
			return nil, fmt.Errorf("runtime ownership cannot be established")
		}
		held[len(held)-1].locked = true
		// Preserve one inode across release/restart: never unlink lock files.
		named, err = os.Lstat(path)
		if err != nil || !named.Mode().IsRegular() || !os.SameFile(opened, named) {
			return nil, fmt.Errorf("runtime ownership file changed")
		}
	}
	afterRoot, rootErr := os.Lstat(registry)
	afterDirectory, dirErr := os.Stat(c.Directory)
	if rootErr != nil || dirErr != nil || !afterRoot.IsDir() || !owned(afterRoot) ||
		!os.SameFile(root, afterRoot) || !afterDirectory.IsDir() || !os.SameFile(directory, afterDirectory) {
		return nil, fmt.Errorf("runtime ownership boundary changed")
	}
	success = true
	return &Lease{release: release}, nil
}
