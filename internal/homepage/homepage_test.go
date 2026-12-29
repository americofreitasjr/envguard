package homepage

import (
	"context"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/phone"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/webui"
)

const canary = "ENVGUARD_CANARY_home_7d1f"

func writeEnc(t *testing.T, path string, id *age.X25519Identity, plain string) {
	t.Helper()
	f, err := envfile.ParsePlain([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	f.Recipients = []string{id.Recipient().String()}
	if err := f.EncryptAll([]age.Recipient{id.Recipient()}); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, f.MarshalEnc(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func serve(t *testing.T, s *Server) (string, func()) {
	t.Helper()
	urls := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.Out = io.Discard
	s.OpenBrowser = func(u string) error { urls <- u; return nil }
	go func() { _ = s.Run(ctx); close(done) }()
	select {
	case u := <-urls:
		return u, func() { cancel(); <-done }
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("servidor não abriu")
		return "", nil
	}
}

func do(t *testing.T, method, u string, want int) (string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, u, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s = %d, esperado %d", method, u, resp.StatusCode, want)
	}
	return string(b), resp.Header
}

func setup(t *testing.T) (*Server, string, string) {
	t.Helper()
	id, _ := age.GenerateX25519Identity()
	dir := t.TempDir()
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	writeEnc(t, enc, id, "DB_PASSWORD="+canary+"\nSTRIPE_SECRET_KEY="+canary+"2\n")
	other := filepath.Join(dir, "varrer", "worker", ".env.staging.enc")
	writeEnc(t, other, id, "QUEUE_URL="+canary+"3\n")
	auditPath := filepath.Join(dir, "audit.jsonl")
	log := audit.Open(auditPath)
	_ = log.Append("requested", "r1", map[string]any{"op": "run", "file": enc})
	_ = log.Append("init", "", map[string]any{"file": filepath.Join(dir, "legado", ".env.enc")})
	s := &Server{
		AuditPath: auditPath,
		Timeout:   time.Minute,
		Status: func() Status {
			return Status{Configured: true, Method: "app autenticador", TOTP: true, Window: "0 (autenticação a cada solicitação)",
				DeviceRecipient: id.Recipient().String(), DevicePath: filepath.Join(dir, "device")}
		},
	}
	return s, dir, other
}

// T45: index without values, gone paths flagged, security headers, read-only.
func TestHomeIndex(t *testing.T) {
	s, dir, _ := setup(t)
	u, stop := serve(t, s)
	defer stop()

	for _, p := range []string{"", "/projetos", "/configuracao", "/auditoria"} {
		body, h := do(t, http.MethodGet, u+p, http.StatusOK)
		if strings.Contains(body, canary) || strings.Contains(body, "envguard:v1:") {
			t.Fatalf("%s mostra valor ou cifra", p)
		}
		if h.Get("Cache-Control") != "no-store" || h.Get("Content-Security-Policy") != pageCSP || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: cabeçalhos = %v", p, h)
		}
		// T113: the only script is the webui bundle, allowed by its hash.
		if strings.Count(body, "<script") != 1 || !strings.Contains(body, "<script>"+string(webui.Script())+"</script>") ||
			strings.Contains(body, " onclick=") || strings.Contains(body, " onsubmit=") || strings.Contains(body, "http://") || strings.Contains(body, "https://") {
			t.Errorf("%s: script fora do pacote ou recurso externo", p)
		}
		// T114 and T119: Gravando… and the modal behavior on every page.
		if !strings.Contains(body, `<body data-eg="gravando modal atual">`) {
			t.Errorf("%s: sem o Gravando… ou sem o comportamento dos modais", p)
		}
		do(t, http.MethodPost, u+p, http.StatusMethodNotAllowed)
	}

	// The audit opens inside the home, with the menu, not as a separate page.
	if aud, _ := do(t, http.MethodGet, u+"/auditoria", http.StatusOK); !strings.Contains(aud, `class="on">Auditoria`) || !strings.Contains(aud, "<aside>") || !strings.Contains(aud, `class="audit"`) {
		t.Error("a auditoria não abre dentro da home")
	}

	list, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	page := openProject(t, u, list, "api-pagamentos")
	for _, want := range []string{"api-pagamentos", "DB_PASSWORD", "STRIPE_SECRET_KEY", "envguard edit"} {
		if !strings.Contains(page, want) {
			t.Errorf("índice sem %q", want)
		}
	}
	if strings.Contains(page, "QUEUE_URL") {
		t.Error("pasta não varrida apareceu no índice")
	}
	// Files that no longer exist are hidden by default, and listed on request.
	files, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	if strings.Contains(list, ">legado<") || !strings.Contains(files, "Mostrar arquivos que não existem mais") {
		t.Error("linha \"não encontrado\" deveria vir escondida")
	}
	if all, _ := do(t, http.MethodGet, u+"/projetos?ausentes=1", http.StatusOK); !strings.Contains(all, ">legado<") {
		t.Error("?ausentes=1 deveria mostrar o arquivo que não existe mais")
	}

	// Filters run on the server.
	page, _ = do(t, http.MethodGet, u+"/projetos?q=stripe", http.StatusOK)
	if !strings.Contains(page, "api-pagamentos") || strings.Contains(page, ">legado<") {
		t.Error("busca por variável falhou")
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?filtro=aviso", http.StatusOK)
	if strings.Contains(page, "STRIPE_SECRET_KEY") || strings.Contains(page, ">api-pagamentos</div>") {
		t.Error("filtro de aviso falhou")
	}

	// Scan from the page.
	page, _ = do(t, http.MethodGet, u+"/projetos?pasta="+url.QueryEscape(filepath.Join(dir, "varrer")), http.StatusOK)
	if !strings.Contains(page, "QUEUE_URL") || strings.Contains(page, canary) {
		t.Error("varredura pela página falhou ou mostrou valor")
	}

	// Wrong path and wrong Host.
	do(t, http.MethodGet, strings.Replace(u, "/h/", "/h/x", 1), http.StatusNotFound)
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Host = "evil.example:80"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Host errado = %d", resp.StatusCode)
	}
}

// The home writes nothing: no file appears in the project folders after use.
func TestHomeWritesNothing(t *testing.T) {
	s, dir, _ := setup(t)
	before := snapshot(t, dir)
	u, stop := serve(t, s)
	for _, p := range []string{"", "/projetos?pasta=" + url.QueryEscape(dir), "/configuracao", "/auditoria"} {
		do(t, http.MethodGet, u+p, http.StatusOK)
	}
	stop()
	after := snapshot(t, dir)
	if len(before) != len(after) {
		t.Fatalf("arquivos mudaram: antes %v, depois %v", before, after)
	}
}

func snapshot(t *testing.T, dir string) map[string]int64 {
	t.Helper()
	m := map[string]int64{}
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			m[p] = info.Size()
		}
		return nil
	})
	return m
}

// T48: Ctrl+C (context) and the timeout close the port.
func TestHomeCloses(t *testing.T) {
	s, _, _ := setup(t)
	u, stop := serve(t, s)
	parsed, _ := url.Parse(u)
	stop()
	if c, err := net.DialTimeout("tcp", parsed.Host, time.Second); err == nil {
		c.Close()
		// The port may already belong to another test running in parallel; it only
		// fails if the home itself still answers.
		if resp, err := http.Get(u); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				t.Fatal("home continua no ar depois de encerrar")
			}
		}
	}

	s2, _, _ := setup(t)
	s2.Timeout = 200 * time.Millisecond
	s2.Out = io.Discard
	opened := make(chan string, 1)
	s2.OpenBrowser = func(u string) error { opened <- u; return nil }
	done := make(chan struct{})
	go func() { _ = s2.Run(context.Background()); close(done) }()
	u2 := <-opened
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("home não expirou")
	}
	p2, _ := url.Parse(u2)
	if c, err := net.DialTimeout("tcp", p2.Host, time.Second); err == nil {
		c.Close()
		t.Fatal("porta aberta depois de expirar")
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/home/u/api": "/home/u/api", "/a b": "'/a b'", "it's": `'it'\''s'`, "": "''",
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, esperado %q", in, got, want)
		}
	}
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

// T47: home actions need anti-CSRF, accept only .env.enc files, run one at a time
// and never decrypt in the home itself.
func TestHomeActions(t *testing.T) {
	s, dir, other := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	release := make(chan struct{})
	got := make(chan []string, 2)
	s.Export = func(_ *Window, files []string) (string, error) { got <- files; <-release; return "", nil }
	edited := make(chan string, 1)
	s.Edit = func(_ *Window, file, _ string) (string, error) { edited <- file; return "Nenhuma alteração.", nil }
	defer func(d time.Duration) { approvalWait = d }(approvalWait)
	approvalWait = 50 * time.Millisecond
	u, stop := serve(t, s)
	defer stop()
	defer close(release)

	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	m := csrfRe.FindStringSubmatch(body)
	if m == nil || !strings.Contains(body, `name="f" value="`+enc+`"`) {
		t.Fatal("index without csrf or checkboxes")
	}
	csrf := m[1]
	postForm := func(path string, form url.Values, want int) string {
		t.Helper()
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("POST %s = %d, esperado %d: %s", path, resp.StatusCode, want, b)
		}
		if strings.Contains(string(b), canary) {
			t.Fatalf("POST %s mostra valor", path)
		}
		return string(b)
	}
	postForm("/exportar", url.Values{"f": {enc}}, http.StatusForbidden)
	wrong := "0"
	if csrf[0] == '0' {
		wrong = "1"
	}
	postForm("/exportar", url.Values{"csrf": {wrong + csrf[1:]}, "f": {enc}}, http.StatusForbidden)
	do(t, http.MethodGet, u+"/exportar", http.StatusMethodNotAllowed)
	postForm("/exportar", url.Values{"csrf": {csrf}}, http.StatusBadRequest)
	postForm("/exportar", url.Values{"csrf": {csrf}, "f": {"relativo/.env.enc"}}, http.StatusBadRequest)
	postForm("/exportar", url.Values{"csrf": {csrf}, "f": {filepath.Join(dir, "audit.jsonl")}}, http.StatusBadRequest)
	link := filepath.Join(dir, "link.env.enc")
	if os.Symlink(enc, link) == nil {
		postForm("/exportar", url.Values{"csrf": {csrf}, "f": {link}}, http.StatusBadRequest)
	}

	if b := postForm("/exportar", url.Values{"csrf": {csrf}, "f": {enc, other, enc}}, http.StatusOK); !strings.Contains(b, "nova janela") {
		t.Fatal("no notice after starting the export")
	}
	select {
	case files := <-got:
		if len(files) != 2 || files[0] != enc || files[1] != other {
			t.Fatalf("files = %v", files)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("export not started")
	}
	// One action at a time while the approval is open.
	if b := postForm("/editar", url.Values{"csrf": {csrf}, "editar": {enc}}, http.StatusBadRequest); !strings.Contains(b, "outra operação") {
		t.Fatal("second action accepted while the first is open")
	}
	release <- struct{}{}
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, _ := http.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}})
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("action still busy after the export ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if f := <-edited; f != enc {
		t.Fatalf("edit file = %s", f)
	}
}

// The Cofre page: names and states only, CSRF on every action, conflicts shown
// once, link page with candidates.
func TestHomeVault(t *testing.T) {
	s, dir, _ := setup(t)
	var synced, linked, moved []string
	behind := 1 // the conflict has changes to bring until it is resolved
	s.Vault = func(scan []string, _ []projects.Project) VaultView {
		return VaultView{Dir: "/cofre", Exists: true, Behind: behind, LastCommit: "init github.com/voce/api/.env.enc", Rows: []VaultRow{
			{Entry: "github.com/voce/api", Files: []string{".env"}, Folder: "/src/api", State: "ok", Class: "ok"},
			{Entry: "local/scripts", Files: []string{".env"}, State: "sem pasta nesta máquina", Class: "warn", Link: "local/scripts"},
			{Entry: "github.com/voce/site", Files: []string{".env.enc (no projeto)"}, State: "no projeto", Class: "warn", Move: filepath.Join(dir, "api-pagamentos", ".env.enc")},
		}}
	}
	s.VaultSync = func(prefer string) (string, []VaultConflict, error) {
		synced = append(synced, prefer)
		if prefer == "" {
			return "", []VaultConflict{{File: "github.com/voce/api/.env.enc", What: "STRIPE_SECRET_KEY"}}, errors.New("a sincronização parou num conflito; nada foi alterado")
		}
		behind = 0
		return "Alterações juntadas.", nil, nil
	}
	s.VaultTest = func(string) error { return nil }
	s.VaultConnect = func(*Window, string) (string, error) { return "Repositório conectado ao cofre.", nil }
	s.VaultLink = func(entry, folder string) error { linked = append(linked, entry+"="+folder); return nil }
	s.VaultMove = func(file string) (string, error) { moved = append(moved, file); return "Copiado para o cofre.", nil }
	s.LinkCandidates = func(entry string, scan []string) []LinkCandidate {
		return []LinkCandidate{{Path: "/src/scripts", Note: "sem remote · tem .env.example"}}
	}
	u, stop := serve(t, s)
	defer stop()

	body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	for _, want := range []string{"ainda não tem cópia fora deste computador", "Conectar repositório", `id="conectar"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("página do cofre sem %q", want)
		}
	}
	// The Cofre lists no projects and has no search or folder choice
	// (doc 06 §32.1). T183.
	for _, not := range []string{"Projetos no cofre", "Escolher a pasta", "Mover para o cofre", "Remover do cofre", "github.com/voce/api", "ligação manual", "local/", "Procurar"} {
		if strings.Contains(body, not) {
			t.Fatalf("página do cofre com %q", not)
		}
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	post := func(path string, form url.Values, want int) string {
		t.Helper()
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("POST %s = %d, esperado %d", path, resp.StatusCode, want)
		}
		return string(b)
	}
	post("/cofre/sincronizar", url.Values{}, http.StatusForbidden)
	b := post("/cofre/sincronizar", url.Values{"csrf": {csrf}}, http.StatusBadRequest)
	if !strings.Contains(b, "STRIPE_SECRET_KEY") || !strings.Contains(b, `value="theirs"`) {
		t.Fatal("conflito não mostrado com a escolha de lado")
	}
	// The conflict stays on the page (and on Início) until it is resolved
	// (achado 85).
	if b, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); !strings.Contains(b, "STRIPE_SECRET_KEY") || !strings.Contains(b, `value="ours"`) {
		t.Fatal("conflito sumiu ao recarregar")
	}
	if b, _ := do(t, http.MethodGet, u, http.StatusOK); !strings.Contains(b, "A sincronização do cofre parou") {
		t.Fatal("Início sem o conflito")
	}
	post("/cofre/sincronizar", url.Values{"csrf": {csrf}, "manter": {"x"}}, http.StatusBadRequest)
	if b := post("/cofre/sincronizar", url.Values{"csrf": {csrf}, "manter": {"theirs"}}, http.StatusOK); !strings.Contains(b, "Alterações juntadas") {
		t.Fatal("sem aviso depois de escolher o lado")
	}
	if len(synced) != 2 || synced[1] != "theirs" {
		t.Fatalf("sync = %v", synced)
	}
	if b, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK); strings.Contains(b, "STRIPE_SECRET_KEY") {
		t.Fatal("conflito resolvido ainda aparece")
	}

	lb, _ := do(t, http.MethodGet, u+"/projetos?entrada=local/scripts", http.StatusOK)
	if !strings.Contains(lb, `class="modal open" id="ligar"`) || !strings.Contains(lb, "Escolher a pasta de scripts") || strings.Contains(lb, "pasta de local/") || !strings.Contains(lb, "/src/scripts") {
		t.Fatal("página de ligação sem a entrada ou os candidatos")
	}
	post("/cofre/ligar", url.Values{"csrf": {csrf}, "entrada": {"local/scripts"}}, http.StatusBadRequest)
	if b := post("/cofre/ligar", url.Values{"csrf": {csrf}, "entrada": {"local/scripts"}, "pasta": {"/src/scripts"}}, http.StatusOK); !strings.Contains(b, "scripts agora fica na pasta /src/scripts.") || strings.Contains(b, "local/scripts agora") {
		t.Fatal("ligar sem a mensagem com o nome do projeto")
	}
	if len(linked) != 1 || linked[0] != "local/scripts=/src/scripts" {
		t.Fatalf("link = %v", linked)
	}
	// A path typed in "Ou informe o caminho" wins over the suggested folder
	// that comes checked (achado 80).
	post("/cofre/ligar", url.Values{"csrf": {csrf}, "entrada": {"local/scripts"}, "pasta": {"/src/scripts"}, "outra": {"/home/ana/pasta com espaço"}}, http.StatusOK)
	if len(linked) != 2 || linked[1] != "local/scripts=/home/ana/pasta com espaço" {
		t.Fatalf("link = %v", linked)
	}
	post("/cofre/mover", url.Values{"csrf": {csrf}, "arquivo": {"relativo/.env.enc"}}, http.StatusBadRequest)
	post("/cofre/mover", url.Values{"csrf": {csrf}, "arquivo": {filepath.Join(dir, "api-pagamentos", ".env.enc")}}, http.StatusOK)
	if len(moved) != 1 {
		t.Fatalf("move = %v", moved)
	}
	// Errors reopen the modal with what was typed (achado 84).
	s.VaultTest = func(string) error { return errors.New("o endereço não respondeu") }
	if b := post("/cofre/remote", url.Values{"csrf": {csrf}, "url": {"git@exemplo:x.git"}}, http.StatusBadRequest); !strings.Contains(b, `class="modal open" id="conectar"`) || !strings.Contains(b, `value="git@exemplo:x.git"`) {
		t.Fatal("conectar com erro não reabriu o modal com o endereço")
	}
	s.VaultTest = func(string) error { return nil }
	if b := post("/cofre/remote", url.Values{"csrf": {csrf}, "url": {"git@github.com:voce/cofre.git"}}, http.StatusOK); !strings.Contains(b, "Repositório conectado ao cofre.") {
		t.Fatal("conectar sem o resultado")
	}
}

// Device configured before the vault existed: the Cofre page offers both ways
// to start, visually, and "Criar cofre" needs the anti-CSRF token.
func TestHomeVaultNotCreated(t *testing.T) {
	s, _, _ := setup(t)
	exists, created, tested := false, 0, ""
	s.Vault = func([]string, []projects.Project) VaultView { return VaultView{Dir: "/cofre", Exists: exists} }
	s.VaultCreate = func() (string, error) { created++; exists = true; return "Cofre criado em /cofre.", nil }
	s.VaultTest = func(u string) error { tested = u; return nil }
	s.VaultConnect = func(*Window, string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()

	body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	for _, want := range []string{"Começar um cofre novo", "Já tenho um cofre", "/cofre/criar", ">Trazer<"} {
		if !strings.Contains(body, want) {
			t.Fatalf("página sem %q", want)
		}
	}
	if strings.Contains(body, "Conectar remote") {
		t.Fatal("card de conectar remote sem cofre criado")
	}
	if resp, err := http.PostForm(u+"/cofre/criar", url.Values{}); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("criar sem token: %v %v", resp.StatusCode, err)
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := http.PostForm(u+"/cofre/criar", url.Values{"csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if created != 1 || !strings.Contains(string(b), "Cofre criado") || !strings.Contains(string(b), "Conectar repositório") {
		t.Fatalf("criar: %d %q", created, string(b))
	}
	resp, err = http.PostForm(u+"/cofre/remote", url.Values{"csrf": {csrf}, "url": {"git@github.com:voce/cofre.git"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if tested != "git@github.com:voce/cofre.git" {
		t.Fatal("trazer não testou o endereço")
	}
}

// Two devices: the one without access sees its own key and what to do; the
// one that reads gets "Dar acesso a outro computador", behind anti-CSRF and a
// key check.
func TestHomeVaultAccess(t *testing.T) {
	s, _, _ := setup(t)
	const self = "age1selfselfselfselfselfselfselfselfselfselfselfselfselfsel"
	var mu sync.Mutex
	view := VaultView{Dir: "/cofre", Exists: true, Remote: "git@github.com:voce/cofre.git", Device: self, NoAccess: 2}
	s.Vault = func([]string, []projects.Project) VaultView { mu.Lock(); defer mu.Unlock(); return view }
	var granted []string
	grants := func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), granted...) }
	s.VaultCheckKey = func(pub string) error {
		if !strings.HasPrefix(pub, "age1") {
			return errors.New("chave pública inválida")
		}
		return nil
	}
	s.VaultGrant = func(_ *Window, pub, _ string) (string, error) {
		mu.Lock()
		granted = append(granted, pub)
		mu.Unlock()
		return "", nil
	}
	u, stop := serve(t, s)
	defer stop()

	body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	for _, want := range []string{"Este computador ainda não lê", self, "Sincronizar"} {
		if !strings.Contains(body, want) {
			t.Fatalf("página sem %q", want)
		}
	}
	if strings.Contains(body, "/cofre/acesso") {
		t.Fatal("cartão de dar acesso num computador que não lê nada")
	}

	mu.Lock()
	view = VaultView{Dir: "/cofre", Exists: true, Remote: "git@github.com:voce/cofre.git", Device: self, Readable: 3}
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	if !strings.Contains(body, "/cofre/acesso") || strings.Contains(body, "Este computador ainda não lê") {
		t.Fatal("cartão de dar acesso ausente")
	}
	if resp, err := http.PostForm(u+"/cofre/acesso", url.Values{"chave": {"age1x"}}); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatal("dar acesso sem token")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, _ := http.PostForm(u+"/cofre/acesso", url.Values{"csrf": {csrf}, "chave": {"xyz"}})
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "chave pública inválida") || len(grants()) != 0 {
		t.Fatal("chave inválida aceita")
	}
	other := "age1otherotherotherotherotherotherotherotherotherotherothe"
	resp, _ = http.PostForm(u+"/cofre/acesso", url.Values{"csrf": {csrf}, "chave": {other}})
	resp.Body.Close()
	for i := 0; i < 50 && len(grants()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if g := grants(); len(g) != 1 || g[0] != other {
		t.Fatalf("acesso não pedido: %v", g)
	}
}

// doc 06 §13.2-15: pending items first, "Tudo certo" when nothing is left,
// the recovery key still on disk is pending, and the closing warning is there.
func TestHomeChecklist(t *testing.T) {
	s, _, _ := setup(t)
	base := s.Status
	s.Status = func() Status {
		st := base()
		st.RecoveryRecipient = "age1recuperacao"
		st.RecoveryFile = "/home/x/Downloads/recuperacao-envguard.txt"
		return st
	}
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Remote: "git@github.com:x/cofre.git"}
	}
	u, stop := serve(t, s)
	body, _ := do(t, "GET", u, 200)
	stop()
	pend := strings.Index(body, "A chave de recuperação está ao alcance deste computador")
	done := strings.Index(body, "Cofre com cópia no repositório privado")
	if pend < 0 || done < 0 || pend > done {
		t.Fatalf("pendência deveria vir antes do que está feito (%d, %d)", pend, done)
	}
	for _, want := range []string{"1 pendente<", "O EnvGuard fecha em 2 minutos", "O EnvGuard foi fechado"} {
		if !strings.Contains(body, want) {
			t.Errorf("Início sem %q", want)
		}
	}
	if strings.Contains(body, "Tudo certo") {
		t.Error("Tudo certo com pendência")
	}

	s.Status = func() Status { st := base(); st.RecoveryRecipient = "age1recuperacao"; return st }
	u, stop = serve(t, s)
	body, _ = do(t, "GET", u, 200)
	stop()
	if !strings.Contains(body, "Tudo certo") || strings.Contains(body, "pendente(s)") {
		t.Error("sem pendências, o Início deveria dizer Tudo certo")
	}
	if strings.Contains(body, "/recuperacao\"") {
		t.Error("menu ainda aponta para a página Recuperação")
	}
}

// doc 06 §13.1: the Proteger modal shows the plan, and only a POST with the
// anti-CSRF token protects.
func TestHomeProtect(t *testing.T) {
	s, dir, _ := setup(t)
	var done string
	s.ProtectPlan = func(d string) (ProtectPlan, error) {
		return ProtectPlan{Dir: d, Steps: []string{"Cifrar as 2 variáveis do .env e guardar no cofre"}}, nil
	}
	s.Protect = func(d string) (string, error) { done = d; return "Protegido: " + d + ".", nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, "GET", u+"/projetos?proteger="+url.QueryEscape(dir), 200)
	if !strings.Contains(body, `class="modal open" id="proteger"`) || !strings.Contains(body, "Cifrar as 2 variáveis") {
		t.Fatal("modal do Proteger não veio aberto com o plano")
	}
	resp, err := http.PostForm(u+"/proteger", url.Values{"pasta": {dir}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || done != "" {
		t.Fatalf("sem token: %d, protegeu %q", resp.StatusCode, done)
	}
	csrf := regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`).FindStringSubmatch(body)[1]
	resp, err = http.PostForm(u+"/proteger", url.Values{"pasta": {dir}, "csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if done != dir || !strings.Contains(string(b), "Protegido: ") {
		t.Fatalf("não protegeu: %q", done)
	}
}

// doc 06 §13.2-5 and J5: Tirar acesso and Remover do cofre need the token,
// refuse this computer's own key and odd entries, and start the approval.
func TestHomeVaultRevokeRemove(t *testing.T) {
	s, _, _ := setup(t)
	self := s.Status().DeviceRecipient
	var revoked, removed []string
	var mu sync.Mutex
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Remote: "x", Readable: 1, Device: self,
			Rows:      []VaultRow{{Entry: "github.com/voce/api", Files: []string{".env.enc"}, State: "ok", Class: "ok"}},
			Computers: []Computer{{Key: self, This: true, Files: 1, Total: 1}, {Key: "age1outro", Short: "age1outro", Name: "Notebook antigo", Files: 1, Total: 1}}}
	}
	s.VaultRevoke = func(_ *Window, p string) (string, error) {
		mu.Lock()
		revoked = append(revoked, p)
		mu.Unlock()
		return "Acesso tirado.", nil
	}
	s.VaultRemove = func(_ *Window, e string) (string, error) {
		mu.Lock()
		removed = append(removed, e)
		mu.Unlock()
		return e + " saiu do cofre.", nil
	}
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	for _, want := range []string{"Notebook antigo", "este computador", `href="#tirar-1"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("cofre sem %q", want)
		}
	}
	// Remover do cofre is on Projetos (doc 06 §32.1). T183.
	base := s.Status
	s.Status = func() Status { st := base(); st.VaultExists = true; return st }
	if page, _ := do(t, http.MethodGet, u+"/projetos?remover=github.com/voce/api", http.StatusOK); !strings.Contains(page, `id="remover-cofre"`) || !strings.Contains(page, `name="entrada" value="github.com/voce/api"`) {
		t.Fatal("Projetos sem o modal Remover do cofre")
	}
	if strings.Contains(body, `href="#tirar-0"`) {
		t.Fatal("oferece tirar o acesso deste computador")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	post := func(path string, form url.Values) int {
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if post("/cofre/tirar", url.Values{"chave": {"age1outro"}}) != http.StatusForbidden {
		t.Fatal("tirar sem token")
	}
	if post("/cofre/tirar", url.Values{"csrf": {csrf}, "chave": {self}}) != http.StatusBadRequest {
		t.Fatal("aceitou tirar a própria chave")
	}
	if post("/cofre/remover", url.Values{"csrf": {csrf}, "entrada": {"../fora"}}) != http.StatusBadRequest {
		t.Fatal("aceitou entrada inválida")
	}
	post("/cofre/tirar", url.Values{"csrf": {csrf}, "chave": {"age1outro"}})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(revoked) == 1 })
	// The page after Remover never opens "Escolher a pasta" (it is only for
	// projects without remote).
	resp, err := http.PostForm(u+"/cofre/remover", url.Values{"csrf": {csrf}, "entrada": {"github.com/voce/api"}})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(after), `id="ligar"`) || !strings.Contains(string(after), "saiu do cofre") {
		t.Fatal("depois de Remover, a página abriu Escolher a pasta")
	}
	if page, _ := do(t, http.MethodGet, u+"/projetos?entrada=github.com/voce/api", http.StatusOK); strings.Contains(page, `id="ligar"`) {
		t.Fatal("Escolher a pasta aberto para projeto com remote")
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(removed) == 1 && removed[0] == "github.com/voce/api"
	})
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("tempo esgotado")
}

// Configuração: the interval only from the list, with the token; the change
// itself runs in the background (approval in a new tab).
func TestHomeConfigInterval(t *testing.T) {
	s, _, _ := setup(t)
	var got []int
	var mu sync.Mutex
	s.SetWindow = func(_ *Window, sec int) (string, error) {
		mu.Lock()
		got = append(got, sec)
		mu.Unlock()
		return "", nil
	}
	s.NewRecovery = func(*Window, string) (string, error) { return "", nil }
	status := s.Status
	s.Status = func() Status {
		st := status()
		mu.Lock()
		defer mu.Unlock()
		if len(got) > 0 {
			st.WindowSec = got[len(got)-1]
		}
		return st
	}
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	for _, want := range []string{`id="intervalo"`, `href="#nova-recuperacao"`, "<b>Novo código</b>", "Sem novo código por</h2>", "Para mudar, pede o código do app."} {
		if !strings.Contains(body, want) {
			t.Fatalf("configuração sem %q", want)
		}
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	for _, c := range []struct {
		form url.Values
		want int
	}{
		{url.Values{"segundos": {"900"}}, http.StatusForbidden},
		{url.Values{"csrf": {csrf}, "segundos": {"7"}}, http.StatusBadRequest},
		{url.Values{"csrf": {csrf}, "segundos": {"900"}}, http.StatusOK},
	} {
		resp, err := http.PostForm(u+"/config/intervalo", c.form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Fatalf("POST %v = %d, esperado %d", c.form, resp.StatusCode, c.want)
		}
	}
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 1 && got[0] == 900 })
}

// Atualização: verify needs the token; install only when a signed newer
// version is known; the toggle changes the check on open.
func TestHomeUpdate(t *testing.T) {
	s, _, _ := setup(t)
	view := UpdateView{Current: "0.3.0-rc.1", Which: "WSL", CheckOnOpen: true}
	var mu sync.Mutex
	installs, checks := 0, 0
	auto := true
	s.Update = func() UpdateView { mu.Lock(); defer mu.Unlock(); v := view; v.CheckOnOpen = auto; return v }
	s.UpdateCheck = func() { mu.Lock(); checks++; mu.Unlock() }
	s.UpdateInstall = func() (string, error) { mu.Lock(); installs++; mu.Unlock(); return "", nil }
	s.UpdateAuto = func(on bool) error { mu.Lock(); auto = on; mu.Unlock(); return nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, "EnvGuard 0.3.0-rc.1") || !strings.Contains(body, "Verificar atualização") || strings.Contains(body, `id="atualizar"`) {
		t.Fatal("cartão de versão inesperado")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	post := func(path string, form url.Values, want int) {
		t.Helper()
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("POST %s = %d, esperado %d", path, resp.StatusCode, want)
		}
	}
	post("/atualizacao/instalar", url.Values{"csrf": {csrf}}, http.StatusNotFound)
	post("/atualizacao/verificar", url.Values{}, http.StatusForbidden)
	post("/atualizacao/verificar", url.Values{"csrf": {csrf}}, http.StatusOK)
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return checks == 1 })

	mu.Lock()
	view.Latest, view.Command = "0.3.0", "curl -fsSL https://example.test/install.sh | sh"
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, "curl -fsSL") || strings.Contains(body, `id="atualizar"`) {
		t.Fatal("sem chave de verificação, deveria mostrar só o comando")
	}
	post("/atualizacao/instalar", url.Values{"csrf": {csrf}}, http.StatusNotFound)

	mu.Lock()
	view.CanInstall = true
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, `id="atualizar"`) || !strings.Contains(body, "Atualizar para 0.3.0") {
		t.Fatal("botão Atualizar ausente")
	}
	post("/atualizacao/instalar", url.Values{"csrf": {csrf}}, http.StatusOK)
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return installs == 1 })

	post("/atualizacao/ao-abrir", url.Values{"csrf": {csrf}, "ligar": {"0"}}, http.StatusOK)
	mu.Lock()
	off := !auto
	mu.Unlock()
	if !off {
		t.Fatal("não desligou a verificação ao abrir")
	}
}

// Janela (doc 06 §18.4): the choice and "Limpar a janela" need the token and no
// approval; the notice shows when the page fell back to the default browser.
func TestHomeAppWindow(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	app, clears := true, 0
	s.AppWindow = func() AppWindowView {
		mu.Lock()
		defer mu.Unlock()
		return AppWindowView{App: app, Configured: true, Browser: "Edge", Profile: "/home/ana/navegador", Notice: "Abrimos no navegador padrão."}
	}
	s.AppWindowSet = func(on bool) error { mu.Lock(); app = on; mu.Unlock(); return nil }
	s.AppWindowClear = func() (string, error) { mu.Lock(); clears++; mu.Unlock(); return "A janela foi limpa.", nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	for _, want := range []string{`<h2>Janela</h2>`, "Janela própria (Edge)", "Usar o navegador padrão", `id="limpar-janela"`, "Abrimos no navegador padrão.", `<title>EnvGuard · Configuração</title>`} {
		if !strings.Contains(body, want) {
			t.Fatalf("seção Janela sem %q", want)
		}
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	post := func(path string, form url.Values, want int) string {
		t.Helper()
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("POST %s = %d, esperado %d", path, resp.StatusCode, want)
		}
		return string(b)
	}
	post("/janela/abrir-em", url.Values{"modo": {"navegador"}}, http.StatusForbidden)
	if b := post("/janela/abrir-em", url.Values{"csrf": {csrf}, "modo": {"navegador"}}, http.StatusOK); !strings.Contains(b, "navegador padrão") || !strings.Contains(b, "Usar a janela própria") {
		t.Fatal("não mudou para o navegador padrão")
	}
	post("/janela/abrir-em", url.Values{"csrf": {csrf}, "modo": {"janela"}}, http.StatusOK)
	post("/janela/limpar", url.Values{}, http.StatusForbidden)
	if b := post("/janela/limpar", url.Values{"csrf": {csrf}}, http.StatusOK); !strings.Contains(b, "A janela foi limpa.") {
		t.Fatal("limpar sem mensagem")
	}
	mu.Lock()
	defer mu.Unlock()
	if !app || clears != 1 {
		t.Fatalf("app=%v limpezas=%d", app, clears)
	}
}

// Desinstalar: "tudo" needs the list read and "remover" typed; afterwards
// every page shows the final screen.
func TestHomeUninstall(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	var runs []string
	done := ""
	s.Uninstall = func([]string) UninstallView {
		return UninstallView{Which: "WSL", Program: []string{"/home/voce/.local/bin/envguard"}, Projects: []Cleanup{{Dir: "/p/api", Hook: true}}}
	}
	s.UninstallRun = func(_ *Window, all, revoke, lose bool) error {
		mu.Lock()
		defer mu.Unlock()
		runs = append(runs, fmt.Sprint(all, revoke))
		done = "O EnvGuard foi removido deste computador."
		return nil
	}
	hooks := 0
	s.RemoveHook = func(string) error { hooks++; return nil }
	s.Uninstalled = func() string { mu.Lock(); defer mu.Unlock(); return done }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/desinstalar", http.StatusOK)
	if !strings.Contains(body, "Remover só o programa") || !strings.Contains(body, "Remover hook") {
		t.Fatal("página de desinstalação incompleta")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	post := func(path string, form url.Values, want int) {
		t.Helper()
		form.Set("csrf", csrf)
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("POST %s %v = %d, esperado %d", path, form, resp.StatusCode, want)
		}
	}
	post("/desinstalar/hook", url.Values{"pasta": {"/outra"}}, http.StatusBadRequest)
	post("/desinstalar/hook", url.Values{"pasta": {"/p/api"}}, http.StatusOK)
	post("/desinstalar/remover", url.Values{"modo": {"tudo"}, "confirma": {"remover"}}, http.StatusBadRequest)
	post("/desinstalar/remover", url.Values{"modo": {"tudo"}, "li": {"1"}, "confirma": {"sim"}}, http.StatusBadRequest)
	// The error keeps what was checked and typed (achado 84).
	resp, err := http.PostForm(u+"/desinstalar/remover", url.Values{"csrf": {csrf}, "modo": {"tudo"}, "li": {"1"}, "confirma": {"remove"}})
	if err != nil {
		t.Fatal(err)
	}
	eb, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(eb), `name="li" value="1" checked`) || !strings.Contains(string(eb), `name="confirma" value="remove"`) {
		t.Fatal("Remover tudo com erro perdeu o que foi marcado e digitado")
	}
	post("/desinstalar/remover", url.Values{"modo": {"tudo"}, "li": {"1"}, "confirma": {"Remover"}, "tirar": {"1"}}, http.StatusOK)
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(runs) == 1 && runs[0] == "true true" })
	if hooks != 1 {
		t.Fatal("hook não removido")
	}
	body, _ = do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(body, "O EnvGuard foi removido deste computador.") || strings.Contains(body, `href="`+strings.TrimPrefix(u, "http://127.0.0.1")+`/cofre"`) {
		t.Fatal("tela final ausente")
	}
}

// One home per computer: a second home on the same port asks the first to
// open the page again (with its start path) and returns at once.
func TestHomeSingle(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	s, _, _ := setup(t)
	s.SinglePort, s.Install = port, "wsl:Ubuntu"
	opened := make(chan string, 4)
	s.OpenBrowser = func(u string) error { opened <- u; return nil }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = s.Run(ctx) }()
	first := <-opened

	s2, _, _ := setup(t)
	s2.SinglePort, s2.Install = port, "wsl:Ubuntu"
	s2.StartPath = ProtectStart("/src/api")
	s2.OpenBrowser = func(string) error { t.Error("a segunda home abriu outra página"); return nil }
	done := make(chan error, 1)
	go func() { done <- s2.Run(context.Background()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a segunda home não reaproveitou a primeira")
	}
	again := <-opened
	if again != first+"/projetos?proteger=%2Fsrc%2Fapi#proteger" {
		t.Fatalf("reaberta em %q", again)
	}
	// A page in the browser cannot ask (no custom header), nor send another host.
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/abrir", port), "application/x-www-form-urlencoded", strings.NewReader("p=/"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("sem o cabeçalho = %d", resp.StatusCode)
	}
	for _, p := range []string{"//evil.example", "http://evil.example/", "/../x"} {
		if safeStart(p) {
			t.Errorf("aceitou %q", p)
		}
	}
}

// T89: with the WSL's mirrored network, the Windows and the WSL homes can see
// each other's port. A home only reopens for its own installation: the other
// one gets a refusal and opens its own page.
func TestHomeSingleOtherInstall(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	win, _, _ := setup(t)
	win.SinglePort, win.Install = port, "windows"
	opened := make(chan string, 4)
	win.OpenBrowser = func(u string) error { opened <- u; return nil }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = win.Run(ctx) }()
	<-opened

	wsl, _, _ := setup(t)
	wsl.SinglePort, wsl.Install = port, "wsl:Ubuntu"
	own := make(chan string, 1)
	wsl.OpenBrowser = func(u string) error { own <- u; return nil }
	wctx, wcancel := context.WithCancel(context.Background())
	defer wcancel()
	done := make(chan error, 1)
	go func() { done <- wsl.Run(wctx) }()
	select {
	case u := <-own:
		if !strings.HasPrefix(u, "http://127.0.0.1:") || strings.Contains(u, fmt.Sprintf(":%d/", port)) {
			t.Fatalf("a home do WSL abriu %q", u)
		}
	case err := <-done:
		t.Fatalf("a home do WSL reaproveitou a do Windows: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("a home do WSL não abriu")
	}
	select {
	case u := <-opened:
		t.Fatalf("a home do Windows abriu %q para o WSL", u)
	default:
	}
	if ok, _ := openExisting(port, "/", "wsl:Ubuntu"); ok {
		t.Fatal("a home do Windows aceitou o WSL")
	}
	if ok, _ := openExisting(port, "/", "windows"); !ok {
		t.Fatal("a home do Windows recusou a própria instalação")
	}
}

// T90 (home): the installation name under the brand on every page; the side
// in the window title only when the computer has the two installations.
func TestHomeInstallName(t *testing.T) {
	s, _, _ := setup(t)
	s.InstallName, s.InstallSide = "DEV-2024 · WSL (Ubuntu)", "WSL (Ubuntu)"
	u, stop := serve(t, s)
	for _, p := range []string{"", "/projetos", "/cofre", "/auditoria", "/configuracao"} {
		body, _ := do(t, http.MethodGet, u+p, http.StatusOK)
		if !strings.Contains(body, `class="where"`) || !strings.Contains(body, "DEV-2024 · WSL (Ubuntu)") {
			t.Errorf("%s sem o nome da instalação", p)
		}
		if strings.Contains(body, "Início · WSL") || strings.Contains(body, "Projetos · WSL") {
			t.Errorf("%s: lado no título com uma instalação só", p)
		}
	}
	stop()
	s2, _, _ := setup(t)
	s2.InstallName, s2.InstallSide, s2.TitleSide = "DEV-2024 · WSL (Ubuntu)", "WSL (Ubuntu)", true
	u, stop = serve(t, s2)
	defer stop()
	if body, _ := do(t, http.MethodGet, u, http.StatusOK); !strings.Contains(body, "<title>EnvGuard · Início · WSL (Ubuntu)</title>") {
		t.Error("título sem o lado com as duas instalações")
	}
}

// T88 (home): "Dar acesso a outro computador" opens filled with the other
// side's public key and name; anything that is not a public key is ignored.
func TestHomeGrantPrefill(t *testing.T) {
	s, _, _ := setup(t)
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Exists: true, Readable: 2, Remote: "git@github.com:ana/envguard-cofre.git"}
	}
	s.VaultCheckKey = func(string) error { return nil }
	s.VaultGrant = func(*Window, string, string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	id, _ := age.GenerateX25519Identity()
	pub := id.Recipient().String()
	start := GrantStart(pub, "DEV-2024 · WSL (Ubuntu)")
	if !safeStart(start) || !strings.HasSuffix(start, "#dar-acesso") {
		t.Fatalf("caminho %q", start)
	}
	body, _ := do(t, http.MethodGet, u+strings.TrimSuffix(start, "#dar-acesso"), http.StatusOK)
	if !strings.Contains(body, `name="chave" value="`+pub+`"`) || !strings.Contains(body, `name="nome" value="DEV-2024 · WSL (Ubuntu)"`) {
		t.Fatal("modal sem a chave ou o nome")
	}
	if GrantStart("AGE-SECRET-KEY-1FICTICIA", "x") != "" {
		t.Fatal("aceitou algo que não é chave pública")
	}
	body, _ = do(t, http.MethodGet, u+"/cofre?chave=AGE-SECRET-KEY-1FICTICIA&nome=x", http.StatusOK)
	if strings.Contains(body, "AGE-SECRET-KEY") {
		t.Fatal("mostrou o que não é chave pública")
	}
	if GrantName("a\x00b..c"+strings.Repeat("x", 80)) != "ab.c"+strings.Repeat("x", 56) {
		t.Fatalf("nome %q", GrantName("a\x00b..c"+strings.Repeat("x", 80)))
	}
}

// Passkeys (doc 06 §21.2): the Início suggestion with Agora não; the
// Configuração rows, the registration and removal in the background, the
// preferred one without approval.
func TestHomePasskeys(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	var added, removed []string
	hint := true
	list := []PasskeyView{}
	status := s.Status
	s.Status = func() Status {
		st := status()
		mu.Lock()
		defer mu.Unlock()
		st.PasskeyHint, st.PasskeyComputer, st.Passkeys = hint, "Windows Hello", list
		return st
	}
	s.SetWindow = func(*Window, int) (string, error) { return "", nil }
	s.PasskeyAdd = func(_ *Window, kind, name string) (string, error) {
		mu.Lock()
		added = append(added, kind+":"+name)
		mu.Unlock()
		return "Passkey cadastrada.", nil
	}
	s.PasskeyRemove = func(_ *Window, id string) (string, error) {
		mu.Lock()
		removed = append(removed, id)
		mu.Unlock()
		return "Passkey removida.", nil
	}
	s.PasskeyPreferred = func(id string) (string, error) { return "Preferida na aprovação: " + id + ".", nil }
	s.PasskeyHintOff = func() error { mu.Lock(); hint = false; mu.Unlock(); return nil }
	u, stop := serve(t, s)
	defer stop()

	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	if !strings.Contains(body, "Aprovar mais rápido com Windows Hello") || !strings.Contains(body, "Agora não") {
		t.Fatal("Início sem a sugestão da passkey")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	body = postPK(t, u+"/passkey/agora-nao", http.StatusOK, url.Values{"csrf": {csrf}})
	if strings.Contains(body, "Aprovar mais rápido") {
		t.Fatal("Agora não não escondeu a sugestão")
	}

	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	for _, want := range []string{`id="passkey-cadastrar"`, `value="computador"`, `value="celular"`, `value="chave"`, "Só com PIN, a proteção é menor"} {
		if !strings.Contains(body, want) {
			t.Fatalf("configuração sem %q", want)
		}
	}
	postPK(t, u+"/config/passkey/cadastrar", http.StatusBadRequest, url.Values{"csrf": {csrf}, "tipo": {"outro"}})
	postPK(t, u+"/config/passkey/cadastrar", http.StatusOK, url.Values{"csrf": {csrf}, "tipo": {"celular"}, "nome": {"iPhone"}})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(added) == 1 && added[0] == "celular:iPhone" })

	mu.Lock()
	list = []PasskeyView{{ID: "AQ", Kind: "computador", KindLabel: "Este computador (Windows Hello)", Name: "Notebook", Created: "17/12/2026", Preferred: true},
		{ID: "Ag", Kind: "celular", KindLabel: "Celular", Name: "iPhone", Created: "17/12/2026"}}
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	for _, want := range []string{"Notebook", "padrão na aprovação", "Usar como padrão", "/config/metodo-padrao", `id="passkey-remover-1"`, "Cadastrar outra"} {
		if !strings.Contains(body, want) {
			t.Fatalf("configuração sem %q", want)
		}
	}
	if body = postPK(t, u+"/config/passkey/preferida", http.StatusOK, url.Values{"csrf": {csrf}, "id": {"Ag"}}); !strings.Contains(body, "Preferida na aprovação: Ag.") {
		t.Fatal("preferida sem aviso")
	}
	postPK(t, u+"/config/passkey/remover", http.StatusForbidden, url.Values{"id": {"AQ"}})
	postPK(t, u+"/config/passkey/remover", http.StatusOK, url.Values{"csrf": {csrf}, "id": {"AQ"}})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(removed) == 1 && removed[0] == "AQ" })
}

func postPK(t *testing.T, u string, want int, form url.Values) string {
	t.Helper()
	resp, err := http.PostForm(u, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("POST %s = %d, esperado %d", u, resp.StatusCode, want)
	}
	return string(b)
}

// Editar never ends in silence: an error before the approval answers the
// click; one after it shows on the next page of the home.
func TestHomeEditError(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	late := make(chan struct{})
	calls := 0
	s.Edit = func(_ *Window, file, _ string) (string, error) {
		calls++
		if calls == 1 {
			return "", errors.New("o arquivo do cofre não foi encontrado")
		}
		<-late
		return "", errors.New("aprovação negada")
	}
	defer func(d time.Duration) { approvalWait = d }(approvalWait)
	approvalWait = 200 * time.Millisecond
	u, stop := serve(t, s)
	defer stop()

	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := http.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "o arquivo do cofre não foi encontrado") {
		t.Fatalf("erro imediato da edição não apareceu (%d)", resp.StatusCode)
	}

	resp, err = http.PostForm(u+"/editar", url.Values{"csrf": {csrf}, "editar": {enc}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "nova janela") {
		t.Fatal("edição em andamento sem o aviso da janela")
	}
	close(late)
	for i := 0; i < 50; i++ {
		page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
		if strings.Contains(page, "provação negada") {
			if again, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK); strings.Contains(again, "provação negada") {
				t.Fatal("o erro da edição aparece mais de uma vez")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("erro tardio da edição não apareceu na home")
}

// T119 (doc 06 §27.5, presence): the home turns on the "modal" behavior, and
// every modal still works without script: it opens by :target (or comes open
// from the server) and has the ✕ to close.
func TestModalsWorkWithoutScript(t *testing.T) {
	s, _, _ := setup(t)
	s.ProtectPlan = func(d string) (ProtectPlan, error) { return ProtectPlan{Dir: d}, nil }
	s.Protect = func(d string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	modal := regexp.MustCompile(`(?s)<div class="modal( open)?" id="([^"]+)" role="dialog"(.*?)</div>\s*</div>`)
	seen := 0
	for _, p := range []string{"", "/projetos", "/cofre", "/configuracao"} {
		body, _ := do(t, http.MethodGet, u+p, http.StatusOK)
		if !strings.Contains(body, `<body data-eg="gravando modal atual">`) || !strings.Contains(body, ".modal:target") {
			t.Errorf("%s: sem o comportamento dos modais ou sem :target", p)
		}
		for _, m := range modal.FindAllStringSubmatch(body, -1) {
			seen++
			if !strings.Contains(m[3], `class="x"`) {
				t.Errorf("%s: o modal %s não tem o ✕", p, m[2])
			}
		}
	}
	if seen == 0 {
		t.Fatal("nenhum modal encontrado")
	}
}

// T118 (doc 06 §27.4, home): in "▸ nomes", each name is a form button (works
// without script) that posts Editar of that file plus chave=<name>; the home
// passes the name on to the editor only when it is a valid variable name.
func TestNamesOpenTheEditor(t *testing.T) {
	s, dir, _ := setup(t)
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	edited := make(chan string, 4)
	s.Edit = func(_ *Window, file, key string) (string, error) { edited <- file + "|" + key; return "", nil }
	u, stop := serve(t, s)
	defer stop()

	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	body = openProject(t, u, body, "api-pagamentos")
	btn := regexp.MustCompile(`<button type="submit" form="(ed-\d+)" name="chave" value="DB_PASSWORD" title="Editar DB_PASSWORD" data-eg-texto="Abrindo…">DB_PASSWORD</button>`).FindStringSubmatch(body)
	if btn == nil {
		t.Fatal("o nome não virou botão")
	}
	form := regexp.MustCompile(`<form id="` + btn[1] + `" method="post" action="[^"]*/editar\?projeto=[^"]*" hidden><input type="hidden" name="csrf" value="([0-9a-f]+)"><input type="hidden" name="q" value=""><input type="hidden" name="filtro" value=""><input type="hidden" name="editar" value="([^"]+)"></form>`).FindStringSubmatch(body)
	if form == nil || form[2] != enc {
		t.Fatalf("formulário do nome ausente ou de outro arquivo: %v", form)
	}
	if strings.Contains(body, canary) {
		t.Fatal("a página mostra valor")
	}
	post := func(chave string) string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			resp, err := http.PostForm(u+"/editar", url.Values{"csrf": {form[1]}, "editar": {enc}, "chave": {chave}})
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("POST /editar = %d", resp.StatusCode)
			}
			time.Sleep(20 * time.Millisecond)
		}
		select {
		case got := <-edited:
			return got
		case <-time.After(5 * time.Second):
			t.Fatal("a edição não começou")
			return ""
		}
	}
	if got := post("DB_PASSWORD"); got != enc+"|DB_PASSWORD" {
		t.Fatalf("Edit recebeu %q", got)
	}
	for _, bad := range []string{"", "DB PASSWORD", "A=B", "X\nY", "1ABC", "<script>"} {
		if got := post(bad); got != enc+"|" {
			t.Errorf("chave %q: Edit recebeu %q, esperado só o arquivo", bad, got)
		}
	}
}

// Achado 40: an action that worked answers with a redirect (303) to the page,
// with the notice kept in memory: reloading does not send the form again and
// shows the notice only once. An error still answers with the page (400),
// so the modals reopen with what was typed.
func TestHomePostRedirects(t *testing.T) {
	s, dir, _ := setup(t)
	moved := 0
	s.Vault = func([]string, []projects.Project) VaultView { return VaultView{Dir: "/cofre", Exists: true} }
	s.VaultMove = func(string) (string, error) { moved++; return "Copiado para o cofre.", nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.PostForm(u+"/cofre/mover", url.Values{"csrf": {csrf}, "arquivo": {filepath.Join(dir, "api-pagamentos", ".env.enc")}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	hu, _ := url.Parse(u)
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, hu.Path+"/projetos?aviso=") || moved != 1 {
		t.Fatalf("POST = %d %q (moved %d)", resp.StatusCode, loc, moved)
	}
	page := u + loc[len(hu.Path):]
	if b, _ := do(t, http.MethodGet, page, http.StatusOK); !strings.Contains(b, "Copiado para o cofre.") {
		t.Fatal("aviso não apareceu depois do redirecionamento")
	}
	if b, _ := do(t, http.MethodGet, page, http.StatusOK); strings.Contains(b, "Copiado para o cofre.") || moved != 1 {
		t.Fatal("recarregar repetiu o aviso ou a ação")
	}
	resp, _ = c.PostForm(u+"/cofre/mover", url.Values{"csrf": {csrf}, "arquivo": {"relativo/.env.enc"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("erro = %d, esperado 400 com a página", resp.StatusCode)
	}
}

// Achados 77 e 78: Dar acesso refuses the recovery key and a computer that
// already opens every file; Tirar acesso refuses the recovery key and a key
// without access, all before any approval.
func TestHomeVaultAccessChecks(t *testing.T) {
	s, _, _ := setup(t)
	const rec = "age1recrecrecrecrecrecrecrecrecrecrecrecrecrecrecrecrecrecr"
	const note = "age1notenotenotenotenotenotenotenotenotenotenotenotenoten"
	const stranger = "age1strangerstrangerstrangerstrangerstrangerstrangerstra"
	status := s.Status
	s.Status = func() Status { st := status(); st.RecoveryRecipient = rec; return st }
	s.Vault = func([]string, []projects.Project) VaultView {
		return VaultView{Dir: "/cofre", Exists: true, Readable: 2, Computers: []Computer{{Key: note, Short: "…oten", Name: "Notebook", Files: 2, Total: 2}}}
	}
	s.VaultCheckKey = func(string) error { return nil }
	asked := 0
	s.VaultGrant = func(*Window, string, string) (string, error) { asked++; return "", nil }
	s.VaultRevoke = func(*Window, string) (string, error) { asked++; return "", nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/cofre", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	for _, c := range []struct {
		path, key, want string
	}{
		{"/cofre/acesso", rec, "chave de recuperação"},
		{"/cofre/acesso", note, "Notebook já tem acesso"},
		{"/cofre/tirar", rec, "chave de recuperação"},
		{"/cofre/tirar", stranger, "essa chave não tem acesso ao cofre"},
	} {
		resp, err := http.PostForm(u+c.path, url.Values{"csrf": {csrf}, "chave": {c.key}, "nome": {"recuperação"}})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), c.want) {
			t.Fatalf("%s %s = %d, sem %q", c.path, c.key[:8], resp.StatusCode, c.want)
		}
		if c.path == "/cofre/acesso" && (!strings.Contains(string(b), `class="modal open" id="dar-acesso"`) || !strings.Contains(string(b), `value="`+c.key+`"`)) {
			t.Fatal("dar acesso com erro não reabriu o modal com a chave")
		}
	}
	if asked != 0 {
		t.Fatalf("pediu aprovação %d vez(es)", asked)
	}
}

// Achados 75 e 82: Procurar says what it found, refuses a folder that does
// not exist and a whole disk, and keeps only folders that exist. It is on
// Projetos, "Procurar projetos em…" (doc 06 §32.1).
func TestHomeProjectsSearch(t *testing.T) {
	s, dir, _ := setup(t)
	withProtect(s)
	empty := filepath.Join(dir, "src")
	if err := os.MkdirAll(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	u, stop := serve(t, s)
	defer stop()
	missing, root := filepath.Join(dir, "nao", "existe"), filepath.VolumeName(dir)+string(filepath.Separator)
	for _, c := range []struct{ q, want string }{
		{missing, "a pasta não existe"},
		{root, "é o disco inteiro"},
		{filepath.Join(dir, "varrer"), "1 projeto tem pasta lá"},
		{empty, "nenhum projeto tem pasta lá"},
	} {
		b, _ := do(t, http.MethodGet, u+"/projetos?pasta="+url.QueryEscape(c.q), http.StatusOK)
		if !strings.Contains(b, c.want) {
			t.Fatalf("Procurar %q sem %q", c.q, c.want)
		}
	}
	b, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	if !strings.Contains(b, "Não lembra onde está?") || !strings.Contains(b, "Pastas procuradas") {
		t.Fatal("Proteger uma pasta sem a busca de pastas e as pastas procuradas")
	}
	s.mu.Lock()
	last := append([]string(nil), s.searched...)
	s.mu.Unlock()
	if len(last) != 2 {
		t.Fatalf("pastas procuradas: %v", last)
	}
	for _, d := range last {
		if d == root || d == missing {
			t.Fatalf("pasta inválida ficou na busca: %v", last)
		}
	}
	if (runtime.GOOS != "windows" && (!wholeDisk("/mnt/c") || wholeDisk("/mnt/c/Users"))) || wholeDisk(dir) {
		t.Fatal("wholeDisk")
	}
}

// Achado 100: the error of "Verificar atualização" without network is short
// and in Portuguese, without the address or the Go details.
func TestUpdateError(t *testing.T) {
	raw := `consultar as versões: Get "https://api.github.com/repos/x/y/releases?per_page=30": dial tcp: lookup api.github.com: connect: network is unreachable`
	if got := updateError(raw); got != "Não foi possível consultar o GitHub (sem conexão). Tente de novo mais tarde." {
		t.Fatalf("updateError = %q", got)
	}
	if got := updateError(`consultar as versões: Get "https://api.github.com/x": resposta 403`); strings.Contains(got, "http") || !strings.HasPrefix(got, "Não foi possível verificar: consultar as versões") {
		t.Fatalf("updateError = %q", got)
	}
	if updateError("") != "" {
		t.Fatal("erro vazio")
	}
}

// Início and Desinstalar hand the index they built to the Cofre view, so it
// is not built (and git is not asked) twice per page; pages without an index
// pass nil.
func TestVaultGetsIndexOfThePage(t *testing.T) {
	s, dir, _ := setup(t)
	var mu sync.Mutex
	got := map[string]int{}
	s.Vault = func(_ []string, index []projects.Project) VaultView {
		mu.Lock()
		defer mu.Unlock()
		got["chamadas"]++
		if index != nil {
			got["com índice"]++
			for _, p := range index {
				if p.File == filepath.Join(dir, "api-pagamentos", ".env.enc") {
					got["com o projeto"]++
				}
			}
		}
		return VaultView{Dir: "/cofre", Exists: true}
	}
	s.Uninstall = func([]string) UninstallView { return UninstallView{Which: "WSL"} }
	u, stop := serve(t, s)
	defer stop()
	for _, p := range []string{"", "/desinstalar"} {
		mu.Lock()
		got = map[string]int{}
		mu.Unlock()
		do(t, http.MethodGet, u+p, http.StatusOK)
		mu.Lock()
		if got["chamadas"] == 0 || got["com índice"] != got["chamadas"] || got["com o projeto"] != got["chamadas"] {
			t.Errorf("página %q: visão do cofre %v", p, got)
		}
		mu.Unlock()
	}
}

// T169 (doc 06 §30.7): depois de Proteger, a caixa curta com o nome do
// projeto, o comando copiável e os avisos em linhas; numa página sem a caixa,
// o mesmo em texto.
func TestT169ProtectBox(t *testing.T) {
	s, dir, _ := setup(t)
	s.ProtectPlan = func(d string) (ProtectPlan, error) { return ProtectPlan{Dir: d, Steps: []string{"Cifrar"}}, nil }
	box := ProtectedBox{Name: "loja-api", Command: "cd ~/src/loja-api && envguard run prd -- <comando>",
		Notes: []string{"Loja-api · .env.enc no cofre, com 3 variáveis.", "O cofre ainda não tem cópia fora deste computador. Conecte um repositório privado no EnvGuard: Cofre."}}
	s.Protect = func(string) (string, error) { return box.String(), nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, "GET", u+"/projetos", 200)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	resp, err := http.PostForm(u+"/proteger", url.Values{"pasta": {dir}, "csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	page := string(b)
	want := `<div class="ok-msg protegido"><b>loja-api</b> protegido
<pre>cd ~/src/loja-api &amp;&amp; envguard run prd -- &lt;comando&gt;</pre><div>Loja-api · .env.enc no cofre, com 3 variáveis.</div><div>O cofre ainda não tem cópia fora deste computador.`
	if !strings.Contains(page, want) || strings.Contains(page, "\x1e") || strings.Contains(page, "envguard-protegido") {
		t.Fatalf("caixa do Proteger: %s", page)
	}
	// Later, on another page: a paragraph, never the mark.
	s.Later(box.String(), nil)
	body, _ = do(t, "GET", u+"/cofre", 200)
	if !strings.Contains(body, "loja-api protegido. Para usar: cd ~/src/loja-api &amp;&amp; envguard run prd -- &lt;comando&gt;.") || strings.Contains(body, "envguard-protegido") {
		t.Fatalf("caixa fora de Projetos: %s", body)
	}
}

// ShellDir: ~ for the personal folder; quoted when the shell would split it.
func TestShellDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sep := string(filepath.Separator)
	if got := ShellDir(filepath.Join(home, "src", "loja-api")); got != "~"+sep+filepath.Join("src", "loja-api") {
		t.Fatalf("pasta pessoal: %q", got)
	}
	if runtime.GOOS != "windows" {
		if got := ShellDir("/srv/meu projeto/$x"); got != `'/srv/meu projeto/$x'` {
			t.Fatalf("com espaço: %q", got)
		}
	}
	// The command is copied and pasted: a folder name never expands into a
	// command ($(...), backquote, the ! of bash, quotes), on either shell.
	for _, c := range []struct{ goos, dir, want string }{
		{"windows", `C:\src\repo\api$(Start-Process calc)`, `'C:\src\repo\api$(Start-Process calc)'`},
		{"windows", "C:\\src\\a`b $x", "'C:\\src\\a`b $x'"},
		{"windows", `C:\src\d'Ávila`, `'C:\src\d''Ávila'`},
		{"windows", "C:\\src\\d\u2019x", "'C:\\src\\d\u2019\u2019x'"},
		{"windows", `C:\src\loja`, `C:\src\loja`},
		{"linux", "/srv/api$(touch x)", `'/srv/api$(touch x)'`},
		{"linux", "/srv/a`b`!c", "'/srv/a`b`!c'"},
		{"linux", "/srv/d'Ávila", `'/srv/d'\''Ávila'`},
		{"linux", `/srv/a\b`, `'/srv/a\b'`},
		{"darwin", "/srv/a b", `'/srv/a b'`},
	} {
		if got := shellDir(c.dir, c.goos); got != c.want {
			t.Errorf("%s %q = %q, esperado %q", c.goos, c.dir, got, c.want)
		}
	}
}

// T171 (doc 06 §30.9): com a chave ainda neste computador, o Início e a
// Configuração mostram Abrir a pasta e Já guardei: apagar daqui; apagar pede
// o token e a confirmação, e o formulário nunca leva um caminho.
func TestT171HomeRecoveryButtons(t *testing.T) {
	s, dir, _ := setup(t)
	status := s.Status
	key := filepath.Join(dir, "Downloads", "recuperacao-envguard.txt")
	s.Status = func() Status {
		st := status()
		st.RecoveryRecipient, st.RecoveryFile = "age1recuperacao", key
		return st
	}
	opened, deleted := 0, 0
	s.RecoveryFolder = func() error { opened++; return nil }
	s.RecoveryDelete = func() (string, error) { deleted++; return "Chave de recuperação apagada.", nil }
	u, stop := serve(t, s)
	defer stop()
	for _, page := range []string{"", "/configuracao"} {
		body, _ := do(t, http.MethodGet, u+page, http.StatusOK)
		if !strings.Contains(body, `/config/recuperacao/pasta"`) || !strings.Contains(body, "Já guardei: apagar daqui") {
			t.Fatalf("%s sem os botões", page)
		}
	}
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, `id="apagar-recuperacao"`) || !strings.Contains(body, "Você copiou a chave para fora deste computador?") || strings.Contains(body, `name="caminho"`) {
		t.Fatal("modal de apagar")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	post := func(path string, form url.Values) (int, string) {
		t.Helper()
		resp, err := http.PostForm(u+path, form)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b)
	}
	if code, _ := post("/config/recuperacao/apagar", url.Values{"confirmo": {"1"}}); code != http.StatusForbidden || deleted != 0 {
		t.Fatalf("sem token: %d", code)
	}
	if code, _ := post("/config/recuperacao/apagar", url.Values{"csrf": {csrf}}); code != http.StatusBadRequest || deleted != 0 {
		t.Fatalf("sem confirmação: %d", code)
	}
	if code, b := post("/config/recuperacao/apagar", url.Values{"csrf": {csrf}, "confirmo": {"1"}}); code != http.StatusOK || deleted != 1 || !strings.Contains(b, "Chave de recuperação apagada.") {
		t.Fatalf("apagar: %d %d", code, deleted)
	}
	if code, _ := post("/config/recuperacao/pasta", url.Values{"csrf": {csrf}}); code != http.StatusOK || opened != 1 {
		t.Fatalf("abrir a pasta: %d %d", code, opened)
	}
}

// T216 (achado do teste da rc.14): when the .env of the folder replaces
// values of the protected file, the modal names them and Proteger only goes
// on with the replacement checked.
func TestHomeProtectAsksBeforeReplacing(t *testing.T) {
	s, dir, _ := setup(t)
	var done string
	s.ProtectPlan = func(d string) (ProtectPlan, error) {
		return ProtectPlan{Dir: d, Steps: []string{"Juntar"}, Replaced: []string{"NEXT_PUBLIC_API"}}, nil
	}
	s.Protect = func(d string) (string, error) { done = d; return "Protegido.", nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, "GET", u+"/projetos?proteger="+url.QueryEscape(dir), 200)
	if !strings.Contains(body, `name="substituir" value="1" required`) || !strings.Contains(body, "<b>NEXT_PUBLIC_API</b>") {
		t.Fatal("o modal não pede para confirmar a troca")
	}
	csrf := regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`).FindStringSubmatch(body)[1]
	resp, err := http.PostForm(u+"/proteger", url.Values{"pasta": {dir}, "csrf": {csrf}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if done != "" || !strings.Contains(string(b), "troca o valor de NEXT_PUBLIC_API") {
		t.Fatalf("protegeu sem confirmar a troca: %q", done)
	}
	resp, err = http.PostForm(u+"/proteger", url.Values{"pasta": {dir}, "csrf": {csrf}, "substituir": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if done != dir {
		t.Fatal("com a troca marcada, deveria proteger")
	}
}

// T234 (Configuração, doc 06 §39.5): Celular with the relay guide while no
// relay is saved; Parear sends the relay; each phone has Usar como padrão
// and Remover; the method row says when it is the default.
func TestHomePhones(t *testing.T) {
	s, _, _ := setup(t)
	var mu sync.Mutex
	var paired, removed []string
	phones := []PhoneView{}
	relay, def, common := "", "", false
	status := s.Status
	s.Status = func() Status {
		st := status()
		mu.Lock()
		defer mu.Unlock()
		st.Phones, st.PhoneRelay, st.HasRelay, st.DefaultMethod = phones, relay, relay != "" || common, def
		return st
	}
	s.SetWindow = func(*Window, int) (string, error) { return "", nil }
	s.PhoneAdd = func(_ *Window, r string) (string, error) {
		mu.Lock()
		paired = append(paired, r)
		mu.Unlock()
		return "Celular pareado.", nil
	}
	s.PhoneRemove = func(_ *Window, id string) (string, error) {
		mu.Lock()
		removed = append(removed, id)
		mu.Unlock()
		return "Celular removido.", nil
	}
	s.DefaultMethod = func(m string) (string, error) { return "Padrão: " + m + ".", nil }
	u, stop := serve(t, s)
	defer stop()

	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	for _, want := range []string{`id="celular-parear"`, "Parear celular", phone.RelayGuideURL, `name="retransmissor" required`} {
		if !strings.Contains(body, want) {
			t.Fatalf("configuração sem %q", want)
		}
	}
	if strings.Contains(body, `<span class="tag ok">padrão na aprovação</span>`) {
		t.Fatal("sem celular nem passkey, não há padrão a mostrar")
	}
	postPK(t, u+"/config/celular/parear", http.StatusBadRequest, url.Values{"csrf": {csrf}})
	postPK(t, u+"/config/celular/parear", http.StatusForbidden, url.Values{"retransmissor": {"ana"}})
	postPK(t, u+"/config/celular/parear", http.StatusOK, url.Values{"csrf": {csrf}, "retransmissor": {"ana"}})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(paired) == 1 && paired[0] == "ana" })

	mu.Lock()
	phones, relay, def = []PhoneView{{ID: "Aw", Name: "iPhone da Ana", Created: "22/12/2026"}}, "ana", "codigo"
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	for _, want := range []string{"iPhone da Ana", "pareado em 22/12/2026", `id="celular-remover-0"`, "Parear outro", `value="celular"`, `value="ana"`, "padrão na aprovação"} {
		if !strings.Contains(body, want) {
			t.Fatalf("configuração sem %q", want)
		}
	}
	// T291 (doc 06 §49.1): the address has a row of its own, and Parear uses it
	// without asking again.
	for _, want := range []string{`href="#celular-retransmissor">Trocar`, `<input type="hidden" name="retransmissor" value="ana">`, "Trocar o retransmissor"} {
		if !strings.Contains(body, want) {
			t.Fatalf("configuração sem %q", want)
		}
	}
	if strings.Contains(body, "Usar o do EnvGuard") {
		t.Fatal("esta versão não tem o retransmissor comum")
	}
	phone.CommonRelay = "https://retransmissor.example"
	t.Cleanup(func() { phone.CommonRelay = "" })
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, "Usar o do EnvGuard") {
		t.Fatal("com o comum, dá para trocar para ele")
	}
	postPK(t, u+"/config/celular/parear", http.StatusOK, url.Values{"csrf": {csrf}})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(paired) == 2 && paired[1] == "" })
	mu.Lock()
	relay, common = "", true
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, "Do EnvGuard. Leva a resposta do celular, cifrada.") || strings.Contains(body, "Usar o do EnvGuard") {
		t.Fatal("a linha diz qual retransmissor está em uso")
	}
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, "49-config.html"), []byte(body), 0o600)
	}
	mu.Lock()
	phones, common = nil, false
	mu.Unlock()
	if body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK); !strings.Contains(body, "Usar o meu retransmissor") || strings.Contains(body, `id="retransmissor"`) {
		t.Fatal("o primeiro celular usa o comum, com o próprio num link")
	}
	postPK(t, u+"/config/celular/remover", http.StatusOK, url.Values{"csrf": {csrf}, "id": {"Aw"}})
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(removed) == 1 && removed[0] == "Aw" })
}

// T280 (doc 06 §46.1): Perdi o celular shows only when the status says the
// phones are the only method.
func TestT280LostPhoneRow(t *testing.T) {
	s, _, _ := setup(t)
	status := s.Status
	lost, asked := false, make(chan bool, 1)
	var mu sync.Mutex
	s.Status = func() Status {
		st := status()
		mu.Lock()
		defer mu.Unlock()
		st.Phones, st.PhoneRelay, st.PhoneLost = []PhoneView{{ID: "Aw", Name: "iPhone da Ana", Created: "12/12/2026", Default: true}}, "ana", lost
		return st
	}
	s.PhoneAdd = func(*Window, string) (string, error) { return "", nil }
	s.SetWindow = func(*Window, int) (string, error) { return "", nil }
	s.PhoneLost = func(*Window) (string, error) { asked <- true; return "Pronto.", nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if strings.Contains(body, "Perdi o celular") {
		t.Fatal("com outro método, a opção não aparece")
	}
	mu.Lock()
	lost = true
	mu.Unlock()
	body, _ = do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	if !strings.Contains(body, `href="#celular-perdi"`) || !strings.Contains(body, "iPhone da Ana deixa de aprovar neste computador") {
		t.Fatalf("sem a opção:\n%s", body)
	}
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, "perdi-config.html"), []byte(body), 0o600)
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	postPK(t, u+"/config/celular/perdi", http.StatusForbidden, url.Values{})
	postPK(t, u+"/config/celular/perdi", http.StatusOK, url.Values{"csrf": {csrf}})
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("a troca não começou")
	}
}

// Doc 06 §40.3: with the phone as the only method, the Início suggests a
// passkey of this computer as the reserve (losing the phone leaves only
// the recovery key), and the approval words name the phone.
func TestPhoneOnlySuggestsReserve(t *testing.T) {
	s, _, _ := setup(t)
	status := s.Status
	s.Status = func() Status {
		st := status()
		st.PhoneOnly, st.TOTP, st.PasskeyHint, st.Method = true, false, true, "celular"
		return st
	}
	s.PasskeyAdd = func(*Window, string, string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u, http.StatusOK)
	for _, want := range []string{"Cadastre uma reserva", "Se perder o celular, só a chave de recuperação abre os segredos", "Cadastrar pede o celular"} {
		if !strings.Contains(body, want) {
			t.Errorf("Início sem %q", want)
		}
	}
	if authAsk(Status{PhoneOnly: true}) != "o celular" || authWords(Status{PhoneOnly: true}) != "celular" {
		t.Error("as palavras da aprovação nomeiam o celular")
	}
}
