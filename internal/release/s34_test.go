package release

import (
	"bytes"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T197 (página): desinstalar e tirar o acesso é um pedido só; a aprovação
// mostra as duas ações, o final da chave e os arquivos que serão cifrados de
// novo (doc 06 §34.1). Sem "tirar o acesso", a página é a de antes.
func TestT197UninstallRevokeApprovalPage(t *testing.T) {
	key := "age1qyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqs9wxyz"
	req := &request.Request{Op: "uninstall", Argv: []string{"uninstall", "tudo", UninstallRevokeMark, key},
		Files: []request.FileRef{{Path: "/cofre/github.com/voce/api/.env.enc", Label: "api · .env"}, {Path: "/cofre/local/painel/.env.enc", Label: "painel · .env"}}}
	d := pageData(req, "x", "y")
	if d.Subject != "Desinstalar o EnvGuard deste computador e tirar o acesso dele ao cofre" {
		t.Fatalf("assunto: %q", d.Subject)
	}
	if d.KeyEnd != "wxyz" || len(d.Actions) != 2 {
		t.Fatalf("final da chave %q, ações %q", d.KeyEnd, d.Actions)
	}
	var b bytes.Buffer
	if err := approveTmpl.Execute(&b, d); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, want := range []string{"CHAVE QUE VAI PERDER O ACESSO", "wxyz", "Um pedido só, com duas ações", "o programa, a chave, o cofre local e a auditoria",
		"Tirar o acesso deste computador ao cofre", "api · .env", "painel · .env", "Arquivos (2)"} {
		if !strings.Contains(page, want) {
			t.Errorf("página sem %q", want)
		}
	}
	// Só o programa: a outra ação diz o que fica.
	req.Argv[1] = "programa"
	if d := pageData(req, "x", "y"); !strings.Contains(d.Actions[0], "o cofre e a auditoria continuam") {
		t.Fatalf("ação de só o programa: %q", d.Actions[0])
	}
	// Sem tirar o acesso: uma ação só, sem chave.
	plain := &request.Request{Op: "uninstall", Argv: []string{"uninstall", "tudo"}}
	if d := pageData(plain, "x", "y"); d.KeyEnd != "" || d.Actions != nil || !strings.Contains(d.Subject, "(remover tudo)") {
		t.Fatalf("desinstalação simples: %+v", d)
	}
	if UninstallRevokeKey(&request.Request{Op: "recipients-remove", Argv: []string{"recipients", "remove", UninstallRevokeMark, key}}) != "" {
		t.Fatal("a marca vale fora da desinstalação")
	}
}

// T197 (página): only the name left to take, no file: the action says so.
func TestT197UninstallRevokeNoFilesPage(t *testing.T) {
	key := "age1qyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqs9wxyz"
	req := &request.Request{Op: "uninstall", Argv: []string{"uninstall", "programa", UninstallRevokeMark, key}}
	d := pageData(req, "x", "y")
	if len(d.Actions) != 2 || strings.Contains(d.Actions[1], "arquivos abaixo") || !strings.Contains(d.Actions[1], "lista de computadores") {
		t.Fatalf("ações: %q", d.Actions)
	}
}
