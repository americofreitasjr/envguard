package homepage

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sshDemo is a fictitious list: Ana's keys.
func sshDemo() SSHView {
	return SSHView{
		Keys: []SSHKey{
			{ID: "k1", Name: "Trabalho", Type: "Ed25519", Public: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFICTICIAxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", Fingerprint: "SHA256:k3Vb0ficticiaTrabalhoAAAAAAAAAAAAAAAAAAAAAA",
				EncPath: "/home/ana/cofre/ssh/k1.env.enc", Servers: []SSHServer{
					{ID: "s1", Name: "servidor-prod", Addr: "10.0.0.5", Port: 22, User: "deploy", Key: "k1", Tested: true, OldName: "id_ed25519"},
					{ID: "s2", Name: "homologacao", Addr: "hml.exemplo.com", Port: 2222, User: "ana", Key: "k1", From: "NOTE-ANA"}}},
			{ID: "k2", Name: "Pessoal", Type: "RSA 4096", Public: "ssh-rsa AAAAB3FICTICIA", Fingerprint: "SHA256:p9Qz1ficticiaPessoalAAAAAAAAAAAAAAAAAAAAAAA", File: "id_rsa", CanDelete: true, Brought: true,
				EncPath: "/home/ana/cofre/ssh/k2.env.enc", Servers: []SSHServer{{ID: "s3", Name: "vps", Addr: "vps.exemplo.com", Port: 22, User: "root", Key: "k2", NewID: "k1", NewName: "Trabalho"}}},
		},
		Local:   []SSHLocal{{Name: "id_rsa", InVault: "Pessoal"}, {Name: "id_ed25519"}, {Name: "id_cliente", Encrypted: true}},
		Suggest: []SSHSuggestion{{Name: "banco", Addr: "10.0.0.9", User: "ana", Port: 22, Key: "id_ed25519"}},
	}
}

// Doc 06 §41.6: every modal of Segredos → Chaves SSH opens by its address,
// the forms need the csrf, what fails comes back with what was typed, and a
// password never does. With EG_TELAS, the pages are written there.
func TestSSHPages(t *testing.T) {
	s, _, _ := setup(t)
	s.Timeout = 30 * time.Minute
	view := sshDemo()
	const pass = "CANARIO-senha-da-chave"
	var called []string
	s.Export = func(*Window, []string) (string, error) { return "", nil }
	s.SSH = &SSHActions{
		View: func() SSHView { return view },
		Create: func(n string) (string, string, error) {
			called = append(called, "nova "+n)
			return "", "Chave criada <b>.", nil
		},
		Bring: func(f, p, n string) (string, string, error) {
			if p != pass {
				t.Errorf("senha: %q", p)
			}
			return "", "", errors.New("a senha da chave não confere")
		},
		CheckServer: func(f SSHForm) (SSHCheck, error) {
			if f.Port == 23 {
				return SSHCheck{}, errors.New("sem resposta de " + f.Addr)
			}
			f.HostKey = "ssh-ed25519 AAAAidentificacao"
			return SSHCheck{SSHForm: f, Fingerprint: "SHA256:Zx7ficticiaServidorAAAAAAAAAAAAAAAAAAAAAAAA"}, nil
		},
		SaveServer: func(f SSHForm) (string, error) {
			called = append(called, "salvar "+f.Name+" "+f.HostKey)
			return "Servidor salvo.", nil
		},
		DropServer: func(string) (string, error) { return "Removido.", nil },
		CheckHost: func(string) (SSHCheck, error) {
			return SSHCheck{SSHForm: SSHForm{ID: "s1", Key: "k1", Name: "servidor-prod", Addr: "10.0.0.5", User: "deploy", Port: 22, HostKey: "ssh-ed25519 AAAAnova"},
				Fingerprint: "SHA256:NovaficticiaAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", Old: "SHA256:AntigaficticiaAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, nil
		},
		Test: func(_ *Window, id string) (string, error) {
			called = append(called, "testar "+id)
			return "Conectou.", nil
		},
		Install:    func(*Window, string, string, string, string) (string, error) { return "Instalada.", nil },
		DeleteFile: func(string) (string, error) { return "Apagado.", nil },
	}
	u, stop := serve(t, s)
	defer stop()
	save := func(name, body string) {
		if d := os.Getenv("EG_TELAS"); d != "" {
			if err := os.WriteFile(filepath.Join(d, name+".html"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	page := func(name, q string, want ...string) string {
		t.Helper()
		body, _ := do(t, http.MethodGet, u+"/ssh"+q, http.StatusOK)
		save(name, body)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s sem %q", name, w)
			}
		}
		return body
	}
	list := page("lista", "", "Segredos", `aria-current="page">Chaves SSH <span>`, "envguard ssh servidor-prod", "Só no cofre", "Ainda em arquivo", "Testar a chave Trabalho", "Tirar a chave antiga", "Cadastrado em NOTE-ANA", "deixam de achar esta chave")
	page("criar", "?nova", `class="modal open" id="ssh-nova"`, "Criar a chave")
	page("trazer", "?trazer", `id="ssh-trazer"`, "tem senha", "já no cofre: Pessoal")
	page("servidor", "?servidor=k1", `id="ssh-servidor"`, "sugestao=banco")
	page("sugestao", "?servidor=k1&sugestao=banco", `value="10.0.0.9"`)
	page("editar", "?editar=s2", `value="hml.exemplo.com"`, `value="2222"`)
	page("instalar", "?instalar=s1", `id="ssh-instalar"`, `value="arquivo:id_cliente"`, `value="cofre:k2"`)
	if b, _ := do(t, http.MethodGet, u+"/ssh?instalar=nada", http.StatusOK); strings.Contains(b, "modal open") {
		t.Error("abriu um modal de um servidor que não existe")
	}
	if b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); !strings.Contains(b, `class="on">Projetos</a>`) || strings.Contains(b, `aria-label="Segredos"`) {
		t.Error("Projetos não é um item do menu")
	}

	csrf := csrfRe.FindStringSubmatch(list)[1]
	post := func(path string, form url.Values, want int) string {
		t.Helper()
		resp, err := http.PostForm(u+"/ssh"+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("POST %s = %d, esperado %d", path, resp.StatusCode, want)
		}
		return string(b)
	}
	post("/nova", url.Values{"nome": {"x"}}, http.StatusForbidden)
	if len(called) != 0 {
		t.Fatal("agiu sem o csrf")
	}
	if b := post("/nova", url.Values{"csrf": {csrf}, "nome": {"x"}}, http.StatusOK); !strings.Contains(b, "Chave criada &lt;b&gt;.") {
		t.Error("criar sem o aviso")
	}
	b := post("/trazer", url.Values{"csrf": {csrf}, "arquivo": {"id_cliente"}, "senha": {pass}, "nome": {"Cliente"}}, http.StatusBadRequest)
	save("trazer-erro", b)
	if !strings.Contains(b, `modal open" id="ssh-trazer"`) || !strings.Contains(b, "não confere") || !strings.Contains(b, `value="Cliente"`) || strings.Contains(b, pass) {
		t.Error("trazer com erro: modal, aviso, nome ou a senha de volta")
	}
	form := url.Values{"csrf": {csrf}, "chave": {"k1"}, "nome": {"novo"}, "endereco": {"10.0.0.7"}, "porta": {"23"}, "usuario": {"ana"}}
	if b := post("/servidor/conferir", form, http.StatusBadRequest); !strings.Contains(b, `modal open" id="ssh-servidor"`) || !strings.Contains(b, "sem resposta de 10.0.0.7") || !strings.Contains(b, `value="novo"`) {
		t.Error("servidor sem resposta não volta ao formulário preenchido")
	}
	form.Set("porta", "22")
	b = post("/servidor/conferir", form, http.StatusOK)
	save("conferir", b)
	if !strings.Contains(b, `id="ssh-conferir"`) || !strings.Contains(b, "ainda não conhece este servidor") || !strings.Contains(b, "SHA256:Zx7") {
		t.Error("conferência do servidor")
	}
	form.Set("identificacao", "ssh-ed25519 AAAAidentificacao")
	post("/servidor/salvar", form, http.StatusOK)
	b = post("/servidor/identificacao", url.Values{"csrf": {csrf}, "id": {"s1"}}, http.StatusOK)
	save("mudou", b)
	if !strings.Contains(b, "mudou</h2>") || !strings.Contains(b, "SHA256:Antiga") || !strings.Contains(b, "SHA256:Nova") {
		t.Error("identificação que mudou")
	}
	if b := post("/instalar", url.Values{"csrf": {csrf}, "id": {"s1"}, "nova": {"k1"}}, http.StatusBadRequest); !strings.Contains(b, `modal open" id="ssh-instalar"`) {
		t.Error("instalar sem a chave de hoje não volta ao formulário")
	}
	post("/testar", url.Values{"csrf": {csrf}, "id": {"s1"}}, http.StatusOK)
	if got := strings.Join(called, "|"); got != "nova x|salvar novo ssh-ed25519 AAAAidentificacao|testar s1" {
		t.Errorf("ações: %s", got)
	}
	view = SSHView{Local: view.Local}
	page("vazia", "", "Nenhuma chave ainda", "Criar uma chave", "Trazer uma que já uso")
}
