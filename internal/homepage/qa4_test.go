package homepage

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/projects"
)

// Achados 0, 4 e 6 da quarta rodada de QA: a Configuração, o modal e o
// resultado usam as palavras dos métodos deste computador, e "a cada pedido"
// não fica depois de "Sem novo … por".
func TestQA4AuthWords(t *testing.T) {
	for _, c := range []struct {
		st        Status
		words, as string
	}{
		{Status{}, "login", "o login"},
		{Status{TOTP: true}, "código", "o código do app"},
		{Status{TOTP: true, Passkeys: []PasskeyView{{ID: "p"}}}, "código ou passkey", "o código do app ou a passkey"},
		{Status{Passkeys: []PasskeyView{{ID: "p"}}}, "login ou passkey", "o login ou a passkey"},
	} {
		if authWords(c.st) != c.words || authAsk(c.st) != c.as {
			t.Errorf("%+v: %q %q", c.st, authWords(c.st), authAsk(c.st))
		}
	}
	if msg, _ := windowResult(0, Status{Passkeys: []PasskeyView{{ID: "p"}}}); msg != "Pronto: cada pedido volta a pedir o login ou a passkey." {
		t.Errorf("0: %q", msg)
	}
}

// Achados 9 e 15 da quarta rodada: o campo do Renomear não corta o nome
// colado (o servidor explica), e o mesmo nome de novo não diz "X agora se
// chama X".
func TestQA4Rename(t *testing.T) {
	s, _ := regServer(t)
	called := false
	s.RenameProject = func(id, name string) (string, error) { called = true; return "x agora se chama " + name + ".", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?renomear=1111111111111111", http.StatusOK)
	if strings.Contains(page, `maxlength="80"`) {
		t.Error("Renomear com maxlength: o navegador corta sem avisar")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	code, body := postValues(t, u+"/projeto/renomear", url.Values{"csrf": {csrf}, "projeto": {"1111111111111111"}, "nome": {"painel"}})
	if code != http.StatusOK || called || !strings.Contains(body, "O projeto já se chama painel.") {
		t.Errorf("mesmo nome: %d %v", code, called)
	}
}

// Achado 10 da quarta rodada: um nome longo sem espaço quebra, em vez de
// fazer a página rolar na horizontal.
func TestQA4LongNameWraps(t *testing.T) {
	s, _ := regServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, ".name { font-weight:600; overflow-wrap:anywhere; }") {
		t.Error("nome do projeto sem quebra de palavra")
	}
}

// Achados 1 e 3 da quarta rodada: o modal Juntar diz o padrão como a CLI
// decide (o marcado, senão o .env.enc do projeto), e a mensagem depois de
// juntar é só a da CLI, sem uma nota da home que a contradiga.
func TestQA4Join(t *testing.T) {
	into := RegProject{ID: "a", Name: "pagamentos"}
	from := RegProject{ID: "b", Name: "novo-a", Default: "dev.env.enc"}
	d := &pageData{AllGroups: []group{{Project: &into, Rows: []row{{Project: projects.Project{}, Base: ".env.enc"}}}}}
	d.setJoin(&into, []RegProject{into, from})
	if d.Join.Effective != ".env.enc" || len(d.JoinOthers) != 1 || d.JoinOthers[0].Effective != "dev.env.enc" {
		t.Errorf("padrões: %+v %+v", d.Join, d.JoinOthers)
	}
	d = &pageData{}
	d.setJoin(&into, []RegProject{into, from})
	if d.Join.Effective != "" {
		t.Errorf("sem .env.enc nem padrão: %q", d.Join.Effective)
	}

	s, _ := regServer(t)
	const cli = "loja foi juntado a painel (1 arquivo). O arquivo padrão do projeto continua stage.env.enc."
	s.JoinProject = func(into, from string) (string, error) { return cli, nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?juntar=1111111111111111", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	_, body := postValues(t, u+"/projeto/juntar", url.Values{"csrf": {csrf}, "projeto": {"1111111111111111"}, "outro": {"2222222222222222"}})
	if !strings.Contains(body, cli) || strings.Contains(body, "Só um padrão fica:") {
		t.Error("mensagem de Juntar diferente da CLI")
	}
}

// Achado 12 da quarta rodada: o resumo da auditoria nomeia o lugar no cofre
// pelo projeto também depois da operação, e Juntar diz em qual projeto.
func TestQA4AuditSummary(t *testing.T) {
	s, _ := regServer(t)
	if got := s.auditSummary(audit.Event{Type: "requested"}, "editar · local/painel/.env.enc"); got != "editar · painel · .env.enc" {
		t.Errorf("resumo: %q", got)
	}
	ev := audit.Event{Type: "projects", Fields: map[string]any{"action": "join", "project_id": "1111111111111111", "moved": float64(2)}}
	if got := s.auditSummary(ev, "projetos juntados"); got != "projetos juntados em painel · 2 arquivos movidos" {
		t.Errorf("juntar: %q", got)
	}
}

// B8 do manual: o Excluir vários diz quantos estão marcados e a dica do
// campo tem o número certo; o comportamento "marcados" atualiza os dois.
func TestQA4DeleteCounter(t *testing.T) {
	s, api, worker, _, _ := deleteServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, "Marcados: </p>") || strings.Contains(body, `placeholder="excluir 2"`) || !strings.Contains(body, `data-eg="marcados"`) {
		t.Error("contador ou dica errados sem nada marcado")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	_, page := postDelete(t, u, "", url.Values{"csrf": {csrf}, "f": {api, worker}, "confirmar": {"excluir 3"}})
	if !strings.Contains(page, `placeholder="excluir 2"`) {
		t.Error("contador ou dica errados com dois marcados")
	}
}
