//go:build linux

package request

import (
	"os"
	"testing"
)

func TestProcStat(t *testing.T) {
	name, ppid, ok := procStat(os.Getpid())
	if !ok || name == "" {
		t.Fatalf("procStat(self) = %q, %d, %v", name, ppid, ok)
	}
	if ppid != os.Getppid() {
		t.Fatalf("ppid = %d, quero %d", ppid, os.Getppid())
	}
	if _, _, ok := procStat(-1); ok {
		t.Fatal("procStat(-1) deveria falhar")
	}
	if o := currentOrigin(); len(o) > 8 {
		t.Fatalf("origem com mais de 8 processos: %d", len(o))
	}
}
