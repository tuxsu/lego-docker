package logging

import "golang.org/x/sys/unix"

func terminalDescriptor(descriptor uintptr) bool {
	_, err := unix.IoctlGetTermios(int(descriptor), unix.TCGETS)
	return err == nil
}
