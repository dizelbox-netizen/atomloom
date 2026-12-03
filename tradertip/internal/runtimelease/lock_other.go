//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package runtimelease

import "fmt"

func defaultRegistry() (string, error) {
	return "", fmt.Errorf("runtime ownership requires supported process locks on this platform")
}

func acquireAt(string, Config) (*Lease, error) {
	return nil, fmt.Errorf("runtime ownership requires supported process locks on this platform")
}
