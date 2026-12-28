package homepage

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/americofreitasjr/envguard/internal/projects"
)

// Doc 06 §35 (Segundo computador e WSL, issue #26).

// T204: the folder suggested to search is the first common one that exists,
// else the parent folder of the project's folder on the other computer, taken
// to the personal folder here.
func TestT204SuggestSearch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	other := RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja",
		Folders: []RegFolder{{Machine: "DEV-2024 · Windows", Path: `C:\Users\ana\trabalho\clientes\loja`}}}}}
	if got := suggestSearch(other); got != "" {
		t.Fatalf("sem pasta nenhuma: %q", got)
	}
	_ = os.MkdirAll(filepath.Join(home, "trabalho", "clientes"), 0o755)
	if got := suggestSearch(other); got != "~/trabalho/clientes" {
		t.Fatalf("pasta-mãe do outro computador: %q", got)
	}
	linux := RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja",
		Folders: []RegFolder{{Path: "/home/ana/trabalho/clientes/loja"}}}}}
	if got := suggestSearch(linux); got != "~/trabalho/clientes" {
		t.Fatalf("pasta-mãe de um Linux: %q", got)
	}
	// A path that leaves the personal folder is never followed.
	escape := RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja",
		Folders: []RegFolder{{Path: `C:\Users\ana\..\..\etc\loja`}}}}}
	if got := suggestSearch(escape); got != "" {
		t.Fatalf("seguiu ..: %q", got)
	}
	_ = os.MkdirAll(filepath.Join(home, "repos"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, "source"), 0o755)
	if got := suggestSearch(other); got != "~/source" {
		t.Fatalf("pasta comum: %q", got)
	}
	_ = os.MkdirAll(filepath.Join(home, "src"), 0o755)
	if got := suggestSearch(other); got != "~/src" {
		t.Fatalf("primeira pasta comum: %q", got)
	}
}

// T203: the proposals of Ligar todas. The remote read here comes checked;
// the name of the folder on the other computer and the project's name come
// unchecked (decision 79), even from a section forged in the registry; a
// folder is in one proposal only; the refusals of the picker hold per line.
func TestT203Proposals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	src := filepath.Join(home, "source")
	dirs := map[string]string{}
	for _, n := range []string{"loja", "painel-web", "api", "Blog", "outro", "ja-ligada", "pai"} {
		dirs[n] = filepath.Join(src, n)
		_ = os.MkdirAll(dirs[n], 0o755)
	}
	_ = os.MkdirAll(filepath.Join(dirs["pai"], "filho"), 0o755)
	s := &Server{}
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			// By its remote; also with the name of a folder of a forged
			// section: the remote wins, checked.
			{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja", Folders: []RegFolder{{Machine: "forjado", Path: `C:\x\api`}}},
			// By the name of its folder on the other computer (a section
			// anyone with the repository could write): unchecked.
			{ID: "bbbb2222bbbb2222", Name: "Painel", Entry: "github.com/ana/painel", Folders: []RegFolder{{Machine: "DEV-2024", Path: `C:\Users\ana\source\painel-web`}}},
			// By its name: unchecked. Its folder "api" would also match by
			// the forged folder of Loja, but Loja already has one.
			{ID: "cccc3333cccc3333", Name: "blog", Entry: "local/blog"},
			// Its remote is in a folder that is already another project's
			// here: refused, never checked.
			{ID: "dddd4444dddd4444", Name: "Velho", Entry: "github.com/ana/velho"},
			// With a folder here already: not proposed.
			{ID: "eeee5555eeee5555", Name: "Ligado", Entry: "github.com/ana/ligado", Here: true, Folders: []RegFolder{{Path: dirs["ja-ligada"], Mine: true}}},
			// Its folder contains another project's folder: refused.
			{ID: "ffff6666ffff6666", Name: "Pai", Entry: "github.com/ana/pai"},
			{ID: "abab7777abab7777", Name: "Filho", Entry: "github.com/ana/filho", Here: true, Folders: []RegFolder{{Path: filepath.Join(dirs["pai"], "filho"), Mine: true}}},
			// A project whose signature does not check: never checked.
			{ID: "acac8888acac8888", Name: "Assinatura", Entry: "github.com/ana/outro", Unsigned: true},
		}}
	}
	found := map[string]string{
		dirs["loja"]:       "github.com/ana/loja",
		dirs["painel-web"]: "",
		dirs["api"]:        "",
		dirs["Blog"]:       "",
		dirs["ja-ligada"]:  "github.com/ana/velho",
		dirs["pai"]:        "github.com/ana/pai",
		dirs["outro"]:      "github.com/ana/outro",
		home:               "",
	}
	got := s.proposals(s.regView(), found)
	byID := map[string]LinkProposal{}
	folders := map[string]int{}
	for _, p := range got {
		if _, dup := byID[p.ID]; dup {
			t.Errorf("%s em duas propostas", p.Name)
		}
		byID[p.ID] = p
		folders[p.Folder]++
	}
	for f, n := range folders {
		if n > 1 {
			t.Errorf("a pasta %s aparece %d vezes", f, n)
		}
	}
	check := func(id, folder, why string, checked bool, refused bool) {
		t.Helper()
		p, ok := byID[id]
		if !ok {
			t.Errorf("sem proposta para %s", id)
			return
		}
		if p.Folder != folder || p.Why != why || p.Checked != checked || (p.Refuse != "") != refused {
			t.Errorf("proposta de %s = %+v", p.Name, p)
		}
	}
	check("aaaa1111aaaa1111", dirs["loja"], whyRemote, true, false)
	check("bbbb2222bbbb2222", dirs["painel-web"], whyOtherFolder, false, false)
	check("cccc3333cccc3333", dirs["Blog"], whyName, false, false)
	check("dddd4444dddd4444", dirs["ja-ligada"], whyRemote, false, true)
	check("ffff6666ffff6666", dirs["pai"], whyRemote, false, true)
	check("acac8888acac8888", dirs["outro"], whyRemote, false, false)
	if _, ok := byID["eeee5555eeee5555"]; ok {
		t.Error("propôs um projeto que já tem pasta aqui")
	}
	if folders[dirs["api"]] != 0 || folders[home] != 0 {
		t.Error("propôs uma pasta sem motivo ou a pasta pessoal")
	}

	// A forged section alone (a folder with the name of the project's folder
	// on "another computer") never makes a checked proposal.
	forged := RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja",
		Folders: []RegFolder{{Machine: "forjado", Path: "/home/x/api"}}}}}
	for _, p := range s.proposals(forged, map[string]string{dirs["api"]: ""}) {
		if p.Checked {
			t.Fatalf("seção forjada gerou proposta marcada: %+v", p)
		}
	}
	// A folder whose remote is another repository is not proposed by name.
	if ps := s.proposals(forged, map[string]string{dirs["api"]: "github.com/ana/outro"}); len(ps) != 0 {
		t.Fatalf("propôs pelo nome uma pasta de outro repositório: %+v", ps)
	}
}

// T203: Ligar todas on the page and its POST: the modal lists project, folder
// and why; the POST checks each line again (a project of the list, a folder
// the picker accepts, no folder twice) and calls LinkAll once with all.
func TestT203LigarTodasPage(t *testing.T) {
	s, _, _ := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	withProtect(s)
	loja, painel := filepath.Join(home, "source", "loja"), filepath.Join(home, "source", "painel")
	_ = os.MkdirAll(loja, 0o755)
	_ = os.MkdirAll(painel, 0o755)
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja"},
			{ID: "bbbb2222bbbb2222", Name: "painel", Entry: "local/painel"},
		}}
	}
	var mu sync.Mutex
	var scanned []string
	s.FoundFolders = func(scan []string) map[string]string {
		mu.Lock()
		scanned = append([]string(nil), scan...)
		mu.Unlock()
		return map[string]string{loja: "github.com/ana/loja", painel: ""}
	}
	var calls [][]LinkPair
	s.LinkAll = func(pairs []LinkPair) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, pairs)
		return "2 projetos ligados.", nil
	}
	u, stop := serve(t, s)
	defer stop()

	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, "/projetos?ligar=todas\">Escolher as pastas de vários projetos</a>") {
		t.Error("sem Escolher as pastas de vários projetos")
	}
	if !strings.Contains(page, `value="~/source" placeholder="~/src"`) {
		t.Error("o Procurar não sugere ~/source")
	}
	if strings.Contains(page, `id="ligar-todas"`) {
		t.Error("o Ligar todas abriu sem pedir")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?ligar=todas", http.StatusOK)
	mu.Lock()
	if len(scanned) != 1 || scanned[0] != filepath.Join(home, "source") {
		t.Errorf("procurou em %v", scanned)
	}
	mu.Unlock()
	if !strings.Contains(page, `id="ligar-todas"`) || !strings.Contains(page, "mesmo repositório") || !strings.Contains(page, "mesmo nome do projeto") || !strings.Contains(page, "Usar 1 pasta") {
		t.Fatalf("modal do Ligar todas incompleto: %.2000s", page[max(0, strings.Index(page, `id="ligar-todas"`)):])
	}
	if !strings.Contains(page, `value="aaaa1111aaaa1111:`+loja+`" aria-label="Usar `+loja+` em Loja" checked`) || strings.Contains(page, `value="bbbb2222bbbb2222:`+painel+`" aria-label="Usar `+painel+` em painel" checked`) {
		t.Error("marcação das propostas errada")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	post := func(v url.Values) (int, string) {
		v.Set("csrf", csrf)
		return postValues(t, u+"/projetos/ligar-todas", v)
	}
	// Refusals per line, checked again on the POST: nothing is written.
	for _, bad := range []url.Values{
		{"ligar": {"aaaa1111aaaa1111:" + home}},
		{"ligar": {"aaaa1111aaaa1111:/"}},
		{"ligar": {"9999999999999999:" + loja}},
		{"ligar": {"aaaa1111aaaa1111:" + loja, "bbbb2222bbbb2222:" + loja}},
		{},
	} {
		if code, p := post(bad); code != http.StatusBadRequest || !strings.Contains(p, `id="ligar-todas"`) || !strings.Contains(p, `class="err-msg"`) {
			t.Errorf("POST %v = %d, sem o erro no modal", bad, code)
		}
	}
	mu.Lock()
	if len(calls) != 0 {
		t.Fatalf("gravou com linha recusada: %v", calls)
	}
	mu.Unlock()
	if code, _ := post(url.Values{"ligar": {"aaaa1111aaaa1111:" + loja, "bbbb2222bbbb2222:" + painel}}); code != http.StatusOK {
		t.Fatalf("Ligar 2 projetos = %d", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 1 || len(calls[0]) != 2 || calls[0][0] != (LinkPair{"aaaa1111aaaa1111", loja}) || calls[0][1] != (LinkPair{"bbbb2222bbbb2222", painel}) {
		t.Fatalf("LinkAll = %v", calls)
	}
}

// T202: the Cofre while waiting for the access, after the time limit, and
// when it arrives: once, to Projetos with Ligar todas open when projects have
// no folder here; else the Cofre says it is ready.
func TestT202CofreWaitsForAccess(t *testing.T) {
	s, _, _ := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var mu sync.Mutex
	wait := AccessWaitView{Side: "Windows", Where: "DEV-2024 · Windows", Waiting: true}
	s.AccessWait = func() AccessWaitView { mu.Lock(); defer mu.Unlock(); return wait }
	free := true
	s.Registry = func() RegView {
		mu.Lock()
		defer mu.Unlock()
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja", Here: !free}}}
	}
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Remote: "git@github.com:ana/cofre.git", NoAccess: 2}
	}
	s.FoundFolders = func([]string) map[string]string { return nil }
	s.LinkAll = func([]LinkPair) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	if !strings.Contains(page, "Esperando o acesso do Windows (DEV-2024 · Windows)") || !strings.Contains(page, `data-eg="acompanhar"`) || strings.Contains(page, "Este computador ainda não lê") {
		t.Fatal("o Cofre não mostra a espera")
	}
	mu.Lock()
	wait = AccessWaitView{Side: "Windows", Where: "DEV-2024 · Windows", Expired: true}
	mu.Unlock()
	page, _ = do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	if !strings.Contains(page, "ainda não chegou") || !strings.Contains(page, "Sincronizar") || strings.Contains(page, `class="state" data-eg="acompanhar"`) {
		t.Fatal("depois do prazo, o Cofre não oferece Sincronizar")
	}
	mu.Lock()
	wait = AccessWaitView{Side: "Windows", Ready: true}
	mu.Unlock()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(u + "/cofre")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	to := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(to, "/projetos?ligar=todas&aviso=") {
		t.Fatalf("com o acesso: %d %q", resp.StatusCode, to)
	}
	page, _ = do(t, http.MethodGet, "http://"+hostPart(u)+to, http.StatusOK)
	if !strings.Contains(page, "Pronto: este computador já abre o cofre.") || !strings.Contains(page, `id="ligar-todas"`) {
		t.Fatal("Projetos sem o Pronto ou sem o Ligar todas")
	}
	// Once only.
	if page, _ = do(t, http.MethodGet, u+"/cofre", http.StatusOK); strings.Contains(page, "Pronto: este") {
		t.Fatal("o Pronto repetiu")
	}
}

// T202: with every project linked here, the Cofre itself says it is ready.
func TestT202CofreReadyWithoutProjects(t *testing.T) {
	s, _, _ := setup(t)
	s.AccessWait = func() AccessWaitView { return AccessWaitView{Side: "Windows", Ready: true} }
	s.Registry = func() RegView { return RegView{} }
	s.FoundFolders = func([]string) map[string]string { return nil }
	s.LinkAll = func([]LinkPair) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	if !strings.Contains(page, "Pronto: este computador já abre o cofre.") {
		t.Fatal("o Cofre não diz que está pronto")
	}
}

func hostPart(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Host
}

// T204: Procurar suggests the folder even with every project linked here,
// and the search inside Ligar todas keeps the list open (with nothing found,
// it says so instead of closing).
func TestT204SuggestAndSearchInLigar(t *testing.T) {
	s, _, _ := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_ = os.MkdirAll(filepath.Join(home, "source"), 0o755)
	withProtect(s)
	empty := filepath.Join(home, "vazia")
	_ = os.MkdirAll(empty, 0o755)
	var mu sync.Mutex
	linked := true
	s.Registry = func() RegView {
		mu.Lock()
		defer mu.Unlock()
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja", Here: linked,
			Folders: []RegFolder{{Path: filepath.Join(home, "source", "loja"), Mine: linked}}}}}
	}
	s.FoundFolders = func([]string) map[string]string { return nil }
	s.LinkAll = func([]LinkPair) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(page, `value="~/source" placeholder="~/src"`) || strings.Contains(page, ">Escolher as pastas de vários projetos</a>") {
		t.Error("com tudo ligado, o Procurar não sugere ~/source ou oferece o Ligar todas")
	}
	mu.Lock()
	linked = false
	mu.Unlock()
	page, _ = do(t, http.MethodGet, u+"/projetos?ligar=todas", http.StatusOK)
	i := strings.Index(page, `id="ligar-todas"`)
	if i < 0 || !strings.Contains(page[i:], `<input type="hidden" name="ligar" value="todas">`) {
		t.Fatal("a busca do Ligar todas não mantém a lista aberta")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?ligar=todas&pasta="+url.QueryEscape(empty), http.StatusOK)
	if !strings.Contains(page, `id="ligar-todas"`) || !strings.Contains(page, "Nenhuma pasta encontrada") {
		t.Error("procurar sem achar nada fechou o Ligar todas")
	}
}

// T203: Ligar todas writes nothing on a computer not configured.
func TestT203LigarTodasNotConfigured(t *testing.T) {
	s, _, _ := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	loja := filepath.Join(home, "source", "loja")
	_ = os.MkdirAll(loja, 0o755)
	var mu sync.Mutex
	configured := true
	status := s.Status
	s.Status = func() Status {
		st := status()
		mu.Lock()
		st.Configured = configured
		mu.Unlock()
		return st
	}
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/ana/loja"}}}
	}
	s.FoundFolders = func([]string) map[string]string { return map[string]string{loja: "github.com/ana/loja"} }
	called := false
	s.LinkAll = func([]LinkPair) (string, error) { called = true; return "", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?ligar=todas", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	mu.Lock()
	configured = false
	mu.Unlock()
	if code, _ := postValues(t, u+"/projetos/ligar-todas", url.Values{"csrf": {csrf}, "ligar": {"aaaa1111aaaa1111:" + loja}}); code != http.StatusNotFound || called {
		t.Fatalf("Ligar todas sem configuração = %d, gravou: %v", code, called)
	}
}
