package aistrat

import (
	"fmt"
	"io/fs"
	"syscall"
)

const relabelStableRawIdentity = true

func relabelStatIdentity(info fs.FileInfo) (uint64, uint64, int64, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, 0, fmt.Errorf("file stat unavailable")
	}
	return uint64(stat.Dev), uint64(stat.Ino), int64(stat.Ctim.Sec)*1e9 + int64(stat.Ctim.Nsec), nil
}
