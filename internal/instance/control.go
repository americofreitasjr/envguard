package instance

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

// Closing the home from the terminal (doc 06 §27.7, §27.8): `envguard home
// --fechar` asks the home of this installation to close, as a second
// `envguard` asks it to open the page again (§20.5). The home listens on
// the port next to its fixed port; the question and the answer carry the
// installation ("windows", "wsl:Ubuntu"), so the WSL never closes the
// Windows home, nor the reverse. Nothing is written to disk.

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

// ServeClose listens on 127.0.0.1:port until ctx ends and calls closeHome
// once for a request of the same installation. It returns at once with the
// error when the port is taken.
func ServeClose(ctx context.Context, port int, install string, closeHome func()) error {
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return err
	}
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
		fmt.Fprint(w, controlReply+"\n"+install)
		go closeHome()
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
		_ = l.Close()
	}()
	return nil
}

// AskClose asks the home of install listening for control on port to close;
// it reports whether that home answered.
func AskClose(port int, install string) bool {
	if port <= 0 {
		return false
	}
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/fechar", strings.NewReader(url.Values{"i": {install}}.Encode()))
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
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return resp.StatusCode == http.StatusOK && string(b) == controlReply+"\n"+install
}
