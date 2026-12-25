package setup

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/phone/phonetest"
)

// T239 (doc 06 §40.3): the phone comes first and recommended; choosing it,
// the setup asks for the relay, shows the QR, pairs without a previous
// approval (it is the first configuration) and saves the phone as the
// method; then it goes on to the next step by itself.
func TestT239SetupWithPhone(t *testing.T) {
	relay := phonetest.NewRelay()
	defer relay.Close()
	ph := phonetest.New(relay, "iPhone da Ana")
	srv := &Server{Hostname: "NOTE-ANA", Phone: &PhoneSetup{HTTP: relay.Client(), Page: "-", Computer: "NOTE-ANA · Windows", Poll: 10 * time.Millisecond}}
	res, err := run(t, srv, func(h *harness) {
		page := h.get()
		c, a := strings.Index(page, `value="celular" checked`), strings.Index(page, `value="totp"`)
		if c < 0 || a < 0 || c > a || strings.Count(page, "Recomendado") != 1 || strings.Index(page, "Recomendado") > a {
			t.Error("o celular deveria vir primeiro, marcado e com o único Recomendado")
		}
		if strings.Contains(page, "app do seu celular") {
			t.Error("o app autenticador não é o app do celular")
		}
		h.post("choose", url.Values{"method": {"celular"}})
		page = h.get()
		if !strings.Contains(page, phone.RelayGuideURL) || !strings.Contains(page, `name="retransmissor"`) {
			t.Fatal("o passo do celular pede o retransmissor, com a documentação")
		}
		if _, p := h.post("celular", url.Values{"retransmissor": {"http://inseguro"}}); !strings.Contains(p, "Confira o retransmissor") {
			t.Error("retransmissor inválido não avisou")
		}
		_, page = h.post("celular", url.Values{"retransmissor": {relay.URL()}})
		m := regexp.MustCompile(`<b id="codigo">(?:[^<]* )?([0-9A-Z-]{24})</b>`).FindStringSubmatch(page)
		if m == nil || !strings.Contains(page, `<svg class="qr" id="qr"`) || !strings.Contains(page, "O QR se renova sozinho") {
			t.Fatal("sem o QR e o código: " + page)
		}
		if err := ph.Pair(m[1]); err != nil {
			t.Fatal(err)
		}
		for i := 0; ; i++ {
			req, _ := http.NewRequest(http.MethodGet, h.page+"/celular/estado", nil)
			req.Header.Set("X-EnvGuard", "fetch")
			resp, err := h.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var st phoneState
			_ = json.NewDecoder(resp.Body).Decode(&st)
			resp.Body.Close()
			if st.Name != "" {
				if st.Back != strings.TrimPrefix(h.page, "http://"+resp.Request.URL.Host) {
					t.Errorf("a página volta ao setup: %q", st.Back)
				}
				break
			}
			if i > 200 {
				t.Fatal("o celular não pareou")
			}
			time.Sleep(20 * time.Millisecond)
		}
		if page = h.get(); !strings.Contains(page, "Último passo") {
			t.Error("depois de parear, o setup segue para o próximo passo")
		}
		if c := h.saved; c == nil || c.Method != keystore.MethodPhone || len(c.Phones) != 1 || c.Phones[0].Name != "iPhone da Ana" ||
			c.PhoneRelay != relay.URL() || len(c.PasskeyUser) == 0 || c.DefaultMethod != keystore.DefaultPhone || c.TOTPSecret != "" {
			t.Errorf("configuração salva: %+v", c)
		}
		h.post("recovery", url.Values{"action": {"finish"}, "nome": {"NOTE-ANA"}})
	})
	if err != nil || res.Method != keystore.MethodPhone {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

// Without the phone offered (old callers), the app is still the
// recommended one; the phone's endpoints answer nothing useful.
func TestSetupPhoneStateWithoutPairing(t *testing.T) {
	_, err := run(t, &Server{}, func(h *harness) {
		if strings.Contains(h.get(), `value="celular"`) {
			t.Error("sem PhoneSetup, sem a opção do celular")
		}
		if _, p := h.post("choose", url.Values{"method": {"celular"}}); !strings.Contains(p, "Escolha uma das opções") {
			t.Error("celular sem PhoneSetup não pode ser escolhido")
		}
		h.post("cancel", nil)
	})
	if !IsCanceled(err) {
		t.Fatal(err)
	}
}

// A worker that answers 404 is not the relay of the guide (the author used
// the worker of the spike in the test of the rc.17): the setup says so
// instead of "não respondeu".
func TestSetupPhoneWrongWorker(t *testing.T) {
	srv404 := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv404.Close()
	srv := &Server{Hostname: "NOTE-ANA", Phone: &PhoneSetup{HTTP: srv404.Client(), Page: "-", Poll: 10 * time.Millisecond}}
	_, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"celular"}})
		if _, p := h.post("celular", url.Values{"retransmissor": {srv404.URL}}); !strings.Contains(p, "não é o retransmissor do EnvGuard") {
			t.Errorf("worker errado: %s", p)
		}
		h.post("cancel", nil)
	})
	if !IsCanceled(err) {
		t.Fatal(err)
	}
}

// T291 (doc 06 §49.1): with the common relay, choosing the phone goes
// straight to the QR, without an address; Usar o meu retransmissor takes
// another one, tested before the QR; the way back to the common is there.
func TestT291CommonRelay(t *testing.T) {
	common, own := phonetest.NewRelay(), phonetest.NewRelay()
	defer common.Close()
	defer own.Close()
	phone.CommonRelay = common.URL()
	defer func() { phone.CommonRelay = "" }()
	save := func(name, page string) {
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, name), []byte(page), 0o600)
		}
	}
	ph := phonetest.New(common, "iPhone da Ana")
	srv := &Server{Hostname: "NOTE-ANA", Phone: &PhoneSetup{HTTP: common.Client(), Page: "-", Computer: "NOTE-ANA", Poll: 10 * time.Millisecond}}
	code := regexp.MustCompile(`<b id="codigo">([0-9A-Z-]{24})</b>`)
	_, err := run(t, srv, func(h *harness) {
		_, page := h.post("choose", url.Values{"method": {"celular"}})
		save("49-qr.html", page)
		if !code.MatchString(page) || strings.Contains(page, common.URL()) || !strings.Contains(page, "Usar o meu retransmissor") {
			t.Fatal("o celular deveria ir direto ao QR: " + page)
		}
		_, page = h.post("celular/meu", nil)
		save("49-meu.html", page)
		if !strings.Contains(page, `name="retransmissor"`) || !strings.Contains(page, phone.RelayGuideURL) || !strings.Contains(page, "Usar o do EnvGuard") {
			t.Fatal("sem o endereço do próprio: " + page)
		}
		_, page = h.post("celular", url.Values{"retransmissor": {"https://127.0.0.1:1"}})
		save("49-falha.html", page)
		if !strings.Contains(page, "127.0.0.1:1 não respondeu") {
			t.Fatal("o teste do endereço não disse a causa")
		}
		if _, page = h.post("celular", url.Values{"retransmissor": {own.URL()}}); !strings.Contains(page, own.URL()+" ") || strings.Contains(page, "Usar o meu retransmissor") {
			t.Fatal("o QR do próprio: " + page)
		}
		h.post("back", nil)
		_, page = h.post("celular", nil) // Usar o do EnvGuard
		if !code.MatchString(page) {
			t.Fatal("de volta ao do EnvGuard: " + page)
		}
		if _, page = h.post("back", nil); !strings.Contains(page, `value="celular"`) {
			t.Fatal("Voltar do QR comum vai à escolha")
		}
		_, page = h.post("choose", url.Values{"method": {"celular"}})
		if err := ph.Pair(code.FindStringSubmatch(page)[1]); err != nil {
			t.Fatal(err)
		}
		for i := 0; !strings.Contains(h.get(), "Último passo"); i++ {
			if i > 200 {
				t.Fatal("o celular não pareou")
			}
			time.Sleep(20 * time.Millisecond)
		}
		if c := h.saved; c == nil || c.PhoneRelay != common.URL() || len(c.Phones) != 1 || len(c.Phones[0].Key) != phone.KeySize {
			t.Fatalf("configuração salva: %+v", c)
		}
		h.post("recovery", url.Values{"action": {"finish"}, "nome": {"NOTE-ANA"}})
	})
	if err != nil {
		t.Fatal(err)
	}
}
