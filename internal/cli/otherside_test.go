package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/keystore"
)

// T88: __info-publica prints only public data: the installation, the
// computer's name and the vault's repository without any password or token.
func TestPublicInfo(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "__info-publica")
	var info publicInfo
	if err := json.Unmarshal(out.Bytes(), &info); err != nil || info.Configured || info.Install == "" || info.Name == "" {
		t.Fatalf("sem configurar: %q %v", out, err)
	}
	dev, err := keystore.New(keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: "JBSWY3DPEHPK3PXP", VaultRemote: "https://ana:ghp_FICTICIO0000@github.com/ana/envguard-cofre.git"})
	if err != nil {
		t.Fatal(err)
	}
	if err := keystore.Save(app.DevicePath, dev); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	mustRun(t, app, 0, "__info-publica")
	s := out.String()
	for _, bad := range []string{"AGE-SECRET-KEY", "ghp_", "JBSWY3DPEHPK3PXP", "ana:", dev.Identity} {
		if strings.Contains(s, bad) {
			t.Fatalf("__info-publica mostrou %q", bad)
		}
	}
	if err := json.Unmarshal(out.Bytes(), &info); err != nil || !info.Configured || info.Remote != "https://github.com/ana/envguard-cofre.git" {
		t.Fatalf("configurado: %q %v", s, err)
	}
	if publicRemote("git@github.com:ana/cofre.git") != "git@github.com:ana/cofre.git" {
		t.Fatal("remote ssh alterado")
	}
}

// T88: from the WSL, the setup asks the Windows envguard.exe (a stand-in here)
// for its public data and to open the grant on its home.
func TestSameVaultFromWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	log := filepath.Join(tmp, "pedidos")
	exe := filepath.Join(tmp, "envguard.exe")
	script := `#!/bin/sh
case "$1" in
__info-publica) echo '{"instalacao":"windows","nome":"DEV-2024 · Windows","configurado":true,"remote":"git@github.com:ana/envguard-cofre.git"}' ;;
__dar-acesso) printf '%s|%s\n' "$2" "$3" >> '` + log + `'; echo "EnvGuard aberto" ;;
esac
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if app.sameVault() != nil {
		t.Fatal("procurou o Windows num teste")
	}
	app.WindowsExe = exe
	sv := app.sameVault()
	if sv == nil || sv.Side != "Windows" || sv.Where != "DEV-2024 · Windows" || sv.Remote != "git@github.com:ana/envguard-cofre.git" {
		t.Fatalf("sameVault = %+v", sv)
	}
	if err := sv.RequestAccess("age1pub", "DEV-2024 · WSL (Ubuntu)"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(log); string(b) != "age1pub|DEV-2024 · WSL (Ubuntu)\n" {
		t.Fatalf("pedido = %q", b)
	}
	// Not configured on Windows, or the interop fails: no option.
	_ = os.WriteFile(exe, []byte("#!/bin/sh\necho '{\"instalacao\":\"windows\",\"configurado\":false}'\n"), 0o755)
	if app.sameVault() != nil {
		t.Fatal("ofereceu o cofre de um Windows sem configuração")
	}
	_ = os.WriteFile(exe, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	if app.sameVault() != nil {
		t.Fatal("ofereceu com a interop falhando")
	}
}

// __dar-acesso refuses anything that is not a public key.
func TestGrantRequestRefusesSecret(t *testing.T) {
	tmp := t.TempDir()
	app, _, _ := newTestApp(t, tmp)
	mustRun(t, app, 2, "__dar-acesso", "AGE-SECRET-KEY-1FICTICIA", "x")
}
