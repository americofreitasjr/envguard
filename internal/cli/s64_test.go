package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/sshkeys/sshtest"
)

// T417: one failure to read the configuration of this computer does not hide
// the projects and the SSH keys until EnvGuard closes.
func TestT417ConfigBusyOnce(t *testing.T) {
	r := newSSHRig(t)
	r.create("Servidores") // the vault is born here
	if _, err := r.app.newProject("Loja", ""); err != nil {
		t.Fatal(err)
	}
	path := r.app.devicePath()
	aside := filepath.Join(filepath.Dir(path), "fora")
	if err := os.Rename(path, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("em uso"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.app.reg = nil // as when the window opens
	if v := r.app.homeRegistry(); len(v.Projects) != 0 || !strings.Contains(v.Unread, "nada foi perdido") {
		t.Fatalf("a página não diz que não leu: %+v", v)
	}
	if _, _, err := r.app.sshStore(); err == nil || strings.Contains(err.Error(), "ainda não foi configurado") {
		t.Fatalf("Chaves SSH: %v", err)
	}
	if err := os.Rename(aside, path); err != nil {
		t.Fatal(err)
	}
	if v := r.app.homeRegistry(); len(v.Projects) != 1 || v.Unread != "" {
		t.Fatalf("os projetos não voltaram: %+v", v)
	}
	if st, _, err := r.app.sshStore(); err != nil || len(st.Keys) != 1 {
		t.Fatalf("as chaves não voltaram: %v", err)
	}
}

// T419: a WSL that uses the configuration of Windows finds the server and the
// project created on Windows after it was connected.
func TestT419OtherSideNews(t *testing.T) {
	r := newAnnexRig(t)
	r.use()
	p, err := sshkeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.win.sshAddKey(p, "Servidores", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.win.newProject("Cobrança", ""); err != nil {
		t.Fatal(err)
	}
	mustRun(t, r.win, 0, "vault", "sync")
	if st, _, err := r.wsl.sshStore(); err != nil || len(st.Keys) != 0 {
		t.Fatalf("o teste precisa do cofre do WSL atrasado: %v", err)
	}
	// By name: not found here, so the vault is asked.
	if _, _, err := r.wsl.pickNamed(".env.enc", "cobranca:dev", false, "run"); err == nil || strings.Contains(err.Error(), "nenhum projeto se chama") {
		t.Fatalf("o projeto do Windows não chegou: %v", err)
	}
	if st, _, err := r.wsl.sshStore(); err != nil || len(st.Keys) != 1 {
		t.Fatalf("a chave do Windows não chegou: %v", err)
	}
}

// T419: envguard ssh lists what the other computer saved.
func TestT419SSHListNews(t *testing.T) {
	r := newAnnexRig(t)
	r.use()
	p, err := sshkeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	key, err := r.win.sshAddKey(p, "Servidores", false)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	srv := sshtest.New(t)
	c, err := r.win.sshCheckServer(homepage.SSHForm{Key: key, Name: "banco", Addr: "127.0.0.1", User: srv.User, Port: srv.Port})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.win.sshSaveServer(c.SSHForm); err != nil {
		t.Fatal(err)
	}
	mustRun(t, r.win, 0, "vault", "sync")
	var out strings.Builder
	r.wsl.Stdout, r.wsl.Stderr = &out, &out
	mustRun(t, r.wsl, 0, "ssh")
	if !strings.Contains(out.String(), "banco") {
		t.Fatalf("o servidor não aparece: %s", out.String())
	}
}
