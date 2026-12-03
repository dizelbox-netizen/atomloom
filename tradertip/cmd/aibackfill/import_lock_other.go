//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package main

import "fmt"

func lockImportJob(string) (func(), error) {
	return nil, fmt.Errorf("historical import requires supported kernel file ownership")
}
