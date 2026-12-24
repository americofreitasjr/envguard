package release

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// T251 (doc 06 §41.5): the approval page and the phone say where, with which
// key and what will run; an open session, a server from another computer and
// a changed identity are highlighted. With EG_TELAS, writes the pages there.
func TestT251SSHApprovalPages(t *testing.T) {
	base := request.SSH{Server: "servidor-prod", User: "deploy", Addr: "10.0.0.5", Port: 2222, HostKey: "SHA256:ServidorFicticioAAAAAAAAAAAAAAAAAAAAAAAAAAA", Key: "Trabalho", KeyFP: "SHA256:ChaveFicticiaAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}
	cases := []struct {
		name, op string
		edit     func(*request.SSH)
		want     []string
		phone    string
	}{
		{"aprovar-comando", "ssh", func(s *request.SSH) { s.Command = "docker ps <x>" }, []string{"Conectar em servidor-prod como deploy", "COMANDO NO SERVIDOR", "docker ps &lt;x&gt;", "deploy@10.0.0.5, porta 2222", "SHA256:Servidor", "SHA256:Chave"}, "Rodar um comando por SSH?"},
		{"aprovar-aberta", "ssh", func(s *request.SSH) { s.From = "NOTE-ANA" }, []string{"SESSÃO ABERTA", "qualquer comando neste servidor", "cadastrado em outro computador (NOTE-ANA)"}, "Conectar por SSH, sessão aberta?"},
		{"aprovar-teste", "ssh-test", nil, []string{"Testar a conexão com servidor-prod"}, "Testar a conexão SSH?"},
		{"aprovar-instalar", "ssh-install", func(s *request.SSH) { s.OldKey, s.OldKeyFP = "id_rsa", "SHA256:Velha" }, []string{"Instalar a chave Trabalho em servidor-prod", "Chave a instalar", "Entra com", "id_rsa"}, "Instalar a chave SSH Trabalho?"},
		{"aprovar-tirar", "ssh-remove-old", func(s *request.SSH) { s.OldKey, s.OldKeyFP = "id_rsa", "SHA256:Velha" }, []string{"Tirar a chave antiga (id_rsa)", "Chave a tirar"}, "Tirar a chave SSH id_rsa?"},
		{"aprovar-mudou", "ssh-host", func(s *request.SSH) { s.Key, s.KeyFP, s.NewHostKey = "", "", "SHA256:NovaIdent" }, []string{"Identificação salva", "SHA256:NovaIdent", "se passando por ele"}, "Aceitar a nova identificação?"},
		{"aprovar-excluir", "ssh-delete", func(s *request.SSH) {
			*s = request.SSH{Key: "Trabalho", KeyFP: "SHA256:Chave", Servers: []string{"servidor-prod", "vps"}}
		}, []string{"Excluir a chave SSH Trabalho", "servidor-prod, vps"}, ""},
	}
	for _, c := range cases {
		s := base
		if c.edit != nil {
			c.edit(&s)
		}
		req, err := request.NewNoFile(c.op, []string{"ssh", "x"})
		if err != nil {
			t.Fatal(err)
		}
		req.Files = []request.FileRef{{Path: "/home/ana/cofre/ssh/k1.env.enc", SHA256: "x"}}
		req.SSH, req.Cwd, req.Origin = &s, "/home/ana/api", []string{"bash", "claude"}
		var b bytes.Buffer
		if err := approveTmpl.Execute(&b, pageData(req, "x", "y")); err != nil {
			t.Fatal(err)
		}
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, c.name+".html"), b.Bytes(), 0o600)
		}
		for _, w := range c.want {
			if !strings.Contains(b.String(), w) {
				t.Errorf("%s: página sem %q", c.name, w)
			}
		}
		if strings.Contains(b.String(), "k1.env.enc") {
			t.Errorf("%s: mostra o arquivo do cofre", c.name)
		}
		if q, _ := phoneQuestion(req); c.phone != "" && q != c.phone {
			t.Errorf("%s: celular %q", c.name, q)
		}
	}
	if got, cut := shortCommand("true; " + strings.Repeat("x", 2000) + "; rm -rf /"); !cut || !strings.Contains(got, "corte: veja inteiro no computador") {
		t.Errorf("comando comprido cortado sem aviso: %q", got)
	}
}
