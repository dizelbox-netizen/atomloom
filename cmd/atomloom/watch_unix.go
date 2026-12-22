//go:build darwin || linux || freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

const watchStoreBuilt = true

func openWatchStore(dir string) (al.Store, func() error, error) {
	db, err := al.OpenFileStore(dir)
	if err != nil {
		return nil, nil, err
	}
	return db, db.Close, nil
}

func readWatchStore(dir string) (al.State, error) { return al.ReadExistingFileStore(dir) }
