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
	// many is a request for two servers.
	many := func(edit func([]request.SSHTarget)) func(*request.SSH) {
		return func(s *request.SSH) {
			ts := []request.SSHTarget{
				{SSHHop: request.SSHHop{Server: s.Server, User: s.User, Addr: s.Addr, Port: s.Port, HostKey: s.HostKey, Key: "Antiga", KeyFP: "SHA256:Antiga"}},
				{SSHHop: request.SSHHop{Server: "banco", User: "ana", Addr: "10.0.0.9", Port: 22, HostKey: "SHA256:IdentBanco", Key: "Antiga", KeyFP: "SHA256:Antiga"}},
			}
			edit(ts)
			*s = request.SSH{Key: s.Key, KeyFP: s.KeyFP, Targets: ts}
		}
	}
	cases := []struct {
		name, op string
		edit     func(*request.SSH)
		want     []string
		phone    string
	}{
		{"aprovar-comando", "ssh", func(s *request.SSH) { s.Command = "docker ps <x>" }, []string{"Conectar em servidor-prod como deploy", "COMANDO NO SERVIDOR", "docker ps &lt;x&gt;", "deploy@10.0.0.5, porta 2222", "SHA256:Servidor", "SHA256:Chave"}, "Rodar um comando por SSH?"},
		{"aprovar-aberta", "ssh", func(s *request.SSH) { s.From = "NOTE-ANA" }, []string{"SESSÃO ABERTA", "qualquer comando neste servidor", "cadastrado em outro computador (NOTE-ANA)"}, "Conectar por SSH, sessão aberta?"},
		{"aprovar-caminho", "ssh", func(s *request.SSH) {
			s.Via = []request.SSHHop{{Server: "bastion", User: "ana", Addr: "bastion.exemplo.com", Port: 22, HostKey: "SHA256:IdentBastion", Key: "Trabalho", KeyFP: "SHA256:ChaveBastion"}}
			s.Ports, s.Socks = []request.SSHPort{{Local: 5433, Dest: "10.0.0.8:5432"}}, 1080
		}, []string{"SESSÃO ABERTA", "este computador → bastion → servidor-prod", "5433 → 10.0.0.8:5432", "1080 → proxy", "as portas 5433 e 1080", "qualquer programa deste computador", "ana@bastion.exemplo.com", "SHA256:IdentBastion", "SHA256:ChaveBastion", "qualquer comando neste servidor"}, "Conectar por SSH, sessão aberta?"},
		{"aprovar-tunel", "ssh", func(s *request.SSH) {
			s.Tunnel, s.Ports = true, []request.SSHPort{{Local: 5433, Dest: "10.0.0.8:5432"}}
		}, []string{"Abrir túnel por servidor-prod", "SÓ OS TÚNEIS", "pode usar a porta 5433"}, "Abrir túnel por SSH?"},
		{"aprovar-ler", "ssh-read", func(s *request.SSH) {
			s.HostKey, s.Key, s.KeyFP = "", "", ""
			s.Via = []request.SSHHop{{Server: "bastion", User: "ana", Addr: "b", Port: 22, HostKey: "SHA256:IdentBastion", Key: "Trabalho", KeyFP: "SHA256:ChaveBastion"}}
		}, []string{"Ler a identificação de servidor-prod, passando por bastion", "só para ler a identificação", "SHA256:IdentBastion"}, "Ler a identificação do servidor?"},
		{"aprovar-teste", "ssh-test", nil, []string{"Testar a conexão com servidor-prod"}, "Testar a conexão SSH?"},
		{"aprovar-instalar", "ssh-install", many(func(ts []request.SSHTarget) {
			ts[0].Key, ts[0].KeyFP, ts[1].From = "id_rsa", "SHA256:Velha", "NOTE-ANA"
			ts[1].Via = []request.SSHHop{{Server: "bastion", User: "ana", Addr: "b", Port: 22, HostKey: "SHA256:IdentBastion", Key: "Trabalho", KeyFP: "SHA256:ChaveBastion"}}
		}), []string{"Instalar e testar a chave Trabalho em 2 servidores", "Chave a instalar", "entra com id_rsa", "SHA256:Velha", "deploy@10.0.0.5, porta 2222", "ana@10.0.0.9, porta 22", "SHA256:IdentBanco",
			"este computador → bastion → banco", "SHA256:IdentBastion", "SHA256:ChaveBastion", "banco foi cadastrado em outro computador (NOTE-ANA)", "Nenhuma chave é removida."}, "Instalar e testar a chave Trabalho em 2 servidores?"},
		{"aprovar-ler-varios", "ssh-read", many(func([]request.SSHTarget) {}), []string{"Ler a identificação de 2 servidores", "Nenhum comando roda"}, "Ler a identificação de 2 servidores?"},
		{"aprovar-apagar-arquivo", "ssh-file-delete", func(s *request.SSH) {
			*s = request.SSH{Key: "Antiga", KeyFP: "SHA256:Chave", KeyFile: "id_rsa", Keep: true}
		}, []string{"Guardar a chave Antiga no cofre e apagar o arquivo id_rsa", "Arquivo a apagar", "GitHub"}, "Guardar a chave Antiga no cofre e apagar o arquivo id_rsa?"},
		{"aprovar-tirar", "ssh-remove-old", func(s *request.SSH) {
			many(func(ts []request.SSHTarget) {
				ts[0].Drops, ts[1].Drops = []request.SSHKeyName{{Name: "id_rsa", FP: "SHA256:Velha"}}, []request.SSHKeyName{{Name: "id_rsa", FP: "SHA256:Velha"}}
			})(s)
			s.Key, s.KeyFP = "", ""
		}, []string{"Tirar a chave id_rsa de 2 servidores", "Chave a tirar", "SHA256:Velha", "outros computadores"}, "Tirar a chave id_rsa de 2 servidores?"},
		{"aprovar-mudou", "ssh-host", func(s *request.SSH) { s.Key, s.KeyFP, s.NewHostKey = "", "", "SHA256:NovaIdent" }, []string{"Identificação salva", "SHA256:NovaIdent", "se passando por ele"}, "Aceitar a nova identificação?"},
		{"aprovar-excluir", "ssh-delete", func(s *request.SSH) {
			*s = request.SSH{Key: "Trabalho", KeyFP: "SHA256:Chave", Servers: []string{"servidor-prod", "vps"}, Back: []string{"banco"}}
		}, []string{"Excluir a chave SSH Trabalho", "Ficam sem chave no EnvGuard:</b> servidor-prod, vps.", "Voltam a usar outra chave:</b> banco."}, ""},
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

// T411 (doc 06 §63.4): approving only on the phone shows the way and every
// port; the command, when there is one, stays exact.
func TestT411PhoneShowsTunnels(t *testing.T) {
	req := &request.Request{Op: "ssh", SSH: &request.SSH{Server: "banco", User: "ana", Via: []request.SSHHop{{Server: "bastion"}},
		Ports: []request.SSHPort{{Local: 5433, Dest: "10.0.0.8:5432"}, {Local: 6380, Dest: "cache:6379"}}, Socks: 1080}}
	if _, who := phoneQuestion(req); who != "banco como ana, por bastion" {
		t.Errorf("quem: %q", who)
	}
	got, partial := phoneCommand(req)
	for _, w := range []string{"porta 5433 → 10.0.0.8:5432", "porta 6380 → cache:6379", "porta 1080 → proxy"} {
		if !strings.Contains(got, w) {
			t.Errorf("o celular não mostra %q: %q", w, got)
		}
	}
	if partial || !quiet(req) {
		t.Error("tudo está no celular: não precisa da página")
	}
	req.SSH.Ports, req.SSH.Socks, req.SSH.Command = nil, 0, "docker ps"
	if got, _ := phoneCommand(req); got != "docker ps" {
		t.Errorf("comando: %q", got)
	}
}

// Doc 06 §69.2: the phone shows how many servers and their names; when they do
// not fit, or one came from another computer, it asks to look at the computer.
func TestPhoneTargets(t *testing.T) {
	req := &request.Request{Op: "ssh-install", SSH: &request.SSH{Key: "Nova"}}
	add := func(name string) {
		req.SSH.Targets = append(req.SSH.Targets, request.SSHTarget{SSHHop: request.SSHHop{Server: name}})
	}
	add("prod")
	add("banco")
	q, who := phoneQuestion(req)
	if _, partial := phoneCommand(req); q != "Instalar e testar a chave Nova em 2 servidores?" || who != "prod e banco" || partial {
		t.Errorf("%q %q %v", q, who, partial)
	}
	req.SSH.Targets[1].From = "NOTE-ANA"
	if _, partial := phoneCommand(req); !partial {
		t.Error("servidor de outro computador só aparece na página")
	}
	req.SSH.Targets[1].From = ""
	for i := range 8 {
		add(strings.Repeat("x", i+1))
	}
	_, who = phoneQuestion(req)
	if _, partial := phoneCommand(req); !partial || !strings.Contains(who, "mais 4") {
		t.Errorf("lista comprida: %q %v", who, partial)
	}
}
