package instance

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func askAbrir(t *testing.T, addr, install string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/abrir", strings.NewReader(url.Values{"i": {install}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-EnvGuard", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// T161 (doc 06 §29.7): the fixed port is held by one listener from the setup
// to the home; between them it answers "finishing" to this installation only,
// and changing the handler never frees the port.
func TestFixedPortHandsOver(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := ServeFixed(l, "wsl:Ubuntu")
	defer f.Close()
	addr := f.Addr()

	code, body := askAbrir(t, addr, "wsl:Ubuntu")
	if !IsFinishing(code, body, "wsl:Ubuntu") {
		t.Fatalf("antes da home: %d %q", code, body)
	}
	if code, body := askAbrir(t, addr, "windows"); code != http.StatusConflict || IsFinishing(code, body, "windows") {
		t.Fatalf("outra instalação: %d %q", code, body)
	}
	if _, err := net.Listen("tcp", addr); err == nil {
		t.Fatal("a porta fixa ficou livre")
	}
	f.Handle(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "envguard-home\nwsl:Ubuntu") }))
	if code, body := askAbrir(t, addr, "wsl:Ubuntu"); code != http.StatusOK || IsFinishing(code, body, "wsl:Ubuntu") {
		t.Fatalf("depois da troca: %d %q", code, body)
	}
	f.Handle(Finishing(addr, "wsl:Ubuntu"))
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/abrir", strings.NewReader("i=wsl%3AUbuntu"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("sem o cabeçalho: %v %v", resp, err)
	}
	f.Close()
	l2, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("depois de fechar, a porta não voltou: %v", err)
	}
	l2.Close()
}
