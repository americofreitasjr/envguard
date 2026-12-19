//go:build !windows

package appwindow

import (
	"os"
	"os/exec"
	"testing"
)

func TestDetachAndAlive(t *testing.T) {
	cmd := exec.Command("true")
	Detach(cmd)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Error("Detach não pôs o processo numa sessão própria")
	}
	if !processAlive(os.Getpid()) {
		t.Error("este processo tido como morto")
	}
	if processAlive(1 << 22) {
		t.Error("pid inexistente tido como vivo")
	}
}
