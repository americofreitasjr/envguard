package instance

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// T121: `envguard --fechar` closes the home of this installation only.
func TestT121CloseControl(t *testing.T) {
	if ControlPort(47613) != 47713 || ControlPort(47616) != 47716 || ControlPort(0) != 0 || ControlPort(-1) != 0 {
		t.Fatal("porta de controle inesperada")
	}
	port := freePort(t)
	dir := t.TempDir()
	keyFile := ControlFile(dir, port)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closed := make(chan struct{}, 2)
	if err := ServeClose(ctx, port, "wsl:Ubuntu", keyFile, func() { closed <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	if err := ServeClose(ctx, port, "wsl:Ubuntu", keyFile, func() {}); err == nil {
		t.Fatal("duas homes na mesma porta de controle")
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(keyFile); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("arquivo da chave: %v %v", info, err)
		}
	}
	if AskClose(port, "windows", keyFile) {
		t.Fatal("o Windows fechou a home do WSL")
	}
	// Without the header (a web page), nothing happens.
	resp, err := http.Post("http://127.0.0.1:"+strconv.Itoa(port)+"/fechar", "application/x-www-form-urlencoded", strings.NewReader("i=wsl%3AUbuntu"))
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("sem o cabeçalho: %d", resp.StatusCode)
		}
	}
	select {
	case <-closed:
		t.Fatal("fechou sem pedido válido")
	case <-time.After(100 * time.Millisecond):
	}
	// Another account of the computer (no key, or a key of its own) cannot
	// close the home, even with the header and the installation.
	other := ControlFile(t.TempDir(), port)
	if err := os.WriteFile(other, []byte(strings.Repeat("ab", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	if AskClose(port, "wsl:Ubuntu", other) || AskClose(port, "wsl:Ubuntu", filepath.Join(dir, "nada")) {
		t.Fatal("fechou sem a chave da conta")
	}
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/fechar", strings.NewReader("i=wsl%3AUbuntu&d="+strings.Repeat("0", 64)+"&a=00"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-EnvGuard", "1")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("assinatura errada: %d", resp.StatusCode)
		}
	}
	select {
	case <-closed:
		t.Fatal("fechou sem a chave da conta")
	case <-time.After(100 * time.Millisecond):
	}
	if !AskClose(port, "wsl:Ubuntu", keyFile) {
		t.Fatal("pedido de fechar não respondido")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("a home não fechou")
	}
	if AskClose(freePort(t), "wsl:Ubuntu", keyFile) {
		t.Fatal("respondeu sem home aberta")
	}
	// The key leaves with the home.
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(keyFile); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a chave ficou depois de a home fechar")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A program that takes the control port before the home and answers what a
// home would answer does not make --fechar say the home is closing.
func TestCloseControlSquatter(t *testing.T) {
	keyFile := ControlFile(t.TempDir(), 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The home's key exists (the home itself is elsewhere).
	if _, err := writeKey(keyFile); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		// It sees the request, but the request does not carry the key.
		_, _ = w.Write([]byte(controlReply + "\n" + r.PostFormValue("i") + "\n" + r.PostFormValue("a")))
	})}
	go func() { _ = srv.Serve(l) }()
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if AskClose(l.Addr().(*net.TCPAddr).Port, "windows", keyFile) {
		t.Fatal("aceitou a resposta de quem ocupou a porta")
	}
}

// T205 (doc 06 §27.8): the key goes before the port. Whoever takes the port
// next (the new version, after an update) writes its own key, which the one
// leaving must not delete.
func TestServeCloseKeyGoesBeforePort(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	file := ControlFile(t.TempDir(), port)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := ServeClose(ctx, port, "teste", file, func() {}); err != nil {
		t.Fatal(err)
	}
	// A connection still open makes the server take its time to stop.
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(50 * time.Millisecond)
	cancel()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if l, err = net.Listen("tcp", addr); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("a porta não foi liberada")
		}
	}
	defer l.Close()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("a porta foi liberada com a chave antiga ainda no lugar")
	}
}
