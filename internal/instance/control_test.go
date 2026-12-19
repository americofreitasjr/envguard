package instance

import (
	"context"
	"net"
	"net/http"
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

// T121: `envguard home --fechar` closes the home of this installation only.
func TestT121CloseControl(t *testing.T) {
	if ControlPort(47613) != 47713 || ControlPort(47616) != 47716 || ControlPort(0) != 0 || ControlPort(-1) != 0 {
		t.Fatal("porta de controle inesperada")
	}
	port := freePort(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closed := make(chan struct{}, 2)
	if err := ServeClose(ctx, port, "wsl:Ubuntu", func() { closed <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	if err := ServeClose(ctx, port, "wsl:Ubuntu", func() {}); err == nil {
		t.Fatal("duas homes na mesma porta de controle")
	}
	if AskClose(port, "windows") {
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
	if !AskClose(port, "wsl:Ubuntu") {
		t.Fatal("pedido de fechar não respondido")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("a home não fechou")
	}
	if AskClose(freePort(t), "wsl:Ubuntu") {
		t.Fatal("respondeu sem home aberta")
	}
}
