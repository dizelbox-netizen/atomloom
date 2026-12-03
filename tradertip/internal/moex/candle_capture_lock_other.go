//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package moex

import "fmt"

func captureLock(string) (func(), error) {
	return nil, fmt.Errorf("candle capture requires a supported local file lock")
}
