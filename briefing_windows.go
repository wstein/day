//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// ownGroup: no process groups on Windows; only stw itself is killed at the limit (day is built there, not released).
func ownGroup(c *exec.Cmd) bool { return false }

// Directory handles do not support Sync on Windows.
func syncDirectory(path string) error { return nil }

func processAlive(pid int) bool {
	const synchronize = 0x00100000
	handle, err := syscall.OpenProcess(synchronize, false, uint32(pid))
	if err != nil {
		return err != syscall.Errno(87)
	} // ERROR_INVALID_PARAMETER: no such PID
	defer syscall.CloseHandle(handle)
	result, err := syscall.WaitForSingleObject(handle, 0)
	return err != nil || result != syscall.WAIT_OBJECT_0
}
