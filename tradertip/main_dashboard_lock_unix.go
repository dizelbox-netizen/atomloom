//go:build unix

package main

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// The launcher passes its locked file through the first exec. Keep it open in
// TraderTip, with close-on-exec set before the engine starts subprocesses.
func retainDashboardAccountLock(fd int) error {
	if fd == 0 {
		return nil
	}
	var st unix.Stat_t
	if fd < 3 || unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return fmt.Errorf("не удалось принять дескриптор блокировки счёта")
	}
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	if err == nil {
		_, err = unix.FcntlInt(uintptr(fd), unix.F_SETFD, flags|unix.FD_CLOEXEC)
	}
	if err != nil {
		return fmt.Errorf("не удалось ограничить наследование блокировки счёта: %w", err)
	}
	return nil
}
