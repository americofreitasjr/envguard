package homepage

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keyplace"
)

func keyPage(t *testing.T, st func(*Status)) (*Server, func() string, string) {
	t.Helper()
	s, _, _ := setup(t)
	s.Timeout = 30 * time.Minute
	base := s.Status
	s.Status = func() Status { v := base(); v.RecoveryRecipient = "age1recuperacao"; st(&v); return v }
	s.RecoveryFolder = func() error { return nil }
	s.RecoveryDelete = func() (string, error) { return "", nil }
	s.RecoveryCheck = func([]byte) error { return nil }
	s.RecoveryMove = func(string) (string, error) { return "", nil }
	s.NewRecovery = func(*Window, string) (string, error) { return "ok", nil }
	s.SetWindow = func(*Window, int) (string, error) { return "", nil }
	u, stop := serve(t, s)
	t.Cleanup(stop)
	return s, func() string { b, _ := do(t, "GET", u, 200); return b }, u
}

// T330, T332 (doc 06 §56): os estados do Início.
func TestT330States(t *testing.T) {
	for name, c := range map[string]struct {
		st        func(*Status)
		want, not []string
	}{
		"conferir": {func(*Status) {}, []string{"Confira a chave de recuperação", "#conferir-chave"}, []string{"Chave de recuperação guardada", "fora deste computador"}},
		"guardada": {func(s *Status) { s.RecoveryChecked = "28/12/2026" }, []string{"Chave de recuperação guardada", "Conferida em 28/12/2026", "Conferir de novo"}, []string{"Confira a chave"}},
		"alcance": {func(s *Status) {
			s.RecoveryFile, s.RecoveryChecked = "/home/ana/Documentos/recuperacao-envguard-release-NOTE-ANA-linux-2026-12-28-1016.txt", "28/12/2026"
		}, []string{"está ao alcance deste computador", "/home/ana/Documentos/recuperacao-envguard-release-", "Mudar de lugar"}, []string{"Chave de recuperação guardada"}},
		"pendrive": {func(s *Status) { s.RecoveryFile, s.RecoveryIn = "/media/ana/K/x.txt", keyplace.Removable }, []string{"Tire o pendrive"}, []string{"Mudar de lugar"}},
		"wsl":      {func(s *Status) { s.RecoveryOnWindows = true }, nil, []string{"Confira a chave", "Chave de recuperação guardada", "Crie a chave de recuperação"}},
	} {
		_, get, _ := keyPage(t, c.st)
		b := get()
		keyShot(name, b)
		for _, w := range c.want {
			if !strings.Contains(b, w) {
				t.Errorf("%s: falta %q", name, w)
			}
		}
		for _, n := range c.not {
			if strings.Contains(b, n) {
				t.Errorf("%s: não deveria ter %q", name, n)
			}
		}
	}
	// In Configuração of the WSL, no button of the key.
	_, _, u := keyPage(t, func(s *Status) { s.RecoveryOnWindows = true })
	b, _ := do(t, "GET", u+"/configuracao", 200)
	if !strings.Contains(b, "É a mesma do Windows") || strings.Contains(b, "nova-recuperacao\"") || strings.Contains(b, "#conferir-chave") {
		t.Error("Configuração do WSL ligado com ações da chave")
	}
}

// keyShot writes the page in the folder of EG_TELAS, for the manual.
func keyShot(name, page string) {
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, "chave-"+name+".html"), []byte(page), 0o600)
	}
}

func postKey(t *testing.T, u, csrf string, fields [][3]string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	m := multipart.NewWriter(&buf)
	_ = m.WriteField("csrf", csrf)
	for _, f := range fields {
		if f[1] != "" {
			p, _ := m.CreateFormFile(f[0], f[1])
			_, _ = p.Write([]byte(f[2]))
		} else {
			_ = m.WriteField(f[0], f[2])
		}
	}
	m.Close()
	resp, err := http.Post(u+"/config/recuperacao/conferir", m.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	return resp.StatusCode, b.String()
}

var csrfField = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

// T329 (doc 06 §56): a página lê o arquivo ou o texto colado, mostra o motivo
// na mesma caixa e nunca devolve a chave.
func TestT329CheckForm(t *testing.T) {
	s, _, u := keyPage(t, func(*Status) {})
	page, _ := do(t, "GET", u+"/configuracao", 200)
	csrf := csrfField.FindStringSubmatch(page)[1]
	var got string
	s.RecoveryCheck = func(b []byte) error {
		got = string(b)
		if strings.Contains(got, "OUTRA") {
			return ErrOtherRecovery
		}
		return nil
	}
	const canary = "AGE-SECRET-KEY-CANARIO"
	if code, b := postKey(t, u, csrf, [][3]string{{"arquivo", "k.txt", canary}, {"chave", "", ""}}); code != 200 || got != canary || strings.Contains(b, canary) || !strings.Contains(b, "Chave conferida") {
		t.Fatalf("arquivo: %d %q", code, got)
	}
	if code, _ := postKey(t, u, csrf, [][3]string{{"arquivo", "vazio", ""}, {"chave", "", canary + "2"}}); code != 200 || got != canary+"2" {
		t.Fatalf("colada: %d %q", code, got)
	}
	code, b := postKey(t, u, csrf, [][3]string{{"chave", "", canary + "OUTRA"}})
	keyShot("outra", b)
	keyShot("config", page)
	if code != 400 || !strings.Contains(b, "Esta chave não é a desta instalação") || !strings.Contains(b, `class="modal open" id="conferir-chave"`) || strings.Contains(b, canary) {
		t.Fatalf("outra: %d", code)
	}
	got = ""
	if code, b := postKey(t, u, csrf, nil); code != 400 || !strings.Contains(b, "Escolha o arquivo da chave") {
		t.Fatalf("vazio: %d", code)
	}
	if code, b := postKey(t, u, csrf, [][3]string{{"arquivo", "g", strings.Repeat("x", 200<<10)}}); code != 400 || !strings.Contains(b, "grande demais") {
		t.Fatalf("grande: %d", code)
	}
	if code, _ := postKey(t, u, "errado", [][3]string{{"chave", "", canary}}); code != 403 || got != "" {
		t.Fatalf("sem csrf: %d", code)
	}
}

// T327, T331 (doc 06 §56): o lugar vem da lista ou do seletor, com as mesmas
// recusas dele; "Outra pasta…" abre o seletor.
func TestT327ChoosePlace(t *testing.T) {
	s, _, u := keyPage(t, func(s *Status) { s.RecoveryFile = "/home/ana/x.txt" })
	place, dir := t.TempDir(), t.TempDir()
	s.RecoveryPlaces = func() []keyplace.Place {
		return []keyplace.Place{{Kind: keyplace.Removable, Name: "Pendrive K", Path: place, Text: "Fica fora do computador quando você tirar.", Recommended: true},
			{Kind: keyplace.Cloud, Name: "OneDrive", Path: "/home/ana/OneDrive", Text: "A pasta também abre neste computador. Prefira uma que fique trancada."}}
	}
	var got []string
	s.RecoveryMove = func(d string) (string, error) {
		got = append(got, d)
		if d == place {
			return "", errors.New("pendrive cheio")
		}
		return "Chave guardada.", nil
	}
	page, _ := do(t, "GET", u+"/configuracao", 200)
	if strings.Count(page, "Pendrive K") != 2 || !strings.Contains(page, "recomendado") {
		t.Fatal("os lugares deveriam estar em Criar outra e em Mudar de lugar")
	}
	keyShot("mudar", page)
	csrf := csrfField.FindStringSubmatch(page)[1]
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	post := func(lugar string) *http.Response {
		r, err := c.PostForm(u+"/config/recuperacao/mudar", url.Values{"csrf": {csrf}, "lugar": {lugar}})
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r
	}
	if r := post("outra"); r.StatusCode != 303 || !strings.Contains(r.Header.Get("Location"), "/configuracao?escolher=mudar-chave#seletor") {
		t.Fatalf("outra pasta: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	hidden := filepath.Join(dir, ".oculta")
	_ = os.Mkdir(hidden, 0o700)
	for _, bad := range []string{hidden, "relativa", filepath.Join(dir, "nao")} {
		if r := post(bad); r.StatusCode != 400 {
			t.Errorf("%s: %d", bad, r.StatusCode)
		}
	}
	if len(got) != 0 {
		t.Fatalf("mudou para %v", got)
	}
	if r := post(place); r.StatusCode != 400 {
		t.Errorf("a falha não apareceu: %d", r.StatusCode)
	}
	if r := post(dir); r.StatusCode != 303 || got[len(got)-1] != dir {
		t.Errorf("pasta do seletor: %d %v", r.StatusCode, got)
	}
	b, _ := do(t, "GET", u+"/configuracao?escolher=mudar-chave&em="+url.QueryEscape(dir), 200)
	if !strings.Contains(b, "Guardar nesta pasta") || !strings.Contains(b, "/config/recuperacao/mudar") || strings.Contains(b, "/projetos?escolher=mudar-chave") {
		t.Error("seletor da chave")
	}
	if f := Browse(dir); f.Dir != dir || len(f.Dirs) != 0 || f.Error != "" {
		t.Errorf("Browse: %+v", f)
	}
}
