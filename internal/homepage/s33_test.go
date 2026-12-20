package homepage

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// Doc 06 §33 (Exportar e recuperar, issue #24).

// checkedFiles are the files checked in the Exportar modal.
func checkedFiles(page string) map[string]bool {
	out := map[string]bool{}
	i := strings.Index(page, `id="exportar"`)
	if i < 0 {
		return out
	}
	re := regexp.MustCompile(`name="f" value="([^"]+)"( checked)?>`)
	for _, m := range re.FindAllStringSubmatch(page[i:], -1) {
		out[m[1]] = m[2] != ""
	}
	return out
}

// Exportar… on a row marks only that file; on the project's card, only the
// files of that project; the top's keeps everything marked (doc 06 §33.1).
// T190.
func TestExportLinksMarkFileOrProject(t *testing.T) {
	s, dir, _ := setup(t)
	id, _ := age.GenerateX25519Identity()
	enc := filepath.Join(dir, "api-pagamentos", ".env.enc")
	prd := filepath.Join(dir, "api-pagamentos", ".env.prd.enc")
	writeEnc(t, prd, id, "DB_PASSWORD="+canary+"\n")
	other := filepath.Join(dir, "loja", ".env.enc")
	writeEnc(t, other, id, "API_KEY="+canary+"\n")
	log := audit.Open(s.AuditPath)
	_ = log.Append("requested", "r2", map[string]any{"op": "run", "file": prd})
	_ = log.Append("requested", "r3", map[string]any{"op": "run", "file": other})
	s.Export = func(*Window, []string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()

	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	all := checkedFiles(page)
	if len(all) != 3 || !all[enc] || !all[prd] || !all[other] {
		t.Fatalf("Exportar… do topo: %v", all)
	}
	if strings.Contains(page, `class="modal open" id="exportar"`) {
		t.Error("o modal abriu sem pedir")
	}
	rowLink := `href="` + pathOf(u) + `/projetos?exportar=` + strings.ReplaceAll(prd, "/", "%2f") + `#exportar">Exportar…</a>`
	if !strings.Contains(page, rowLink) {
		t.Fatalf("linha sem Exportar…: %s", rowLink)
	}

	page, _ = do(t, http.MethodGet, u+"/projetos?exportar="+prd, http.StatusOK)
	got := checkedFiles(page)
	if len(got) != 3 || !got[prd] || got[enc] || got[other] {
		t.Fatalf("Exportar… da linha marca %v", got)
	}
	if !strings.Contains(page, `class="modal open" id="exportar"`) {
		t.Error("Exportar… da linha não abre o modal")
	}

	m := regexp.MustCompile(`projetos\?exportar_projeto=([^"#]+)#exportar`).FindAllStringSubmatch(page, -1)
	var key string
	for _, x := range m {
		if strings.Contains(x[1], "api-pagamentos") {
			key = x[1]
		}
	}
	if key == "" {
		t.Fatalf("cartão do projeto sem Exportar…: %v", m)
	}
	page, _ = do(t, http.MethodGet, u+"/projetos?exportar_projeto="+key, http.StatusOK)
	got = checkedFiles(page)
	if !got[enc] || !got[prd] || got[other] {
		t.Fatalf("Exportar… do projeto marca %v", got)
	}
	if strings.Contains(page, canary) {
		t.Fatal("a página mostra valor")
	}
}
