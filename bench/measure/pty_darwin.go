package main

import (
	"bytes"
	"unsafe"

	"golang.org/x/sys/unix"
)

func ptsname(fd int) (string, error) {
	var name [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		return "", errno
	}
	return string(name[:bytes.IndexByte(name[:], 0)]), nil
}
