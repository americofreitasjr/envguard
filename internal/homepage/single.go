package homepage

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// One home per computer (doc 06 §13.3): the first home also listens on a fixed
// port; a second `envguard` asks it to open the page again and exits. Nothing
// is written to disk and the secret URL never leaves the first process.

const (
	singleReply  = "envguard-home"
	singleHeader = "X-EnvGuard" // a custom header: a web page cannot send it without a CORS preflight, which is never answered
)

// openExisting asks the home already listening on port to open path. It
// reports whether that home answered.
func openExisting(port int, path string) bool {
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/abrir", strings.NewReader(url.Values{"p": {path}}.Encode()))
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
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return resp.StatusCode == http.StatusOK && string(b) == singleReply
}

// serveSingle answers "open the page again" on l until ctx ends.
func (s *Server) serveSingle(ctx context.Context, l net.Listener, home string) {
	host := l.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("/abrir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Host != host || r.Header.Get(singleHeader) != "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		p := r.PostFormValue("p")
		if !safeStart(p) {
			p = ""
		}
		if s.OpenBrowser != nil {
			_ = s.OpenBrowser(home + p)
		}
		fmt.Fprint(w, singleReply)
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

// ProtectStart is the home path that opens "Proteger um projeto" for dir.
func ProtectStart(dir string) string {
	return "/projetos?" + url.Values{"proteger": {dir}}.Encode() + "#proteger"
}
