package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/setup"
)

// addPhoneFromHome is Parear celular on Configuração (doc 06 §45): the QR
// shows at once in the home's window; a new phone then asks for an approval
// in it, and at the end it goes back to Configuração.
func (a *App) addPhoneFromHome(w *homepage.Window, relay string) (string, error) {
	return a.annexAfter(a.withHomeWindow(w, "", "o celular não foi pareado", func(b *App) int {
		b.lend.setDeadline(time.Now().Add(release.PairingTime))
		msg, err := b.addPhone(relay)
		if errors.Is(err, release.ErrPairingCanceled) {
			b.lend.setResult("Pareamento cancelado. Nada mudou.")
			return 0
		}
		if err != nil {
			fmt.Fprintf(b.stderr(), "erro: o celular não foi pareado: %v\n", err)
			return 1
		}
		b.lend.setResult(msg)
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

// addPhone is Parear (doc 06 §45): the QR page, without an approval before
// it. A phone already paired signs with its passkey and only changes where its
// notices go; a new one is saved after an approval that names it, by the
// methods of this computer or by the recovery key. It returns the sentence of
// the result.
func (a *App) addPhone(relayIn string) (string, error) {
	relay, err := phone.NormalizeRelay(relayIn)
	if err != nil {
		return "", err
	}
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if err := a.checkPhonePage(); err != nil {
		return "", err
	}
	userID := dev.Config.PasskeyUser
	if len(userID) == 0 {
		if userID, err = passkey.NewUserID(); err != nil {
			return "", err
		}
	}
	var got *phone.Paired
	err = release.PhonePairing{
		Relay: relay, UserID: userID, Phones: dev.Config.Phones, Computer: release.Machine(), Now: a.now,
		Out: a.stderr(), OpenBrowser: a.openPage, Back: a.backFor, HTTP: a.PhoneHTTP, Poll: a.PhonePoll,
		Save: func(p *phone.Paired) error {
			got = p
			if !p.Again {
				p.Later = true // the approval comes after the QR page
				return nil
			}
			return a.relinkPhone(p.Phone, userID, relay)
		},
	}.Run(a.baseCtx())
	if err != nil {
		return "", err
	}
	name := got.Phone.Name
	if got.Again {
		return name + " voltou a receber os pedidos deste computador.", nil
	}
	a.lend.setDeadline(time.Time{})
	if err := a.approvePhone(dev.Config, got.Phone, userID, relay); err != nil {
		got.Answer(false)
		return "", err
	}
	got.Answer(true)
	return "Celular pareado: " + name + ". Os próximos pedidos podem ser aprovados nele.", nil
}

// checkPhonePage: the page that will hold the passkey is the one of this
// version (R40).
func (a *App) checkPhonePage() error {
	if a.PhonePage == "-" {
		return nil
	}
	page := a.PhonePage
	if page == "" {
		page = phone.PageURL
	}
	return phone.CheckPage(a.baseCtx(), a.PhoneHTTP, page)
}

// changePhones changes the phones of the configuration as it is now.
func (a *App) changePhones(userID []byte, relay string, change func(c *keystore.Config) error) error {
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
	if err := change(&cur.Config); err != nil {
		return err
	}
	cur.Config.PhoneRelay = relay
	return keystore.Update(a.devicePath(), cur)
}

// relinkPhone gives a phone already paired its new address for notices. Its
// passkey, which is what approves, does not change; the phone just signed
// with it, so no other approval is needed. A phone removed meanwhile stays
// removed.
func (a *App) relinkPhone(p keystore.Phone, userID []byte, relay string) error {
	err := a.changePhones(userID, relay, func(c *keystore.Config) error {
		for i := range c.Phones {
			if bytes.Equal(c.Phones[i].Passkey.ID, p.Passkey.ID) {
				c.Phones[i].Subscription, c.Phones[i].VAPIDPublic, c.Phones[i].VAPIDPrivate = p.Subscription, p.VAPIDPublic, p.VAPIDPrivate
				return nil
			}
		}
		return errors.New("este celular foi removido deste computador")
	})
	if err != nil {
		return err
	}
	_ = audit.Open(a.auditPath()).Append("config", "", map[string]any{"phone_relinked": p.Name})
	return nil
}

// approvePhone asks for the approval of a new phone, then saves it. The
// request names the phone and carries the hash of its passkey: what is
// approved is that phone, not whichever reads the QR.
func (a *App) approvePhone(cfg keystore.Config, p keystore.Phone, userID []byte, relay string) error {
	key := sha256.Sum256(p.Passkey.ID)
	req, err := a.pageReq(request.NewNoFile("phone-add", []string{"celular", "parear", relay, p.Name, hex.EncodeToString(key[:])}))
	if err != nil {
		return err
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return err
	}
	if cfg.Method != keystore.MethodPhone {
		cfg.Phones = nil // with code or login, those approve configuration changes
	}
	approver := a.passkeyReleaser(cfg, nil)
	if approver == nil {
		approver = a.baseReleaser(cfg, nil, false)
	}
	if r, ok := approver.(*release.Passkey); ok && cfg.RecoveryTrusted != "" && cfg.RecoveryTrusted == cfg.RecoveryRecipient {
		r.Recovery = func(pasted []byte) error {
			if !isRecoveryKey(pasted, cfg.RecoveryTrusted) {
				return errors.New("Esta não é a chave de recuperação deste computador.")
			}
			return nil
		}
	}
	grant, err := approver.Release(a.baseCtx(), req)
	if err != nil {
		a.releaseFailed(log, req.ID, err)
		return err
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return err
	}
	if err := a.changePhones(userID, relay, func(c *keystore.Config) error {
		c.Phones = append(c.Phones, p)
		return nil
	}); err != nil {
		return err
	}
	_ = log.Append("config", req.ID, map[string]any{"phone_added": p.Name})
	return nil
}

// isRecoveryKey tells whether the text pasted is the secret key of pub.
func isRecoveryKey(pasted []byte, pub string) bool {
	key, err := setup.ParseRecoveryKey(pasted)
	if err != nil {
		return false
	}
	defer wipeBytes(key)
	id, err := age.ParseX25519Identity(string(key))
	return err == nil && id.Recipient().String() == pub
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
