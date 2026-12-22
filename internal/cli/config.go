package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// ---------------------------------------------------------------- config

func (a *App) cmdConfig(args []string) int {
	stderr := a.stderr()
	if len(args) == 0 {
		return a.showConfig()
	}
	if args[0] != "reauth" || len(args) != 2 {
		fmt.Fprintln(stderr, "erro: uso: envguard config [reauth <duração>]")
		return 2
	}
	sec, err := parseWindow(args[1])
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 2
	}
	return a.setReauthWindow(sec)
}

func (a *App) showConfig() int {
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	out := a.stdout()
	cfg := dev.Config
	method := "login Google"
	switch cfg.Method {
	case keystore.MethodTOTP:
		method = "app autenticador"
	case keystore.MethodPhone:
		method = "celular"
	}
	fmt.Fprintf(out, "Aprovação:            %s\n", method)
	if cfg.Method == keystore.MethodOIDC && len(cfg.AllowedEmails) > 0 {
		fmt.Fprintf(out, "Contas:               %s\n", strings.Join(cfg.AllowedEmails, ", "))
	}
	fmt.Fprintf(out, "Reautenticar depois:  %s\n", formatWindow(cfg.ReauthWindowSec))
	if cfg.ReauthWindowSec > 0 {
		fmt.Fprintln(out, "                      dentro desse intervalo, run e edit pedem só o clique em Autorizar")
	}
	recovery := "não criada (envguard recovery create)"
	if cfg.RecoveryRecipient != "" {
		recovery = cfg.RecoveryRecipient
	}
	fmt.Fprintf(out, "Chave de recuperação: %s\n", recovery)
	fmt.Fprintf(out, "Arquivo:              %s\n", a.devicePath())
	return 0
}

// parseWindow reads "0", a number of minutes ("15") or a Go duration ("30m", "1h").
func parseWindow(s string) (int, error) {
	s = strings.TrimSpace(s)
	var d time.Duration
	if n, err := strconv.Atoi(s); err == nil {
		d = time.Duration(n) * time.Minute
	} else {
		parsed, err := time.ParseDuration(s)
		if err != nil {
			return 0, fmt.Errorf("duração inválida: %q (exemplos: 0, 15m, 1h)", s)
		}
		d = parsed
	}
	if d < 0 {
		return 0, fmt.Errorf("a duração não pode ser negativa")
	}
	if d > time.Duration(keystore.MaxReauthWindowSec)*time.Second {
		return 0, fmt.Errorf("a duração máxima é 12h")
	}
	return int(d / time.Second), nil
}

// setReauthWindow changes the window after a full authentication: the click
// alone never changes the configuration, so an agent cannot widen the window.
func (a *App) setReauthWindow(sec int) int {
	stderr, stdout := a.stderr(), a.stdout()
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	if dev.Config.ReauthWindowSec == sec {
		fmt.Fprintf(stdout, "Nada a mudar: %s.\n", windowSentence(sec, release.MethodWords(dev.Config)))
		return 0
	}
	req, err := a.pageReq(request.NewNoFile("config", []string{"config", "reauth", formatWindow(sec)}))
	if err != nil {
		fmt.Fprintf(stderr, "erro ao preparar pedido: %v\n", err)
		return 1
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	ctx, stop := signal.NotifyContext(a.baseCtx(), os.Interrupt)
	defer stop()
	grant, err := a.releaser(dev.Config).Release(ctx, req)
	if err != nil {
		return a.releaseFailed(log, req.ID, err)
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	before := dev.Config.ReauthWindowSec
	dev.Config.ReauthWindowSec = sec
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		fmt.Fprintf(stderr, "erro ao gravar a configuração deste computador: %v\n", err)
		return 1
	}
	if err := log.Append("config", req.ID, map[string]any{"reauth_window_sec": sec, "previous_reauth_window_sec": before}); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}
	fmt.Fprintf(stdout, "Pronto: %s.\n", windowSentence(sec, release.MethodWords(dev.Config)))
	if sec > 0 {
		ask := release.MethodAsk(dev.Config)
		fmt.Fprintf(stdout, "Dentro desse intervalo, depois de aprovar com %s, run e edit pedem só o clique em Autorizar.\n", ask)
		fmt.Fprintf(stdout, "Atenção: nesse intervalo, um agente que controle o navegador consegue clicar em Autorizar sem %s.\n", ask)
	}
	return 0
}
