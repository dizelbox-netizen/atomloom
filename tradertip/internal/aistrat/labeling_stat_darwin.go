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
	return uint64(stat.Dev), stat.Ino, stat.Ctimespec.Sec*1e9 + stat.Ctimespec.Nsec, nil
}
