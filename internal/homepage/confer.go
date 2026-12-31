package homepage

import (
	_ "embed"
	"errors"
	"net/http"
	"slices"
	"strings"
)

//go:embed confer.html
var conferHTML string

// Quem tem acesso ao cofre (doc 06 §58): the keys nobody approved in this
// computer. Nothing here opens a value.

const conferPage = "/cofre/conferir"

func (s *Server) conferRoutes(mux *http.ServeMux, host, base string) {
	confer := func(w http.ResponseWriter, r *http.Request, keys []string) (string, error) {
		return s.lend(r.Context(), w, base, conferPage, "A aprovação abriu numa nova janela: confira as chaves antes de autorizar.", opKind{what: "conferir quem tem acesso"}, func(win *Window) (string, error) { return s.VaultConfer(win, keys) })
	}
	mux.HandleFunc(base+conferPage+"/gravar", s.actionW(host, base, conferPage, func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.VaultConfer == nil {
			return "", errNotFound
		}
		if err := r.ParseForm(); err != nil {
			return "", err
		}
		keys := r.PostForm["chave"]
		if len(keys) == 0 && r.PostFormValue("nenhuma") != "1" {
			return "", errors.New("marque as chaves que são suas ou, se nenhuma for, marque Nenhuma destas é minha")
		}
		return confer(w, r, keys)
	}))
	// É meu, dar acesso: the key comes from the other computer, pasted whole.
	// This page shows only a part of it.
	mux.HandleFunc(base+conferPage+"/meu", s.actionW(host, base, conferPage, func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.VaultConfer == nil || s.Vault == nil {
			return "", errNotFound
		}
		pub := strings.TrimSpace(r.PostFormValue("chave"))
		if !slices.ContainsFunc(s.Vault(nil, nil).Strangers, func(x Stranger) bool { return x.Key == pub }) {
			return "", errors.New("a chave colada não é nenhuma destas. Copie a chave inteira no outro computador: EnvGuard → Cofre (em versões anteriores, Configuração). Se ela não bate, não é a sua: tire do cofre")
		}
		return confer(w, r, []string{pub})
	}))
}
