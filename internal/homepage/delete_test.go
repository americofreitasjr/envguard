package homepage

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func deleteServer(t *testing.T) (*Server, string, string, *[][]string, *sync.Mutex) {
	s, dir, other := setup(t)
	s.Scan = []string{filepath.Join(dir, "varrer")}
	var mu sync.Mutex
	var got [][]string
	s.Delete = func(_ *Window, files []string) (string, error) {
		mu.Lock()
		got = append(got, files)
		mu.Unlock()
		return "Arquivos excluídos de teste.", nil
	}
	s.DeleteInfo = func(file string) (string, string) {
		if strings.Contains(file, "worker") {
			return "na pasta do projeto", "não está no git do projeto: não volta depois de excluído"
		}
		return "no cofre", ""
	}
	return s, filepath.Join(dir, "api-pagamentos", ".env.enc"), other, &got, &mu
}

func postDelete(t *testing.T, u, host string, form url.Values) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, u+"/excluir", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// T74 (page): the list comes unchecked; two files need "excluir 2"; then one
// approval for both. The row's Excluir… opens the modal of that file alone.
func TestDeleteFromHome(t *testing.T) {
	s, api, worker, got, mu := deleteServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos?aba=arquivos", http.StatusOK)
	if !strings.Contains(body, `aba=arquivos#excluir"`) || !strings.Contains(body, `id="excluir"`) || !strings.Contains(body, "não volta depois de excluído") {
		t.Fatal("modal Excluir ausente")
	}
	if strings.Contains(body, `name="f" value="`+api+`" checked`) || strings.Contains(body, canary) {
		t.Fatal("arquivo pré-marcado ou valor na página")
	}
	csrf := csrfRe.FindStringSubmatch(body)[1]
	two := url.Values{"csrf": {csrf}, "f": {api, worker}}
	code, page := postDelete(t, u, "", two)
	if code != http.StatusBadRequest || !strings.Contains(page, "digite: excluir 2") || !strings.Contains(page, `class="modal open" id="excluir"`) {
		t.Fatalf("sem confirmação = %d", code)
	}
	if !strings.Contains(page, `value="`+worker+`" checked`) {
		t.Fatal("a lista reaberta perdeu as marcas")
	}
	two.Set("confirmar", "Excluir  2")
	if code, page = postDelete(t, u, "", two); code != http.StatusOK || !strings.Contains(page, "Arquivos excluídos de teste.") {
		t.Fatalf("com confirmação = %d", code)
	}
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(*got) == 1 && len((*got)[0]) == 2 })

	one, _ := do(t, http.MethodGet, u+"/projetos?excluir="+url.QueryEscape(api), http.StatusOK)
	if !strings.Contains(one, `id="excluir-um"`) || !strings.Contains(one, "Excluir o arquivo .env.enc de api-pagamentos?") {
		t.Fatal("modal de um arquivo ausente")
	}
	if code, _ = postDelete(t, u, "", url.Values{"csrf": {csrf}, "f": {api}, "um": {"1"}}); code != http.StatusOK {
		t.Fatalf("um arquivo = %d", code)
	}
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(*got) == 2 })
}

// T75: without the token, from another Host, or a file outside the index and
// "A organizar", nothing is deleted.
func TestDeleteRefused(t *testing.T) {
	s, api, _, got, mu := deleteServer(t)
	u, stop := serve(t, s)
	defer stop()
	body, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(body)[1]
	if code, _ := postDelete(t, u, "", url.Values{"f": {api}, "um": {"1"}}); code != http.StatusForbidden {
		t.Errorf("sem token = %d", code)
	}
	if code, _ := postDelete(t, u, "evil.example:80", url.Values{"csrf": {csrf}, "f": {api}, "um": {"1"}}); code != http.StatusForbidden {
		t.Errorf("outro Host = %d", code)
	}
	outside := filepath.Join(t.TempDir(), ".env.enc")
	_ = os.WriteFile(outside, []byte("# envguard:v1\n"), 0o644)
	if code, page := postDelete(t, u, "", url.Values{"csrf": {csrf}, "f": {outside}, "um": {"1"}}); code != http.StatusBadRequest || !strings.Contains(page, "fora da lista") {
		t.Errorf("fora da lista = %d", code)
	}
	if code, _ := postDelete(t, u, "", url.Values{"csrf": {csrf}}); code != http.StatusBadRequest {
		t.Errorf("sem arquivo = %d", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*got) != 0 {
		t.Fatal("excluiu depois de recusa")
	}
}
