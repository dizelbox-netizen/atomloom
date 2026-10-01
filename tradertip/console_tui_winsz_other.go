//go:build !darwin && !linux

package main

// console_tui_winsz_other.go — прочие ОС: размер терминала недоступен без x/sys,
// TUI работает с консервативным размером 40×120.

import "os"

func termSize(f *os.File) (rows, cols int) { return 40, 120 }
