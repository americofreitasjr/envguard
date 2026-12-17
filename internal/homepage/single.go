package homepage

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// One home per installation (doc 06 §13.3, §20.5): the first home also listens
// on a fixed port; a second `envguard` asks it to open the page again and
// exits. The question and the answer carry the installation ("windows",
// "wsl:Ubuntu"): a home only answers its own installation, so with the WSL's
// mirrored network the WSL never reopens the Windows home, nor the reverse.
// Nothing is written to disk and the secret URL never leaves the first process.

const (
	singleReply  = "envguard-home"
	singleHeader = "X-EnvGuard" // a custom header: a web page cannot send it without a CORS preflight, which is never answered
)

// openExisting asks the home already listening on port to open path. It
// reports whether that home, of the same installation, answered and opened it.
func openExisting(port int, path, install string) bool {
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/abrir", strings.NewReader(url.Values{"p": {path}, "i": {install}}.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(singleHeader, "1")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return resp.StatusCode == http.StatusOK && string(b) == singleReply+"\n"+install
}

// serveSingle answers "open the page again" on l until ctx ends.
func (s *Server) serveSingle(ctx context.Context, l net.Listener, home string) {
	install := s.Install
	host := l.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("/abrir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Host != host || r.Header.Get(singleHeader) != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.PostFormValue("i") != install {
			// Another installation of this computer: it opens its own home.
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, singleReply+"\n"+install)
			return
		}
		p := r.PostFormValue("p")
		if !safeStart(p) {
			p = ""
		}
		if s.OpenBrowser != nil {
			_ = s.OpenBrowser(home + p)
		}
		fmt.Fprint(w, singleReply+"\n"+install)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	<-ctx.Done()
	c, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = srv.Shutdown(c)
}

// safeStart accepts only a path inside the home, such as
// "/projetos?proteger=%2Fsrc%2Fapi#proteger".
func safeStart(p string) bool {
	if p == "" {
		return true
	}
	u, err := url.Parse(p)
	return err == nil && u.Scheme == "" && u.Host == "" && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.Contains(p, "..")
}

// OpenExisting asks the home of this installation, if one is open on port,
// to open path; it reports whether it did (doc 06 §20.3).
func OpenExisting(port int, path, install string) bool {
	return safeStart(path) && openExisting(port, path, install)
}

// grantKeyRE is an age X25519 public key (bech32, lower case).
var grantKeyRE = regexp.MustCompile(`^age1[02-9ac-hj-np-z]{58}$`)

// GrantName cleans a suggested computer name: printable, at most 60 runes.
func GrantName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.TrimSpace(name))
	for strings.Contains(name, "..") { // safeStart refuses ".." in a start path
		name = strings.ReplaceAll(name, "..", ".")
	}
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return name
}

// GrantStart is the home path that opens "Dar acesso a outro computador"
// filled with the public key pub and the name (doc 06 §20.3). Empty when pub
// is not a public key.
func GrantStart(pub, name string) string {
	if !grantKeyRE.MatchString(pub) {
		return ""
	}
	return "/cofre?" + url.Values{"chave": {pub}, "nome": {GrantName(name)}}.Encode() + "#dar-acesso"
}

// ProtectStart is the home path that opens "Proteger um projeto" for dir.
func ProtectStart(dir string) string {
	return "/projetos?" + url.Values{"proteger": {dir}}.Encode() + "#proteger"
}
