package cli

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone/phonetest"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

var pairCodeRE = regexp.MustCompile(`<span class="codigo" id="codigo">[^<]* ([0-9A-Z]{4}-[0-9A-Z]{4})</span>`)

// pairByPage plays the person: the code on the approval page, then the
// phone with the code of the QR page, until the page says it paired.
func pairByPage(t *testing.T, ph *phonetest.Phone, code string) func(string) error {
	return func(u string) error {
		go func() {
			c := noFollow()
			page, _ := httpBody(c.Get(u))
			m := csrfRE.FindStringSubmatch(page)
			if m == nil {
				t.Errorf("página sem csrf: %s", page)
				return
			}
			_, resp := httpBody(c.PostForm(u+"/approve", url.Values{"csrf": {m[1]}, "code": {code}}))
			pu, _ := url.Parse(u)
			origin := "http://" + pu.Host
			next := resp.Header.Get("Location")
			qr, _ := httpBody(c.Get(origin + next))
			k := pairCodeRE.FindStringSubmatch(qr)
			if k == nil || !strings.Contains(qr, `<svg class="qr"`) {
				t.Errorf("página do QR: %s", qr)
				return
			}
			if err := ph.Pair(k[1]); err != nil {
				t.Error(err)
				return
			}
			for i := 0; i < 400; i++ {
				st, _ := httpBody(c.Get(origin + strings.TrimSuffix(next, "/") + "/estado"))
				if strings.Contains(st, `"pareado"`) {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Error("a página não disse que o celular pareou")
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
	if err := app.addPhone(relay.URL()); err != nil {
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
	if shortRelay("https://envguard-retransmissor.ana.workers.dev") != "ana" {
		t.Fatal("o retransmissor aparece pelo subdomínio")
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
	if err := app.addPhone(relay.URL()); err != nil {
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
