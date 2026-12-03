//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package candlevolume

import "fmt"

func lockStore(string) (func(), error) {
	return nil, fmt.Errorf("volume storage requires supported kernel locking")
}
