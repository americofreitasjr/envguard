package cli

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// Passkeys (doc 06 §21). Registering and removing one ask for the method
// already configured (code or login), never for a passkey: that is what
// stops a program from registering its own (the attack that worked in the
// spike). The passkeys and the method stay in the file of this computer;
// approving with a passkey leaves only method=passkey, kind and name in the
// audit log.

// baseReleaser is the method configured, without passkeys. With localhost,
// the page (or the return from the login) is on localhost, where the
// continuation can register a passkey.
func (a *App) baseReleaser(cfg keystore.Config, cont release.Continuation, localhost bool) release.Releaser {
	if a.BaseReleaser != nil {
		return a.BaseReleaser(cfg, cont)
	}
	release.SetMachine(a.machineName())
	if cfg.Method == keystore.MethodPhone {
		// The phone is the method (doc 06 §40.3): never a passkey of this
		// computer here, as for the code and the login.
		cfg.Passkeys = nil
		return &release.Passkey{Lost: a.lostPhoneHook(), Config: cfg, UserID: cfg.PasskeyUser, Out: a.stderr(), Continue: cont, OpenBrowser: a.openPage, Back: a.backFor, Now: a.Now,
			Phone: release.PhoneAsk(cfg, a.PhoneSend, a.PhoneHTTP, a.PhonePoll), Quiet: a.phoneQuiet()}
	}
	if cfg.Method == keystore.MethodTOTP {
		return &release.TOTP{Config: cfg, Out: a.stderr(), Continue: cont, LastStep: a.lastTOTPStep, OpenBrowser: a.openPage, Back: a.backFor, Now: a.Now, Localhost: localhost}
	}
	return &release.OIDC{Config: cfg, Out: a.stderr(), Continue: cont, OpenBrowser: a.openPage, Back: a.backFor, Now: a.Now, ContinueOnLocalhost: localhost}
}

// phoneQuiet is how long a command of the terminal waits for the phone alone
// before the page opens on the computer (doc 06 §43); 0 inside the window of
// the app, where the approval already has its place.
func (a *App) phoneQuiet() time.Duration {
	if a.lend != nil {
		return 0
	}
	if a.OpenBrowser != nil { // tests
		return a.PhoneQuiet
	}
	return 20 * time.Second
}

// passkeyReleaser is the approval with a passkey, the method configured
// staying as the alternative; nil without passkeys.
func (a *App) passkeyReleaser(cfg keystore.Config, cont release.Continuation) release.Releaser {
	if (len(cfg.Passkeys) == 0 && len(cfg.Phones) == 0) || len(cfg.PasskeyUser) == 0 {
		return nil
	}
	p := &release.Passkey{Config: cfg, UserID: cfg.PasskeyUser, Out: a.stderr(), Continue: cont, LastStep: a.lastTOTPStep, OpenBrowser: a.openPage, Back: a.backFor, Now: a.Now}
	if len(cfg.Phones) > 0 {
		p.Lost = a.lostPhoneHook()
		p.Phone = release.PhoneAsk(cfg, a.PhoneSend, a.PhoneHTTP, a.PhonePoll)
		p.Quiet = a.phoneQuiet()
	}
	if cfg.Method == keystore.MethodOIDC {
		p.Login = a.baseReleaser(cfg, cont, false)
	}
	return p
}

// passkeyName is the name the person gave, cleaned: one line, at most 40
// characters; empty becomes the kind.
func passkeyName(kind, name string) string {
	name = strings.Join(strings.Fields(name), " ")
	for utf8.RuneCountInString(name) > 40 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "" {
		switch kind {
		case keystore.PasskeyPhone:
			return "Celular"
		case keystore.PasskeyKey:
			return "Chave física"
		}
		return "Este computador"
	}
	return name
}

// passkeyID is the form of a passkey ID in the home (not a secret).
func passkeyID(id []byte) string { return base64.RawURLEncoding.EncodeToString(id) }

func findPasskey(cfg keystore.Config, id string) (keystore.Passkey, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return keystore.Passkey{}, false
	}
	for _, p := range cfg.Passkeys {
		if bytes.Equal(p.ID, raw) {
			return p, true
		}
	}
	return keystore.Passkey{}, false
}

// addPasskeyFromHome is Cadastrar passkey on the home: the code (or the
// login) approves in the home's window, the registration page follows in
// it, and at the end it goes back to Configuração (doc 06 §29.2). The way
// back is the process's; the registration page takes no address.
func (a *App) addPasskeyFromHome(w *homepage.Window, kind, name string) (string, error) {
	return a.withHomeWindow(w, "Passkey cadastrada. A próxima aprovação já pode usar a passkey.", "a passkey não foi cadastrada", func(b *App) int {
		if err := b.addPasskey(kind, name); err != nil {
			fmt.Fprintf(b.stderr(), "erro: a passkey não foi cadastrada: %v\n", err)
			return 1
		}
		return 0
	})
}

// removePasskeyFromHome is Remover passkey on the home, approved in its
// window (doc 06 §29.2).
func (a *App) removePasskeyFromHome(w *homepage.Window, id string) (string, error) {
	return a.withHomeWindow(w, "Passkey removida.", "a passkey não foi removida", func(b *App) int {
		if err := b.removePasskey(id); err != nil {
			fmt.Fprintf(b.stderr(), "erro: a passkey não foi removida: %v\n", err)
			return 1
		}
		return 0
	})
}

// addPasskey registers a passkey: the code or the login first, then the
// registration page, on localhost, in the same window.
func (a *App) addPasskey(kind, name string) error {
	if !passkey.ValidKind(kind) {
		return fmt.Errorf("tipo de passkey desconhecido")
	}
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	name = passkeyName(kind, name)
	userID := dev.Config.PasskeyUser
	if len(userID) == 0 {
		var err error
		if userID, err = passkey.NewUserID(); err != nil {
			return err
		}
	}
	req, err := a.pageReq(request.NewNoFile("passkey-add", []string{"passkey", "cadastrar", kind, name}))
	if err != nil {
		return err
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return err
	}
	added := false
	cont := release.RegisterPasskey(release.PasskeyRegistration{
		UserID: userID, Existing: dev.Config.Passkeys, Kind: kind, Name: name, Now: a.now,
		// In the home's window, the end of the registration goes back to
		// the home (doc 06 §29.2): fixed by this process.
		Back: a.lend.handed,
		Save: func(p keystore.Passkey) error {
			cur := a.loadDeviceQuiet()
			if cur == nil {
				return errors.New("não foi possível abrir a configuração deste computador")
			}
			if len(cur.Config.PasskeyUser) == 0 {
				cur.Config.PasskeyUser = userID
			}
			if !bytes.Equal(cur.Config.PasskeyUser, userID) {
				return errors.New("a configuração deste computador mudou durante o cadastro")
			}
			cur.Config.Passkeys = append(cur.Config.Passkeys, p)
			if len(cur.Config.Passkeys) == 1 {
				cur.Config.PreferredPasskey = p.ID
			}
			if err := keystore.Update(a.devicePath(), cur); err != nil {
				return err
			}
			added = true
			return nil
		},
	})
	grant, err := a.baseReleaser(dev.Config, cont, true).Release(a.baseCtx(), req)
	if grant != nil {
		if aerr := log.Append("approved", req.ID, grant.AuditFields()); aerr != nil {
			return aerr
		}
	}
	if added {
		_ = log.Append("config", req.ID, map[string]any{"passkey_added": kind, "passkey_name": name})
	}
	if err != nil {
		a.releaseFailed(log, req.ID, err)
		return err
	}
	return nil
}

// removePasskey removes a passkey after the code or the login. Without
// passkeys, the approval goes back to the method configured.
func (a *App) removePasskey(id string) error {
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	p, ok := findPasskey(dev.Config, id)
	if !ok {
		return errors.New("passkey não encontrada")
	}
	req, err := a.pageReq(request.NewNoFile("passkey-remove", []string{"passkey", "remover", p.Kind, p.Name}))
	if err != nil {
		return err
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return err
	}
	grant, err := a.baseReleaser(dev.Config, nil, false).Release(a.baseCtx(), req)
	if err != nil {
		a.releaseFailed(log, req.ID, err)
		return err
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return err
	}
	cur := a.loadDevice()
	if cur == nil {
		return errors.New("não foi possível abrir a configuração deste computador")
	}
	var keep []keystore.Passkey
	for _, x := range cur.Config.Passkeys {
		if !bytes.Equal(x.ID, p.ID) {
			keep = append(keep, x)
		}
	}
	cur.Config.Passkeys = keep
	if bytes.Equal(cur.Config.PreferredPasskey, p.ID) {
		cur.Config.PreferredPasskey = nil
	}
	if err := keystore.Update(a.devicePath(), cur); err != nil {
		return err
	}
	_ = log.Append("config", req.ID, map[string]any{"passkey_removed": p.Kind, "passkey_name": p.Name})
	return nil
}

// setPreferredPasskey chooses the main button of the approval page. It does
// not change who can approve, so it asks for no approval.
func (a *App) setPreferredPasskey(id string) (string, error) {
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	p, ok := findPasskey(dev.Config, id)
	if !ok {
		return "", errors.New("passkey não encontrada")
	}
	dev.Config.PreferredPasskey = p.ID
	dev.Config.DefaultMethod = ""
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return "", err
	}
	_ = audit.Open(a.auditPath()).Append("config", "", map[string]any{"passkey_preferred": p.Kind, "passkey_name": p.Name})
	return "Padrão na aprovação: " + p.Name + ".", nil
}

// setDefaultMethod makes the authenticator app code or the Google login the
// method alone on the approval page (doc 06 §39.4), in place of a passkey.
// Like the preferred passkey, it changes no one's power to approve.
func (a *App) setDefaultMethod(method string) (string, error) {
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	var label string
	switch {
	case method == keystore.DefaultCode && dev.Config.Method == keystore.MethodTOTP:
		label = "o código do app autenticador"
	case method == keystore.DefaultLogin && dev.Config.Method == keystore.MethodOIDC:
		label = "o login com o Google"
	case method == keystore.DefaultPhone && len(dev.Config.Phones) > 0:
		label = "o celular"
	default:
		return "", errors.New("método não configurado neste computador")
	}
	dev.Config.DefaultMethod = method
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return "", err
	}
	_ = audit.Open(a.auditPath()).Append("config", "", map[string]any{"default_method": method})
	return "Padrão na aprovação: " + label + ".", nil
}

// hidePasskeyHint is "Agora não" of the Início suggestion.
func (a *App) hidePasskeyHint() error {
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	dev.Config.NoPasskeyHint = true
	return keystore.Update(a.devicePath(), dev)
}

// passkeyViews lists the passkeys for the Configuração page.
func passkeyViews(cfg keystore.Config) []homepage.PasskeyView {
	pref, _ := cfg.Preferred()
	var out []homepage.PasskeyView
	for _, p := range cfg.Passkeys {
		out = append(out, homepage.PasskeyView{
			ID: passkeyID(p.ID), Kind: p.Kind, KindLabel: release.PasskeyKindLabel(p.Kind),
			Name: p.Name, Created: p.Created.Local().Format("02/01/2006"),
			Preferred: cfg.DefaultMethod == "" && bytes.Equal(p.ID, pref.ID),
		})
	}
	return out
}
