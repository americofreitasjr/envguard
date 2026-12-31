package homepage

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/projects"
)

// T461 (doc 06 §70): the Cofre says that the previous recovery key still
// opens, warns before taking out a key without a name, and tells an access
// that was taken from one that never came. With EG_TELAS, writes the screens.
func TestT461AccessPages(t *testing.T) {
	s, _, _ := setup(t)
	self := Computer{Key: s.Status().DeviceRecipient, Name: "Notebook da Ana", Short: "age1qyqszq…s9wxyz", This: true, Files: 3, Total: 3}
	desk := Computer{Key: keyWork, Name: "Desktop da Ana", Short: "age1nmmp9a…h7k3qx", Files: 3, Total: 3}
	v := VaultView{Exists: true, Remote: "git@github.com:ana/envguard-cofre.git", Readable: 3, Device: self.Key, Checked: true,
		Computers: []Computer{self, desk}, OldRecovery: true}
	s.Vault = func([]string, []projects.Project) VaultView { return v }
	s.VaultTest = func(string) error { return nil }
	s.VaultConnect = func(*Window, string) (string, error) { return "ok", nil }
	u, stop := serve(t, s)
	defer stop()
	check := func(name, path string, want, not []string) {
		t.Helper()
		page, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(page), 0o600)
		}
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Errorf("%s: falta %q", name, w)
			}
		}
		for _, w := range not {
			if strings.Contains(page, w) {
				t.Errorf("%s: tem %q", name, w)
			}
		}
	}
	const maybe, look = "Pode ser uma chave de recuperação. Confira antes de tirar o acesso.", "Esta pode ser uma chave de recuperação"
	check("acesso-anterior", "/cofre", []string{"A chave de recuperação anterior ainda abre o cofre.", "no computador em que você a criou"}, []string{maybe, look, "Abrir a Configuração"})
	v.RecoveryHere = true
	check("acesso-anterior-aqui", "/cofre", []string{"feche a anterior em Configuração → Recuperação", "Abrir a Configuração"}, []string{"no computador em que você a criou"})

	v.OldRecovery = false
	v.Computers = append(v.Computers, Computer{Key: keyRec, Short: "age1recupe…c9d8f7", Files: 3, Total: 3})
	check("acesso-sem-nome", "/cofre", []string{"Chave sem nome", maybe, look}, []string{">Sem nome", "anterior ainda abre"})
	v.Computers[2].SaysRecovery = true
	check("acesso-diz-ser", "/cofre", []string{"Diz ser a chave de recuperação", look}, []string{"Chave sem nome"})

	v = VaultView{Exists: true, Remote: v.Remote, NoAccess: 3, Device: self.Key, Checked: true, Computers: []Computer{desk}}
	check("acesso-ainda-nao", "/cofre", []string{"Este computador ainda não lê"}, []string{"foi tirado"})
	v.LostAt = "30/12/2026"
	check("acesso-tirado", "/cofre", []string{"Este computador não abre mais o cofre", "foi tirado em 30/12/2026", self.Key}, []string{"ainda não lê"})
	check("acesso-tirado-inicio", "", []string{"Este computador não abre mais 3 arquivos do cofre", "foi tirado em 30/12/2026"}, []string{"ainda não lê"})
}
