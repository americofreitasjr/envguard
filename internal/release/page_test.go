package release

import (
	"bytes"
	"context"
	"html"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

func renderPage(t *testing.T, d approveData) string {
	t.Helper()
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, d); err != nil {
		t.Fatal(err)
	}
	page, _, _ := strings.Cut(b.String(), "<script>")
	return page
}

// QA 9: each argument of the command is delimited as a shell would read it,
// so the person sees where one ends and the next begins.
func TestApprovePageCommandArgs(t *testing.T) {
	req := &request.Request{Op: "run", Argv: []string{"sh", "-c", `test -n "$TOKEN" && echo tem`, "it's", ""}}
	page := html.UnescapeString(renderPage(t, pageData(req, "x", "y")))
	want := `sh -c 'test -n "$TOKEN" && echo tem' 'it'\''s' ''`
	if !strings.Contains(page, `<div class="v">`+want+`</div>`) {
		t.Fatalf("comando sem os argumentos separados: %s", page)
	}
	if got := cmdline([]string{"npm", "run", "dev", "--port=3000", "ação"}); got != "npm run dev --port=3000 ação" {
		t.Fatalf("argumentos simples ganharam aspas: %q", got)
	}
	if got := cmdline([]string{"a\nb"}); got != `$'a\nb'` {
		t.Fatalf("caractere de controle visível: %q", got)
	}
}

// QA 68: the title and the details name the operation in Portuguese.
func TestApprovePageOperationName(t *testing.T) {
	for op, want := range map[string]string{"edit": "Aprovar edição", "export": "Aprovar exportação", "run": "Aprovar uso dos segredos", "update": "Aprovar atualização", "uninstall": "Aprovar desinstalação"} {
		page := renderPage(t, pageData(&request.Request{Op: op, File: "/c/a/.env.enc", Argv: []string{op, "x"}}, "x", "y"))
		if !strings.Contains(page, "<title>EnvGuard · "+want+"</title>") {
			t.Errorf("%s: título sem %q", op, want)
		}
		if strings.Contains(page, "<dd>"+op+"</dd>") || strings.Contains(page, "Aprovar "+op+"<") {
			t.Errorf("%s: nome interno na página", op)
		}
	}
	for op := range opNames {
		if opName(op) == "pedido" {
			t.Errorf("%s sem nome", op)
		}
	}
}

// QA 69: no "arquivo(s)" nor "todos os 1 arquivos".
func TestApprovePagePlurals(t *testing.T) {
	one := &request.Request{Op: "export_all", Files: []request.FileRef{{Path: "/c/loja/.env.enc"}}}
	page := renderPage(t, pageData(one, "x", "y"))
	for _, want := range []string{"Exportar os segredos de 1 arquivo<", "os valores do arquivo acima", ">Arquivo</div>"} {
		if !strings.Contains(page, want) {
			t.Errorf("1 arquivo: página sem %q", want)
		}
	}
	if strings.Contains(page, "(s)") || strings.Contains(page, "todos os 1") {
		t.Error("plural errado com 1 arquivo")
	}
	two := &request.Request{Op: "export_all", Files: []request.FileRef{{Path: "/c/a/.env.enc"}, {Path: "/c/b/.env.enc"}}}
	page = renderPage(t, pageData(two, "x", "y"))
	for _, want := range []string{"Exportar os segredos de 2 arquivos", "todos os 2 arquivos acima", "Arquivos (2)"} {
		if !strings.Contains(page, want) {
			t.Errorf("2 arquivos: página sem %q", want)
		}
	}
	del := &request.Request{Op: "delete", Files: []request.FileRef{{Path: "/c/a/.env.enc"}}}
	if page := renderPage(t, pageData(del, "x", "y")); !strings.Contains(page, "O arquivo acima vai ser excluído") {
		t.Error("exclusão de 1 arquivo no plural")
	}
}

// QA 66: the list names project and file, not the path inside the vault; the
// path stays in the details.
func TestApprovePageFileLabel(t *testing.T) {
	for in, want := range map[string]string{
		"/home/ana/.local/share/envguard/cofre/local/loja-api/.env.enc": "loja-api · .env.enc",
		`C:\Users\ana\cofre\local\loja-api\dev.env.enc`:                 "loja-api · dev.env.enc",
		".env.enc": ".env.enc",
	} {
		if got := fileLabel(in); got != want {
			t.Errorf("fileLabel(%q) = %q, quero %q", in, got, want)
		}
	}
	req := &request.Request{Op: "export_all", Files: []request.FileRef{{Path: "/home/ana/cofre/local/loja-api/dev.env.enc", Tag: "dev"}}}
	page := renderPage(t, pageData(req, "x", "y"))
	facts, details, _ := strings.Cut(page, "<details>")
	if !strings.Contains(facts, "loja-api · dev.env.enc · tag dev") || strings.Contains(facts, "local/loja-api") {
		t.Errorf("lista com o caminho interno: %s", facts)
	}
	if !strings.Contains(details, "/home/ana/cofre/local/loja-api/dev.env.enc") {
		t.Error("detalhes sem o caminho")
	}
}

// QA 79: uninstalling says so, and no request falls into "Mudar quem tem acesso".
func TestApprovePageUninstall(t *testing.T) {
	if s := subject(&request.Request{Op: "uninstall", Argv: []string{"uninstall", "tudo"}}); s != "Desinstalar o EnvGuard deste computador (remover tudo)" {
		t.Errorf("tudo: %q", s)
	}
	if s := subject(&request.Request{Op: "uninstall", Argv: []string{"uninstall", "programa"}}); s != "Desinstalar o EnvGuard deste computador (só o programa)" {
		t.Errorf("programa: %q", s)
	}
	if s := subject(&request.Request{Op: "nova-operacao"}); strings.Contains(s, "quem tem acesso") {
		t.Errorf("operação desconhecida: %q", s)
	}
}

// QA 87 e 107: a configuration change shows what it sets (the repository's
// address, with no password; the time without a new code).
func TestApprovePageConfigChange(t *testing.T) {
	req := &request.Request{Op: "config", Argv: []string{"vault", "remote", "/home/ana/cofre-remoto.git"}, Origin: []string{"envguard"}}
	page := renderPage(t, pageData(req, "x", "y"))
	for _, want := range []string{"Conectar o cofre a um repositório", "ENDEREÇO DO REPOSITÓRIO", "/home/ana/cofre-remoto.git", "pedido por"} {
		if !strings.Contains(page, want) {
			t.Errorf("repositório: página sem %q", want)
		}
	}
	req = &request.Request{Op: "config", Argv: []string{"vault", "remote", "https://ana:s3nha-ficticia@git.example/cofre.git"}}
	if page := renderPage(t, pageData(req, "x", "y")); strings.Contains(page, "s3nha-ficticia") || !strings.Contains(page, "git.example/cofre.git") {
		t.Error("senha do endereço na página")
	}
	req = &request.Request{Op: "config", Argv: []string{"config", "reauth", "15 minutos"}}
	page = renderPage(t, pageData(req, "x", "y"))
	for _, want := range []string{"Mudar o tempo sem novo login", "SEM NOVO LOGIN POR", ">15 minutos<"} {
		if !strings.Contains(page, want) {
			t.Errorf("intervalo: página sem %q", want)
		}
	}
	d := pageData(req, "x", "y")
	d.Back = testHome
	if page := renderPage(t, d); !strings.Contains(page, "pedido pelo EnvGuard, nesta janela") {
		t.Error("intervalo pelo EnvGuard sem dizer de onde veio")
	}
}

// QA 130 e T159 (doc 06 §29.5): in the home's window, there is one button to
// deny, "Negar e voltar", and no second link that does the same; from the
// terminal, "Negar". Neither is the Enter's default (R11).
func TestApprovePageBackLink(t *testing.T) {
	req := &request.Request{Op: "edit", File: "/c/local/loja-api/dev.env.enc", Vault: "local/loja-api/dev.env.enc", Tag: "dev", Origin: []string{"envguard"}}
	d := pageData(req, "abc", "y")
	if d.Project != "loja-api" {
		t.Errorf("projeto %q", d.Project)
	}
	d.Back = testHome
	page := renderPage(t, d)
	for _, want := range []string{">Negar e voltar</button>", "Se não foi você, negue.", `action="/a/abc/deny"`, ">PEDIDO<", "Editar dev.env.enc · loja-api", "pedido pelo EnvGuard, nesta janela", `data-volta="` + testHome + `"`, "Projeto</div><div class=\"v\">loja-api"} {
		if !strings.Contains(page, want) {
			t.Errorf("página sem %q", want)
		}
	}
	if strings.Contains(page, "PEDIDO POR") || strings.Contains(page, "Voltar para a home") || strings.Contains(page, ">Negar</button>") {
		t.Error("página da home com o texto do terminal ou dois botões de negar")
	}
	if n := strings.Count(page, `/deny"`); n != 1 {
		t.Errorf("%d formulários de negar, quer 1", n)
	}
	assertNoDefaultDeny(t, page)
	d.Back = ""
	page = renderPage(t, d)
	if strings.Contains(page, "Voltar para a home") || strings.Contains(page, "data-volta") || strings.Contains(page, "Negar e voltar") || !strings.Contains(page, ">Negar</button>") || !strings.Contains(page, "Se não foi você, negue.") {
		t.Error("página do terminal com a volta da home")
	}
	assertNoDefaultDeny(t, page)
}

// assertNoDefaultDeny: the deny button is never the form's only submit that
// Enter would press from a field, nor autofocused (R11).
func assertNoDefaultDeny(t *testing.T, page string) {
	t.Helper()
	i := strings.Index(page, `/deny"`)
	j := strings.Index(page[i:], "</form>")
	if f := page[i : i+j]; strings.Contains(f, "autofocus") || strings.Contains(f, "<input id=") {
		t.Errorf("negar como padrão do Enter: %s", f)
	}
}

// QA 16 e T158 (doc 06 §29.4): the denial page says why, the click on Negar
// needs no reason, and what did not happen depends on the operation.
func TestDenyText(t *testing.T) {
	if s := denyText(&DenyError{Reason: ReasonUser}, "run"); s != "Nada foi liberado." {
		t.Errorf("negar: %q", s)
	}
	if s := denyText(&DenyError{Reason: "código do app autenticador incorreto (3 tentativas)"}, "edit"); !strings.HasPrefix(s, "Código do app autenticador incorreto") || !strings.HasSuffix(s, "Nada foi liberado.") {
		t.Errorf("códigos: %q", s)
	}
	for op, want := range map[string]string{
		"run": "Nada foi liberado.", "edit": "Nada foi liberado.", "export": "Nada foi liberado.", "export_all": "Nada foi liberado.",
		"delete": "Nada foi excluído.",
		"config": "Nada mudou.", "recipients-add": "Nada mudou.", "recipients-remove": "Nada mudou.", "recipients-recover": "Nada mudou.",
		"recovery-new": "Nada mudou.", "passkey-add": "Nada mudou.", "passkey-remove": "Nada mudou.", "projects": "Nada mudou.", "vault-remove": "Nada mudou.",
		"uninstall": "Nada foi removido; o EnvGuard continua instalado.",
		"update":    "Nada mudou; a versão instalada continua.",
	} {
		if s := denyText(&DenyError{Reason: ReasonUser}, op); s != want {
			t.Errorf("%s: %q, quer %q", op, s, want)
		}
		// The page carries the same text for the script's expired message.
		if page := renderPage(t, pageData(&request.Request{Op: op}, "x", "y")); !strings.Contains(page, `data-nada="`+want+`"`) {
			t.Errorf("%s: página sem data-nada %q", op, want)
		}
	}
	_, err, _ := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		var d decision
		for i := 0; i < MaxCodeAttempts; i++ {
			d = postFetch(t, c, u+"/approve", url.Values{"csrf": {csrf}, "code": {"000000"}})
		}
		if d.Result != "negado" || !strings.Contains(d.Message, "Código do app autenticador incorreto") {
			t.Errorf("negado por código sem o motivo: %+v", d)
		}
	})
	assertDenied(t, err)
}

// T158: a denied delete says nothing was deleted, on the page itself.
func TestDenyTextOnDeletePage(t *testing.T) {
	_, err, _ := releaseTOTPReq(t, &request.Request{Op: "delete", Files: []request.FileRef{{Path: "/c/local/a/.env.enc"}}}, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		d := postFetch(t, c, u+"/deny", url.Values{"csrf": {csrf}})
		if d.Result != "negado" || d.Message != "Nada foi excluído." {
			t.Errorf("negar exclusão: %+v", d)
		}
	})
	assertDenied(t, err)
}

// QA 57 e 61: the page knows how long the request waits, and a page opened
// (or a click sent) after the decision says the request was answered instead
// of showing the form again.
func TestApprovePageAfterDecision(t *testing.T) {
	done := make(chan error, 1)
	var wg sync.WaitGroup
	code, _ := totp.Code(testTOTPSecret, totpNow)
	o := &TOTP{
		Config: keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, TimeoutSec: 60},
		OpenBrowser: func(u string) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { done <- nil }()
				c := noRedirectClient()
				page := bodyString(t, mustGet(t, c, u, http.StatusOK))
				if !strings.Contains(page, `data-expira="`) || strings.Contains(page, `data-expira="0"`) {
					t.Error("página sem o tempo de espera")
				}
				csrf := extractCSRF(t, page)
				if d := postFetch(t, c, u+"/approve", url.Values{"csrf": {csrf}, "code": {code}}); d.Result != "continuar" {
					t.Errorf("autorizar: %+v", d)
				}
				again := bodyString(t, mustGet(t, c, u, http.StatusConflict))
				if !strings.Contains(again, "Este pedido já foi respondido.") || strings.Contains(again, `name="code"`) {
					t.Errorf("página reaberta mostra o formulário: %s", again)
				}
				if d := postFetch(t, c, u+"/deny", url.Values{"csrf": {csrf}}); d.Result != "encerrado" || !strings.Contains(d.Message, "já foi respondido") {
					t.Errorf("negar depois: %+v", d)
				}
			}()
			return nil
		},
		Out: &bytes.Buffer{},
		Now: func() time.Time { return totpNow },
		Continue: func(ctx context.Context, g *Grant, mount Mount, base string) (string, <-chan error, error) {
			return base + "/", done, nil
		},
	}
	g, err := o.Release(context.Background(), &request.Request{ID: "t", Op: "edit", File: "/tmp/x.env.enc", FileSHA256: "00"})
	wg.Wait()
	if err != nil || g == nil {
		t.Fatalf("grant=%v err=%v", g, err)
	}
}

// T190 (doc 06 §33.1): the export of one file names the project and the file.
func TestApproveSubjectExportOneFile(t *testing.T) {
	req := &request.Request{Op: "export", File: "/home/ana/cofre/github.com/ana/loja-api/.env.prd.enc", Vault: "github.com/ana/loja-api/.env.prd.enc", Project: "loja-api", Tag: "prd"}
	if s := subject(req); s != "Exportar os segredos de loja-api · .env.prd" {
		t.Errorf("assunto = %q", s)
	}
	req = &request.Request{Op: "export", File: "/home/ana/cofre/a-organizar/dev.env.enc", Vault: "a-organizar/dev.env.enc", Project: "A organizar"}
	if s := subject(req); s != "Exportar os segredos de A organizar · dev.env" {
		t.Errorf("assunto = %q", s)
	}
}
