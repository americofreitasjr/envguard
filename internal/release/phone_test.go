package release

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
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

// T234 at the level of the page: the QR page shows the code of the relay,
// the phone pairs, the page says so and the phone is saved; a relay that
// does not answer stops the continuation with the reason.
func TestT234PairPhonePage(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "Pixel")
	var saved []keystore.Phone
	cont := PairPhone(PhonePairing{
		Relay: relay.URL(), UserID: pkUser, Computer: "NOTE-ANA", HTTP: relay.Client(),
		Poll: 10 * time.Millisecond, Back: func() string { return "http://127.0.0.1:47713/configuracao" },
		Save: func(p keystore.Phone) error { saved = append(saved, p); return nil },
	})
	mux := http.NewServeMux()
	mount := func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/x"+p, h) }
	path, done, err := cont(context.Background(), &Grant{}, mount, "/e/x")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	page := bodyString(t, mustGet(t, srv.Client(), srv.URL+path, http.StatusOK))
	m := regexp.MustCompile(`<span class="codigo" id="codigo">[^<]* ([0-9A-Z]{4}-[0-9A-Z]{4})</span>`).FindStringSubmatch(page)
	if m == nil || !strings.Contains(page, `data-eg="parear-celular"`) || !strings.Contains(page, `<svg class="qr"`) {
		t.Fatalf("página do QR:\n%s", page)
	}
	if err := ph.Pair(m[1]); err != nil {
		t.Fatal(err)
	}
	var st struct {
		Waiting bool   `json:"esperando"`
		Name    string `json:"pareado"`
		Back    string `json:"volta"`
	}
	for i := 0; i < 300 && st.Name == ""; i++ {
		resp := mustGet(t, srv.Client(), srv.URL+"/e/x/estado", http.StatusOK)
		_ = json.NewDecoder(resp.Body).Decode(&st)
		drain(resp)
		time.Sleep(10 * time.Millisecond)
	}
	if st.Name != "Pixel" || st.Back == "" || <-done != nil || len(saved) != 1 || saved[0].Passkey.Kind != keystore.PasskeyPhoneApp {
		t.Fatalf("pareamento: %+v %+v", st, saved)
	}

	relay.Close()
	if _, _, err := PairPhone(PhonePairing{Relay: relay.URL(), UserID: pkUser, HTTP: relay.Client()})(context.Background(), &Grant{}, mount, "/e/y"); err == nil || !strings.Contains(err.Error(), "retransmissor") {
		t.Fatalf("retransmissor fora do ar: %v", err)
	}
}

// T235 by PhoneAsk: the phone signs the request hash; another request's
// approval would not check (covered in internal/phone).
func TestT235PhoneAsk(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "Pixel")
	var cfg keystore.Config
	cont := PairPhone(PhonePairing{Relay: relay.URL(), UserID: pkUser, HTTP: relay.Client(), Poll: 10 * time.Millisecond,
		Save: func(p keystore.Phone) error { cfg.Phones = append(cfg.Phones, p); return nil }})
	mux := http.NewServeMux()
	path, done, err := cont(context.Background(), &Grant{}, func(p string, h http.HandlerFunc) { mux.HandleFunc("/e/z"+p, h) }, "/e/z")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	page := bodyString(t, mustGet(t, srv.Client(), srv.URL+path, http.StatusOK))
	code := regexp.MustCompile(`([0-9A-Z]{4}-[0-9A-Z]{4})</span>`).FindStringSubmatch(page)[1]
	if err := ph.Pair(code); err != nil || <-done != nil {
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
