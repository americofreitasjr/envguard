package homepage

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

func writeTagged(t *testing.T, path string, id *age.X25519Identity, tag, plain string) {
	t.Helper()
	f, err := envfile.ParsePlain([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	f.SetTag(tag)
	f.Recipients = []string{id.Recipient().String()}
	if err := f.EncryptAll([]age.Recipient{id.Recipient()}); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, f.MarshalEnc(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// groupServer has: loja with 4 files (closed), site with 1 (open), a vault
// project cloned in two folders, and a vault project without a folder here.
func groupServer(t *testing.T) (s *Server, loja, site, cloneA, cloneB string, calls *[][2]string, mu *sync.Mutex) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("sem git")
	}
	s, dir, _ := setup(t)
	id, _ := age.GenerateX25519Identity()
	loja = filepath.Join(dir, "src", "loja")
	for name, tag := range map[string]string{"prd.env.enc": "prd", "dev.env.enc": "dev", "hml.env.enc": "hml", "api.env.enc": ""} {
		writeTagged(t, filepath.Join(loja, name), id, tag, "K_"+strings.ToUpper(strings.TrimSuffix(name, ".env.enc"))+"="+canary+"\n")
	}
	site = filepath.Join(dir, "src", "site")
	writeTagged(t, filepath.Join(site, ".env.enc"), id, "", "SITE_KEY="+canary+"\n")
	vaultDir := filepath.Join(dir, "cofre")
	_ = exec.Command("git", "init", "-q", vaultDir).Run()
	writeTagged(t, filepath.Join(vaultDir, "github.com", "acme", "app", "dev.env.enc"), id, "dev", "APP_KEY="+canary+"\n")
	writeTagged(t, filepath.Join(vaultDir, "local", "antigo", ".env.enc"), id, "", "OLD_KEY="+canary+"\n")
	cloneA, cloneB = filepath.Join(dir, "src", "app"), filepath.Join(dir, "src", "app-2")
	_ = os.MkdirAll(cloneA, 0o755)
	_ = os.MkdirAll(cloneB, 0o755)
	s.Scan = []string{loja, site, vaultDir}
	s.VaultMap = func([]string) (string, map[string][]string) {
		return vaultDir, map[string][]string{"github.com/acme/app": {cloneA, cloneB}, "local/antigo": nil}
	}
	s.FolderDefault = func(d string) FolderDefault {
		switch filepath.Clean(d) {
		case loja:
			return FolderDefault{Marked: "dev.env.enc", File: "dev.env.enc"}
		case site:
			return FolderDefault{Marked: "sumiu.env.enc", Stale: true, File: ".env.enc"}
		}
		return FolderDefault{}
	}
	mu = &sync.Mutex{}
	calls = &[][2]string{}
	s.SetDefault = func(d, file string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		*calls = append(*calls, [2]string{d, file})
		return file + " agora é o padrão", nil
	}
	return s, loja, site, cloneA, cloneB, calls, mu
}

// T96 and T311 (doc 06 §53): one line per project of this computer; two
// clones show apart; files without a folder here go to "Sem pasta neste
// computador"; the page of each project has its environments.
func TestProjectsGrouped(t *testing.T) {
	s, loja, site, cloneA, cloneB, _, _ := groupServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if strings.Contains(page, canary) {
		t.Fatal("valor na página")
	}
	// One line per folder, with its path once; two clones show apart.
	last := -1
	for _, d := range []string{cloneA, cloneB, loja, site} {
		if strings.Count(page, `<span class="path">`+d+`</span>`) != 1 {
			t.Errorf("pasta %s repetida ou ausente", d)
		}
	}
	for _, name := range []string{"loja", "site", "Sem pasta neste computador"} {
		at := strings.Index(page, `<div class="name">`+name+`</div>`)
		if at < last {
			t.Errorf("%s fora de ordem", name)
		}
		last = at
	}
	// The environments in the order dev, hml, prd, then without one.
	line := listLine(t, page, "loja")
	d, h, p, n := strings.Index(line, ">dev<"), strings.Index(line, ">hml<"), strings.Index(line, ">prd<"), strings.Index(line, ">sem ambiente<")
	if !(d >= 0 && d < h && h < p && p < n) {
		t.Errorf("ordem dos ambientes: dev %d, hml %d, prd %d, sem ambiente %d", d, h, p, n)
	}
	// The page of the project: files, the default and its stale warning.
	proj := openProject(t, u, page, "loja")
	if !regexp.MustCompile(`(?s)<span class="tag env">dev</span>.{0,900}dev\.env\.enc</span></div>\s*<div class="est">Ambiente padrão: `).MatchString(proj) || strings.Count(proj, "Ambiente padrão: vale") != 1 {
		t.Error("o ambiente padrão deveria ser só o dev")
	}
	if strings.Contains(proj, "SITE_KEY") || strings.Contains(proj, canary) {
		t.Error("a página do projeto mostra outro projeto, ou um valor")
	}
	if proj := openProject(t, u, page, "site"); !strings.Contains(proj, "<code>sumiu.env.enc</code>, não existe mais") {
		t.Error("aviso do ambiente padrão inexistente ausente")
	}
	// Vault files without a folder here: Escolher a pasta.
	if proj := openProject(t, u, page, "Sem pasta neste computador"); !strings.Contains(proj, `&amp;entrada=local%2fantigo#ligar">Escolher a pasta`) {
		t.Error("arquivo sem pasta aqui sem Escolher a pasta")
	}

	// "Com aviso" shows the projects with something to solve.
	_ = os.WriteFile(filepath.Join(loja, "hml.env"), []byte("K=1\n"), 0o600)
	page, _ = do(t, http.MethodGet, u+"/projetos?filtro=aviso", http.StatusOK)
	if !strings.Contains(page, ">loja</div>") || strings.Contains(page, `<span class="path">`+cloneA+`</span>`) {
		t.Error("Com aviso deveria mostrar só os projetos com aviso")
	}

	// The search by variable leaves only the environment that has it.
	page, _ = do(t, http.MethodGet, u+"/projetos?q=K_PRD", http.StatusOK)
	if line := listLine(t, page, "loja"); !strings.Contains(line, ">prd<") || strings.Contains(line, ">dev<") || strings.Contains(page, `<span class="path">`+site+`</span>`) {
		t.Error("a busca deveria mostrar só o ambiente que combina")
	}
}

// listLine is the line of the project name in the list of Projetos.
func listLine(t *testing.T, page, name string) string {
	t.Helper()
	at := strings.Index(page, `<div class="name">`+name+`</div>`)
	if at < 0 {
		t.Fatalf("a lista não tem %q", name)
	}
	start := strings.LastIndex(page[:at], `<div class="li"`)
	end := strings.Index(page[at:], `aria-label="Abrir `)
	if start < 0 || end < 0 {
		t.Fatalf("a linha de %q não tem Abrir", name)
	}
	return page[start : at+end]
}

// openProject follows Abrir of the project name in the list.
func openProject(t *testing.T, u, page, name string) string {
	t.Helper()
	m := regexp.MustCompile(`href="([^"]+)" aria-label="Abrir ` + regexp.QuoteMeta(name) + `"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("a lista não tem Abrir de %q", name)
	}
	p, _ := url.Parse(u)
	body, _ := do(t, http.MethodGet, p.Scheme+"://"+p.Host+strings.ReplaceAll(m[1], "&amp;", "&"), http.StatusOK)
	return body
}

// T97/T99 (page): Usar como ambiente padrão changes the default without approval; a
// folder and file outside the index is refused.
func TestProjectsSetDefault(t *testing.T) {
	s, loja, _, _, _, calls, mu := groupServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	page = openProject(t, u, page, "loja")
	csrf := csrfRe.FindStringSubmatch(page)[1]
	prd := filepath.Join(loja, "prd.env.enc")
	pu, _ := url.Parse(u)
	if !strings.Contains(page, `formaction="`+pu.Path+`/padrao?projeto=`+strings.ReplaceAll(url.QueryEscape(loja), "%5C", "%5C")+`" name="padrao" value="`+loja+"&#10;"+prd+`"`) {
		t.Fatal("botão Usar como ambiente padrão ausente")
	}
	post := func(v string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, u+"/padrao", strings.NewReader(url.Values{"csrf": {csrf}, "padrao": {v}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := post(loja + "\r\n" + prd); /* como o navegador envia */ code != http.StatusOK || !strings.Contains(body, "prd.env.enc agora é o padrão") {
		t.Fatalf("Usar como padrão = %d", code)
	}
	mu.Lock()
	if len(*calls) != 1 || (*calls)[0] != [2]string{loja, "prd.env.enc"} {
		t.Fatalf("chamadas = %v", *calls)
	}
	mu.Unlock()
	if code, body := post(loja + "\n" + filepath.Join(loja, "..", "site", ".env.enc")); code != http.StatusBadRequest || !strings.Contains(body, "fora da lista") {
		t.Fatalf("par fora da lista aceito: %d", code)
	}
	if code, _ := post(prd); code != http.StatusBadRequest {
		t.Fatal("valor sem pasta aceito")
	}
}
