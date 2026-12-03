//go:build !darwin && !linux

package aistrat

import (
	"fmt"
	"io/fs"
)

const relabelStableRawIdentity = false

func relabelStatIdentity(fs.FileInfo) (uint64, uint64, int64, error) {
	return 0, 0, 0, fmt.Errorf("file change time unavailable on this platform")
}
