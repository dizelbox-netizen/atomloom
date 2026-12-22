//go:build !darwin && !linux && !freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

const eventStoreBuilt = false

func readEventStore(_ string) (al.State, error) {
	return al.State{}, al.Reject(al.Unavailable)
}

func openExistingEventStore(_ string) (al.Store, func() error, error) {
	return nil, nil, al.Reject(al.Unavailable)
}
