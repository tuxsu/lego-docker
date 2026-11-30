package logging

import "golang.org/x/sys/windows"

func terminalDescriptor(descriptor uintptr) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(descriptor), &mode) == nil
}
