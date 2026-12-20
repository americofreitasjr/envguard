package homepage

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/projects"
)

// Terceira rodada de QA da home: achados 23, 62, 93 e 103 e os novos 0 a 9,
// 22, 24, 25, 31 a 37.

// regServer is a home with a registry of two projects, each with a folder
// of this computer: painel (dir/projetos/painel) and loja (dir/projetos/loja).
func regServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir, _ := setup(t)
	for _, d := range []string{"projetos/painel/sub", "projetos/loja", "projetos/vazia"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{
			{ID: "1111111111111111", Name: "painel", Entry: "local/painel", Default: "stage.env.enc", Here: true,
				Folders: []RegFolder{{Machine: "DEV", Path: filepath.Join(dir, "projetos", "painel"), Mine: true}}},
			{ID: "2222222222222222", Name: "loja", Entry: "local/loja", Here: true,
				Folders: []RegFolder{{Machine: "DEV", Path: filepath.Join(dir, "projetos", "loja"), Mine: true}}},
		}}
	}
	return s, dir
}

// Achados 23 e novos 0 e 1: "Projeto novo, numa pasta…" follows the rules of
// Adicionar pasta: not the root, not the home folder, not a folder (or a
// subfolder) of a project already, not a folder with projects inside.
func TestNewProjectDirRules(t *testing.T) {
	s, dir := regServer(t)
	home, _ := os.UserHomeDir()
	file := filepath.Join(dir, "arquivo.txt")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	// The root of this system: "/" or the drive of the home folder ("C:\\").
	root := filepath.VolumeName(home) + string(filepath.Separator)
	for _, c := range []struct{ in, want string }{
		{root, "a pasta pessoal, a raiz"},
		{"~", "a pasta pessoal, a raiz"},
		{home, "a pasta pessoal, a raiz"},
		{filepath.Join(dir, "projetos", "painel"), "já é uma pasta de painel"},
		{filepath.Join(dir, "projetos", "painel", "sub"), "fica dentro de " + filepath.Join(dir, "projetos", "painel") + ", que é de painel"},
		{filepath.Join(dir, "projetos"), "tem dentro pastas de painel, loja"},
		{file, "não é uma pasta"},
		{filepath.Join(dir, "nao-existe"), "a pasta não existe"},
	} {
		if _, err := s.newProjectDir(c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, esperado %q", c.in, err, c.want)
		}
	}
	if got, err := s.newProjectDir(filepath.Join(dir, "projetos", "vazia")); err != nil || got != filepath.Join(dir, "projetos", "vazia") {
		t.Errorf("pasta livre: %q %v", got, err)
	}
}

// Novos 0 e 1 pela página: Ligar e Conferir recusam "/" e a pasta de outro
// projeto, e nada é ligado.
func TestLinkNewProjectRefusesWideFolders(t *testing.T) {
	s, dir, f := uploadServer(t)
	reg, _ := regServer(t)
	_ = os.MkdirAll(filepath.Join(dir, "projetos", "painel"), 0o755)
	s.Registry = func() RegView {
		v := reg.Registry()
		v.Projects[0].Folders[0].Path = filepath.Join(dir, "projetos", "painel")
		return v
	}
	f.order = append(f.order, "a-organizar/homolog.env.enc")
	f.stored["a-organizar/homolog.env.enc"] = "x"
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	for _, d := range []string{"/", filepath.Join(dir, "projetos", "painel")} {
		code, body := postValues(t, u+"/organizar/ligar", url.Values{"csrf": {csrf}, "arquivo": {"a-organizar/homolog.env.enc"}, "projeto": {"nova"}, "pasta": {d}})
		if code != http.StatusBadRequest || !strings.Contains(body, `id="ligar-projeto"`) {
			t.Errorf("Ligar em %s: %d", d, code)
		}
	}
	if len(f.linked) != 0 {
		t.Fatalf("ligou mesmo assim: %v", f.linked)
	}
}

// Novo 2: Adicionar pasta recusa uma pasta com pastas de outros projetos
// dentro, no seletor (sem o botão) e no envio.
func TestAddFolderRefusesParentOfProjects(t *testing.T) {
	s, dir := regServer(t)
	called := false
	s.AddFolder = func(id, d string) (string, error) { called = true; return "ok", nil }
	u, stop := serve(t, s)
	defer stop()
	parent := filepath.Join(dir, "projetos")
	page, _ := do(t, http.MethodGet, u+"/projetos?escolher=projeto&projeto=1111111111111111&em="+url.QueryEscape(parent), http.StatusOK)
	if !strings.Contains(page, "Esta pasta tem dentro pastas de loja") || strings.Contains(page, "Escolher esta pasta</button>") {
		t.Error("o seletor oferece a pasta-mãe")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	code, body := postValues(t, u+"/projeto/pasta", url.Values{"csrf": {csrf}, "projeto": {"1111111111111111"}, "pasta": {parent}})
	if code != http.StatusBadRequest || !strings.Contains(body, "tem dentro pastas de loja") || called {
		t.Errorf("pasta-mãe aceita: %d %v", code, called)
	}
	// Novo 8: um arquivo colado diz que não é uma pasta.
	file := filepath.Join(dir, "recuperacao.txt")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	if _, body := postValues(t, u+"/projeto/pasta", url.Values{"csrf": {csrf}, "projeto": {"1111111111111111"}, "pasta": {file}}); !strings.Contains(body, "não é uma pasta") || strings.Contains(body, "a pasta não existe") {
		t.Error("arquivo colado como pasta")
	}
}

// Novo 3: Juntar diz antes qual padrão fica; a mensagem depois é a da CLI.
func TestJoinSaysWhichDefaultStays(t *testing.T) {
	s, _ := regServer(t)
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?juntar=1111111111111111", http.StatusOK)
	if !strings.Contains(page, "Só um padrão fica.") || !strings.Contains(page, "Fica o de painel: <code>stage.env.enc</code>") || !strings.Contains(page, "padrão: nenhum") {
		t.Error("o modal Juntar não diz qual padrão fica")
	}
}

// Novos 4 e 33: o Início conta projetos como a página Projetos, não pastas.
func TestCountProjectsLikeProjetos(t *testing.T) {
	s, dir, _ := setup(t)
	a := filepath.Join(dir, "api-pagamentos")
	b := filepath.Join(dir, "varrer", "worker")
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "1111111111111111", Name: "pagamentos", Here: true,
			Folders: []RegFolder{{Path: a, Mine: true}, {Path: b, Mine: true}}}}}
	}
	list := []projects.Project{
		{File: filepath.Join(a, ".env.enc"), Root: a, Dir: a, Rel: ".env.enc"},
		{File: filepath.Join(b, ".env.staging.enc"), Root: b, Dir: b, Rel: ".env.staging.enc"},
	}
	if n := s.countProjects(list); n != 1 {
		t.Errorf("projetos = %d, esperado 1 (duas pastas do mesmo projeto)", n)
	}
	d := pageData{}
	s.summarize(&d, list)
	if d.Projects != 1 || d.Files != 2 {
		t.Errorf("Início: %d projetos, %d arquivos", d.Projects, d.Files)
	}
}

// Novos 5 e 22: cancelar depois da aprovação não diz que nada foi liberado.
func TestCancelledText(t *testing.T) {
	if got := cancelledText(false, "editar"); !strings.Contains(got, "Nada foi liberado") {
		t.Error(got)
	}
	if got := cancelledText(true, "editar"); !strings.HasPrefix(got, "Editor fechado") || strings.Contains(got, "liberado") {
		t.Error(got)
	}
	if got := cancelledText(true, "exportar"); !strings.Contains(got, "pasta de downloads") || strings.Contains(got, "liberado") {
		t.Error(got)
	}
}

// Novo 7: um nome maior que o campo é recusado, não cortado.
func TestRenameTooLong(t *testing.T) {
	s, _ := regServer(t)
	called := false
	s.RenameProject = func(id, name string) (string, error) { called = true; return "ok", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	code, body := postValues(t, u+"/projeto/renomear", url.Values{"csrf": {csrf}, "projeto": {"1111111111111111"}, "nome": {strings.Repeat("ç", 200)}})
	if code != http.StatusBadRequest || !strings.Contains(body, "até 80 caracteres; este tem 200") || called {
		t.Errorf("nome longo: %d %v", code, called)
	}
}

// Novo 9: o 404 da home é uma página em português, com o mesmo CSP.
func TestHomeNotFoundPage(t *testing.T) {
	s, _, _ := setup(t)
	u, stop := serve(t, s)
	defer stop()
	pu, _ := url.Parse(u)
	for _, p := range []string{u + "/xyz", pu.Scheme + "://" + pu.Host + "/", pu.Scheme + "://" + pu.Host + "/a/000"} {
		body, h := do(t, http.MethodGet, p, http.StatusNotFound)
		if !strings.Contains(body, "Página não encontrada") || !strings.Contains(body, `lang="pt-BR"`) || strings.Contains(body, "<script") {
			t.Errorf("%s: 404 sem a página em português", p)
		}
		if h.Get("Content-Security-Policy") == "" || h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: cabeçalhos %v", p, h)
		}
	}
}

// Achados 62 e novo 24: a página da home tem o comportamento que a recarrega
// quando volta do cache do navegador, e não é guardada (no-store).
func TestHomeReloadsFromBackCache(t *testing.T) {
	s, _, _ := setup(t)
	u, stop := serve(t, s)
	defer stop()
	body, h := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, `data-eg="gravando modal atual"`) || !strings.Contains(body, `EG.comportamento("atual"`) || !strings.Contains(body, "e.persisted") {
		t.Error("sem o comportamento atual")
	}
	if h.Get("Cache-Control") != "no-store" {
		t.Error("página guardada pelo navegador")
	}
}

// Novo 25: a operação aberta diz o projeto do arquivo; o erro termina com
// ponto.
func TestOpenOperationNamesProject(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	if got := s.fileLabel(enc); got != "api-pagamentos · .env.enc" {
		t.Errorf("rótulo = %q", got)
	}
	if got := sentence("edição expirou sem salvar"); got != "edição expirou sem salvar." {
		t.Error(got)
	}
	if got := sentence("Negado."); got != "Negado." {
		t.Error(got)
	}
}

// Novo 31 e T156 (doc 06 §29.2): Atualizar, a única operação que ainda
// aprova numa janela própria, diz o que está aberto e, quando a ação conta a
// página dela, tem "Voltar à operação aberta".
func TestOwnWindowOperation(t *testing.T) {
	s, _, _ := setup(t)
	var waiting atomic.Bool
	waiting.Store(true)
	page, closeApproval := fakeApproval(t, &waiting)
	defer closeApproval()
	release := make(chan struct{})
	s.Update = func() UpdateView { return UpdateView{Current: "0.4.0", Latest: "0.5.0", CanInstall: true} }
	s.UpdateInstall = func() { s.OwnWindow(page); <-release }
	s.SetWindow = func(*Window, int) (string, error) { t.Error("outra operação começou"); return "", nil }
	u, stop := serve(t, s)
	defer stop()
	defer close(release)
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	_ = postFollow(t, u+"/atualizacao/instalar", url.Values{"csrf": {csrf}})
	var b string
	for i := 0; i < 50; i++ {
		b, _ = do(t, http.MethodGet, u+"/cofre", http.StatusOK)
		if strings.Contains(b, `href="`+page+`"`) {
			break
		}
	}
	for _, want := range []string{"Operação aberta: atualizar o EnvGuard", `href="` + page + `"`, "Voltar à operação aberta", "Aprove ou negue na janela dela."} {
		if !strings.Contains(b, want) {
			t.Errorf("aviso sem %q", want)
		}
	}
	if code, eb := postValues(t, u+"/config/intervalo", url.Values{"csrf": {csrf}, "segundos": {"300"}}); code != http.StatusBadRequest || !strings.Contains(eb, "outra operação aberta (atualizar o EnvGuard)") {
		t.Errorf("segundo clique: %d", code)
	}
	// Not a local page: ignored.
	s.OwnWindow("https://exemplo.com/a/0abc")
	s.mu.Lock()
	got := s.cur.page
	s.mu.Unlock()
	if got != page {
		t.Errorf("página trocada por %q", got)
	}
}

// Novo 32: Ligar a pasta já ligada não grava nada; com duas pastas, a tabela
// do Cofre mostra as duas e a mensagem diz isso. Novo 34: o conflito mostra
// o projeto. Achado 93: depois de um erro do Sincronizar, o repositório não
// fica "conectado".
func TestVaultLinkConflictAndSyncFail(t *testing.T) {
	s, dir := regServer(t)
	painel, extra := filepath.Join(dir, "projetos", "painel"), filepath.Join(dir, "outra")
	_ = os.MkdirAll(extra, 0o755)
	var linked []string
	folders := []RegFolder{{Machine: "DEV", Path: painel, Mine: true}}
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "1111111111111111", Name: "Painel Web", Entry: "local/painel", Here: true, Folders: folders}}}
	}
	s.VaultLink = func(entry, folder string) error {
		linked = append(linked, folder)
		folders = append(folders, RegFolder{Machine: "DEV", Path: folder, Mine: true})
		return nil
	}
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Remote: "/home/ana/remoto.git", Rows: []VaultRow{{Entry: "local/painel", Files: []string{".env.enc"}, Folder: painel, State: "em dia", Class: "ok"}}}
	}
	fail := true
	s.VaultSync = func(prefer string) (string, []VaultConflict, error) {
		if prefer == "x" {
			return "", []VaultConflict{{File: "local/painel/.env.enc", What: "API_KEY"}}, errors.New("a sincronização parou num conflito; nada foi alterado")
		}
		if fail {
			return "", nil, errors.New("o repositório não respondeu")
		}
		return "Cofre em dia.", nil, nil
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if b := postFollow(t, u+"/cofre/ligar", url.Values{"csrf": {csrf}, "entrada": {"local/painel"}, "outra": {painel}}); !strings.Contains(b, "Painel Web já estava ligado à pasta "+painel) || len(linked) != 0 {
		t.Errorf("mesma pasta ligada de novo: %v", linked)
	}
	b := postFollow(t, u+"/cofre/ligar", url.Values{"csrf": {csrf}, "entrada": {"local/painel"}, "outra": {extra}})
	if !strings.Contains(b, "Painel Web ligado também à pasta "+extra+". Neste computador, o projeto tem 2 pastas.") || !strings.Contains(b, painel+"<br>"+extra) {
		t.Error("a tabela do Cofre não mostra as duas pastas")
	}
	// Achado 93.
	if code, _ := postValues(t, u+"/cofre/sincronizar", url.Values{"csrf": {csrf}}); code != http.StatusBadRequest {
		t.Fatalf("sincronizar com erro: %d", code)
	}
	b, _ = do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	if strings.Contains(b, `<span class="tag ok">conectado</span>`) || !strings.Contains(b, "sem resposta") || !strings.Contains(b, `<span class="tag warn">não conferido</span>`) || !strings.Contains(b, "O repositório não respondeu na última sincronização: o repositório não respondeu.") {
		t.Error("o Cofre segue conectado depois do erro")
	}
	if b, _ := do(t, http.MethodGet, u, http.StatusOK); !strings.Contains(b, "O repositório do cofre não respondeu") || strings.Contains(b, "Cofre com cópia no repositório privado") {
		t.Error("o Início segue com o cofre em dia")
	}
	fail = false
	_ = postFollow(t, u+"/cofre/sincronizar", url.Values{"csrf": {csrf}})
	if b, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); !strings.Contains(b, `<span class="tag ok">conectado</span>`) {
		t.Error("o Sincronizar que deu certo não limpou o erro")
	}
	// Novo 34.
	_, _ = postValues(t, u+"/cofre/sincronizar", url.Values{"csrf": {csrf}, "manter": {"ours"}})
	s.mu.Lock()
	s.conflicts = []VaultConflict{{File: "local/painel/.env.enc", What: "API_KEY"}}
	s.mu.Unlock()
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Remote: "/home/ana/remoto.git", Behind: 1}
	}
	if b, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); !strings.Contains(b, `<td class="mono">Painel Web · .env.enc</td>`) || strings.Contains(b, "local/painel/.env.enc") {
		t.Error("o conflito mostra o caminho no cofre")
	}
}

// Novo 36: Desinstalar fala só do que vale neste computador.
func TestUninstallKeepsOnlyWhatApplies(t *testing.T) {
	s, _, _ := setup(t) // app autenticador, fora do Windows
	s.Uninstall = func([]string) UninstallView { return UninstallView{Which: "Linux"} }
	s.UninstallRun = func(w *Window, all, revoke bool) {}
	u, stop := serve(t, s)
	defer stop()
	b, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK)
	if strings.Contains(b, "Google") || strings.Contains(b, "Remove-EventLog") || !strings.Contains(b, "O repositório do cofre é apagado por você") {
		t.Error("Desinstalar fala de Google ou do Windows")
	}
}

// Achado 103: com o registro, o padrão é do projeto (um por projeto).
func TestUploadDefaultIsProjects(t *testing.T) {
	s, _, _ := uploadServer(t)
	s.SetDefault = func(d, f string) (string, error) { return "", nil }
	s.Registry = func() RegView { return RegView{} }
	id := s.hold([]*upFile{newUpFile("dev.env", []byte("A=1\n"))})
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos?envio="+id, http.StatusOK)
	if !strings.Contains(page, "no projeto, em todas as pastas e computadores; um por projeto") || strings.Contains(page, "um por pasta") {
		t.Error("a ajuda do Conferir ainda diz um por pasta")
	}
}

// Novo 35: a auditoria da home nomeia o lugar no cofre pelo projeto.
func TestAuditSummaryByProject(t *testing.T) {
	s, _ := regServer(t)
	_ = audit.Open(s.AuditPath).Append("vault", "", map[string]any{"action": "link", "entry": "local/loja", "folder": "/home/ana/loja"})
	s.Summary = func(ev audit.Event) string {
		e, _ := ev.Fields["entry"].(string)
		return e
	}
	u, stop := serve(t, s)
	defer stop()
	b, _ := do(t, http.MethodGet, u+"/auditoria?tipo=vault", http.StatusOK)
	if !strings.Contains(b, `<div class="summary">loja</div>`) {
		t.Error("resumo com o caminho no cofre")
	}
}

// Prova da segunda leva: a home usa o plural comum, com zero no plural.
func TestHomePluralZero(t *testing.T) {
	for n, want := range map[int]string{0: "0 arquivos", 1: "1 arquivo", 2: "2 arquivos"} {
		if got := plural(n, "arquivo", "arquivos"); got != want {
			t.Errorf("plural(%d) = %q, quero %q", n, got, want)
		}
	}
}
