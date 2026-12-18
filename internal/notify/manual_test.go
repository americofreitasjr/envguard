//go:build manual

package notify

// Teste manual num Windows 11 (pelo WSL ou no Windows), com uma identidade de
// TESTE que não toca o atalho "EnvGuard" real:
//
//	go test -tags manual -run TestManual -v ./internal/notify/
//
// Registra o atalho "EnvGuard Teste" (AppUserModelID EnvGuard.Teste) e o link
// envguard-teste:, mostra um aviso, confere que ele chegou à central de
// notificações, chama o link como o clique faria (o comando de teste só grava
// o endereço recebido num arquivo) e apaga tudo no fim. No Linux com área de
// trabalho, mostra o aviso do notify-send com o botão Abrir pedido.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	manualAppID    = "EnvGuard.Teste"
	manualShortcut = "EnvGuard Teste"
	manualScheme   = "envguard-teste"
)

func TestManualWindowsToast(t *testing.T) {
	if Choose(Here()) != Windows {
		t.Skip("só no Windows ou no WSL")
	}
	f, err := FindWindowsFolders()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.LocalAppData, "Temp", "envguard-teste19")
	winDir := f.WinLocalAppData + `\Temp\envguard-teste19`
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Cleanup(func() {
		_ = RunPowerShell(ctx, UnregisterScript(manualShortcut, manualScheme)+
			"[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null\n"+
			"[Windows.UI.Notifications.ToastNotificationManager]::History.Clear('"+manualAppID+"')\n")
		_ = os.RemoveAll(dir)
		if exists(filepath.Join(f.AppData, "Microsoft", "Windows", "Start Menu", "Programs", manualShortcut+".lnk")) {
			t.Error("o atalho de teste ficou")
		}
	})
	_ = os.WriteFile(filepath.Join(dir, "envguard.ico"), IconICO(), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "envguard.png"), IconPNG(), 0o644)
	reg := Registration{
		AppID: manualAppID, Shortcut: manualShortcut, Scheme: manualScheme,
		Icon:    winDir + `\envguard.ico`,
		Target:  `C:\Windows\System32\cmd.exe`,
		Args:    `/c echo atalho de teste`,
		Command: `C:\Windows\System32\cmd.exe /c echo %1> "` + winDir + `\clique.txt"`,
	}
	start := time.Now()
	if err := RunPowerShell(ctx, reg.Script()); err != nil {
		t.Fatalf("registro: %v", err)
	}
	t.Logf("registro em %v", time.Since(start).Round(time.Millisecond))

	url := "http://127.0.0.1:47999/a/" + strings.Repeat("5e", 16)
	nt := &Notifier{AppID: manualAppID, Shortcut: manualShortcut}
	start = time.Now()
	n := Notice{Project: `loja<api>&"x"`, File: "dev.env.enc", Tag: "dev", Op: "run · nest start --watch", URL: url}
	if err := nt.Show(ctx, n); err != nil {
		t.Fatalf("aviso: %v", err)
	}
	t.Logf("aviso em %v", time.Since(start).Round(time.Millisecond))
	if err := nt.Show(ctx, TestNotice()); err != nil {
		t.Fatalf("aviso de teste: %v", err)
	}
	// The notices are in the notification center, with the test identity.
	out, err := psOutput(ctx, "[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null\n"+
		"([Windows.UI.Notifications.ToastNotificationManager]::History.GetHistory('"+manualAppID+"') | Measure-Object).Count\n")
	if err != nil || strings.TrimSpace(out) != "2" {
		t.Errorf("central de notificações: %q %v", out, err)
	}
	// Without the registration, no notice (T81).
	if err := (&Notifier{AppID: "EnvGuard.Inexistente", Shortcut: "EnvGuard Inexistente"}).Show(ctx, n); err != ErrNotRegistered {
		t.Errorf("sem registro: %v", err)
	}
	// The link, as the click calls it.
	if _, err := psOutput(ctx, "Start-Process '"+LaunchURI(url)+"'.Replace('envguard:', '"+manualScheme+":')\n"); err != nil {
		t.Fatalf("link: %v", err)
	}
	var got []byte
	for i := 0; i < 50 && len(got) == 0; i++ {
		time.Sleep(100 * time.Millisecond)
		got, _ = os.ReadFile(filepath.Join(dir, "clique.txt"))
	}
	arg := strings.TrimSpace(string(got))
	t.Logf("o link recebeu: %s", arg)
	if p, err := ParseApprovalURL(strings.Replace(arg, manualScheme+":", Scheme()+":", 1)); err != nil || p != url {
		t.Errorf("o endereço chegou diferente: %q (%v)", arg, err)
	}
}

func psOutput(ctx context.Context, script string) (string, error) {
	out, err := (&Notifier{}).run(ctx, PowerShell(), PowerShellArgs(script)...)
	return string(out), err
}

func TestManualLinuxNotice(t *testing.T) {
	if Choose(Here()) != Linux {
		t.Skip("só no Linux com área de trabalho")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	nt := &Notifier{Open: func(u string) error { t.Logf("abriria %s", u); return nil }}
	err := nt.Show(ctx, Notice{Project: "loja-api", File: "dev.env.enc", Tag: "dev", Op: "run · npm run dev", URL: "http://127.0.0.1:1/a/" + strings.Repeat("5e", 16)})
	t.Logf("resultado: %v (clique em Abrir pedido em até 30 s; o pedido fictício não espera, então nada abre)", err)
}
