package release

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T354 (doc 06 §58.5): the approval shows who gets, loses and keeps access,
// with every key whole; the phone shows the name, the beginning and the end,
// and says there is more on the computer. With EG_TELAS, writes the screens.
func TestT354AccessOnApproval(t *testing.T) {
	const a = "age1nmmp9aqefx36trzwsy4v9vyx53c0n5tdp0dkl86gjsfrd4v7lapsh7k3qx"
	const b = "age17f83lva5rxm5jsqd29hkvykqtcpq86e5h54g0lnrxkgsjdtkwdkq4zw2mt"
	files := []request.FileRef{{Path: "/cofre/a/.env.enc", Label: "api · .env"}, {Path: "/cofre/b/.env.enc", Label: "loja · .env"}}
	add := &request.Access{Add: []request.Holder{{Name: "Notebook do trabalho", Key: a}}, Stay: []request.Holder{{Name: "Desktop da Ana (este computador)", Key: b}}}
	for name, c := range map[string]struct {
		req  *request.Request
		want []string
	}{
		"dar":      {&request.Request{Op: "recipients-add", Argv: []string{"recipients", "add", a}, Files: files, Access: add}, []string{"Ganha acesso", "Notebook do trabalho", "Continua com acesso", "Desktop da Ana", "vai abrir o cofre inteiro"}},
		"tirar":    {&request.Request{Op: "recipients-remove", Argv: []string{"recipients", "remove", a}, Files: files, Access: &request.Access{Leave: add.Add, Stay: add.Stay}}, []string{"Perde o acesso", "sem nome"}},
		"conferir": {&request.Request{Op: "access-check", Argv: []string{"cofre", "conferir"}, Access: &request.Access{Stay: add.Add}}, []string{"Você reconhece", "Confirmar quem pode abrir", "Nenhum arquivo muda"}},
		"recupera": {&request.Request{Op: "recipients-recover", Argv: []string{"recovery", "restore"}, Files: files, Access: &request.Access{Add: add.Add, Leave: add.Stay}}, []string{"clique em Negar", "Perde o acesso"}},
		"criar":    {&request.Request{Op: "recovery-new", Argv: []string{"recovery", "create"}}, []string{"Criar uma chave de recuperação", "abre também com esta chave"}},
	} {
		if name == "tirar" {
			c.req.Access.Leave = []request.Holder{{Key: a}}
		}
		var buf bytes.Buffer
		if err := approveTmpl.Execute(&buf, pageData(c.req, "x", "y")); err != nil {
			t.Fatal(name, err)
		}
		page := buf.String()
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, "aprovar-"+name+".html"), buf.Bytes(), 0o600)
		}
		for _, w := range c.want {
			if !strings.Contains(page, w) {
				t.Errorf("%s sem %q", name, w)
			}
		}
		if c.req.Access != nil {
			plain := strings.NewReplacer("<b>", "", "</b>", "").Replace(page)
			for _, k := range [][]request.Holder{c.req.Access.Add, c.req.Access.Leave, c.req.Access.Stay} {
				for _, h := range k {
					if !strings.Contains(plain, h.Key) {
						t.Errorf("%s não mostra a chave inteira", name)
					}
				}
			}
			if !needsPage(c.req) {
				t.Errorf("%s: o celular não diz que há mais para ver", name)
			}
		}
	}
	req := &request.Request{Op: "recipients-add", Access: add}
	if _, who := phoneQuestion(req); who != "Notebook do trabalho (age1nmmp9aq…h7k3qx)" {
		t.Errorf("celular: %q", who)
	}
	req = &request.Request{Op: "recipients-add", Access: &request.Access{Add: []request.Holder{{Name: "<b>Ana</b>", Key: a}}}}
	var buf bytes.Buffer
	_ = approveTmpl.Execute(&buf, pageData(req, "x", "y"))
	if strings.Contains(buf.String(), "<b><b>Ana") {
		t.Error("o nome entra como HTML")
	}
}

// T361: the approvals of Fechar a chave anterior and Completar o acesso.
func TestT361BuildingApprovals(t *testing.T) {
	for op, want := range map[string][]string{
		"recovery-close":      {"Fechar a chave de recuperação anterior", "deixa de abrir os arquivos de agora"},
		"recipients-complete": {"Completar o acesso ao cofre", "passam a abrir também os arquivos que faltam"},
	} {
		req := &request.Request{Op: op, Files: []request.FileRef{{Path: "/cofre/a/.env.enc"}}, Access: &request.Access{Leave: []request.Holder{{Name: "x", Key: "age1x"}}}}
		var b bytes.Buffer
		if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(b.String(), w) {
				t.Errorf("%s sem %q", op, w)
			}
		}
	}
}
