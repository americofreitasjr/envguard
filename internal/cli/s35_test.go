//go:build !windows

package cli

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// Doc 06 §35 (Segundo computador e WSL, issue #26).

// T202: the wait syncs every accessPoll until this computer reads the vault,
// and stops at the time limit; after it, a Sincronizar that brought the
// access counts as its arrival.
func TestT202AccessWaitLoop(t *testing.T) {
	oldPoll, oldLimit := accessPoll, accessLimit
	defer func() { accessPoll, accessLimit = oldPoll, oldLimit }()
	accessPoll, accessLimit = 10*time.Millisecond, 5*time.Second

	var syncs atomic.Int32
	w := &accessWait{side: "Windows", where: "DEV-2024 · Windows"}
	if v := w.view(); !v.Waiting || v.Ready || v.Expired || v.Where != "DEV-2024 · Windows" {
		t.Fatalf("antes de começar: %+v", v)
	}
	w.run(make(chan struct{}), func() bool { return syncs.Load() >= 3 }, func() { syncs.Add(1) })
	if v := w.view(); !v.Ready || v.Waiting || v.Expired || syncs.Load() != 3 {
		t.Fatalf("com o acesso: %+v, %d sincronizações", w.view(), syncs.Load())
	}

	// Past the limit: Expired, and syncs stop.
	accessLimit = 60 * time.Millisecond
	var readable atomic.Bool
	syncs.Store(0)
	w = &accessWait{side: "Windows"}
	start := time.Now()
	w.run(make(chan struct{}), readable.Load, func() { syncs.Add(1) })
	if v := w.view(); !v.Expired || v.Waiting || v.Ready {
		t.Fatalf("depois do prazo: %+v", v)
	}
	if time.Since(start) > 2*time.Second || syncs.Load() == 0 {
		t.Fatalf("prazo de %v com %d sincronizações", time.Since(start), syncs.Load())
	}
	n := syncs.Load()
	time.Sleep(50 * time.Millisecond)
	if syncs.Load() != n {
		t.Fatal("continuou sincronizando depois do prazo")
	}
	readable.Store(true) // Sincronizar brought the access
	if v := w.view(); !v.Ready || v.Expired {
		t.Fatalf("depois do Sincronizar: %+v", v)
	}

	// The home closing stops the wait.
	accessLimit = time.Minute
	stop := make(chan struct{})
	close(stop)
	w = &accessWait{side: "Windows"}
	done := make(chan struct{})
	go func() { w.run(stop, func() bool { return false }, func() {}); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a espera não parou com a home")
	}
}

// T201, T202, T203 and T204 end to end: the WSL setup with "Usar o mesmo
// cofre do Windows" asks the Windows side (a stand-in for envguard.exe) with
// the name typed in step 3; the home of the same process opens on the Cofre
// waiting for the access, syncing by itself; when the Windows side gives the
// access, the Cofre goes to Projetos with Ligar todas open over the
// suggested folder (~/source), the folders with the same repository checked;
// Ligar 2 projetos writes both in one commit, with one audit event each.
func TestT202SecondComputerWaitsThenLinksAll(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	oldPoll := accessPoll
	accessPoll = 100 * time.Millisecond
	defer func() { accessPoll = oldPoll }()

	// The Windows side: a vault with two projects, sent to its repository.
	tmpW, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appW, outW, _ := newTestApp(t, tmpW)
	approveAll(appW)
	chdirTemp(t, tmpW)
	mustRun(t, appW, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	bare := filepath.Join(tmpW, "cofre.git")
	gitT(t, tmpW, "init", "-q", "--bare", bare)
	mustRun(t, appW, 0, "vault", "remote", bare)
	for _, name := range []string{"loja", "painel"} {
		dir := filepath.Join(tmpW, "source", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		gitT(t, dir, "init", "-q")
		gitT(t, dir, "remote", "add", "origin", "git@github.com:acme/"+name+".git")
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("A=EGCAN-s35"+name+"00000\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		chdirTemp(t, dir)
		mustRun(t, appW, 0, "init", "--yes")
	}

	// The WSL side: its personal folder has the clones in ~/source.
	tmpL, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", tmpL)
	t.Setenv("USERPROFILE", tmpL)
	t.Setenv("ENVGUARD_BROWSER_PROFILE", t.TempDir())
	var clones []string
	for _, name := range []string{"loja", "painel"} {
		dir := filepath.Join(tmpL, "source", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		gitT(t, dir, "init", "-q")
		gitT(t, dir, "remote", "add", "origin", "https://github.com/acme/"+name+".git")
		clones = append(clones, dir)
	}
	app, out, _ := newTestApp(t, tmpL)
	chdirTemp(t, tmpL)
	app.homeAfterSetup = nil
	app.HomePort = freeHomePort(t)
	asked := filepath.Join(tmpL, "pedidos")
	exe := filepath.Join(tmpL, "envguard.exe")
	script := `#!/bin/sh
case "$1" in
__info-publica) echo '{"instalacao":"windows","nome":"DEV-2024 · Windows","configurado":true,"remote":"` + bare + `"}' ;;
__dar-acesso) printf '%s|%s\n' "$2" "$3" >> '` + asked + `'; echo "EnvGuard aberto" ;;
esac
`
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	app.WindowsExe = exe
	now := time.Unix(1_800_000_000, 0)
	app.Now = func() time.Time { return now }
	b := browser{t: t, c: &http.Client{Timeout: 30 * time.Second}}
	noFollow := &http.Client{Timeout: 70 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	homes := make(chan string, 1)
	app.OpenBrowser = func(u string) error {
		if !strings.Contains(u, "/s/") {
			return nil
		}
		go func() {
			b.post(u, "choose", url.Values{"method": {"totp"}})
			m := totpKeyRE.FindStringSubmatch(b.get(u))
			if m == nil {
				t.Error("chave do app ausente")
				return
			}
			code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
			b.post(u, "totp", url.Values{"code": {code}})
			b.post(u, "vault", url.Values{"cofre": {"mesmo"}})
			if fileExists(asked) {
				t.Error("pediu acesso antes do nome (T201)")
			}
			b.post(u, "recovery", url.Values{"action": {"finish"}, "nome": {"Notebook da Ana · WSL"}})
			resp, err := noFollow.Get(u + "/seguir")
			if err != nil {
				t.Error(err)
				homes <- ""
				return
			}
			resp.Body.Close()
			homes <- resp.Header.Get("Location")
		}()
		return nil
	}
	done := make(chan int, 1)
	go func() { done <- app.Main([]string{"setup"}) }()
	t.Cleanup(func() {
		closer, _, _ := newTestApp(t, tmpL)
		closer.HomePort = app.HomePort
		_ = closer.Main([]string{"app", "--fechar"})
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("a home não fechou")
		}
	})
	var home string
	select {
	case home = <-homes:
	case <-time.After(90 * time.Second):
		t.Fatalf("a página final não foi para a home: %s", out.String())
	}
	if !strings.HasSuffix(home, "/cofre") {
		t.Fatalf("a home não abriu no Cofre: %q", home)
	}
	base := strings.TrimSuffix(home, "/cofre")

	// T201: the Windows side got this side's key with the name typed.
	req, _ := os.ReadFile(asked)
	pub, name, _ := strings.Cut(strings.TrimSpace(string(req)), "|")
	if !strings.HasPrefix(pub, "age1") || name != "Notebook da Ana · WSL" || strings.Count(string(req), "\n") != 1 {
		t.Fatalf("pedido de acesso = %q", req)
	}

	// T202: waiting, with the page that follows by itself.
	page := b.get(home)
	if !strings.Contains(page, "Esperando o acesso do Windows (DEV-2024 · Windows)") || !strings.Contains(page, `data-eg="acompanhar"`) || !strings.Contains(page, "Esta página continua sozinha") {
		i := strings.Index(page, "<h1>Cofre")
		t.Fatalf("o Cofre não espera o acesso: %.600s", page[max(i, 0):])
	}

	// The Windows side gives the access (in its home, with approval).
	if code := appW.cmdRecipients([]string{"add", pub, "--cofre"}); code != 0 {
		t.Fatalf("dar acesso: %d %s", code, outW.String())
	}
	var to string
	deadline := time.Now().Add(60 * time.Second)
	for to == "" {
		if time.Now().After(deadline) {
			t.Fatalf("o acesso não chegou: %s", out.String())
		}
		resp, err := noFollow.Get(home)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusSeeOther {
			to = resp.Header.Get("Location")
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !strings.Contains(to, "/projetos?ligar=todas") {
		t.Fatalf("com o acesso, foi para %q", to)
	}
	if strings.HasPrefix(to, "/") {
		to = "http://" + hostOf(base) + to
	}
	page = b.get(to)
	if !strings.Contains(page, "Pronto: este computador já abre o cofre.") || !strings.Contains(page, `id="ligar-todas"`) {
		t.Fatalf("Projetos sem o Pronto e o Ligar todas: %.400s", page[max(0, strings.Index(page, "<h1>Projetos")):])
	}
	// The Cofre says Pronto only once.
	if p := b.get(home); strings.Contains(p, "Esperando o acesso") {
		t.Error("o Cofre continua esperando depois do acesso")
	}

	// T204: ~/source was suggested and searched; T203: both clones come
	// checked by their remote.
	if !strings.Contains(page, filepath.Join(tmpL, "source")) {
		t.Error("não procurou na pasta sugerida")
	}
	reg, _, err := app.loadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, name := range []string{"loja", "painel"} {
		id := reg.ByEntry("github.com/acme/" + name)
		v := id + ":" + filepath.Join(tmpL, "source", name)
		if !regexp.MustCompile(`value="` + regexp.QuoteMeta(v) + `"[^>]*checked`).MatchString(page) {
			t.Errorf("%s não veio marcado pelo repositório", name)
		}
		values = append(values, v)
	}
	if !strings.Contains(page, "mesmo repositório") || !strings.Contains(page, "Ligar 2 projetos") {
		t.Error("a lista não diz o porquê ou o botão não conta")
	}
	commitsBefore := vaultCommits(t, app.vaultDir())
	csrf := csrfFieldRE.FindStringSubmatch(page)[1]
	resp, err := noFollow.PostForm(base+"/projetos/ligar-todas", url.Values{"csrf": {csrf}, "ligar": values})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("Ligar 2 projetos = %d", resp.StatusCode)
	}
	for i, dir := range clones {
		if got := app.regFind(dir).ID; got == "" || got != strings.SplitN(values[i], ":", 2)[0] {
			t.Errorf("%s não ficou ligado (%q)", dir, got)
		}
	}
	// One commit for both, by the git queue.
	deadline = time.Now().Add(30 * time.Second)
	for vaultCommits(t, app.vaultDir()) == commitsBefore {
		if time.Now().After(deadline) {
			t.Fatal("a fila não fez o commit")
		}
		time.Sleep(100 * time.Millisecond)
	}
	msgs := vaultLog(t, app.vaultDir(), vaultCommits(t, app.vaultDir())-commitsBefore)
	if strings.Count(msgs, "projetos:") != 1 || !strings.Contains(msgs, "2 pastas ligadas") {
		t.Errorf("commits do Ligar todas: %q", msgs)
	}
	events, _ := audit.ReadAll(app.auditPath())
	added := 0
	for _, ev := range events {
		if ev.Type == "projects" && ev.Fields["action"] == "add_folder" {
			added++
		}
	}
	if added != 2 {
		t.Errorf("%d eventos de pasta ligada, esperado 2", added)
	}
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Host
}

func vaultCommits(t *testing.T, dir string) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(gitT(t, dir, "rev-list", "--count", "HEAD")))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func vaultLog(t *testing.T, dir string, n int) string {
	t.Helper()
	if n <= 0 {
		return ""
	}
	return gitT(t, dir, "log", "-n", strconv.Itoa(n), "--format=%s")
}
