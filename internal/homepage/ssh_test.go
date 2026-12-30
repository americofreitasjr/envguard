package homepage

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// demoVPS stopped in the middle of a change: it is under both keys.
var demoVPS = SSHServer{ID: "s3", Name: "vps", Addr: "vps.exemplo.com", Port: 22, User: "root", Key: "k2", KeyName: "Pessoal", NewID: "k1", NewName: "Trabalho", State: SSHStopped, Entry: "cofre:k2",
	Enter: []SSHEnter{{Name: "Pessoal", Public: "ssh-rsa AAAAPESSOAL", Fingerprint: "SHA256:p9Qz1", Own: true}}}

// sshDemo is a fictitious list: Ana's keys.
func sshDemo() SSHView {
	return SSHView{
		Keys: []SSHKey{
			{ID: "k1", Name: "Trabalho", Type: "Ed25519", Public: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFICTICIAxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", Fingerprint: "SHA256:k3Vb0ficticiaTrabalhoAAAAAAAAAAAAAAAAAAAAAA",
				EncPath: "/home/ana/cofre/ssh/k1.env.enc", Servers: []SSHServer{
					{ID: "s1", Name: "servidor-prod", Addr: "10.0.0.5", Port: 22, User: "deploy", Key: "k1", KeyName: "Trabalho", State: SSHReady, Entry: "cofre:k1", Enter: []SSHEnter{
						{Name: "Trabalho", Public: "ssh-ed25519 AAAATRABALHO", Fingerprint: "SHA256:k3Vb0", Own: true}, {Name: "id_ed25519", Public: "ssh-ed25519 AAAAANTIGA", Fingerprint: "SHA256:Ant1", Can: true}}},
					{ID: "s2", Name: "homologacao", Addr: "hml.exemplo.com", Port: 2222, User: "ana", Key: "k1", KeyName: "Trabalho", State: SSHUntested, From: "NOTE-ANA"}, demoVPS}},
			{ID: "k2", Name: "Pessoal", Type: "RSA 4096", Public: "ssh-rsa AAAAB3FICTICIA", Fingerprint: "SHA256:p9Qz1ficticiaPessoalAAAAAAAAAAAAAAAAAAAAAAA", File: "id_rsa", Brought: true,
				EncPath: "/home/ana/cofre/ssh/k2.env.enc", EntersIn: []SSHRef{{"s3", "vps"}}, Servers: []SSHServer{demoVPS}},
		},
		Local:   []SSHLocal{{Name: "id_rsa", InVault: "Pessoal"}, {Name: "id_ed25519"}, {Name: "id_cliente", Encrypted: true}},
		Lost:    []SSHServer{{ID: "s4", Name: "antigo", Addr: "10.0.0.4", Port: 22, User: "ana", State: SSHNoKey}},
		Suggest: []SSHSuggestion{{Name: "banco", Addr: "10.0.0.9", User: "ana", Port: 22, Key: "id_ed25519", Entry: "arquivo:id_ed25519"}, {Name: "github.com", Addr: "github.com", User: "git", Port: 22, Git: true}},
	}
}

var idRe = regexp.MustCompile(` id="([^"]+)"`)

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
		Test: func(_ *Window, id, key string) (string, error) {
			called = append(called, "testar "+id+key)
			return "Conectou.", nil
		},
		CancelChange: func(id string) (string, error) { called = append(called, "cancelar "+id); return "Cancelada.", nil },
		Rename: func(id, n string) (string, error) {
			if n == "Pessoal" {
				return "", errors.New("já existe uma chave com o nome Pessoal")
			}
			return "Renomeada.", nil
		},
		DeleteFile: func(_ *Window, f, p, n string) (string, error) {
			called = append(called, "apagar "+f+" "+n)
			if p != pass {
				return "", errors.New("a senha da chave não confere")
			}
			return "Apagado.", nil
		},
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
	list := page("lista", "", "Segredos", `aria-current="page">Chaves SSH <span>`, "envguard ssh servidor-prod", "Só no cofre", "Ainda em arquivo", "Levar aos servidores", "Entra com Pessoal; a troca para Trabalho não terminou.", "id_ed25519 também entra",
		"Servidores sem chave", ">Escolher</a>", ">Continuar</a>", "Já incluí a chave no servidor", "Cancelar a troca", "Tirar uma chave deste servidor", "Cadastrado em NOTE-ANA", "administrators_authorized_keys", "Já incluí: testar")
	// The server changing keys is under both, and nothing repeats an id.
	if strings.Count(list, `<div class="name">vps`) != 2 {
		t.Error("a troca parada não aparece nas duas chaves")
	}
	seen := map[string]bool{}
	for _, m := range idRe.FindAllStringSubmatch(list, -1) {
		if seen[m[1]] {
			t.Errorf("id repetido: %s", m[1])
		}
		seen[m[1]] = true
	}
	page("criar", "?nova", `class="modal open" id="ssh-nova"`, "Criar a chave")
	page("trazer", "?trazer", `id="ssh-trazer"`, "tem senha", "já no cofre: Pessoal")
	page("servidor", "?servidor=k1", `id="ssh-servidor"`, "sugestao=banco")
	page("sugestao", "?servidor=k1&sugestao=banco", `value="10.0.0.9"`)
	page("editar", "?editar=s2", `value="hml.exemplo.com"`, `value="2222"`)
	page("editar-sem-chave", "?editar=s4", `value="10.0.0.4"`, `<option value="">Sem chave</option>`, `<option value="k1">Trabalho`)
	page("trocar", "?trocar=s1", `id="ssh-trocar"`, "levar=k2&amp;marcar=id%3As1", "nova=1&amp;marcar=id%3As1")
	page("tirar", "?tirar=s1&tirar=s3&antigas=1", `value="s1|SHA256:Ant1" checked`, `value="s3|SHA256:p9Qz1" disabled`, "deixar você de fora", "ssh-rsa AAAAPESSOAL")
	page("apagar", "?apagar=id_cliente", "Guardar no cofre e apagar o arquivo id_cliente", `name="senha"`, "GitHub")
	page("renomear", "?nome-chave=k1", `id="ssh-renomear"`, `value="Trabalho"`)
	for _, q := range []string{"levar=nada", "trocar=nada", "tirar=nada", "apagar=nada", "nome-chave=nada", "editar=nada"} {
		if b, _ := do(t, http.MethodGet, u+"/ssh?"+q, http.StatusOK); strings.Contains(b, "modal open") {
			t.Errorf("%s abriu um modal", q)
		}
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
	post("/testar", url.Values{"csrf": {csrf}, "id": {"s1"}}, http.StatusOK)
	post("/testar", url.Values{"csrf": {csrf}, "id": {"s3"}, "chave": {"k1"}}, http.StatusOK)
	post("/testar", url.Values{"csrf": {csrf}}, http.StatusBadRequest)
	post("/servidor/cancelar", url.Values{"csrf": {csrf}, "id": {"s3"}}, http.StatusOK)
	if b := post("/renomear", url.Values{"csrf": {csrf}, "chave": {"k1"}, "nome": {"Pessoal"}}, http.StatusBadRequest); !strings.Contains(b, `modal open" id="ssh-renomear"`) || !strings.Contains(b, "já existe uma chave") {
		t.Error("renomear com erro não volta ao formulário")
	}
	if b := post("/apagar-arquivo", url.Values{"csrf": {csrf}, "arquivo": {"id_cliente"}, "senha": {"CANARIO-errada"}, "nome": {"C"}}, http.StatusBadRequest); strings.Contains(b, "CANARIO-errada") || !strings.Contains(b, "não confere") {
		t.Error("apagar com a senha errada")
	}
	if got := strings.Join(called, "|"); got != "nova x|salvar novo ssh-ed25519 AAAAidentificacao|testar s1|testar s3k1|cancelar s3|apagar id_cliente C" {
		t.Errorf("ações: %s", got)
	}
	view = SSHView{Local: view.Local}
	page("vazia", "", "Nenhuma chave ainda", "Criar uma chave", "Trazer uma que já uso")
}
