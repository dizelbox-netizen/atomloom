//go:build darwin || linux || freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

const eventStoreBuilt = true

func readEventStore(dir string) (al.State, error) {
	return al.ReadExistingFileStore(dir)
}

func openExistingEventStore(dir string) (al.Store, func() error, error) {
	db, e := al.OpenExistingFileStore(dir)
	if e != nil {
		return nil, nil, e
	}
	return db, db.Close, nil
}
