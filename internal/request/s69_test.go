package request

import (
	"reflect"
	"testing"
)

// R67 (doc 06 §69.9): everything of every server of an approval for several is
// in the hash, and the audit gets only the names.
func TestSSHTargetsInTheHash(t *testing.T) {
	build := func(change func(*SSH)) *Request {
		s := &SSH{Key: "Trabalho", KeyFP: "SHA256:Nova", Targets: []SSHTarget{
			{SSHHop: SSHHop{Server: "prod", User: "deploy", Addr: "10.0.0.5", Port: 22, HostKey: "SHA256:Prod", Key: "Antiga", KeyFP: "SHA256:Antiga"}},
			{SSHHop: SSHHop{Server: "banco", User: "ana", Addr: "10.0.0.9", Port: 22, HostKey: "SHA256:Banco", Key: "Antiga", KeyFP: "SHA256:Antiga"},
				Via: []SSHHop{{Server: "bastion"}}, Drops: []SSHKeyName{{"Velha", "SHA256:Velha"}}},
		}}
		if change != nil {
			change(s)
		}
		return &Request{Op: "ssh-install", SSH: s}
	}
	base := build(nil)
	seen := map[string]string{base.Hash(): "sem mudança"}
	for name, change := range map[string]func(*SSH){
		"servidor a mais": func(s *SSH) { s.Targets = append(s.Targets, SSHTarget{SSHHop: SSHHop{Server: "outro"}}) },
		"nome":            func(s *SSH) { s.Targets[1].Server = "x" },
		"usuário":         func(s *SSH) { s.Targets[1].User = "root" },
		"endereço":        func(s *SSH) { s.Targets[1].Addr = "10.0.0.10" },
		"porta":           func(s *SSH) { s.Targets[1].Port = 2222 },
		"identificação":   func(s *SSH) { s.Targets[1].HostKey = "SHA256:Outra" },
		"chave de hoje":   func(s *SSH) { s.Targets[1].KeyFP = "SHA256:Outra" },
		"caminho":         func(s *SSH) { s.Targets[1].Via[0].Addr = "10.0.0.1" },
		"outro PC":        func(s *SSH) { s.Targets[1].From = "NOTE-ANA" },
		"chave a tirar":   func(s *SSH) { s.Targets[1].Drops[0].FP = "SHA256:Outra" },
		"arquivo":         func(s *SSH) { s.KeyFile = "id_rsa" },
		"guardar antes":   func(s *SSH) { s.Keep = true },
		"voltam a outra":  func(s *SSH) { s.Back = []string{"prod"} },
	} {
		h := build(change).Hash()
		if other := seen[h]; other != "" {
			t.Errorf("%s dá o mesmo hash que %s", name, other)
		}
		seen[h] = name
	}
	if w := base.SSH.Targets[1].Way(); w != "bastion → banco" {
		t.Errorf("caminho = %q", w)
	}
	f := build(func(s *SSH) { s.KeyFile = "id_rsa" }).AuditFields()
	if !reflect.DeepEqual(f["servers"], []string{"prod", "banco"}) || f["filename"] != "id_rsa" {
		t.Errorf("auditoria = %v", f)
	}
}
