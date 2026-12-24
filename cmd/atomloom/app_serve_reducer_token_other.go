//go:build !darwin && !linux && !freebsd

package main

import al "github.com/dizelbox-netizen/atomloom"

func readReducerTokenFile(_ string) ([]byte, error) {
	return nil, al.Reject(al.Unavailable)
}
