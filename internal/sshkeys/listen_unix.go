//go:build !windows

package sshkeys

import (
	"errors"
	"net"
	"os"
	"path/filepath"
)

// maxSocketPath: macOS takes 104 bytes in a socket's address, Linux 108.
const maxSocketPath = 100

// listen opens the agent's socket in a folder only this account enters.
func listen() (net.Listener, string, func(), error) {
	dir, err := os.MkdirTemp("", "eg-ssh-")
	if err == nil && len(filepath.Join(dir, "a")) > maxSocketPath {
		_ = os.RemoveAll(dir)
		dir, err = os.MkdirTemp("/tmp", "eg-ssh-")
	}
	if err != nil {
		return nil, "", nil, errors.New("não foi possível preparar a conexão nesta conta")
	}
	path := filepath.Join(dir, "a")
	ln, err := net.Listen("unix", path)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, "", nil, errors.New("não foi possível preparar a conexão nesta conta")
	}
	_ = os.Chmod(path, 0o600)
	return ln, path, func() { _ = os.RemoveAll(dir) }, nil
}
