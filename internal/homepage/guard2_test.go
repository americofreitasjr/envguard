package homepage

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
)

var countRe = regexp.MustCompile(`<span class="count">([^<]*)</span>`)

// The count of a project in Projetos: "1 arquivo" for one, "2 arquivos" for two.
func TestHomeProjectFileCount(t *testing.T) {
	s, dir, _ := setup(t)
	id, _ := age.GenerateX25519Identity()
	log := audit.Open(s.AuditPath)
	for _, f := range []string{
		filepath.Join(dir, "loja", ".env.enc"),
		filepath.Join(dir, "painel", ".env.enc"),
		filepath.Join(dir, "painel", ".env.staging.enc"),
	} {
		writeEnc(t, f, id, "K="+canary+"\n")
		_ = log.Append("requested", "r", map[string]any{"op": "run", "file": f})
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	got := map[string]int{}
	for _, m := range countRe.FindAllStringSubmatch(page, -1) {
		got[m[1]]++
	}
	if got["1 arquivo"] == 0 || got["2 arquivos"] == 0 || got["1 arquivos"] != 0 || got["2 arquivo"] != 0 {
		t.Fatalf("contagens dos projetos: %v", got)
	}
}

// An invalid .env with values in it: neither the answer to the upload nor the
// Conferir screen opened again repeat what is in the file.
func TestUploadInvalidDoesNotEchoValue(t *testing.T) {
	s, _, _ := uploadServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	b, ct := multipartBody(t, csrf, true,
		part{".env", "OK=" + canary + "ok\n"},
		part{"chave.env", "BAD KEY=" + canary + "inv\n"},
		part{"aspas.env", "K='" + canary + "q\n"},
	)
	code, page, final := postUpload(t, u, "", b, ct)
	if code != http.StatusOK || !strings.Contains(page, "não é um .env válido") {
		t.Fatalf("envio = %d, sem o aviso de arquivo inválido", code)
	}
	again, _ := do(t, http.MethodGet, final, http.StatusOK)
	for name, p := range map[string]string{"POST": page, "GET": again} {
		if strings.Contains(p, canary) || strings.Contains(p, "BAD KEY") {
			t.Fatalf("%s: a tela repete o conteúdo do arquivo inválido", name)
		}
	}
}

// Configuração and Conectar name the methods of this computer, never "código,
// login ou passkey" or "login ou código" fixed.
func TestHomeTextsFollowMethod(t *testing.T) {
	s, _, _ := setup(t) // app autenticador
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(page, "Depois de aprovar com o código do app, run e edit") || strings.Contains(page, "código, login ou passkey") {
		t.Error("descrição do intervalo com texto fixo")
	}
	for _, c := range []struct {
		st   Status
		want string
	}{
		{Status{TOTP: true}, "(pede o código do app, como"},
		{Status{}, "(pede o login, como"},
		{Status{Passkeys: []PasskeyView{{ID: "p"}}}, "(pede o login ou a passkey, como"},
	} {
		if got := connectNotice(c.st); !strings.Contains(got, c.want) {
			t.Errorf("%+v: %q", c.st, got)
		}
	}
}
