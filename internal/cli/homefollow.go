package cli

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/instance"
)

// A versão nova abre na mesma janela (doc 06 §29.2; decisão 62 mudada pelo
// autor em 20/12/2026 depois do teste da rc.10). After the executables are
// swapped, the old home:
//
//  1. lets go of the fixed port and of the control port of --fechar;
//  2. starts the new version apart from itself (home --janela
//     --seguir-atualizacao) and gives it a one-time token by its standard
//     input: never in an argument, a variable or a file;
//  3. waits for its "pronto" (the new home serves and holds the fixed port);
//  4. sends its window to http://127.0.0.1:<porta fixa>/seguir/<token>
//     (homepage.Server.Follow) and closes once the window went there, or
//     after followCloseWait. It never waits for the new process.
//
// Without "pronto", the old home takes its ports again and goes on as the
// home, with the error on the page.

const followReady = "pronto"

var (
	// followReadyWait is how long the old home waits for "pronto".
	followReadyWait = 30 * time.Second
	// followCloseWait is how long the old home waits for its window to go to
	// the new version before closing anyway (the new one then opens its own).
	followCloseWait = 2 * time.Minute
	// followGrace lets the answer that sends the window away reach it.
	followGrace = 2 * time.Second
)

// homeHand is what the update needs of the home that serves it.
type homeHand struct {
	srv  *homepage.Server
	scan []string
	// stopControl frees the control port of --fechar (returns once free);
	// startControl serves it again.
	stopControl, startControl func()
}

// followChild is the new version after an update (home --seguir-atualizacao).
type followChild struct {
	token string
	out   io.Writer // where "pronto" goes: the old process
	after func()    // called after "pronto": the old process may be gone
}

func (f *followChild) ready() {
	fmt.Fprintln(f.out, followReady)
	if f.after != nil {
		f.after()
	}
}

// followIO is where the new version reads its token and says "pronto": its
// standard input and output, which the old process holds. Replaced in tests.
var followIO = func() (io.Reader, io.Writer, func()) {
	return os.Stdin, os.Stdout, quietStdout
}

// quietStdout points the standard output at nothing after "pronto": the old
// process closes its end, and writing there must not end the new home.
func quietStdout() {
	if f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		os.Stdout = f
	}
}

// readFollowToken reads the one-time token the old process writes on the
// standard input: 64 hexadecimal characters and a line end, within 10 s.
func readFollowToken(r io.Reader) (string, error) {
	got := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(io.LimitReader(r, 80)).ReadString('\n')
		got <- strings.TrimSpace(line)
	}()
	select {
	case tok := <-got:
		if b, err := hex.DecodeString(tok); err != nil || len(b) != 32 {
			return "", errors.New("uso interno da atualização; abra o EnvGuard normalmente")
		}
		return tok, nil
	case <-time.After(10 * time.Second):
		return "", errors.New("uso interno da atualização; abra o EnvGuard normalmente")
	}
}

func followToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// followExe is the program that runs the new version apart: envguardw.exe
// next to the installed envguard.exe on Windows (doc 06 §27.6), else the
// executable installed.
func followExe(exe string) string {
	if runtime.GOOS == "windows" {
		if _, w, ok := instance.Executables(exe); ok && w != "" && fileExists(w) {
			return w
		}
	}
	return exe
}

// startFollower starts the new version apart from this process, gives it the
// token and waits up to wait for its "pronto". The new process is never
// waited for afterwards. Replaced in tests.
var startFollower = func(exe string, args []string, token string, wait time.Duration) error {
	cmd := exec.Command(exe, args...)
	appwindow.Detach(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	stop := func() {
		_ = cmd.Process.Kill()
		go func() { _ = cmd.Wait() }()
	}
	_, werr := io.WriteString(in, token+"\n")
	_ = in.Close()
	if werr != nil {
		stop()
		return werr
	}
	got := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(io.LimitReader(out, 64)).ReadString('\n')
		got <- strings.TrimSpace(line)
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case line := <-got:
		if line == followReady {
			_ = cmd.Process.Release()
			return nil
		}
		stop()
		return errors.New("a versão nova encerrou sem abrir a home")
	case <-t.C:
		stop()
		return errors.New("a versão nova não respondeu a tempo")
	}
}

// waitPortFree returns once 127.0.0.1:port can be listened on, up to limit.
func waitPortFree(port int, limit time.Duration) {
	if port <= 0 {
		return
	}
	end := time.Now().Add(limit)
	for {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err == nil {
			_ = l.Close()
			return
		}
		if time.Now().After(end) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// finish closes the home: its window went to the new version.
func (u *homeUpdate) finish() { u.once.Do(func() { close(u.done) }) }

// handOver hands the home's window to the version just installed at exe
// (see above). Its result is what the page says when the window does not go.
func (u *homeUpdate) handOver(version, exe string) (string, error) {
	stderr := u.a.stderr()
	v := "v" + strings.TrimPrefix(version, "v")
	u.mu.Lock()
	u.installed = v
	u.mu.Unlock()
	h := u.hand
	if h == nil || h.srv == nil || h.srv.FixedPort() <= 0 {
		// No fixed port to hand over: this home closes and the next
		// `envguard` opens the new version.
		u.finish()
		return "Atualizado para " + v + ". Abra o EnvGuard de novo para usar a versão nova.", nil
	}
	port := h.srv.FixedPort()
	token, err := followToken()
	if err != nil {
		return "", fmt.Errorf("a versão %s foi instalada, mas não abriu: %v. Encerre esta home e abra o EnvGuard de novo", v, err)
	}
	args := []string{"home", "--janela", "--seguir-atualizacao"}
	for _, d := range h.scan {
		args = append(args, "--scan", d)
	}
	h.srv.LetGoFixed()
	if h.stopControl != nil {
		h.stopControl()
	}
	if err := startFollower(followExe(exe), args, token, followReadyWait); err != nil {
		if e := h.srv.TakeFixedAgain(); e != nil {
			fmt.Fprintf(stderr, "EnvGuard: aviso: esta home não voltou a atender o próximo envguard: %v\n", e)
		}
		if h.startControl != nil {
			h.startControl()
		}
		fmt.Fprintf(stderr, "EnvGuard: a versão %s foi instalada, mas não abriu: %v.\n", v, err)
		return "", fmt.Errorf("a versão %s foi instalada, mas não abriu (%v). Esta home continua aberta: encerre-a e abra o EnvGuard de novo para usar a versão nova", v, err)
	}
	h.srv.Follow("http://127.0.0.1:"+strconv.Itoa(port)+"/seguir/"+token, "Atualizado para "+v)
	u.mu.Lock()
	u.handed = true
	u.mu.Unlock()
	followed := h.srv.Followed()
	go func() {
		select {
		case <-followed:
			time.Sleep(followGrace)
		case <-time.After(followCloseWait):
		}
		u.finish()
	}()
	fmt.Fprintf(stderr, "EnvGuard: atualizado para %s; a versão nova abre na mesma janela e esta home se encerra.\n", v)
	return "Atualizado para " + v + ".", nil
}
