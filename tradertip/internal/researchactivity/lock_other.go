//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package researchactivity

import "fmt"

func writerLock(string) (func(), error) {
	return nil, fmt.Errorf("activity publishing requires a supported local file lock")
}
