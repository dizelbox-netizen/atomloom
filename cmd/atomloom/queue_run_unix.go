//go:build darwin || linux || freebsd

package main

import (
	"io"
	"os"
	"path/filepath"
	"syscall"

	al "github.com/dizelbox-netizen/atomloom"
)

const queueStoreBuilt = true

func openQueueCLISubmitStore(dir string) (al.Store, func() error, error) {
	// Only explicit submission may initialize. Once a state file exists,
	// insist on the no-create, owner-private existing-store boundary.
	info, e := os.Lstat(dir)
	if e == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || !info.IsDir() || info.Mode().Perm()&0077 != 0 || stat.Uid != uint32(os.Geteuid()) {
			return nil, nil, al.Reject(al.Denied)
		}
		if _, e = os.Lstat(filepath.Join(dir, "state.json")); e == nil {
			return openQueueCLIRunStore(dir)
		} else if !os.IsNotExist(e) {
			return nil, nil, al.Reject(al.Unavailable)
		}
		// An existing owner-selected directory may be initialized only if
		// it is empty, not if an existing store is missing its state file.
		d, e := os.Open(dir)
		if e != nil {
			return nil, nil, al.Reject(al.Unavailable)
		}
		actual, e := d.Stat()
		if e != nil || !os.SameFile(info, actual) {
			d.Close()
			return nil, nil, al.Reject(al.Conflict)
		}
		items, e := d.ReadDir(1)
		closeErr := d.Close()
		if e != io.EOF || len(items) != 0 || closeErr != nil {
			return nil, nil, al.Reject(al.Conflict)
		}
	} else if !os.IsNotExist(e) {
		return nil, nil, al.Reject(al.Unavailable)
	}
	f, e := al.OpenFileStore(dir)
	if e != nil {
		return nil, nil, e
	}
	return f, f.Close, nil
}

func openQueueCLIRunStore(dir string) (al.Store, func() error, error) {
	f, e := al.OpenExistingFileStore(dir)
	if e != nil {
		return nil, nil, e
	}
	return f, f.Close, nil
}
