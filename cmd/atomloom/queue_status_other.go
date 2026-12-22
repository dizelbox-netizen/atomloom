//go:build !darwin && !linux && !freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

func readQueueStatusStore(_ string) (al.State, error) {
	return al.State{}, al.Reject(al.Unavailable)
}
