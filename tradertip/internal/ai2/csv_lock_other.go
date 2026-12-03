//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package ai2

import "fmt"

func csvExportLock(string) (func(), error) {
	return nil, fmt.Errorf("CSV publisher requires supported local kernel locking")
}
