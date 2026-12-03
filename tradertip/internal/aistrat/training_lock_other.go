//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package aistrat

import "fmt"

func lockTrainingStore(string) (func(), error) {
	return nil, fmt.Errorf("training store requires a supported process lock on this platform")
}
