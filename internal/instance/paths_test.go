package instance_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// T100 (doc 06 §23): the test installation keeps its own key, vault, audit,
// state files, window profile, port, link and shortcut; the main one keeps
// the names it always had.
func TestTestInstallationPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"ENVGUARD_DEVICE", "ENVGUARD_AUDIT", "ENVGUARD_VAULT", appwindow.ProfileEnv, "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", filepath.Join(home, "Local"))
		t.Setenv("APPDATA", filepath.Join(home, "Roaming"))
	}
	paths := func() []string {
		dev, err1 := keystore.DefaultPath()
		aud, err2 := audit.DefaultPath()
		vlt, err3 := vault.DefaultDir()
		if err1 != nil || err2 != nil || err3 != nil {
			t.Fatal(err1, err2, err3)
		}
		out := []string{dev, aud, vlt, vault.LinksPath(aud), vault.DefaultsPath(aud)}
		if runtime.GOOS != "linux" || !notify.IsWSL() { // on WSL the profile is on the Windows side
			if p, err := appwindow.ProfileDir(); err == nil {
				out = append(out, p)
			}
		}
		return out
	}
	defer instance.SetForTest(false)()
	main := paths()
	for _, p := range main {
		if strings.Contains(p, "envguard-rc") {
			t.Fatalf("a principal usa a pasta de teste: %s", p)
		}
	}
	if install.Current().HomePort() == 47615 || install.Current().HomePort() == 47616 || notify.Scheme() != "envguard" || notify.Shortcut() != "EnvGuard" || notify.AppID() != "EnvGuard" {
		t.Fatal("nomes da principal mudaram")
	}

	instance.SetForTest(true)
	test := paths()
	for i, p := range test {
		if !strings.Contains(p, "envguard-rc") {
			t.Fatalf("a de teste usa uma pasta da principal: %s", p)
		}
		if p == main[i] {
			t.Fatalf("pasta compartilhada: %s e %s", p, main[i])
		}
	}
	if p := install.Current().HomePort(); p != 47615 && p != 47616 {
		t.Fatalf("porta da instalação de teste: %d", p)
	}
	if notify.Scheme() != "envguard-rc" || notify.Shortcut() != "EnvGuard RC" || notify.AppID() != "EnvGuard.RC" {
		t.Fatal("link, atalho ou identificador da instalação de teste")
	}
	if !strings.HasSuffix(install.WindowsExeGlob(), "/Programs/envguard-rc/envguard-rc.exe") {
		t.Fatalf("envguard-rc.exe do Windows: %s", install.WindowsExeGlob())
	}
	if f := (notify.WindowsFolders{LocalAppData: "/w/Local", AppData: "/w/Roaming", WinLocalAppData: `C:\L`}); !strings.HasSuffix(f.StartMenuShortcut(), "EnvGuard RC.lnk") || !strings.HasSuffix(filepath.ToSlash(f.InstalledExe()), "Programs/envguard-rc/envguard-rc.exe") {
		t.Fatal("atalho ou executável do Windows da instalação de teste")
	}
	if !strings.HasSuffix(notify.LinuxDesktopFile(), "envguard-rc.desktop") || !strings.HasSuffix(notify.LinuxIcon(), "envguard-rc.png") {
		t.Fatal("lançador do Linux da instalação de teste")
	}
}
