package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/phone/phonetest"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

var pairCodeRE = regexp.MustCompile(`<span class="codigo" id="codigo">(?:[^<]* )?([0-9A-Z-]{24})</span>`)

// pairByPage plays the person: the phone reads the QR page, which opens
// first (doc 06 §45), and the code approves the page that follows.
func pairByPage(t *testing.T, ph *phonetest.Phone, code string) func(string) error {
	return pairPages(t, ph.Pair, func(u, _, csrf string) {
		httpBody(noFollow().PostForm(u+"/approve", url.Values{"csrf": {csrf}, "code": {code}}))
	})
}

// pairPages answers the QR page with read and the approval with approve
// (nil: no approval may open).
func pairPages(t *testing.T, read func(code string) error, approve func(u, page, csrf string)) func(string) error {
	return func(u string) error {
		go func() {
			c := noFollow()
			page, _ := httpBody(c.Get(u))
			if strings.Contains(u, "/p/") {
				k := pairCodeRE.FindStringSubmatch(page)
				if k == nil || !strings.Contains(page, `<svg class="qr"`) {
					t.Errorf("página do QR: %s", page)
					return
				}
				if err := read(k[1]); err != nil {
					t.Error(err)
				}
				for i := 0; i < 400; i++ {
					if st, _ := httpBody(c.Get(u + "/estado")); strings.Contains(st, `"pareado"`) {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Error("a página não disse que o celular respondeu")
				return
			}
			if approve == nil {
				t.Errorf("aprovação inesperada: %s", page)
				return
			}
			csrf := "" // the phone may have answered before the page loaded
			if m := csrfRE.FindStringSubmatch(page); m != nil {
				csrf = m[1]
			}
			approve(u, page, csrf)
		}()
		return nil
	}
}

// T234 and T235 through the program: pairing is approved by the code and
// saves the phone and the relay; then a request goes to the phone, which
// approves by signing it, and "Não fui eu" denies.
func TestPhonePairAndApprove(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "iPhone da Ana")
	app := passkeyApp(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret, TimeoutSec: 20})
	app.PhoneHTTP, app.PhonePage, app.PhonePoll = relay.Client(), "-", 20*time.Millisecond

	code, _ := totp.Code(pkSecret, pkNow)
	app.OpenBrowser = pairByPage(t, ph, code)
	if _, err := app.addPhone(relay.URL()); err != nil {
		t.Fatal(err)
	}
	d, _ := keystore.Load(app.devicePath())
	cfg := d.Config
	if len(cfg.Phones) != 1 || cfg.Phones[0].Name != "iPhone da Ana" || cfg.PhoneRelay != relay.URL() || len(cfg.PasskeyUser) == 0 {
		t.Fatalf("configuração: %+v", cfg)
	}
	events, _ := audit.ReadAll(app.auditPath())
	if last := events[len(events)-1]; last.Type != "config" || last.Fields["phone_added"] != "iPhone da Ana" {
		t.Fatalf("auditoria: %+v", last)
	}

	if msg, err := app.setDefaultMethod(keystore.DefaultPhone); err != nil || !strings.Contains(msg, "celular") {
		t.Fatalf("celular como padrão: %q %v", msg, err)
	}
	if v := phoneViews(keystore.Config{Phones: cfg.Phones, DefaultMethod: keystore.DefaultPhone}); len(v) != 1 || !v[0].Default {
		t.Fatalf("Configuração: %+v", v)
	}

	seen := make(chan phonetest.Notice, 4)
	app.PhoneSend = ph.Sender(seen)
	// The page asks …/estado, as its script does, and takes the decision.
	app.OpenBrowser = func(u string) error {
		go func() {
			for i := 0; i < 400; i++ {
				st, _ := httpBody(noFollow().Get(u + "/estado"))
				if strings.Contains(st, `"decisao"`) || strings.HasPrefix(st, "erro") {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		}()
		return nil
	}
	req := &request.Request{ID: "cel", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Project: "loja-api", Tag: "dev"}
	g, err := app.defaultReleaser(cfg, nil).Release(context.Background(), req)
	if err != nil || g.PasskeyKind != keystore.PasskeyPhoneApp || g.PasskeyName != "iPhone da Ana" {
		t.Fatalf("aprovação pelo celular: %+v %v", g, err)
	}
	if n := <-seen; n.Op != "Liberar os segredos?" || n.Project != "loja-api" || n.Env != "dev" {
		t.Fatalf("o celular mostrou %+v", n)
	}
	if f := g.AuditFields(); f["passkey_kind"] == nil && !strings.Contains(mustJSON(f), "iPhone da Ana") {
		t.Fatalf("auditoria sem o celular: %v", f)
	}

	ph.Deny = true
	if _, err := app.defaultReleaser(cfg, nil).Release(context.Background(), req); err == nil || !strings.Contains(err.Error(), "celular") {
		t.Fatalf("Não fui eu deveria negar: %v", err)
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// T240 (doc 06 §40.3): with the phone as the only method, the phone
// approves the requests and the configuration changes; the page has no
// "Usar outro método" but has "Mandar de novo", which sends the notice once
// more (the first was lost); the last phone cannot be removed.
func TestT240PhoneOnlyMethod(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "iPhone da Ana")
	app := passkeyApp(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret, TimeoutSec: 20})
	app.PhoneHTTP, app.PhonePage, app.PhonePoll = relay.Client(), "-", 20*time.Millisecond
	code, _ := totp.Code(pkSecret, pkNow)
	app.OpenBrowser = pairByPage(t, ph, code)
	if _, err := app.addPhone(relay.URL()); err != nil {
		t.Fatal(err)
	}
	// As the setup leaves it: the phone alone, no code.
	d, _ := keystore.Load(app.devicePath())
	d.Config.Method, d.Config.TOTPSecret, d.Config.DefaultMethod = keystore.MethodPhone, "", keystore.DefaultPhone
	if err := keystore.Update(app.devicePath(), d); err != nil {
		t.Fatal(err)
	}
	cfg := d.Config

	var notices atomic.Int32
	answer := ph.Sender(nil)
	app.PhoneSend = func(ctx context.Context, payload []byte, sub *webpush.Subscription, p keystore.Phone) error {
		if notices.Add(1) == 1 {
			return nil // the first notice is lost on the way
		}
		return answer(ctx, payload, sub, p)
	}
	app.OpenBrowser = func(u string) error {
		go func() {
			c := noFollow()
			page, _ := httpBody(c.Get(u))
			if strings.Contains(page, "Usar outro método") || !strings.Contains(page, "Mandar de novo para o celular") || !strings.Contains(page, "Abra o EnvGuard no celular") {
				t.Errorf("página do celular sozinho: %s", page)
			}
			m := csrfRE.FindStringSubmatch(page)
			if m == nil {
				t.Error("sem csrf")
				return
			}
			_, resp := httpBody(c.PostForm(u+"/reenviar", url.Values{"csrf": {m[1]}}))
			if resp == nil || resp.StatusCode != 303 || !strings.Contains(resp.Header.Get("Location"), "reenviado=1") {
				t.Errorf("Mandar de novo: %+v", resp)
			}
			for i := 0; i < 400; i++ {
				st, _ := httpBody(c.Get(u + "/estado"))
				if strings.Contains(st, `"decisao"`) {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Error("a página não recebeu a decisão do celular")
		}()
		return nil
	}
	req, err := request.NewNoFile("config", []string{"reauth", "15m"})
	if err != nil {
		t.Fatal(err)
	}
	g, err := app.baseReleaser(cfg, nil, false).Release(context.Background(), req)
	if err != nil || g.PasskeyKind != keystore.PasskeyPhoneApp || notices.Load() != 2 {
		t.Fatalf("mudança de configuração pelo celular: %+v %v (avisos: %d)", g, err, notices.Load())
	}
	if w := release.MethodWords(cfg); w != "celular" {
		t.Errorf("o terminal fala em %q", w)
	}
	if err := app.removePhone(passkeyID(cfg.Phones[0].Passkey.ID)); err == nil || !strings.Contains(err.Error(), "único") {
		t.Fatalf("remover o único celular: %v", err)
	}
}

// phoneOnly is an App whose only method is ph, already paired.
func phoneOnly(t *testing.T, relay *phonetest.Relay, ph *phonetest.Phone) *App {
	t.Helper()
	app := passkeyApp(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: pkSecret, TimeoutSec: 20})
	app.PhoneHTTP, app.PhonePage, app.PhonePoll = relay.Client(), "-", 20*time.Millisecond
	code, _ := totp.Code(pkSecret, pkNow)
	app.OpenBrowser = pairByPage(t, ph, code)
	if _, err := app.addPhone(relay.URL()); err != nil {
		t.Fatal(err)
	}
	setConfig(t, app, func(c *keystore.Config) {
		c.Method, c.TOTPSecret, c.DefaultMethod = keystore.MethodPhone, "", keystore.DefaultPhone
	})
	return app
}

func setConfig(t *testing.T, app *App, change func(*keystore.Config)) keystore.Config {
	t.Helper()
	d, err := keystore.Load(app.devicePath())
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(&d.Config)
		if err := keystore.Update(app.devicePath(), d); err != nil {
			t.Fatal(err)
		}
	}
	return d.Config
}

// T271 (doc 06 §45): with the phone as the only method and its app
// installed again, reading the QR is enough: no approval, no second phone,
// the same passkey, the new address of notices.
func TestT271SamePhoneAgain(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "iPhone da Ana")
	app := phoneOnly(t, relay, ph)
	before := setConfig(t, app, nil).Phones[0]
	app.PhoneSend = func(context.Context, []byte, *webpush.Subscription, keystore.Phone) error {
		t.Error("não há o que perguntar ao celular que perdeu os avisos")
		return nil
	}
	app.OpenBrowser = pairPages(t, ph.Relink, nil)
	msg, err := app.addPhone(relay.URL())
	if err != nil || !strings.Contains(msg, "iPhone da Ana voltou a receber") {
		t.Fatalf("%q %v", msg, err)
	}
	cfg := setConfig(t, app, nil)
	if len(cfg.Phones) != 1 || string(cfg.Phones[0].Passkey.ID) != string(before.Passkey.ID) || !strings.Contains(string(cfg.Phones[0].Subscription), "-de-novo") {
		t.Fatalf("%+v", cfg.Phones)
	}
	events, _ := audit.ReadAll(app.auditPath())
	last := events[len(events)-1]
	if last.Type != "config" || last.Fields["phone_relinked"] != "iPhone da Ana" {
		t.Fatalf("auditoria: %+v", last)
	}

	// Another relay (T291, doc 06 §49.1): the same phone reads the QR of the new
	// one, and that is the approval, even with the old relay down (T294: a
	// phone paired before comes to have a key).
	setConfig(t, app, func(c *keystore.Config) { c.PhoneRelay, c.Phones[0].Key = "https://127.0.0.1:1", nil })
	app.OpenBrowser = pairPages(t, ph.Relink, nil)
	if _, err := app.addPhone(relay.URL()); err != nil {
		t.Fatal(err)
	}
	if cfg = setConfig(t, app, nil); cfg.PhoneRelay != relay.URL() || !bytes.Equal(cfg.Phones[0].Key, ph.Key) || len(ph.Key) != phone.KeySize {
		t.Fatalf("troca de retransmissor: %+v", cfg)
	}
	// One that does not work is refused before the QR (T297).
	app.OpenBrowser = func(string) error { t.Error("abriu o QR sem retransmissor"); return nil }
	if _, err := app.addPhone("https://127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "não respondeu") {
		t.Fatal(err)
	}

	// Removed while the QR was open: it does not come back.
	setConfig(t, app, func(c *keystore.Config) { c.Phones[0].Passkey.ID = []byte("outro") })
	if err := app.relinkPhone(before, cfg.PasskeyUser, relay.URL()); err == nil {
		t.Fatal("um celular removido não pode voltar sozinho")
	}
}

// T273 (doc 06 §45, R52): a new phone is saved only after the approval: the
// recovery key of the setup, or the old phone. Refused, nothing is saved.
// A recovery key that changed without an approval ("recovery create
// --force") is not offered.
func TestT273NewPhoneNeedsProof(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	old, neu := phonetest.New(relay, "iPhone da Ana"), phonetest.New(relay, "Pixel")
	app := phoneOnly(t, relay, old)
	dev, _ := keystore.Load(app.devicePath())
	file := filepath.Join(t.TempDir(), "recuperacao-envguard.txt")
	if _, err := app.writeRecovery(dev, file); err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	app.PhoneSend = func(context.Context, []byte, *webpush.Subscription, keystore.Phone) error { return nil } // the old phone is lost

	app.OpenBrowser = pairPages(t, neu.Pair, func(u, _, csrf string) {
		if list, _ := httpBody(noFollow().Get(u + "?metodo=lista")); strings.Contains(list, "Chave de recuperação") {
			t.Error("uma chave trocada sem aprovação não pode aprovar um celular")
		}
		httpBody(noFollow().PostForm(u+"/deny", url.Values{"csrf": {csrf}}))
	})
	if _, err := app.addPhone(relay.URL()); err == nil {
		t.Fatal("negado deveria falhar")
	}
	if n := len(setConfig(t, app, nil).Phones); n != 1 {
		t.Fatalf("um celular negado foi salvo (%d)", n)
	}

	setConfig(t, app, func(c *keystore.Config) { c.RecoveryTrusted = c.RecoveryRecipient })
	app.OpenBrowser = pairPages(t, neu.Pair, func(u, _, csrf string) {
		list, _ := httpBody(noFollow().Get(u + "?metodo=lista"))
		if !strings.Contains(list, "Chave de recuperação") || !strings.Contains(list, "Aprovar o celular Pixel") {
			t.Errorf("lista: %s", list)
		}
		other, _ := age.GenerateX25519Identity()
		if p, _ := httpBody(noFollow().PostForm(u+"/approve", url.Values{"csrf": {csrf}, "recuperacao": {other.String()}})); !strings.Contains(p, "Esta não é a chave de recuperação") {
			t.Errorf("outra chave: %s", p)
		}
		httpBody(noFollow().PostForm(u+"/approve", url.Values{"csrf": {csrf}, "recuperacao": {string(key)}}))
	})
	if msg, err := app.addPhone(relay.URL()); err != nil || !strings.Contains(msg, "Pixel") {
		t.Fatalf("%q %v", msg, err)
	}
	if ps := setConfig(t, app, nil).Phones; len(ps) != 2 || ps[1].Name != "Pixel" {
		t.Fatalf("%+v", ps)
	}
	raw, _ := os.ReadFile(app.auditPath())
	if !strings.Contains(string(raw), `"recuperacao"`) || strings.Contains(string(raw), "AGE-SECRET-KEY") {
		t.Fatalf("auditoria: %s", raw)
	}

	// The old phone, working, approves the new one.
	app.PhoneSend = old.Sender(nil)
	third := phonetest.New(relay, "Galaxy")
	app.OpenBrowser = pairPages(t, third.Pair, func(u, _, _ string) {
		for i := 0; i < 400; i++ {
			if st, _ := httpBody(noFollow().Get(u + "/estado")); strings.Contains(st, `"decisao"`) || strings.HasPrefix(st, "erro") {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	if _, err := app.addPhone(relay.URL()); err != nil {
		t.Fatal(err)
	}
	if n := len(setConfig(t, app, nil).Phones); n != 3 {
		t.Fatalf("celulares: %d", n)
	}
}
