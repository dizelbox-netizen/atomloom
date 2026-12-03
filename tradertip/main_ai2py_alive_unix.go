//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func ai2OpenRunLease(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errAI2RunBusy
		}
		return nil, err
	}
	return file, nil
}

func ai2InheritRunLease(cmd *exec.Cmd, file *os.File) {
	cmd.ExtraFiles = append(cmd.ExtraFiles, file)
}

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
