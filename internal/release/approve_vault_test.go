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
	for _, want := range []string{"No cofre</div><div class=\"v m\">github.com/voce/api/.env.enc</div>", "Usar os segredos de api", `class="danger"`, "alterado fora do EnvGuard", "~STRIPE_SECRET_KEY", "/src/api"} {
		if !strings.Contains(page, want) {
			t.Fatalf("página sem %q", want)
		}
	}
	if strings.Contains(page, "alterações não commitadas") {
		t.Fatal("aviso do modelo antigo num arquivo do cofre")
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
	if !strings.Contains(page, "Trocar a chave de recuperação") || !strings.Contains(page, "Nenhum outro computador ganha acesso") {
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
	for _, want := range []string{"Usar os segredos de api · prd", "Arquivo e tag", "prd.env.enc · tag prd"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("página sem %q", want)
		}
	}
	req.Tag = ""
	b.Reset()
	_ = approveTmpl.Execute(&b, pageData(req, "x", "y"))
	if !strings.Contains(b.String(), "prd.env.enc · sem tag") {
		t.Fatal("arquivo sem tag não indicado")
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
	for _, want := range []string{"Excluir 2 arquivos", "/cofre/a/prd.env.enc · tag prd", "vão ser excluídos", "histórico"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("página sem %q", want)
		}
	}
}
