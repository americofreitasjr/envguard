package setup

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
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
		if !strings.Contains(page, "envguard-retransmissor") || !strings.Contains(page, `name="retransmissor"`) {
			t.Fatal("o passo do celular pede o retransmissor, com o guia")
		}
		if _, p := h.post("celular", url.Values{"retransmissor": {"http://inseguro"}}); !strings.Contains(p, "Confira o retransmissor") {
			t.Error("retransmissor inválido não avisou")
		}
		_, page = h.post("celular", url.Values{"retransmissor": {relay.URL()}})
		m := regexp.MustCompile(`<b id="codigo">[^<]* ([0-9A-Z]{4}-[0-9A-Z]{4})</b>`).FindStringSubmatch(page)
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
