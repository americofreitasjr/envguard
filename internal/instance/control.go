package instance

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Closing the home from the terminal (doc 06 §27.7, §27.8): `envguard home
// --fechar` asks the home of this installation to close, as a second
// `envguard` asks it to open the page again (§20.5). The home listens on
// the port next to its fixed port; the question and the answer carry the
// installation ("windows", "wsl:Ubuntu"), so the WSL never closes the
// Windows home, nor the reverse.
//
// 127.0.0.1 is shared by every account of the computer, so the request also
// proves it comes from the same account: the home writes a random key to a
// file only that account reads (0600, next to the audit) and both sides sign
// with it (HMAC-SHA256 over a fresh challenge). The request never carries
// the key, and the answer is signed too, so a program that takes the port
// before the home can neither learn the key nor pretend the home closed.
// The file lives while the home is open and is removed when it closes.

// closing has one channel for each server of the control port that still has
// to remove its key file, closed when it did. Not a WaitGroup: a home may
// start while another waits.
var closing struct {
	sync.Mutex
	open map[chan struct{}]bool
}

// closingStart notes a server; the function returned ends it.
func closingStart() func() {
	c := make(chan struct{})
	closing.Lock()
	defer closing.Unlock()
	if closing.open == nil {
		closing.open = map[chan struct{}]bool{}
	}
	closing.open[c] = true
	return func() {
		closing.Lock()
		delete(closing.open, c)
		closing.Unlock()
		close(c)
	}
}

// WaitClosed waits, for at most d, until the key files of the control ports
// open now are gone: a process that ends before leaves the WSL asking for a
// window of an app that closed.
func WaitClosed(d time.Duration) {
	closing.Lock()
	var waits []chan struct{}
	for c := range closing.open {
		waits = append(waits, c)
	}
	closing.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	for _, c := range waits {
		select {
		case <-c:
		case <-t.C:
			return
		}
	}
}

// controlOffset puts the control port above the home ports (47613–47616).
const controlOffset = 100

const (
	controlReply  = "envguard-home-fechada"
	controlHeader = "X-EnvGuard" // a custom header: a web page cannot send it without a CORS preflight, which is never answered
)

// ControlPort is the port that closes the home whose fixed port is homePort;
// 0 when homePort is not a fixed port.
func ControlPort(homePort int) int {
	if homePort <= 0 || homePort+controlOffset > 65535 {
		return 0
	}
	return homePort + controlOffset
}

// ControlFile is the key file of the control port, in dir (the audit folder).
func ControlFile(dir string, port int) string {
	return filepath.Join(dir, "home-controle-"+strconv.Itoa(port))
}

// sign is the signature of one step ("pedido" or "resposta") of a request.
func sign(key []byte, step, install, challenge string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(step + "\n" + install + "\n" + challenge))
	return hex.EncodeToString(m.Sum(nil))
}

// writeKey writes a new random key to file, readable only by this account.
func writeKey(file string) ([]byte, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(file) // a key left by a home that did not close well
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = f.Write([]byte(hex.EncodeToString(key)))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(file)
		return nil, err
	}
	return key, nil
}

func readKey(file string) ([]byte, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(key) != 32 {
		return nil, errors.New("chave de controle inválida")
	}
	return key, nil
}

// ServeClose listens on 127.0.0.1:port until ctx ends and calls closeHome
// once for a signed request of the same installation. The key goes to
// keyFile and is removed when ctx ends. It returns at once with the error
// when the port is taken or the key cannot be written.
func ServeClose(ctx context.Context, port int, install, keyFile string, closeHome func(), extras ...Extra) error {
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	key, err := writeKey(keyFile)
	if err != nil {
		_ = l.Close()
		return err
	}
	written := hex.EncodeToString(key)
	host := l.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("/fechar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Host != host || r.Header.Get(controlHeader) != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.PostFormValue("i") != install {
			w.WriteHeader(http.StatusConflict)
			return
		}
		challenge := r.PostFormValue("d")
		got := r.PostFormValue("a")
		if len(challenge) < 32 || len(challenge) > 128 || !hmac.Equal([]byte(got), []byte(sign(key, "pedido", install, challenge))) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, controlReply+"\n"+install+"\n"+sign(key, "resposta", install, challenge))
		go closeHome()
	})
	for _, e := range extras {
		if err := e(ctx, mux, host); err != nil {
			fmt.Fprintf(os.Stderr, "EnvGuard: aviso: %v\n", err)
		}
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	closed := closingStart()
	go func() {
		defer closed()
		<-ctx.Done()
		// Only our own key, and before the port: whoever takes the port next
		// writes its own.
		if b, err := os.ReadFile(keyFile); err == nil && bytes.Equal(bytes.TrimSpace(b), []byte(written)) {
			_ = os.Remove(keyFile)
		}
		c, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
		_ = l.Close()
	}()
	return nil
}

// AskClose asks the home of install listening for control on port to close,
// signing with the key in keyFile; it reports whether that home answered
// with the same key.
func AskClose(port int, install, keyFile string) bool {
	if port <= 0 {
		return false
	}
	key, err := readKey(keyFile)
	if err != nil {
		return false
	}
	d := make([]byte, 32)
	if _, err := rand.Read(d); err != nil {
		return false
	}
	challenge := hex.EncodeToString(d)
	form := url.Values{"i": {install}, "d": {challenge}, "a": {sign(key, "pedido", install, challenge)}}
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/fechar", strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(controlHeader, "1")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	want := controlReply + "\n" + install + "\n" + sign(key, "resposta", install, challenge)
	return resp.StatusCode == http.StatusOK && hmac.Equal(b, []byte(want))
}

// Extra adds a handler to the control port of the app (host is the address
// the handlers check); it lives until ctx ends.
type Extra func(ctx context.Context, mux *http.ServeMux, host string) error

// The window of the WSL is the Windows app's (doc 06 §39.3): the EnvGuard of
// the WSL asks the Windows app, by its control port, to show one of its
// pages. The request is signed like --fechar, with a key the Windows app
// writes to its own folder (%LOCALAPPDATA%\EnvGuard), which the WSL of the
// same person reads under /mnt/c. The key file exists only while the
// Windows app is open. Nothing here depends on the WSL starting Windows
// programs (cmd.exe, wslview): only on the files of /mnt/c and on
// 127.0.0.1, which the Windows app reaches in the WSL.

const wslWindowReply = "envguard-janela-aberta"

// WSLWindowFile is the key file of the window of the WSL in dir (the folder
// of the Windows app in %LOCALAPPDATA%).
func WSLWindowFile(dir string) string { return filepath.Join(dir, "janela-wsl") }

// wslPage tells whether u is a page the Windows app opens for the WSL: http
// on 127.0.0.1 or localhost, with a port.
func wslPage(u string) bool {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "http" || p.User != nil || p.Opaque != "" {
		return false
	}
	if h := p.Hostname(); h != "127.0.0.1" && h != "localhost" {
		return false
	}
	n, err := strconv.Atoi(p.Port())
	return err == nil && n > 0 && n <= 65535
}

// WSLWindow is the Extra of the Windows app that opens the pages of the
// WSL: open gets the installation ("wsl:Ubuntu") and the address. The key
// goes to keyFile and is removed when ctx ends.
func WSLWindow(keyFile string, open func(install, page string) error) Extra {
	return func(ctx context.Context, mux *http.ServeMux, host string) error {
		key, err := writeKey(keyFile)
		if err != nil {
			return fmt.Errorf("o WSL não vai conseguir abrir janelas neste EnvGuard: %w", err)
		}
		written := hex.EncodeToString(key)
		closed := closingStart()
		go func() {
			defer closed()
			<-ctx.Done()
			if b, err := os.ReadFile(keyFile); err == nil && bytes.Equal(bytes.TrimSpace(b), []byte(written)) {
				_ = os.Remove(keyFile)
			}
		}()
		mux.HandleFunc("/janela", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.Host != host || r.Header.Get(controlHeader) != "1" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			install, page, challenge := r.PostFormValue("i"), r.PostFormValue("u"), r.PostFormValue("d")
			if !strings.HasPrefix(install, "wsl:") || len(install) > 80 || !wslPage(page) || len(page) > 2048 {
				w.WriteHeader(http.StatusConflict)
				return
			}
			if len(challenge) < 32 || len(challenge) > 128 || !hmac.Equal([]byte(r.PostFormValue("a")), []byte(sign(key, "janela", install, challenge+"\n"+page))) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if err := open(install, page); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, wslWindowReply+"\n"+install+"\n"+sign(key, "aberta", install, challenge))
		})
		return nil
	}
}

// AskWSLWindow asks the Windows app listening for control on port to show
// page, signing with the key in keyFile; it reports whether the Windows app
// answered that it opened it.
func AskWSLWindow(port int, install, keyFile, page string, timeout time.Duration) bool {
	if port <= 0 {
		return false
	}
	key, err := readKey(keyFile)
	if err != nil {
		return false
	}
	d := make([]byte, 32)
	if _, err := rand.Read(d); err != nil {
		return false
	}
	challenge := hex.EncodeToString(d)
	form := url.Values{"i": {install}, "u": {page}, "d": {challenge}, "a": {sign(key, "janela", install, challenge+"\n"+page)}}
	c := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/janela", strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(controlHeader, "1")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	want := wslWindowReply + "\n" + install + "\n" + sign(key, "aberta", install, challenge)
	return resp.StatusCode == http.StatusOK && hmac.Equal(b, []byte(want))
}
