//go:build darwin

package main

// console_tui_winsz_darwin.go — размер терминала для TUI (macOS): ioctl TIOCGWINSZ.

import (
	"os"
	"syscall"
	"unsafe"
)

type winsize struct {
	rows, cols, x, y uint16
}

// termSize возвращает строки/колонки терминала (0,0 — если не терминал/ошибка).
func termSize(f *os.File) (rows, cols int) {
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(),
		uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return 0, 0
	}
	return int(ws.rows), int(ws.cols)
}
