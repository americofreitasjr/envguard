//go:build windows

package appwindow

import (
	"os/exec"
	"syscall"
)

// CREATE_NEW_PROCESS_GROUP | DETACHED_PROCESS: Ctrl+C in the console does not
// reach the browser.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000200 | 0x00000008}
}

// processAlive is not used on Windows (the profile lock is "lockfile").
func processAlive(pid int) bool { return true }
