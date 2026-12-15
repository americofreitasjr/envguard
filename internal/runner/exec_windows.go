//go:build windows

package runner

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// ReplacesProcess is false: on Windows envguard waits for the child and returns its exit code.
const ReplacesProcess = false

func Run(argv []string, env []string) (int, error) {
	if len(argv) == 0 {
		return 0, errors.New("nenhum comando informado")
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(path, argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = env
	// Ctrl+C reaches the child through the shared console; the parent keeps waiting.
	signal.Ignore(os.Interrupt)
	defer signal.Reset(os.Interrupt)
	err = cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}
