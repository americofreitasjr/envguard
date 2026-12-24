package cli

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// addPhoneFromHome is Parear celular on Configuração (doc 06 §39.5): the
// method configured approves in the home's window, the QR page follows in
// it, and at the end it goes back to Configuração.
func (a *App) addPhoneFromHome(w *homepage.Window, relay string) (string, error) {
	return a.annexAfter(a.withHomeWindow(w, "Celular pareado. Os próximos pedidos podem ser aprovados nele.", "o celular não foi pareado", func(b *App) int {
		if err := b.addPhone(relay); err != nil {
			fmt.Fprintf(b.stderr(), "erro: o celular não foi pareado: %v\n", err)
			return 1
		}
		return 0
	}))
}

// removePhoneFromHome is Remover on a paired phone, approved in the home's
// window.
func (a *App) removePhoneFromHome(w *homepage.Window, id string) (string, error) {
	return a.annexAfter(a.withHomeWindow(w, "Celular removido.", "o celular não foi removido", func(b *App) int {
		if err := b.removePhone(id); err != nil {
			fmt.Fprintf(b.stderr(), "erro: o celular não foi removido: %v\n", err)
			return 1
		}
		return 0
	}))
}

// addPhone pairs a phone: the method already configured approves (a
// passkey of this computer, the code or the login: never a phone, which is
// what is being added), then the pairing page. The relay is saved with the
// phone.
func (a *App) addPhone(relayIn string) error {
	relay, err := phone.NormalizeRelay(relayIn)
	if err != nil {
		return err
	}
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	// R40: the page that will hold the passkey is the one of this version.
	if a.PhonePage != "-" {
		page := a.PhonePage
		if page == "" {
			page = phone.PageURL
		}
		if err := phone.CheckPage(a.baseCtx(), a.PhoneHTTP, page); err != nil {
			return err
		}
	}
	userID := dev.Config.PasskeyUser
	if len(userID) == 0 {
		if userID, err = passkey.NewUserID(); err != nil {
			return err
		}
	}
	req, err := a.pageReq(request.NewNoFile("phone-add", []string{"celular", "parear", relay}))
	if err != nil {
		return err
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return err
	}
	var added *keystore.Phone
	cont := release.PairPhone(release.PhonePairing{
		Relay: relay, UserID: userID, Computer: release.Machine(), Now: a.now, Back: a.lend.handed, HTTP: a.PhoneHTTP, Poll: a.PhonePoll,
		Save: func(p keystore.Phone) error {
			cur := a.loadDeviceQuiet()
			if cur == nil {
				return errors.New("não foi possível abrir a configuração deste computador")
			}
			if len(cur.Config.PasskeyUser) == 0 {
				cur.Config.PasskeyUser = userID
			}
			if !bytes.Equal(cur.Config.PasskeyUser, userID) {
				return errors.New("a configuração deste computador mudou durante o pareamento")
			}
			cur.Config.Phones = append(cur.Config.Phones, p)
			cur.Config.PhoneRelay = relay
			if err := keystore.Update(a.devicePath(), cur); err != nil {
				return err
			}
			added = &p
			return nil
		},
	})
	cfg := dev.Config
	if cfg.Method != keystore.MethodPhone {
		cfg.Phones = nil // with code or login, those approve configuration changes
	}
	approver := a.passkeyReleaser(cfg, cont)
	if approver == nil {
		approver = a.baseReleaser(cfg, cont, true)
	}
	grant, err := approver.Release(a.baseCtx(), req)
	if grant != nil {
		if aerr := log.Append("approved", req.ID, grant.AuditFields()); aerr != nil {
			return aerr
		}
	}
	if added != nil {
		_ = log.Append("config", req.ID, map[string]any{"phone_added": added.Name})
	}
	if err != nil {
		a.releaseFailed(log, req.ID, err)
		return err
	}
	return nil
}

// removePhone removes a paired phone after approval.
func (a *App) removePhone(id string) error {
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	p, ok := findPhone(dev.Config, id)
	if !ok {
		return errors.New("celular não encontrado")
	}
	if dev.Config.Method == keystore.MethodPhone && len(dev.Config.Phones) == 1 {
		return errors.New("este celular é o único jeito de aprovar neste computador; pareie outro celular antes de remover este")
	}
	req, err := a.pageReq(request.NewNoFile("phone-remove", []string{"celular", "remover", p.Name}))
	if err != nil {
		return err
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return err
	}
	grant, err := a.defaultReleaser(dev.Config, nil).Release(a.baseCtx(), req)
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
	var keep []keystore.Phone
	for _, x := range cur.Config.Phones {
		if !bytes.Equal(x.Passkey.ID, p.Passkey.ID) {
			keep = append(keep, x)
		}
	}
	cur.Config.Phones = keep
	if len(keep) == 0 && cur.Config.DefaultMethod == keystore.DefaultPhone {
		cur.Config.DefaultMethod = ""
	}
	if err := keystore.Update(a.devicePath(), cur); err != nil {
		return err
	}
	_ = log.Append("config", req.ID, map[string]any{"phone_removed": p.Name})
	return nil
}

func phoneViews(cfg keystore.Config) []homepage.PhoneView {
	var out []homepage.PhoneView
	for i, p := range cfg.Phones {
		out = append(out, homepage.PhoneView{
			ID: passkeyID(p.Passkey.ID), Name: p.Name, Created: p.Created.Local().Format("02/01/2006"),
			Default: i == 0 && (cfg.DefaultMethod == keystore.DefaultPhone || cfg.DefaultMethod == "" && len(cfg.Passkeys) == 0),
		})
	}
	return out
}

// shortRelay is the relay as the person typed it: the subdomain, for the
// worker named as the guide says.
func shortRelay(relay string) string {
	pre, suf := "https://"+phone.RelayWorkerName+".", ".workers.dev"
	if strings.HasPrefix(relay, pre) && strings.HasSuffix(relay, suf) {
		return strings.TrimSuffix(strings.TrimPrefix(relay, pre), suf)
	}
	return relay
}

func findPhone(cfg keystore.Config, id string) (keystore.Phone, bool) {
	for _, p := range cfg.Phones {
		if passkeyID(p.Passkey.ID) == id {
			return p, true
		}
	}
	return keystore.Phone{}, false
}
