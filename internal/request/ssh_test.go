package request

import (
	"fmt"
	"testing"
)

// Doc 06 §41.4: the audit names the server, the address and the key of an SSH
// request, and leaves out what is empty.
func TestAuditFieldsSSH(t *testing.T) {
	f := (&Request{Op: "ssh", SSH: &SSH{Server: "prod", User: "ana", Addr: "::1", Port: 2222, Key: "Trabalho", HostKey: "SHA256:x"}}).AuditFields()
	for k, want := range map[string]string{"server": "prod", "ssh_user": "ana", "address": "[::1]:2222", "ssh_key": "Trabalho", "host_key": "SHA256:x"} {
		if f[k] != want {
			t.Errorf("%s = %v, esperado %q", k, f[k], want)
		}
	}
	for _, k := range []string{"new_host_key", "old_key"} {
		if v, ok := f[k]; ok {
			t.Errorf("%s vazio na auditoria: %v", k, v)
		}
	}
	if _, ok := (&Request{SSH: &SSH{Key: "x"}}).AuditFields()["address"]; ok {
		t.Error("endereço sem servidor")
	}
}

// T411 (doc 06 §63.4): the audit keeps the way and the ports of a connection,
// and the approval names them.
func TestT411SSHWayAndPorts(t *testing.T) {
	s := &SSH{Server: "banco"}
	if s.Way() != "" || s.Opens() || s.Locals() != "" || s.Many() {
		t.Errorf("direto e sem portas: %+v", s)
	}
	f := (&Request{SSH: s}).AuditFields()
	for _, k := range []string{"via", "ports", "tunnel_only"} {
		if _, ok := f[k]; ok {
			t.Errorf("auditoria com %s sem motivo", k)
		}
	}
	s.Ports = []SSHPort{{5433, "10.0.0.8:5432"}}
	if s.Locals() != "5433" || s.Many() {
		t.Errorf("uma porta: %q", s.Locals())
	}
	s.Via, s.Tunnel, s.Socks = []SSHHop{{Server: "a"}, {Server: "b"}}, true, 1080
	s.Ports = append(s.Ports, SSHPort{6380, "cache:6379"})
	if s.Way() != "a → b → banco" || s.Locals() != "5433, 6380 e 1080" || !s.Many() || !s.Opens() {
		t.Errorf("%q, %q", s.Way(), s.Locals())
	}
	f = (&Request{SSH: s}).AuditFields()
	if got := fmt.Sprint(f["via"], f["ports"], f["tunnel_only"]); got != "[a b] [5433 → 10.0.0.8:5432 6380 → cache:6379 1080 → proxy] true" {
		t.Errorf("auditoria: %s", got)
	}
}
