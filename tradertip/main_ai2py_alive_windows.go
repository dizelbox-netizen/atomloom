//go:build windows

// Файл main_ai2py_alive_windows.go — Windows-заглушки для замка прогона питона
// (main_ai2py.go): живость по сигналу не проверяется (замок защищает от дублей
// только по сроку ai2RunLockStale), прогон отделяется в новую группу процессов.

package main

import (
	"os/exec"
	"syscall"
)

// ai2ProcessAlive — на Windows живость не проверяется (false → замок с PID
// перехватывается по возрасту старше ai2RunLockStale).
func ai2ProcessAlive(pid int) bool { return false }

// ai2DetachChild — отделяем питон-прогон в новую группу процессов.
func ai2DetachChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
