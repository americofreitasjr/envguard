package cli

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// startHomeAt opens the home on path apart, so that the WSL setup that asked
// can go on (doc 06 §20.3): through envguardw.exe, with no terminal window
// (§27.12), or, without it (an installation before §27.6), in a console
// window of its own.
func (a *App) startHomeAt(path string) int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro: %v\n", err)
		return 1
	}
	flags := uint32(0x00000010) // CREATE_NEW_CONSOLE
	if _, win, ok := instance.Executables(exe); ok && fileExists(win) {
		exe, flags = win, 0x00000200|0x00000008 // CREATE_NEW_PROCESS_GROUP | DETACHED_PROCESS
	}
	cmd := exec.Command(exe, "__home-em", path)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(a.stderr(), "erro: o EnvGuard não abriu: %v\n", err)
		return 1
	}
	_ = cmd.Process.Release()
	fmt.Fprintln(a.stdout(), "EnvGuard aberto")
	return 0
}
