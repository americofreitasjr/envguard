package release

import (
	"bytes"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T56 (page): a vault file changed outside EnvGuard is shown in red with the
// changed names; a file both in the project and in the vault is warned about.
func TestApprovePageVault(t *testing.T) {
	req := &request.Request{Op: "run", File: "/cofre/github.com/voce/api/.env.enc", Vault: "github.com/voce/api/.env.enc",
		ProjectRoot: "/src/api", EncUncommitted: true, ChangedVars: []string{"~STRIPE_SECRET_KEY"}}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, want := range []string{"Projeto</div><div class=\"v\">api</div>", "Usar os segredos de api", `class="danger"`, "alterado fora do EnvGuard", "~STRIPE_SECRET_KEY", "/src/api"} {
		if !strings.Contains(page, want) {
			t.Fatalf("página sem %q", want)
		}
	}
	if strings.Contains(page, "alterações não commitadas") {
		t.Fatal("aviso do modelo antigo num arquivo do cofre")
	}
	if strings.Contains(page, "No cofre") {
		t.Fatal("a entrada interna do cofre aparece na página")
	}

	req = &request.Request{Op: "run", File: "/src/api/.env.enc", ProjectRoot: "/src/api", Twin: "/cofre/github.com/voce/api/.env.enc"}
	b.Reset()
	_ = approveTmpl.Execute(&b, pageData(req, "x", "y"))
	if !strings.Contains(b.String(), "duas versões") || strings.Contains(b.String(), `class="danger"`) {
		t.Fatal("aviso de duas versões ausente")
	}
}

// doc 06 §13.2-1: giving access shows the key with its end apart, and the
// warning to authorize only right after pasting it.
func TestApprovePageGrantKey(t *testing.T) {
	key := "age1q8w5d2c9xk0v4mzqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqa7k3"
	req := &request.Request{Op: "recipients-add", Argv: []string{"recipients", "add", key}, Files: []request.FileRef{{Path: "/cofre/a/.env.enc"}}}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, want := range []string{"Dar acesso ao cofre para outro computador", "Confira o final: <b>a7k3</b>", "acabou de colar a chave"} {
		if !strings.Contains(page, want) {
			t.Fatalf("página sem %q", want)
		}
	}
}

// Achado A4 do manual: a new recovery key is not "dar acesso" to a computer.
func TestApprovePageNewRecovery(t *testing.T) {
	req := &request.Request{Op: "recovery-new", Argv: []string{"recuperacao", "nova"}, Files: []request.FileRef{{Path: "/cofre/a/.env.enc"}}}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	if !strings.Contains(page, "Criar outra chave de recuperação") || !strings.Contains(page, "Nenhum outro computador ganha acesso") {
		t.Fatal("página sem o assunto da recuperação")
	}
	for _, bad := range []string{"outro computador</div>", "acabou de colar", "CHAVE QUE VAI"} {
		if strings.Contains(page, bad) {
			t.Fatalf("página da recuperação com %q", bad)
		}
	}
}

// T72 (page): the approval shows the file and tag used, and the subject names
// the tag.
func TestApprovePageTag(t *testing.T) {
	req := &request.Request{Op: "run", File: "/cofre/github.com/voce/api/prd.env.enc", Vault: "github.com/voce/api/prd.env.enc", ProjectRoot: "/src/api", Tag: "prd", Argv: []string{"nest", "start"}}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Usar os segredos de api · prd", "Arquivo e ambiente", "prd.env.enc · ambiente prd"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("página sem %q", want)
		}
	}
	req.Tag = ""
	b.Reset()
	_ = approveTmpl.Execute(&b, pageData(req, "x", "y"))
	if !strings.Contains(b.String(), "prd.env.enc · sem ambiente") {
		t.Fatal("arquivo sem tag não indicado")
	}
}

// T99 (page): the default badge next to the tag, and the alert when the
// folder's default changed since its last use (doc 06 §22.4, R32); none
// without a change.
func TestApprovePageDefault(t *testing.T) {
	req := &request.Request{Op: "run", File: "/cofre/github.com/voce/api/prd.env.enc", Vault: "github.com/voce/api/prd.env.enc", ProjectRoot: "/src/api", Tag: "prd", Argv: []string{"nest", "start"},
		Default: true, ByDefault: true, DefaultWas: "dev.env.enc"}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"prd.env.enc · ambiente prd · padrão", "O padrão desta pasta mudou desde o último uso: era dev.env.enc, agora prd.env.enc."} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("página sem %q", want)
		}
	}
	req.DefaultWas, req.Default = "", false
	b.Reset()
	_ = approveTmpl.Execute(&b, pageData(req, "x", "y"))
	if page, _, _ := strings.Cut(b.String(), "<script>"); strings.Contains(page, "padrão") {
		t.Fatal("selo ou alerta sem padrão")
	}
}

// T73 (page): the deletion approval lists the files with their tags and says
// what happens to them.
func TestApprovePageDelete(t *testing.T) {
	req := &request.Request{Op: "delete", File: "/cofre/a/prd.env.enc", Files: []request.FileRef{{Path: "/cofre/a/prd.env.enc", Tag: "prd"}, {Path: "/src/b/.env.enc"}}}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Excluir 2 arquivos", "a · prd.env.enc · ambiente prd", "b · .env.enc", "vão ser excluídos", "histórico", "/cofre/a/prd.env.enc<br>"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("página sem %q", want)
		}
	}
}

// Achados A6 e A7 do manual: internal commands stay out of the page, and
// removing a project lists its files.
func TestApprovePageNoInternalCommand(t *testing.T) {
	for _, req := range []*request.Request{
		{Op: "vault-remove", Argv: []string{"vault", "remove", "local/app"}, Origin: []string{"bash"}, Files: []request.FileRef{{Path: "/cofre/local/app/dev.env.enc", Tag: "dev"}}},
		{Op: "config", Argv: []string{"config", "reauth", "15 minutos"}, Origin: []string{"bash"}},
		{Op: "delete", Argv: []string{"excluir", "2"}, Origin: []string{"bash"}, Files: []request.FileRef{{Path: "/cofre/a/.env.enc"}, {Path: "/cofre/b/.env.enc"}}},
	} {
		var b bytes.Buffer
		if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
			t.Fatal(err)
		}
		page := b.String()
		if strings.Contains(page, "COMANDO") || strings.Contains(page, ">"+req.Argv[1]+"<") || !strings.Contains(strings.ToUpper(page), "PEDIDO POR") {
			t.Fatalf("%s: página com o comando interno ou sem quem pediu", req.Op)
		}
		for _, f := range req.Files {
			if !strings.Contains(page, f.Path) {
				t.Fatalf("%s: página sem o arquivo %s", req.Op, f.Path)
			}
		}
	}
	run := &request.Request{Op: "run", Argv: []string{"npm", "start"}, Origin: []string{"bash"}}
	var b bytes.Buffer
	_ = approveTmpl.Execute(&b, pageData(run, "x", "y"))
	if !strings.Contains(b.String(), "COMANDO") || !strings.Contains(b.String(), "npm") {
		t.Fatal("run sem o comando")
	}
}

// T90 (approval): the "Pasta" line names the installation that asks.
func TestApprovePageSide(t *testing.T) {
	req := &request.Request{Op: "run", File: "/src/api/.env.enc", ProjectRoot: "/src/api"}
	d := pageData(req, "x", "y")
	if d.Side == "" {
		t.Fatal("sem a instalação")
	}
	d.Side = "WSL (Ubuntu)"
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "WSL (Ubuntu) · /src/api") {
		t.Fatal("a linha Pasta não mostra a instalação")
	}
}

// Achado 79 da QA: tirar o acesso da chave deste computador (na desinstalação)
// diz que é deste computador.
func TestSubjectThisComputer(t *testing.T) {
	req := &request.Request{Op: "recipients-remove", Argv: []string{"recipients", "remove", "age1x", "este-computador"}}
	if got := subject(req); got != "Tirar o acesso deste computador ao cofre" {
		t.Errorf("título: %q", got)
	}
	req.Argv = req.Argv[:3]
	if got := subject(req); got != "Tirar o acesso de um computador" {
		t.Errorf("título sem a marca: %q", got)
	}
}
