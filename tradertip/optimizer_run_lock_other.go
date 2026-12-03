//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package main

import (
	"fmt"
	"os"
)

func lockOptimizerFile(root, name string, create bool, busy error) (*os.File, error) {
	return nil, fmt.Errorf("optimizer version storage requires local file locking")
}
