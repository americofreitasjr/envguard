package instance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// T228–T229: the Windows app opens the page of the WSL only for a request
// signed with its key, for an installation of the WSL and a local page.
func TestT228WSLWindowSigned(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	port := freePort(t)
	closeKey, winKey := filepath.Join(dir, "fechar"), WSLWindowFile(dir)
	var mu sync.Mutex
	var opened []string
	open := func(install, page string) error {
		mu.Lock()
		defer mu.Unlock()
		opened = append(opened, install+" "+page)
		return nil
	}
	if err := ServeClose(ctx, port, "windows", closeKey, func() {}, WSLWindow(winKey, open)); err != nil {
		t.Fatal(err)
	}
	page := "http://127.0.0.1:47614/?t=abc"
	if !AskWSLWindow(port, "wsl:Ubuntu", winKey, page, 3*time.Second) {
		t.Fatal("pedido assinado deveria abrir")
	}
	mu.Lock()
	if len(opened) != 1 || opened[0] != "wsl:Ubuntu "+page {
		t.Fatalf("abriu: %q", opened)
	}
	mu.Unlock()

	// Another key (a program that cannot read the folder of the person).
	other := filepath.Join(dir, "outra")
	if err := os.WriteFile(other, []byte("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, ok := range map[string]bool{
		"outra chave":    AskWSLWindow(port, "wsl:Ubuntu", other, page, 3*time.Second),
		"página de fora": AskWSLWindow(port, "wsl:Ubuntu", winKey, "https://example.com/", 3*time.Second),
		"sem porta":      AskWSLWindow(port, "wsl:Ubuntu", winKey, "http://127.0.0.1/", 3*time.Second),
		"não é do WSL":   AskWSLWindow(port, "windows", winKey, page, 3*time.Second),
		"sem a chave":    AskWSLWindow(port, "wsl:Ubuntu", filepath.Join(dir, "nada"), page, 3*time.Second),
		"porta sem nada": AskWSLWindow(freePort(t), "wsl:Ubuntu", winKey, page, 3*time.Second),
	} {
		if ok {
			t.Errorf("%s: não deveria abrir", name)
		}
	}
	mu.Lock()
	if len(opened) != 1 {
		t.Errorf("abriu o que não devia: %q", opened)
	}
	mu.Unlock()

	// The window does not open: the answer says so.
	cancel()
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(winKey); !os.IsNotExist(err) {
		t.Error("a chave da janela do WSL sai quando o app do Windows fecha")
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	port2 := freePort(t)
	if err := ServeClose(ctx2, port2, "windows", closeKey, func() {}, WSLWindow(winKey, func(string, string) error { return errors.New("sem janela") })); err != nil {
		t.Fatal(err)
	}
	if AskWSLWindow(port2, "wsl:Ubuntu", winKey, page, 3*time.Second) {
		t.Error("sem abrir a janela, a resposta não pode dizer que abriu")
	}
}
