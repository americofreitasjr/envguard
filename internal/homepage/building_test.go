package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/projects"
)

// T361 (doc 06 §58.8): the pages say who does not open the whole vault, offer
// to close the previous recovery key only after the new one was checked, and
// warn before the last door closes. With EG_TELAS, writes the screens.
func TestT361BuildingPages(t *testing.T) {
	s, _, _ := setup(t)
	base := s.Status
	old, checked, last := true, "", true
	s.Status = func() Status {
		st := base()
		st.RecoveryRecipient, st.OldRecoveryOpens, st.RecoveryChecked = keyRec, old, checked
		st.PreviousRecovery = []string{"/home/ana/recuperacao-envguard.txt"}
		return st
	}
	self := Computer{Key: base().DeviceRecipient, Name: "Desktop da Ana", Short: "age1qyqszq…s9wxyz", This: true, Files: 3, Total: 3}
	v := VaultView{Exists: true, Remote: "git@github.com:ana/envguard-cofre.git", Readable: 3, Device: self.Key, Checked: true,
		Computers: []Computer{self, {Key: keyWork, Name: "Notebook do trabalho", Short: "age1nmmp9a…h7k3qx", Files: 1, Total: 3}},
		Half:      []HalfDoor{{Name: "Notebook do trabalho", Missing: 2}}}
	s.Vault = func([]string, []projects.Project) VaultView { return v }
	completed, closed := 0, 0
	s.IncludeRecovery = func(*Window) (string, error) { completed++; return "Pronto.", nil }
	s.CloseOldRecovery = func(*Window) (string, error) { closed++; return "Fechada.", nil }
	s.RecoveryPrevious = func() (string, error) { return "", nil }
	s.RecoveryCheck = func([]byte) error { return nil }
	s.SetWindow = func(*Window, int) (string, error) { return "", nil }
	s.NewRecovery = func(*Window, string) (string, error) { return "", nil }
	s.Uninstall = func([]string) UninstallView { return UninstallView{Which: "WSL", HasRemote: true, LastDoor: last} }
	var lost []bool
	s.UninstallRun = func(_ *Window, all, revoke, lose bool) error {
		lost = append(lost, lose)
		return errors.New("parou aqui")
	}
	u, stop := serve(t, s)
	defer stop()
	shot := func(name, path string) string {
		page, _ := do(t, http.MethodGet, u+path, http.StatusOK)
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(page), 0o600)
		}
		return page
	}
	p := shot("predio-inicio", "")
	if !strings.Contains(p, "Notebook do trabalho não abre 2 arquivos.") || !strings.Contains(p, "Completar o acesso") {
		t.Error("o Início não diz quem não abre tudo")
	}
	if strings.Contains(p, "Feche a chave de recuperação anterior") {
		t.Error("pede para fechar a anterior antes de conferir a nova")
	}
	if p := shot("predio-cofre", "/cofre"); !strings.Contains(p, "Completar o acesso") {
		t.Error("o Cofre não oferece completar")
	}
	p = shot("predio-anterior", "/configuracao")
	if !strings.Contains(p, "Continua abrindo o cofre até você guardar e conferir a nova.") || strings.Contains(p, "Fechar a chave anterior") || strings.Contains(p, "Apagar a chave anterior") {
		t.Error("a anterior pode ser fechada ou apagada antes da conferência")
	}
	checked = "28/12/2026"
	p = shot("predio-fechar", "/configuracao")
	if !strings.Contains(p, "Fechar a chave anterior") || strings.Contains(p, "Apagar a chave anterior") {
		t.Error("conferida a nova, falta o botão de fechar")
	}
	if !strings.Contains(shot("predio-inicio2", ""), "Feche a chave de recuperação anterior") {
		t.Error("o Início não lembra de fechar a anterior")
	}
	csrf := csrfRe.FindStringSubmatch(p)[1]
	for _, path := range []string{"/config/recuperacao/fechar-anterior", "/config/incluir-recuperacao"} {
		if code, _ := postValues(t, u+path, url.Values{}); code != http.StatusForbidden {
			t.Errorf("%s sem o token: %d", path, code)
		}
		if code, _ := postValues(t, u+path, url.Values{"csrf": {csrf}}); code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
	}
	if closed != 1 || completed != 1 {
		t.Errorf("fechou %d, completou %d", closed, completed)
	}

	checked, v.Computers = "", v.Computers[:1]
	p = shot("predio-desinstalar", "/desinstalar")
	if !strings.Contains(p, "ninguém mais abre os seus segredos") || strings.Count(p, `name="perder"`) != 1 || strings.Contains(p, `name="tirar"`) {
		t.Error("a página não avisa da última porta, ou oferece tirar o acesso")
	}
	form := url.Values{"csrf": {csrf}, "modo": {"tudo"}, "li": {"1"}, "confirma": {"remover"}}
	_, _ = postValues(t, u+"/desinstalar/remover", form)
	form.Set("perder", "1")
	_, _ = postValues(t, u+"/desinstalar/remover", form)
	form.Set("modo", "programa")
	_, _ = postValues(t, u+"/desinstalar/remover", form)
	if len(lost) != 3 || lost[0] || !lost[1] || lost[2] {
		t.Errorf("perder de propósito: %v", lost)
	}
	last = false
	if p := shot("predio-desinstalar2", "/desinstalar"); strings.Contains(p, `name="perder"`) || strings.Count(p, `name="tirar"`) != 2 {
		t.Error("com outra porta, a página mudou")
	}
}
