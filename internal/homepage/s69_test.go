package homepage

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Doc 06 §69 (issue #60): Levar aos servidores, the same path in Segredos and
// in the page of a project.

type fakeCarry struct {
	planned, carried SSHCarry
	pass             map[string]string
	drops            []SSHDrop
	fail             bool
}

// carryServer has the demo keys, with k2 in Loja, and a program that answers
// what the path asks.
func carryServer(t *testing.T) (*Server, *RegView, *fakeCarry) {
	s, reg, _ := navServer(t)
	reg.Projects[0].Keys, reg.Projects[1].Keys = []string{"k2"}, nil
	f := &fakeCarry{}
	view := sshDemo()
	view.Keys = append(view.Keys, SSHKey{ID: "k9", Name: "Trabalho 2026", Type: "Ed25519", Public: "ssh-ed25519 AAAANOVA", Mark: "envguard-k9"})
	s.SSH.View = func() SSHView { return view }
	s.SSH.BringData = func(file string, data []byte, pass, name string) (string, string, error) {
		if pass != "CANARIO-certa" {
			return "", "", errors.New("a senha da chave não confere")
		}
		return "k9", "Chave " + name + " guardada: " + file + " " + string(data) + ".", nil
	}
	s.SSH.PlanCarry = func(c SSHCarry) (SSHCarry, error) {
		f.planned = c
		c.KeyName = "Trabalho 2026"
		for i := range c.Items {
			it := &c.Items[i]
			if it.Entry == "" {
				return c, errors.New("escolha a chave com que você entra hoje em " + it.Pick)
			}
			if id, ok := strings.CutPrefix(it.Pick, "id:"); ok {
				v := view.Server(id)
				it.SSHForm = SSHForm{ID: id, Name: v.Name, Addr: v.Addr, User: v.User, Port: v.Port, HostKey: "ssh-ed25519 AAAA"}
				it.Known, it.EntryName = true, v.KeyName
			} else {
				it.SSHForm = SSHForm{ID: "novo1", Name: "banco", Addr: "10.0.0.9", User: "ana", Port: 22, HostKey: "ssh-ed25519 AAAA"}
				it.New, it.Pass, it.EntryName, it.NameTaken = true, true, "id_cliente", true
			}
			it.Fingerprint = "SHA256:Zx7ficticia" + it.ID
		}
		return c, nil
	}
	s.SSH.Carry = func(_ *Window, c SSHCarry, pass map[string]string) (SSHOutcome, string, error) {
		f.carried, f.pass = c, pass
		if f.fail {
			return SSHOutcome{}, "Negado.", nil
		}
		var out SSHOutcome
		for i, it := range c.Going() {
			r := SSHResult{ID: it.ID, Name: it.Name, OK: i == 0, Old: i == 0, Text: "Pronto: já entra com Trabalho 2026"}
			if i > 0 {
				r.Text = "Não instalou: o servidor não aceitou a chave."
			}
			out.Results = append(out.Results, r)
		}
		out.Files = []SSHFileLeft{{Name: "id_cliente"}}
		return out, "", nil
	}
	s.SSH.RemoveKeys = func(_ *Window, d []SSHDrop) (SSHOutcome, string, error) {
		f.drops = d
		return SSHOutcome{Results: []SSHResult{{ID: "s1", Name: "servidor-prod", OK: true, Text: "id_ed25519 não entra mais"}}}, "", nil
	}
	return s, reg, f
}

func shot69(name, body string) {
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(body), 0o600)
	}
}

var planRe = regexp.MustCompile(`name="plano" value="([^"]+)"`)

// T443: from the new key to the result, in Segredos and in a project, coming
// back to where it started; the servers changed stay in the project.
func TestT443CarryPages(t *testing.T) {
	for _, place := range []struct{ name, q, back, title string }{
		{"segredos", "", "/ssh", "<h1>Segredos</h1>"},
		{"projeto", "?parte=chaves&projeto=" + shopID, "/projetos?parte=chaves&projeto=" + shopID, "<h1>Loja</h1>"},
	} {
		t.Run(place.name, func(t *testing.T) {
			s, reg, f := carryServer(t)
			u, stop := serve(t, s)
			defer stop()
			join := "?"
			if place.q != "" {
				join = "&"
			}
			at := u + place.back
			has := func(what, page string, want ...string) {
				t.Helper()
				if !strings.Contains(page, place.title) {
					t.Errorf("%s saiu de %s", what, place.name)
				}
				for _, w := range want {
					if !strings.Contains(page, w) {
						t.Errorf("%s sem %q", what, w)
					}
				}
			}
			page, _ := do(t, http.MethodGet, at, http.StatusOK)
			csrf := csrfRe.FindStringSubmatch(page)[1]
			post := func(path string, form url.Values) (int, string) {
				t.Helper()
				form.Set("csrf", csrf)
				return postForm(t, u+"/ssh"+path+place.q, form)
			}
			// Creating goes straight to the servers, with the one asked marked.
			_, page = post("/nova", url.Values{"nome": {"Trabalho 2026"}, "marcar": {"id:s1"}})
			shot69("s69-1-escolher-"+place.name, page)
			has("passo 1", page, `modal open" id="ssh-levar"`, "1 de 3", "Chave Trabalho 2026 criada.", `value="id:s1" checked`, `<option value="cofre:k1" selected>`,
				"No seu ~/.ssh/config", `value="config:banco"`, "serviço de git", `value="config:github.com" disabled`)
			if place.q != "" {
				has("passo 1", page, "Deste projeto", "Outros do EnvGuard")
			}
			if strings.Count(page, `value="id:s3"`) != 1 {
				t.Error("um servidor aparece duas vezes na lista")
			}
			code, page := post("/levar/conferir", url.Values{"chave": {"k9"}})
			has("sem marcar", page, `modal open" id="ssh-levar"`, "marque pelo menos um servidor")
			if code != http.StatusBadRequest {
				t.Errorf("sem marcar: %d", code)
			}
			form := url.Values{"chave": {"k9"}, "alvo": {"id:s3", "config:banco"}, "entra id:s3": {"cofre:k2"}, "entra config:banco": {""}}
			_, page = post("/levar/conferir", form)
			has("sem a chave de hoje", page, `modal open" id="ssh-levar"`, "escolha a chave com que você entra hoje", `value="id:s3" checked`, `value="config:banco" checked`)
			form.Set("entra config:banco", "arquivo:id_cliente")
			_, page = post("/levar/conferir", form)
			shot69("s69-2-conferir-"+place.name, page)
			has("passo 2", page, `modal open" id="ssh-levar-conferir"`, "2 de 3", "Conhecido", `name="conferi" value="novo1"`, `name="nome novo1"`, `name="senha arquivo:id_cliente"`)
			// Created in the project, the key is already in it.
			if offered := strings.Contains(page, `name="anexar" value="`+shopID+`" checked`); offered != (place.q == "") {
				t.Errorf("oferta de anexar em %s: %v", place.name, offered)
			}
			if f.planned.Items[0].Entry != "cofre:k2" {
				t.Errorf("plano: %+v", f.planned)
			}
			plan := planRe.FindStringSubmatch(page)[1]
			const pass = "CANARIO-senha"
			go2 := url.Values{"plano": {plan}, "nome novo1": {"banco-2"}, "senha arquivo:id_cliente": {pass}, "anexar": {shopID}}
			_, page = post("/levar/instalar", go2)
			has("sem o Conferi", page, `modal open" id="ssh-levar-conferir"`, "confira a identificação de banco-2")
			if f.carried.ID != "" || strings.Contains(page, pass) {
				t.Error("pediu sem o Conferi, ou devolveu a senha")
			}
			go2["conferi"] = []string{"novo1"}
			f.fail = true
			if _, page = post("/levar/instalar", go2); !strings.Contains(page, "Negado.") || strings.Contains(page, "modal open") {
				t.Error("negado sem o aviso")
			}
			f.fail = false
			_, page = post("/levar/instalar", go2)
			shot69("s69-3-resultado-"+place.name, page)
			has("resultado", page, `modal open" id="ssh-levar-resultado"`, "3 de 3", "Pronto: já entra com Trabalho 2026", "não aceitou a chave", "Tentar de novo", "1 servidor ainda aceita", "tirar=s3&amp;antigas=1", "Guardar no cofre e apagar o arquivo")
			if f.pass["arquivo:id_cliente"] != pass || f.carried.Items[1].Name != "banco-2" || !f.carried.Items[1].Checked {
				t.Errorf("o que foi pedido: %+v", f.carried.Items)
			}
			if !containsString(reg.Projects[0].Keys, "k9") {
				t.Error("o servidor trocado sairia do projeto")
			}
			// Shown once; trying again marks only the one that failed.
			if page, _ = do(t, http.MethodGet, at, http.StatusOK); strings.Contains(page, "modal open") {
				t.Error("o resultado abriu de novo")
			}
			page, _ = do(t, http.MethodGet, at+join+"levar=k9&continuar=1", http.StatusOK)
			has("tentar de novo", page, `value="config:banco" checked`, `<option value="arquivo:id_cliente" selected>`)
			if strings.Contains(page, `value="id:s3" checked`) {
				t.Error("tentar de novo marcou o que deu certo")
			}
			// An old plan is worth nothing.
			go2.Set("plano", "outro")
			if code, page = post("/levar/instalar", go2); code != http.StatusBadRequest || !strings.Contains(page, "não vale mais") {
				t.Errorf("plano de outra vez: %d", code)
			}
			// Another server on the way keeps what was marked.
			form.Set("outro", "1")
			_, page = post("/levar/conferir", form)
			has("outro servidor", page, `id="ssh-servidor"`, `name="volta" value="1"`)
			s.SSH.SaveServer = func(SSHForm) (string, error) { return "Salvo.", nil }
			_, page = post("/servidor/salvar", url.Values{"chave": {"k9"}, "nome": {"antigo"}, "endereco": {"10.0.0.4"}, "usuario": {"ana"}, "volta": {"1"}})
			has("de volta", page, `modal open" id="ssh-levar"`, `value="id:s4" checked`, `value="id:s3" checked`, "Servidor antigo salvo.")
			// Taking the old ones off.
			_, page = post("/tirar", url.Values{"tirar": {"s1|SHA256:Ant1"}})
			has("tirar", page, `modal open" id="ssh-levar-resultado"`, "id_ed25519 não entra mais")
			if len(f.drops) != 1 || f.drops[0] != (SSHDrop{"s1", "SHA256:Ant1"}) {
				t.Errorf("tirar: %+v", f.drops)
			}
			if code, _ = post("/tirar", url.Values{}); code != http.StatusBadRequest {
				t.Error("tirar sem marcar")
			}
		})
	}
}

// T453: an identity behind another server is read with an approval, and the
// path goes on from there.
func TestT453CarryRead(t *testing.T) {
	s, _, _ := carryServer(t)
	ask := true
	s.SSH.PlanCarry = func(c SSHCarry) (SSHCarry, error) {
		c.Items = []SSHCarryItem{{Pick: "config:banco", Entry: "cofre:k1", EntryName: "Trabalho", New: true, Ask: true, ViaName: "vps", SSHForm: SSHForm{ID: "novo1", Name: "banco", Addr: "10.0.0.9", User: "ana", Port: 22}}}
		return c, nil
	}
	s.SSH.ReadHosts = func(_ *Window, c SSHCarry, _ map[string]string) (SSHCarry, string, error) {
		if ask {
			return c, "Negado.", nil
		}
		c.Items[0].Ask, c.Items[0].HostKey, c.Items[0].Fingerprint = false, "ssh-ed25519 AAAA", "SHA256:PeloCaminho"
		return c, "", nil
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/ssh", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	_, page = postForm(t, u+"/ssh/levar/conferir", url.Values{"csrf": {csrf}, "chave": {"k9"}, "alvo": {"config:banco"}, "entra config:banco": {"cofre:k1"}})
	if !strings.Contains(page, `formaction="`) || !strings.Contains(page, "Só é visto de vps") || strings.Contains(page, "Instalar e testar") {
		t.Fatal("não ofereceu ler a identificação")
	}
	form := url.Values{"csrf": {csrf}, "plano": {planRe.FindStringSubmatch(page)[1]}}
	if _, page = postForm(t, u+"/ssh/levar/ler", form); !strings.Contains(page, `modal open" id="ssh-levar-conferir"`) || !strings.Contains(page, "Negado.") {
		t.Error("negar a leitura perdeu o caminho")
	}
	ask = false
	if _, page = postForm(t, u+"/ssh/levar/ler", form); !strings.Contains(page, "SHA256:PeloCaminho") || !strings.Contains(page, "Instalar e testar") {
		t.Error("a identificação lida não apareceu")
	}
}

// §69.7: Outro arquivo… sends the key in the form, and the password never
// comes back.
func TestBringOtherFile(t *testing.T) {
	s, reg, _ := carryServer(t)
	u, stop := serve(t, s)
	defer stop()
	const q = "?parte=chaves&projeto=" + shopID
	page, _ := do(t, http.MethodGet, u+"/projetos"+q+"&trazer=1", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	send := func(csrf, pass, content string) (int, string) {
		t.Helper()
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		_ = m.WriteField("csrf", csrf)
		_ = m.WriteField("senha", pass)
		_ = m.WriteField("nome", "Cliente")
		w, _ := m.CreateFormFile("arquivo", "minha.pem")
		_, _ = io.WriteString(w, content)
		_ = m.Close()
		resp, err := http.Post(u+"/ssh/trazer-outro"+q, m.FormDataContentType(), &b)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}
	if code, _ := send("x", "CANARIO-certa", "a"); code != http.StatusForbidden {
		t.Errorf("sem o csrf: %d", code)
	}
	for what, c := range map[string][2]string{"senha": {"CANARIO-errada", "conteudo"}, "vazio": {"CANARIO-certa", ""}, "grande": {"CANARIO-certa", strings.Repeat("a", maxKeyUpload+1)}} {
		if code, page := send(csrf, c[0], c[1]); code != http.StatusBadRequest || !strings.Contains(page, `modal open" id="ssh-trazer"`) || strings.Contains(page, c[0]) {
			t.Errorf("%s: %d", what, code)
		}
	}
	code, page := send(csrf, "CANARIO-certa", "conteudo")
	if code != http.StatusOK || !strings.Contains(page, `modal open" id="ssh-levar"`) || !strings.Contains(page, "Chave Cliente guardada: minha.pem conteudo.") || !strings.Contains(page, "<h1>Loja</h1>") {
		t.Errorf("trazer: %d", code)
	}
	if !containsString(reg.Projects[0].Keys, "k9") {
		t.Error("a chave trazida no projeto não ficou nele")
	}
}

// T455: the same server again goes on with the one that is there.
func TestT455DupServer(t *testing.T) {
	s, _, _ := carryServer(t)
	s.SSH.CheckServer = func(f SSHForm) (SSHCheck, error) {
		return SSHCheck{SSHForm: f, DupID: "s1", DupName: "servidor-prod"}, nil
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/ssh", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	_, page = postForm(t, u+"/ssh/servidor/conferir", url.Values{"csrf": {csrf}, "chave": {"k9"}, "nome": {"x"}, "endereco": {"10.0.0.5"}, "usuario": {"deploy"}})
	if !strings.Contains(page, "Já está no cofre como servidor-prod.") || !strings.Contains(page, `value="id:s1" checked`) {
		t.Error("não seguiu com o que já existe")
	}
}

// The steps tell each server apart, and an action with its own result leaves
// no card.
func TestWindowMarks(t *testing.T) {
	w := newWindow("")
	f := &opFlow{Steps: []string{"Aprovado", "a", "b", "c"}, Quiet: true}
	w.Step(2)
	w.Mark(1, "bad", "não deu certo")
	got := w.marked(f.at(w.StepNow(), "now"))
	if got[0].State != "ok" || got[1] != (stepView{"a: não deu certo", "bad"}) || got[2].State != "now" || got[3].State != "" {
		t.Errorf("%+v", got)
	}
	var none *Window
	none.Mark(1, "ok", "")
}
