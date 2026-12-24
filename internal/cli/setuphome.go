package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/winmode"
)

// setupHandoff carries the end of the setup to the home of the same process
// (doc 06 §29.7): the fixed port's listener, never closed between them; the
// address the setup's page goes to, which never leaves the process; and, for
// "Perdi meu computador", the action that the one-time address starts.
type setupHandoff struct {
	fixed *instance.Fixed
	// ready is closed once url, the address the setup's last page goes to,
	// is set: every request of …/seguir reads it (the meta refresh and the
	// link "Ir para a home" may both ask; the browser keeps the last).
	ready        chan struct{}
	readyOnce    sync.Once
	url          string
	gone         chan struct{} // closed when the setup and its home ended
	first        *homepage.FirstAction
	start        string // the home's first page
	assumeWindow bool   // the setup is apart from the terminal, in its window
}

// next is the setup's Server.Next: the home's address, once it is served;
// "" when it did not start.
func (h *setupHandoff) next(ctx context.Context) string {
	select {
	case <-h.ready:
		return h.url
	case <-h.gone:
	case <-ctx.Done():
	}
	return ""
}

// homeReady is the home's Server.Ready: the setup's page goes to the one-time
// address of first, if any, else to the home's first page.
func (h *setupHandoff) homeReady(url, first string) {
	u := url + h.start
	if first != "" {
		u = url + first
	}
	h.readyOnce.Do(func() {
		h.url = u
		close(h.ready)
	})
}

// recoverFromHome is "Abrir o cofre com a chave de recuperação" started by the
// one-time address of the home after "Perdi meu computador" (doc 06 §29.7):
// the approval goes to the home's window, and the result says the next step,
// on the Cofre page itself.
//
// key, when set, is the recovery key pasted in the setup (doc 06 §33.6): it
// is used in memory and wiped when the action ends, approved, denied,
// expired or canceled.
func (a *App) recoverFromHome(w *homepage.Window, path string, key *heldKey, rotate bool) (string, error) {
	defer key.wipe()
	var out bytes.Buffer
	msg, err := a.withHomeWindow(w, "", "", func(b *App) int {
		b.Stdout = io.MultiWriter(b.Stdout, &out)
		if k := key.bytes(); len(k) > 0 {
			return b.recoverVaultKey(k, rotate)
		}
		return b.recoverVault(path, rotate)
	})
	if err != nil || strings.HasPrefix(msg, "Negado") || !strings.Contains(out.String(), "Seus segredos voltaram") {
		return msg, err
	}
	text := "Seus segredos voltaram: este computador abre o cofre. Agora tire o acesso do computador perdido: em Computadores com acesso, use Tirar acesso na linha dele. Depois, troque as senhas e chaves dos projetos na origem."
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "Nova chave de recuperação") {
			text += " " + strings.TrimSpace(line)
		}
	}
	return text, nil
}

// startDetachedSetup is `envguard` (or `envguard setup`) on WSL, Linux and
// macOS with the application window (doc 06 §29.7): the setup runs as
// `setup --janela`, apart from the terminal, and goes on to the home in the
// same process; the terminal comes back at once.
func (a *App) startDetachedSetup() int {
	exe, err := detachedExe()
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro: não foi possível achar o executável: %v\n", err)
		return 1
	}
	log := winmode.LogPath(a.auditPath())
	args := []string{"setup", "--janela"}
	if runtime.GOOS == "windows" {
		args = []string{"setup"} // envguardw.exe has no terminal already
	}
	if err := spawnHome(exe, args); err != nil {
		fmt.Fprintf(a.stderr(), "erro: a configuração não abriu (%v). Detalhes em %s\n", err, log)
		return 1
	}
	if !a.tracksWindow() {
		fmt.Fprintln(a.stderr(), "EnvGuard: a configuração está abrindo no navegador. Conclua lá; o EnvGuard abre em seguida, na mesma aba. Se não aparecer, rode "+instance.Command()+" de novo.")
		return 0
	}
	fmt.Fprintln(a.stderr(), "EnvGuard: a configuração está abrindo na janela do EnvGuard. Se não aparecer, rode "+instance.Command()+" de novo; o motivo fica em "+log+".")
	return 0
}

// heldKey is the recovery key pasted in "Perdi meu computador" (doc 06
// §33.6, R38), kept only in memory between the setup and the opening of the
// vault in the same process; wipe zeroes it and drops the reference.
type heldKey struct {
	mu sync.Mutex
	b  []byte
}

func newHeldKey(b []byte) *heldKey {
	if len(b) == 0 {
		return nil
	}
	return &heldKey{b: b}
}

func (k *heldKey) bytes() []byte {
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.b
}

func (k *heldKey) wipe() {
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	wipeBytes(k.b)
	k.b = nil
}
