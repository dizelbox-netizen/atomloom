//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package main

import "fmt"

func writerLock(string) (func(), error) {
	return nil, fmt.Errorf("capture requires a supported local file lock")
}
