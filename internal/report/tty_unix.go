//go:build darwin || linux || freebsd

package report

import (
	"os"
	"syscall"
	"unsafe"
)

func ttyWidth(f *os.File) int {
	var ws struct{ rows, cols, x, y uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws))) //nolint:gosec // TIOCGWINSZ needs a pointer to winsize
	if errno != 0 {
		return 0
	}
	return int(ws.cols)
}
