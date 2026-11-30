//go:build !windows && !linux

package logging

func terminalDescriptor(uintptr) bool { return false }
