//go:build !darwin && !linux && !freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

const watchStoreBuilt = false

func openWatchStore(string) (al.Store, func() error, error) {
	return nil, nil, al.Reject(al.Unavailable)
}

func readWatchStore(string) (al.State, error) { return al.State{}, al.Reject(al.Unavailable) }
