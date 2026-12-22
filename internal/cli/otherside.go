package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/setup"
)

// Windows and WSL of the same computer (doc 06 §20.3, spike S12). The WSL
// setup asks the Windows envguard.exe, through the WSL interop, for public
// data only (the vault's repository and the computer's name) and to open its
// home on "Dar acesso a outro computador" filled with the WSL's public key.
// No private key, secret or token crosses between the sides. These commands
// are internal: they are not in the help.

// publicInfo is all that __info-publica prints.
type publicInfo struct {
	Install    string `json:"instalacao"`
	Name       string `json:"nome"`
	Configured bool   `json:"configurado"`
	Remote     string `json:"remote,omitempty"`
}

// cmdPublicInfo is `envguard __info-publica`.
func (a *App) cmdPublicInfo(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(a.stderr(), "erro: argumentos inesperados")
		return 2
	}
	inst := install.Current()
	info := publicInfo{Install: inst.ID, Name: inst.Name()}
	if p := a.devicePath(); p != "" {
		if dev, err := keystore.Load(p); err == nil {
			info.Configured = true
			info.Remote = publicRemote(dev.Config.VaultRemote)
		}
	}
	if err := json.NewEncoder(a.stdout()).Encode(info); err != nil {
		return 1
	}
	return 0
}

// publicRemote drops any user and password from an http(s) remote: a token
// in the address never leaves this side.
func publicRemote(remote string) string {
	if u, err := url.Parse(remote); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.User != nil {
		u.User = nil
		return u.String()
	}
	return remote
}

// cmdGrantRequest is `envguard __dar-acesso <chave> <nome>`: the home of this
// installation opens "Dar acesso a outro computador" filled in. Granting still
// needs the click there and the approval, as always.
func (a *App) cmdGrantRequest(args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(a.stderr(), "erro: uso: envguard __dar-acesso <chave pública> <nome>")
		return 2
	}
	path := homepage.GrantStart(strings.TrimSpace(args[0]), args[1])
	if path == "" {
		fmt.Fprintln(a.stderr(), "erro: chave pública inválida")
		return 2
	}
	if a.loadDeviceQuiet() == nil {
		fmt.Fprintln(a.stderr(), "erro: este computador ainda não foi configurado")
		return 1
	}
	if port := a.homePort(); port > 0 {
		switch ok, err := homepage.OpenExisting(port, path, install.Current().ID); {
		case err != nil:
			fmt.Fprintln(a.stderr(), "erro: "+err.Error())
			return 1
		case ok:
			fmt.Fprintln(a.stdout(), "EnvGuard aberto")
			return 0
		}
	}
	return a.startHomeAt(path)
}

// cmdHomeAt is `envguard __home-em <caminho>`: the home, opened on a page.
func (a *App) cmdHomeAt(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.stderr(), "erro: argumentos inesperados")
		return 2
	}
	return a.runHome(nil, args[0])
}

// sameVault looks for the Windows side of this computer, from the WSL (doc 06
// §20.3). Nil hides the option: not in the WSL, no envguard.exe, the interop
// failed, or the Windows side is not configured.
func (a *App) sameVault() *setup.SameVault {
	exe := a.windowsExe()
	if exe == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "__info-publica").Output()
	if err != nil {
		return nil
	}
	var info publicInfo
	if json.Unmarshal(out, &info) != nil || info.Install != "windows" || !info.Configured {
		return nil
	}
	return &setup.SameVault{
		Side:   "Windows",
		Where:  info.Name,
		Remote: info.Remote,
		RequestAccess: func(pub, name string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, exe, "__dar-acesso", pub, name).CombinedOutput()
			if err != nil {
				if msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "erro:")); msg != "" {
					return errors.New(msg)
				}
				return err
			}
			return nil
		},
	}
}

// windowsExe is the Windows envguard.exe seen from the WSL, or "". Tests
// (HomePort < 0) never look at the real Windows of the computer.
func (a *App) windowsExe() string {
	if a.WindowsExe != "" {
		return a.WindowsExe
	}
	if a.HomePort < 0 || !install.Current().WSL {
		return ""
	}
	return install.WindowsExe()
}
