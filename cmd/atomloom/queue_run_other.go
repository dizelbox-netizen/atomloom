//go:build !darwin && !linux && !freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

const queueStoreBuilt = false

func openQueueCLISubmitStore(_ string) (al.Store, func() error, error) {
	return nil, nil, al.Reject(al.Unavailable)
}

func openQueueCLIRunStore(_ string) (al.Store, func() error, error) {
	return nil, nil, al.Reject(al.Unavailable)
}
