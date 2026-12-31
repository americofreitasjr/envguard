package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/projects"
)

// vaultPages serves s with the view v and checks pages; with EG_TELAS, writes
// the screens.
func vaultPages(t *testing.T, s *Server, v *VaultView) (string, func(name, path string, want, not []string)) {
	t.Helper()
	s.Vault = func([]string, []projects.Project) VaultView { return *v }
	s.VaultTest = func(string) error { return nil }
	s.VaultConnect = func(*Window, string) (string, error) { return "ok", nil }
	u, stop := serve(t, s)
	t.Cleanup(stop)
	return u, func(name, path string, want, not []string) {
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
		if n := strings.Count(page, `id="minha-chave"`); path == "/cofre" && n != 1 {
			t.Errorf("%s: a chave deste computador aparece %d vezes", name, n)
		}
	}
}

// T462 (doc 06 §71): the Cofre shows the whole key of this computer exactly
// once, with Copiar chave, in every state: without a vault, waiting, without
// access, with access, in a conflict and with an empty vault.
func TestT462KeyInTheCofre(t *testing.T) {
	s, _, _ := setup(t)
	self := Computer{Key: s.Status().DeviceRecipient, Name: "Notebook da Ana", Short: "age1qyqszq…s9wxyz", This: true, Files: 3, Total: 3}
	desk := Computer{Key: keyWork, Name: "Desktop da Ana", Short: "age1nmmp9a…h7k3qx", Files: 3, Total: 3}
	const remote = "git@github.com:ana/envguard-cofre.git"
	v := VaultView{Dir: "/home/ana/.local/share/envguard/cofre"}
	var wait AccessWaitView
	s.AccessWait = func() AccessWaitView { return wait }
	u, check := vaultPages(t, s, &v)
	key := []string{self.Key, `data-copia="` + self.Key + `"`, "Copiar chave"}
	const alone = "Outro computador seu precisa dela para dar acesso a este."

	check("71-sem-cofre", "/cofre", append(key, "Escolha como começar", alone), []string{`id="conectar"`})
	v = VaultView{Exists: true, Remote: remote, Device: self.Key, Checked: true}
	check("71-vazio", "/cofre", append(key, alone), nil)
	v.Computers, v.Readable = []Computer{self, desk}, 3
	check("71-dois", "/cofre", append(key, ">Trocar</a>", desk.Short, "abra o EnvGuard → Cofre e copie a chave dele. Em versões anteriores, ela fica em Configuração."), []string{alone, self.Short})
	v.Remote, v.Computers = "", []Computer{self}
	check("71-sem-repositorio", "/cofre", append(key, ">Conectar</a>", "sem cópia"), []string{alone})
	v = VaultView{Exists: true, Remote: remote, Device: self.Key, NoAccess: 3, Checked: true, Computers: []Computer{desk}}
	check("71-sem-acesso", "/cofre", append(key, "Este computador ainda não lê"), []string{alone})
	v.NoAccess, v.Readable, v.Computers = 1, 2, []Computer{self, desk}
	check("71-parcial", "/cofre", append(key, "Este computador ainda não lê 1 arquivo", self.Short), []string{alone})
	wait = AccessWaitView{Waiting: true, Side: "Windows"}
	check("71-esperando", "/cofre", append(key, "Esperando o acesso do Windows"), []string{alone})
	wait = AccessWaitView{}

	// A conflict takes the place of the box about the access.
	s.syncState([]VaultConflict{{File: "loja/dev.env.enc", What: "DB_URL"}}, nil)
	v.Behind = 1
	check("71-conflito", "/cofre", append(key, "A sincronização parou"), []string{"Este computador ainda não lê"})
	_ = u
}

// T463 (doc 06 §71): Configuração no longer has the key nor the repository,
// only the way to the Cofre, and its old addresses do not answer.
func TestT463ConfigPointsToTheCofre(t *testing.T) {
	s, _, _ := setup(t)
	base := s.Status
	s.Status = func() Status {
		st := base()
		st.VaultExists, st.VaultRemote = true, "git@github.com:ana/envguard-cofre.git"
		return st
	}
	v := VaultView{Exists: true, Remote: "git@github.com:ana/envguard-cofre.git", Readable: 1}
	u, check := vaultPages(t, s, &v)
	check("71-configuracao", "/configuracao", []string{"Repositório e computadores ficam no Cofre", "Abrir o Cofre", "Chave de recuperação"},
		[]string{s.Status().DeviceRecipient, "envguard-cofre.git", `id="conectar"`, `id="minha-chave"`})
	page, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	for _, p := range []string{"/configuracao/repositorio", "/configuracao/criar-repositorio"} {
		if code, _ := postValues(t, u+p, url.Values{"csrf": {csrf}, "url": {"git@github.com:ana/x.git"}}); code != http.StatusNotFound {
			t.Errorf("%s respondeu %d", p, code)
		}
	}
}
