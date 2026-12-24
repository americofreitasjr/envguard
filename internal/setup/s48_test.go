package setup

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// T288 (page): before the setup, Desinstalar lists what goes and what stays,
// removes with one click and closes by itself; Voltar changes nothing.
func TestT288UninstallBeforeSetup(t *testing.T) {
	old := uninstallClose
	uninstallClose = 200 * time.Millisecond
	defer func() { uninstallClose = old }()
	tela := func(name, b string) {
		if d := os.Getenv("EG_TELAS"); d != "" {
			_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(b), 0o644)
		}
	}
	for _, c := range []struct {
		left []string
		fail error
	}{{}, {left: []string{"/home/ana/.local/bin/envguard"}}, {fail: errors.New("este computador já foi configurado")}} {
		ran := 0
		srv := &Server{Uninstall: &Uninstall{
			View: func() ([]string, []string) {
				return []string{"/home/ana/.local/bin/envguard"}, []string{"/home/ana/.config/envguard/cofre"}
			},
			Run: func() ([]string, error) { ran++; return c.left, c.fail },
		}}
		_, err := run(t, srv, func(h *harness) {
			tela("48-setup", h.get())
			h.post("desinstalar/remover", nil) // not on the first page
			if ran != 0 {
				t.Error("removeu sem passar pela lista")
			}
			_, b := h.post("desinstalar", nil)
			tela("48-antes", b)
			if !strings.Contains(b, "sem pedir aprovação") || !strings.Contains(b, "/home/ana/.config/envguard/cofre") {
				t.Error("a lista não diz o que sai e o que fica")
			}
			if _, b = h.post("desinstalar/voltar", nil); !strings.Contains(b, "Como você vai aprovar") {
				t.Error("Voltar não voltou")
			}
			h.post("desinstalar", nil)
			if code, _ := h.post("desinstalar/remover", url.Values{"csrf": {strings.Repeat("0", 64)}}); code != 403 || ran != 0 {
				t.Errorf("sem a marca da página: %d", code)
			}
			_, b = h.post("desinstalar/remover", nil)
			switch {
			case c.fail != nil:
				if !strings.Contains(b, "já foi configurado") || !strings.Contains(b, "Desinstalar o EnvGuard") {
					t.Error("a recusa não aparece")
				}
				h.post("desinstalar/voltar", nil)
				h.post("cancel", nil)
			case c.left != nil:
				time.Sleep(3 * uninstallClose)
				if b = h.get(); !strings.Contains(b, "Quase tudo saiu") {
					t.Error("com sobra, a página não ficou")
				}
				h.post("desinstalar/fechar", nil)
			default:
				if !strings.Contains(b, "<h1>Desinstalado</h1>") {
					t.Error("sem a tela do fim")
				}
			}
		})
		if c.fail == nil && !errors.Is(err, ErrUninstalled) || c.fail != nil && !IsCanceled(err) {
			t.Fatalf("fim: %v", err)
		}
	}
	// Without the callback, no link.
	_, _ = run(t, &Server{}, func(h *harness) {
		if strings.Contains(h.get(), `/desinstalar"`) {
			t.Error("link sem ação")
		}
		h.post("cancel", nil)
	})
}
