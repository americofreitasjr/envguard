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

// T96: Projetos groups by folder of this computer; two clones show apart;
// files without a folder here go to "Sem pasta neste computador"; open up to 3
// files; the search filters by file.
func TestProjectsGrouped(t *testing.T) {
	s, loja, site, cloneA, cloneB, _, _ := groupServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if strings.Contains(page, canary) {
		t.Fatal("valor na página")
	}
	idx := func(s string) int {
		i := strings.Index(page, s)
		if i < 0 {
			t.Fatalf("página sem %q", s)
		}
		return i
	}
	// One header per folder, with its path once.
	if strings.Count(page, `<span class="path">`+loja+`</span>`) != 1 || strings.Count(page, `<span class="path">`+site+`</span>`) != 1 {
		t.Error("pasta repetida ou ausente")
	}
	// T176 (doc 06 §31.1, decision 69): without a search the cards come
	// closed, whatever the number of files.
	lojaAt, siteAt := idx(`<span class="path">`+loja+`</span>`), idx(`<span class="path">`+site+`</span>`)
	open := func(at int) bool {
		start := strings.LastIndex(page[:at], `<details class="grp"`)
		return strings.HasPrefix(page[start:], `<details class="grp" open`)
	}
	if open(lojaAt) || open(siteAt) {
		t.Error("sem busca, os cartões deveriam vir recolhidos")
	}
	// Files ordered by tag: dev, hml, prd, then without tag.
	seg := page[lojaAt:siteAt]
	if lojaAt > siteAt {
		t.Fatal("ordem das pastas")
	}
	d, h, p, n := strings.Index(seg, ">dev.env.enc<"), strings.Index(seg, ">hml.env.enc<"), strings.Index(seg, ">prd.env.enc<"), strings.Index(seg, ">api.env.enc<")
	if !(d >= 0 && d < h && h < p && p < n) {
		t.Errorf("ordem dos arquivos: dev %d, hml %d, prd %d, sem tag %d", d, h, p, n)
	}
	// The default badge and its stale warning.
	if !strings.Contains(seg, `dev.env.enc</span><div class="tagline"><span class="tag env">dev</span> <span class="tag ok">padrão</span>`) {
		t.Error("selo padrão ausente em dev.env.enc")
	}
	if !strings.Contains(page, "<code>sumiu.env.enc</code>, não existe mais") {
		t.Error("aviso do padrão inexistente ausente")
	}
	// Two clones: two groups, each with the vault file.
	if !strings.Contains(page, `<span class="path">`+cloneA+`</span>`) || !strings.Contains(page, `<span class="path">`+cloneB+`</span>`) {
		t.Error("os dois clones deveriam aparecer separados")
	}
	// The count is of files: the vault file under the two clones counts once.
	// (9 rows: 8 files, one of them under both clones.)
	if !strings.Contains(page, ">8</span> de 8 arquivos.") {
		t.Errorf("contagem de arquivos: %q", regexp.MustCompile(`\d+</span> de \d+ arquivos?\.`).FindString(page))
	}
	// Vault file without a folder: last group, with Escolher a pasta.
	none := idx("Sem pasta neste computador")
	if none < lojaAt || none < siteAt || !strings.Contains(page[none:], `entrada=local%2fantigo#ligar">Escolher a pasta`) {
		t.Error("grupo Sem pasta neste computador fora do lugar ou sem Escolher a pasta")
	}

	// "Com aviso" also filters by file.
	_ = os.WriteFile(filepath.Join(loja, "hml.env"), []byte("K=1\n"), 0o600)
	page, _ = do(t, http.MethodGet, u+"/projetos?filtro=aviso", http.StatusOK)
	if !strings.Contains(page, ">hml.env.enc<") || strings.Contains(page, ">prd.env.enc<") || strings.Contains(page, `<span class="path">`+site+`</span>`) {
		t.Error("Com aviso deveria mostrar só o arquivo com aviso")
	}

	// Search by file: the folder shows only the matching file.
	page, _ = do(t, http.MethodGet, u+"/projetos?q=K_PRD", http.StatusOK)
	if !strings.Contains(page, ">prd.env.enc<") || strings.Contains(page, ">dev.env.enc<") || strings.Contains(page, `<span class="path">`+site+`</span>`) {
		t.Error("a busca deveria mostrar só o arquivo que combina")
	}
	if !regexp.MustCompile(`>1</span> de \d+ arquivos\.`).MatchString(page) {
		t.Error("a busca deveria contar 1 arquivo")
	}
	// During a search the cards that match come open.
	if at := strings.Index(page, `<span class="path">`+loja+`</span>`); at < 0 || !open2(page, at) {
		t.Error("durante a busca, o cartão que bate deveria vir aberto")
	}
}

// open2 says whether the card around position at of page comes open.
func open2(page string, at int) bool {
	start := strings.LastIndex(page[:at], `<details class="grp"`)
	return start >= 0 && strings.HasPrefix(page[start:], `<details class="grp" open`)
}

// T97/T99 (page): Usar como padrão changes the default without approval; a
// folder and file outside the index is refused.
func TestProjectsSetDefault(t *testing.T) {
	s, loja, _, _, _, calls, mu := groupServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	prd := filepath.Join(loja, "prd.env.enc")
	pu, _ := url.Parse(u)
	if !strings.Contains(page, `formaction="`+pu.Path+`/padrao" name="padrao" value="`+loja+"&#10;"+prd+`"`) {
		t.Fatal("botão Usar como padrão ausente")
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
