package release

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/phone/phonetest"
	"github.com/americofreitasjr/envguard/internal/request"
)

// phoneStatus asks …/estado like the page does, until there is a decision.
func phoneStatus(t *testing.T, c *http.Client, pageURL string) decision {
	t.Helper()
	for i := 0; i < 200; i++ {
		var s struct {
			Waiting  bool      `json:"esperando"`
			Decision *decision `json:"decisao"`
		}
		resp := mustGet(t, c, pageURL+"/estado", http.StatusOK)
		_ = json.NewDecoder(resp.Body).Decode(&s)
		drain(resp)
		if s.Decision != nil {
			return *s.Decision
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a página não recebeu a decisão do celular")
	return decision{}
}

func releasePhone(t *testing.T, cfg keystore.Config, ask PhoneAsker, action func(t *testing.T, pageURL string)) (*Grant, error) {
	t.Helper()
	cfg.TimeoutSec = 5
	cfg.Phones = []keystore.Phone{{Name: "iPhone da Ana"}}
	done := make(chan struct{})
	o := &Passkey{
		Config: cfg, UserID: pkUser, Out: &strings.Builder{}, Phone: ask,
		Now:      func() time.Time { return totpNow },
		LastStep: func() int64 { return 0 },
		OpenBrowser: func(u string) error {
			go func() { defer close(done); action(t, u) }()
			return nil
		},
	}
	req := &request.Request{ID: "cel", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Project: "loja-api", Tag: "dev"}
	g, err := o.Release(context.Background(), req)
	<-done
	return g, err
}

// T236: the phone approves or denies on the page of the computer; the page
// shows the phone as its method and follows the decision.
func TestT236PhoneOnApprovalPage(t *testing.T) {
	approve := func(ctx context.Context, req *request.Request, expires time.Time) (*Grant, error) {
		if op, project := phoneQuestion(req); op != "Liberar os segredos?" || project != "loja-api" {
			t.Errorf("celular mostra %q %q", op, project)
		}
		time.Sleep(50 * time.Millisecond)
		return &Grant{Method: keystore.MethodPasskey, PasskeyKind: keystore.PasskeyPhoneApp, PasskeyName: "iPhone da Ana"}, nil
	}
	g, err := releasePhone(t, keystore.Config{}, approve, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if !strings.Contains(page, "Aviso enviado para iPhone da Ana") || !strings.Contains(page, `data-estado="/a/`) {
			t.Errorf("a página deveria mostrar o celular:\n%s", page)
		}
		if strings.Contains(page, "Autorizar com Google") {
			t.Error("sem login, a página não oferece o Google")
		}
		if d := phoneStatus(t, c, u); d.Result != "autorizado" {
			t.Errorf("decisão: %+v", d)
		}
	})
	if err != nil || g.PasskeyKind != keystore.PasskeyPhoneApp || g.PasskeyName != "iPhone da Ana" || g.Nonce == "" {
		t.Fatalf("%+v %v", g, err)
	}

	deny := func(context.Context, *request.Request, time.Time) (*Grant, error) { return nil, nil }
	_, err = releasePhone(t, keystore.Config{}, deny, func(t *testing.T, u string) {
		if d := phoneStatus(t, noRedirectClient(), u); d.Result != "negado" {
			t.Errorf("decisão: %+v", d)
		}
	})
	var de *DenyError
	if !errors.As(err, &de) || de.Reason != ReasonPhone {
		t.Fatalf("Não fui eu: %v", err)
	}
}

// T236: with a passkey of this computer as the main method, the phone is
// called only when the person picks it in "Usar outro método"; a phone that
// fails leaves the page to the other methods.
func TestT236PhoneOnlyWhenChosen(t *testing.T) {
	a := passkeytest.New()
	cfg := keystore.Config{Passkeys: []keystore.Passkey{registerTest(t, a, keystore.PasskeyComputer, "Notebook")}}
	var calls atomic.Int32
	failing := func(ctx context.Context, _ *request.Request, _ time.Time) (*Grant, error) {
		calls.Add(1)
		return nil, errors.New("o aviso não chegou a nenhum celular")
	}
	g, err := releasePhone(t, cfg, failing, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if calls.Load() != 0 {
			t.Error("o celular não deveria ser chamado com a passkey como padrão")
		}
		list := bodyString(t, mustGet(t, c, u+"?metodo=lista", http.StatusOK))
		if !strings.Contains(list, "?metodo=celular") {
			t.Error("a lista deveria oferecer o celular")
		}
		bodyString(t, mustGet(t, c, u+"?metodo=celular", http.StatusOK))
		for i := 0; i < 100 && calls.Load() == 0; i++ {
			time.Sleep(5 * time.Millisecond)
		}
		if calls.Load() != 1 {
			t.Errorf("o celular deveria ser chamado uma vez, foi %d", calls.Load())
		}
		var btn pkButton
		for _, b := range pageButtons(page) {
			if b.main {
				btn = b
			}
		}
		postPasskey(t, c, u, extractCSRF(t, page), a.Get(btn.options, origin(t, u)))
	})
	if err != nil || g.PasskeyKind != keystore.PasskeyComputer {
		t.Fatalf("%+v %v", g, err)
	}
}

var codeRE = regexp.MustCompile(`<span class="codigo" id="codigo">(?:[^<]* )?([0-9A-Z-]{24})</span>`)

// pairPage runs the QR page and plays the person: act gets the page and its
// address.
func pairPage(t *testing.T, pp PhonePairing, act func(page, u string)) error {
	t.Helper()
	acted := make(chan struct{})
	pp.UserID, pp.Computer, pp.Out, pp.Poll = pkUser, "NOTE-ANA", &strings.Builder{}, 10*time.Millisecond
	pp.OpenBrowser = func(u string) error {
		go func() { defer close(acted); act(bodyString(t, mustGet(t, http.DefaultClient, u, http.StatusOK)), u) }()
		return nil
	}
	err := pp.Run(context.Background())
	<-acted
	return err
}

func pairStatus(t *testing.T, u string) pairState {
	t.Helper()
	var st pairState
	for i := 0; i < 300; i++ {
		resp := mustGet(t, http.DefaultClient, u+"/estado", http.StatusOK)
		_ = json.NewDecoder(resp.Body).Decode(&st)
		drain(resp)
		if !st.Waiting {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("a página não recebeu o resultado")
	return st
}

// T269 (doc 06 §45) at the level of the page: the QR shows at once; the
// phone answers and the page goes on, saying when an approval is still
// needed; Cancelar ends it and nothing is saved; a relay that does not
// answer says why.
func TestT269PairPhonePage(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "Pixel")
	home := "http://127.0.0.1:47713/configuracao"
	var saved []keystore.Phone
	pp := PhonePairing{Relay: relay.URL(), HTTP: relay.Client(), Back: func(string) string { return home },
		Save: func(p *phone.Paired) error { p.Later = true; saved = append(saved, p.Phone); return nil }}
	err := pairPage(t, pp, func(page, u string) {
		m := codeRE.FindStringSubmatch(page)
		if m == nil || !strings.Contains(page, `data-eg="parear-celular"`) || !strings.Contains(page, `<svg class="qr"`) || strings.Contains(page, "Aprovado") {
			t.Errorf("página do QR:\n%s", page)
			return
		}
		if err := ph.Pair(m[1]); err != nil {
			t.Error(err)
		}
		if st := pairStatus(t, u); st.Name != "Pixel" || !st.Confirm || st.Back != home {
			t.Errorf("estado: %+v", st)
		}
	})
	if err != nil || len(saved) != 1 || saved[0].Passkey.Kind != keystore.PasskeyPhoneApp {
		t.Fatalf("pareamento: %v %+v", err, saved)
	}

	// The same phone again: the page names it and needs nothing else.
	pp.Phones, saved = saved, nil
	pp.Save = func(p *phone.Paired) error { saved = append(saved, p.Phone); return nil }
	if err := pairPage(t, pp, func(page, u string) {
		if !strings.Contains(page, "já pareado (Pixel)") {
			t.Errorf("página sem o celular pareado:\n%s", page)
		}
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, "parear-qr.html"), []byte(strings.ReplaceAll(page, "Pixel", "iPhone da Ana")), 0o600)
		}
		if err := ph.Relink(codeRE.FindStringSubmatch(page)[1]); err != nil {
			t.Error(err)
		}
		if st := pairStatus(t, u); st.Name != "Pixel" || st.Confirm {
			t.Errorf("estado: %+v", st)
		}
	}); err != nil || len(saved) != 1 {
		t.Fatalf("religar: %v %+v", err, saved)
	}

	pp.Save = func(*phone.Paired) error { t.Error("nada a salvar"); return nil }
	// Step 1 of Perdi o celular (doc 06 §46.1): the known phones are not named.
	lost := pp
	lost.Phones, lost.Lost = nil, true
	if err := pairPage(t, lost, func(page, u string) {
		if !strings.Contains(page, "Passo 1 de 2") || !strings.Contains(page, "Leia o QR com o celular") || !strings.Contains(page, "data-perdi") {
			t.Errorf("passo 1:\n%s", page)
		}
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, "perdi-qr.html"), []byte(page), 0o600)
		}
		m := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(page)
		if resp, err := http.PostForm(u+"/cancelar", url.Values{"csrf": {m[1]}}); err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("cancelar: %+v %v", resp, err)
		}
	}); !errors.Is(err, ErrPairingCanceled) {
		t.Fatalf("cancelar o passo 1: %v", err)
	}

	if err := pairPage(t, pp, func(page, u string) {
		m := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(page)
		if resp, err := http.PostForm(u+"/cancelar", url.Values{"csrf": {"errado"}}); err != nil || resp.StatusCode != http.StatusForbidden {
			t.Errorf("cancelar sem o csrf: %+v %v", resp, err)
		}
		if resp, err := http.PostForm(u+"/cancelar", url.Values{"csrf": {m[1]}}); err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("cancelar: %+v %v", resp, err)
		}
	}); !errors.Is(err, ErrPairingCanceled) {
		t.Fatalf("cancelar: %v", err)
	}

	relay.Close()
	if err := pp.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "retransmissor") {
		t.Fatalf("retransmissor fora do ar: %v", err)
	}
}

// T272 (doc 06 §45): the recovery key is a method only where Recovery is
// set; a wrong key counts as an attempt, the third one denies, and the right
// one approves. The key never comes back in the page.
func TestT272RecoveryKeyOnPage(t *testing.T) {
	const wrong, right = "AGE-SECRET-KEY-1ERRADA", "AGE-SECRET-KEY-1CERTA"
	ask := func(ctx context.Context, _ *request.Request, _ time.Time) (*Grant, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	run := func(recovery func([]byte) error, act func(u, page, csrf string)) (*Grant, error) {
		o := &Passkey{Config: keystore.Config{Method: keystore.MethodPhone, TimeoutSec: 5, Phones: []keystore.Phone{{Name: "iPhone da Ana"}}},
			UserID: pkUser, Out: &strings.Builder{}, Phone: ask, Recovery: recovery}
		done := make(chan struct{})
		o.OpenBrowser = func(u string) error {
			go func() {
				defer close(done)
				page := bodyString(t, mustGet(t, http.DefaultClient, u+"?metodo=lista", http.StatusOK))
				act(u, page, regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(page)[1])
			}()
			return nil
		}
		g, err := o.Release(context.Background(), &request.Request{ID: "r", Op: "phone-add", Argv: []string{"celular", "parear", "https://r", "Pixel", "aa"}})
		<-done
		return g, err
	}
	post := func(u, csrf, key string) string {
		resp, err := http.PostForm(u+"/approve", url.Values{"csrf": {csrf}, "recuperacao": {key}})
		if err != nil {
			t.Error(err)
			return ""
		}
		b := bodyString(t, resp)
		if strings.Contains(b, key) {
			t.Errorf("a página repete a chave:\n%s", b)
		}
		return b
	}
	is := func(p []byte) error {
		if string(p) != right {
			return errors.New("Esta não é a chave de recuperação.")
		}
		return nil
	}
	g, err := run(is, func(u, page, csrf string) {
		if d := os.Getenv("EG_TELAS"); d != "" {
			key := bodyString(t, mustGet(t, http.DefaultClient, u+"?metodo=chave-recuperacao", http.StatusOK))
			_ = os.WriteFile(filepath.Join(d, "parear-chave.html"), []byte(key), 0o600)
		}
		if !strings.Contains(page, "Chave de recuperação") || !strings.Contains(page, "Aprovar o celular Pixel") {
			t.Errorf("lista:\n%s", page)
		}
		if b := post(u, csrf, wrong); !strings.Contains(b, "Esta não é a chave de recuperação") || !strings.Contains(b, `id="recuperacao"`) || !strings.Contains(b, "2 tentativas") {
			t.Errorf("chave errada:\n%s", b)
		}
		post(u, csrf, right)
	})
	if err != nil || g.Method != MethodRecovery || g.AuditFields()["method"] != MethodRecovery {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := run(is, func(u, _, csrf string) {
		for i := 0; i < 3; i++ {
			post(u, csrf, wrong)
		}
	}); !errors.Is(err, ErrDenied) {
		t.Fatalf("três erradas: %v", err)
	}
	if g, err := run(nil, func(u, page, csrf string) {
		if strings.Contains(page, "Chave de recuperação") {
			t.Error("sem Recovery, a chave não é um método")
		}
		for i := 0; i < 3; i++ {
			post(u, csrf, right)
		}
		_, _ = http.PostForm(u+"/deny", url.Values{"csrf": {csrf}})
	}); err == nil {
		t.Fatalf("aprovou sem Recovery: %+v", g)
	}
}

// T235 by PhoneAsk: the phone signs the request hash; another request's
// approval would not check (covered in internal/phone).
func TestT235PhoneAsk(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "Pixel")
	var cfg keystore.Config
	if err := pairPage(t, PhonePairing{Relay: relay.URL(), HTTP: relay.Client(),
		Save: func(p *phone.Paired) error { cfg.Phones = append(cfg.Phones, p.Phone); return nil }}, func(page, _ string) {
		if err := ph.Pair(codeRE.FindStringSubmatch(page)[1]); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	cfg.PhoneRelay, cfg.PasskeyUser = relay.URL(), pkUser
	seen := make(chan phonetest.Notice, 1)
	req := &request.Request{ID: "x", Op: "edit", Project: "loja-api"}
	g, err := PhoneAsk(cfg, ph.Sender(seen), relay.Client(), 10*time.Millisecond)(context.Background(), req, time.Now().Add(5*time.Second))
	if err != nil || g == nil || g.PasskeyName != "Pixel" {
		t.Fatalf("%+v %v", g, err)
	}
	if n := <-seen; n.Op != "Abrir os segredos no editor?" || n.Project != "loja-api" || n.Computer == "" {
		t.Fatalf("aviso: %+v", n)
	}
	if op, project := phoneQuestion(&request.Request{Op: "delete", Files: []request.FileRef{{}}}); op != "Excluir 1 arquivo?" || project != "" {
		t.Fatalf("outra operação: %q %q", op, project)
	}
	ph.Deny = true
	if g, err := PhoneAsk(cfg, ph.Sender(nil), relay.Client(), 10*time.Millisecond)(context.Background(), req, time.Now().Add(5*time.Second)); err != nil || g != nil {
		t.Fatalf("Não fui eu: %+v %v", g, err)
	}
	if _, err := PhoneAsk(cfg, ph.Sender(nil), relay.Client(), 10*time.Millisecond)(context.Background(), &request.Request{ID: "y"}, time.Now().Add(-time.Second)); err == nil {
		t.Fatal("pedido vencido não pode aprovar")
	}
}

// T296 (doc 06 §49.3): the relay stopped; the page says it, also when it was
// already open, and the other methods stay at hand.
func TestT296PageSaysRelayDown(t *testing.T) {
	ask := func(ctx context.Context, _ *request.Request, _ time.Time) (*Grant, error) {
		ctx.Value(relayDownKey{}).(func(error))(errors.New("O retransmissor do EnvGuard não respondeu."))
		<-ctx.Done()
		return nil, ctx.Err()
	}
	_, err := releasePhone(t, keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: "JBSWY3DPEHPK3PXP", DefaultMethod: keystore.DefaultPhone}, ask, func(t *testing.T, u string) {
		c := noRedirectClient()
		var status string
		for i := 0; i < 200 && !strings.Contains(status, "não respondeu"); i++ {
			status = bodyString(t, mustGet(t, c, u+"/estado", http.StatusOK))
			time.Sleep(5 * time.Millisecond)
		}
		if !strings.Contains(status, `"aviso":"O retransmissor do EnvGuard não respondeu. Use outro método`) || !strings.Contains(status, `"esperando":true`) {
			t.Errorf("estado: %s", status)
		}
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if !strings.Contains(page, `id="err">O retransmissor do EnvGuard não respondeu.`) || !strings.Contains(page, "?metodo=lista") {
			t.Errorf("página:\n%s", page)
		}
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, "49-parado.html"), []byte(page), 0o600)
		}
		csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(page)[1]
		resp, err := c.PostForm(u+"/deny", url.Values{"csrf": {csrf}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	})
	var de *DenyError
	if !errors.As(err, &de) {
		t.Fatal(err)
	}
}
