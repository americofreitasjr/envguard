//go:build !windows

package runner

import (
	"errors"
	"os/exec"
	"syscall"
)

// ReplacesProcess is true: on Unix the command replaces envguard (TTY and signals intact).
const ReplacesProcess = true

// Run replaces the current process; it only returns on error.
func Run(argv []string, env []string) (int, error) {
	if len(argv) == 0 {
		return 0, errors.New("nenhum comando informado")
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return 0, err
	}
	return 0, syscall.Exec(path, argv, env)
}
