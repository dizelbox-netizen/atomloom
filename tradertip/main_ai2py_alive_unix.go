//go:build !windows

// Файл main_ai2py_alive_unix.go — проверка живости питон-процесса для замка прогона
// (main_ai2py.go) на unix: kill(pid, 0) не посылает сигнала, только проверяет права.

package main

import (
	"errors"
	"os/exec"
	"syscall"
)

// ai2ProcessAlive — жив ли процесс: ESRCH — нет, EPERM — чужой живой (тоже жив).
func ai2ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// ai2DetachChild — питон-прогон в СВОЕЙ группе процессов: закрытие терминала /
// сигнал группе движка не достаёт до осиротевшего прогона, он дорабатывает.
func ai2DetachChild(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}
