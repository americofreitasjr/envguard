package homepage

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// T412 (doc 06 §63.1): the options go from the form to the program and back,
// also when something fails; behind another server the identity comes after
// an approval; and the server in the way is recorded first, coming back to
// the one that needs it.
func TestT412SSHOptionsPages(t *testing.T) {
	s, _, _ := setup(t)
	s.Timeout = 30 * time.Minute
	view := sshDemo()
	view.Keys[0].Servers[0].Options = SSHOptions{Via: "s3", Ports: []SSHPort{{"5433", "10.0.0.8:5432"}}, Socks: 1080}
	view.Keys[0].Servers[0].ViaName = "vps"
	view.Suggest = []SSHSuggestion{
		{Name: "banco", Addr: "10.0.0.8", User: "ana", Port: 22, NeedsJump: "bastion", Options: SSHOptions{Ports: []SSHPort{{"5433", "10.0.0.8:5432"}}, Alive: 30}},
		{Name: "bastion", Addr: "bastion.exemplo.com", User: "ana", Port: 22, Key: "id_rsa"},
	}
	var saved, asked []SSHForm
	fail := errors.New("")
	s.SSH = &SSHActions{
		View: func() SSHView { return view },
		CheckServer: func(f SSHForm) (SSHCheck, error) {
			if f.Options.Via != "" {
				return SSHCheck{SSHForm: f, Ask: true}, nil
			}
			f.HostKey = "ssh-ed25519 AAAAidentificacao"
			return SSHCheck{SSHForm: f, Fingerprint: "SHA256:Lida", Same: f.ID != ""}, nil
		},
		CheckHost: func(id string) (SSHCheck, error) { return SSHCheck{SSHForm: SSHForm{ID: id}, Ask: true}, nil },
		ReadHost: func(_ *Window, f SSHForm) (SSHCheck, string, error) {
			asked = append(asked, f)
			if fail.Error() != "" {
				return SSHCheck{}, "", fail
			}
			if f.Addr == "" {
				return SSHCheck{SSHForm: SSHForm{ID: f.ID, Key: "k1", Name: "servidor-prod"}, Fingerprint: "SHA256:Salva", Saved: true}, "", nil
			}
			f.HostKey = "ssh-ed25519 AAAAlida"
			return SSHCheck{SSHForm: f, Fingerprint: "SHA256:PeloCaminho"}, "", nil
		},
		SaveServer: func(f SSHForm) (string, error) { saved = append(saved, f); return "Servidor salvo.", nil },
	}
	u, stop := serve(t, s)
	defer stop()
	get := func(q string, want ...string) string {
		t.Helper()
		b, _ := do(t, http.MethodGet, u+"/ssh"+q, http.StatusOK)
		for _, w := range want {
			if !strings.Contains(b, w) {
				t.Errorf("%s sem %q", q, w)
			}
		}
		return b
	}
	// For the manual, before one breaks.
	shot69("uc57-lista", get(""))
	shot69("uc57-opcoes", get("?editar=s1"))
	shot69("uc57-caminho", get("?servidor=k1&sugestao=banco"))
	view.Keys[0].Servers[1].Broken = "O servidor por onde passa não está mais na lista."
	list := get("", "por vps", "porta 5433", "proxy 1080", "envguard ssh --tunel servidor-prod", "não está mais na lista")
	if strings.Contains(list, "--tunel vps") {
		t.Error("um servidor sem portas mostra --tunel")
	}
	if b := get("?servidor=k1", `<details class="opcoes"><summary>Mais opções`, "ProxyJump", "LocalForward", "DynamicForward", "ServerAliveInterval", `<option value="s3">vps`); strings.Contains(b, `opcoes" open`) {
		t.Error("Mais opções deveria começar fechado")
	}
	if b := get("?editar=s1", `class="opcoes" open`, `<option value="s3" selected>vps`, `name="porta_local" value="5433"`, `value="1080"`); strings.Contains(strings.SplitN(strings.SplitN(b, `<select name="por">`, 2)[1], "</select>", 2)[0], `value="s1"`) {
		t.Error("um servidor não passa por ele mesmo")
	}
	// The one in the way first, with the key whose file it uses.
	get("?servidor=k1&sugestao=banco", "Cadastre bastion primeiro", "/ssh?servidor=k2&amp;sugestao=bastion&amp;depois=banco&amp;chave_depois=k1")
	get("?servidor=k2&sugestao=bastion&depois=banco&chave_depois=k1", `value="bastion.exemplo.com"`, `name="depois" value="banco"`, `name="chave_depois" value="k1"`)

	csrf := csrfRe.FindStringSubmatch(list)[1]
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	post := func(path string, form url.Values) (int, string, string) {
		t.Helper()
		form.Set("csrf", csrf)
		resp, err := client.PostForm(u+"/ssh"+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header.Get("Location")
	}
	bastion := url.Values{"chave": {"k2"}, "nome": {"bastion"}, "endereco": {"b"}, "usuario": {"ana"}, "depois": {"banco"}, "chave_depois": {"k1"}}
	if _, b, _ := post("/servidor/conferir", bastion); !strings.Contains(b, `name="depois" value="banco"`) {
		t.Error("a conferência perdeu para onde voltar")
	}
	if code, _, to := post("/servidor/salvar", bastion); code != http.StatusSeeOther || !strings.HasSuffix(to, "/ssh?servidor=k1&sugestao=banco") {
		t.Errorf("depois de salvar: %d %s", code, to)
	}

	banco := func() url.Values {
		return url.Values{"chave": {"k1"}, "nome": {"banco"}, "endereco": {"10.0.0.8"}, "usuario": {"ana"}, "por": {"s3"},
			"porta_local": {"5433", "", "6380"}, "porta_destino": {"10.0.0.8:5432", "", "cache:6379"}, "ativa": {"30"}}
	}
	post("/servidor/conferir", banco())
	get("", "SHA256:PeloCaminho", `name="por" value="s3"`, `name="porta_local" value="6380"`, `name="porta_destino" value="cache:6379"`, `name="ativa" value="30"`)
	if len(asked) != 1 || len(asked[0].Options.Ports) != 2 {
		t.Fatalf("pedido: %+v", asked)
	}
	if strings.Contains(get(""), "SHA256:PeloCaminho") {
		t.Error("a conferência abriu de novo")
	}
	// Denied or failed, the form comes back whole.
	fail = errors.New("em bastion, no caminho: o servidor não respondeu")
	post("/servidor/conferir", banco())
	get("", `id="ssh-servidor"`, "Em bastion, no caminho", `value="10.0.0.8:5432"`, `value="cache:6379"`)
	fail = errors.New("")
	post("/servidor/identificacao", url.Values{"id": {"s1"}})
	get("", "A identificação é a mesma que foi salva")
	// Only the ports of a saved server changed: saved at once.
	n := len(saved)
	form := banco()
	form.Del("por")
	form.Set("id", "s2")
	if code, _, _ := post("/servidor/conferir", form); code != http.StatusSeeOther || len(saved) != n+1 || len(saved[n].Options.Ports) != 2 || saved[n].Options.Alive != 30 {
		t.Errorf("editar as portas: %d %+v", code, saved)
	}
	form.Set("proxy", "abc")
	if _, b, _ := post("/servidor/conferir", form); !strings.Contains(b, "porta do proxy é um número") || !strings.Contains(b, `value="cache:6379"`) {
		t.Error("o erro perdeu o que foi digitado")
	}
}
