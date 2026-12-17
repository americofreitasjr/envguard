package cli

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// startHomeAt opens the home on path in a console window of its own, so that
// the WSL setup that asked can go on (doc 06 §20.3).
func (a *App) startHomeAt(path string) int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro: %v\n", err)
		return 1
	}
	cmd := exec.Command(exe, "__home-em", path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000010} // CREATE_NEW_CONSOLE
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(a.stderr(), "erro: a home não abriu: %v\n", err)
		return 1
	}
	_ = cmd.Process.Release()
	fmt.Fprintln(a.stdout(), "home aberta")
	return 0
}
