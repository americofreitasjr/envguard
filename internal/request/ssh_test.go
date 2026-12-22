package request

import "testing"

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
