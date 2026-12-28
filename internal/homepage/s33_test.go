package homepage

import (
	"archive/zip"
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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
	esc := strings.NewReplacer("/", "%2f", `\`, "%5c", ":", "%3a")
	rowLink := `href="` + pathOf(u) + `/projetos?projeto=` + esc.Replace(filepath.Dir(prd)) + `&amp;exportar=` + esc.Replace(prd) + `#exportar">Baixar uma cópia</a>`
	page = openProject(t, u, page, "api-pagamentos")
	if !strings.Contains(page, rowLink) {
		t.Fatalf("ambiente sem Baixar uma cópia: %s", rowLink)
	}

	page, _ = do(t, http.MethodGet, u+"/projetos?exportar="+prd, http.StatusOK)
	got := checkedFiles(page)
	if len(got) != 3 || !got[prd] || got[enc] || got[other] {
		t.Fatalf("Exportar… da linha marca %v", got)
	}
	if !strings.Contains(page, `class="modal open" id="exportar"`) {
		t.Error("Exportar… da linha não abre o modal")
	}

	page = openProject(t, u, page, "api-pagamentos")
	m := regexp.MustCompile(`&amp;exportar_projeto=([^"#]+)#exportar`).FindAllStringSubmatch(page, -1)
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

// field is one part of a multipart body, in order; file != "" makes it a file.
type field struct{ name, file, body string }

func multipartOrdered(t *testing.T, fields ...field) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range fields {
		if f.file == "" {
			_ = w.WriteField(f.name, f.body)
			continue
		}
		fw, err := w.CreateFormFile(f.name, f.file)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(f.body))
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

// sealed encrypts data with pass, as the export does, with a cheap work factor.
func sealed(t *testing.T, pass string, logN int, data []byte) string {
	t.Helper()
	r, err := age.NewScryptRecipient(pass)
	if err != nil {
		t.Fatal(err)
	}
	r.SetWorkFactor(logN)
	var out bytes.Buffer
	w, err := age.Encrypt(&out, r)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(data)
	_ = w.Close()
	return out.String()
}

func zipOf(t *testing.T, entries ...part) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(e.body))
	}
	_ = zw.Close()
	return buf.Bytes()
}

// T193 (doc 06 §33.4, R36): the upload takes a file exported by the
// EnvGuard, opened with the passphrase only in memory: one file or a zip
// reaches Conferir, the zip's first folder suggesting the project; a wrong
// passphrase gives an error without values; a work factor above the
// limit, more than 20 entries or an entry above 256 KB are refused; a
// passphrase after the file is refused; a plain zip is refused with its
// message; nothing in plain text on disk.
func TestUploadTakesExportedFile(t *testing.T) {
	defer func(n int) { maxExportWorkFactor = n }(maxExportWorkFactor)
	if maxExportWorkFactor != 18 {
		t.Fatalf("fator de custo máximo = %d, esperado 18 (o da exportação)", maxExportWorkFactor)
	}
	maxExportWorkFactor = 12 // a cheap limit, to test it with cheap files
	s, _, f := uploadServer(t)
	s.Registry = func() RegView {
		return RegView{Projects: []RegProject{{ID: "aaaa1111aaaa1111", Name: "Loja", Entry: "github.com/voce/loja"}}}
	}
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/projetos", http.StatusOK)
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if !strings.Contains(page, `name="senha"`) || strings.Index(page, `name="senha"`) > strings.Index(page, `name="arquivo"`) {
		t.Fatal("o envio não tem o campo da senha antes dos arquivos")
	}
	const pass = "k7m2q-9xw4f-abcde-fghjk"
	privateTemp(t)
	temps := tempEntries(t)
	send := func(fields ...field) (int, string) {
		t.Helper()
		b, ct := multipartOrdered(t, append([]field{{name: "csrf", body: csrf}}, fields...)...)
		code, page, _ := postUpload(t, u, "", b, ct)
		if strings.Contains(page, canary) || strings.Contains(page, pass) {
			t.Fatal("a página mostra um valor ou a senha")
		}
		return code, page
	}

	zipped := zipOf(t, part{"Loja/.env.prd", "API_KEY=" + canary + "z1\n"}, part{"A organizar/dev.env", "DB=" + canary + "z2\n"})
	code, page := send(field{name: "senha", body: pass}, field{name: "arquivo", file: "envguard-export-20261220-1010.zip.age", body: sealed(t, pass, 10, zipped)})
	if code != http.StatusOK || !strings.Contains(page, "Conferir: ambiente e projeto") {
		t.Fatalf("zip exportado = %d", code)
	}
	if !strings.Contains(page, "na cópia: Loja") || !strings.Contains(page, `<option value="aaaa1111aaaa1111" selected>Loja</option>`) {
		t.Error("a primeira pasta do zip não vem como sugestão de projeto")
	}
	f.mu.Lock()
	if f.stored["a-organizar/.env.prd.enc"] != "API_KEY="+canary+"z1\n" || f.stored["a-organizar/dev.env.enc"] != "DB="+canary+"z2\n" {
		t.Errorf("guardado: %v", f.order)
	}
	f.mu.Unlock()

	code, page = send(field{name: "senha", body: pass}, field{name: "arquivo", file: "loja-api.env.hml.age", body: sealed(t, pass, 10, []byte("K="+canary+"s1\n"))})
	if code != http.StatusOK || !strings.Contains(page, "na cópia: loja-api") {
		t.Fatalf("um arquivo exportado = %d", code)
	}
	f.mu.Lock()
	if f.stored["a-organizar/.env.hml.enc"] != "K="+canary+"s1\n" {
		t.Errorf("um arquivo: %v", f.order)
	}
	before := len(f.stored)
	f.mu.Unlock()

	refused := func(what, msg string, fields ...field) {
		t.Helper()
		start := time.Now()
		code, page := send(fields...)
		if code != http.StatusBadRequest || !strings.Contains(page, msg) {
			t.Errorf("%s = %d, sem %q", what, code, msg)
		}
		if time.Since(start) > 5*time.Second {
			t.Errorf("%s demorou %v", what, time.Since(start))
		}
	}
	one := sealed(t, pass, 10, []byte("K="+canary+"\n"))
	wrong := "Senha errada, ou o arquivo não é uma cópia baixada do EnvGuard."
	refused("senha errada", wrong, field{name: "senha", body: pass + "x"}, field{name: "arquivo", file: "a.env.age", body: one})
	refused("sem senha", "escreva a senha", field{name: "arquivo", file: "a.env.age", body: one})
	refused("fator de custo acima do limite", wrong, field{name: "senha", body: pass}, field{name: "arquivo", file: "a.env.age", body: sealed(t, pass, 13, []byte("K="+canary+"\n"))})
	var many []part
	for i := range maxUploadFiles + 1 {
		many = append(many, part{"Loja/" + strings.Repeat("a", i+1) + ".env", "K=" + canary + "\n"})
	}
	refused("mais de 20 entradas", "mais de 20 arquivos", field{name: "senha", body: pass}, field{name: "arquivo", file: "x.zip.age", body: sealed(t, pass, 10, zipOf(t, many...))})
	big := zipOf(t, part{"Loja/.env", "K=" + strings.Repeat("x", maxUploadSize) + "\n"})
	refused("entrada maior que 256 KB", "mais de 256 KB", field{name: "senha", body: pass}, field{name: "arquivo", file: "x.zip.age", body: sealed(t, pass, 10, big)})
	refused("senha depois do arquivo", "a senha precisa vir antes dos arquivos", field{name: "arquivo", file: "dev.env", body: "K=" + canary + "\n"}, field{name: "senha", body: pass}, field{name: "arquivo", file: "a.env.age", body: one})
	refused("senha depois do arquivo exportado", "escreva a senha", field{name: "arquivo", file: "a.env.age", body: one}, field{name: "senha", body: pass})
	refused("zip em texto puro", "Este é um zip em texto puro; descompacte e envie os arquivos.", field{name: "arquivo", file: "envguard-export.zip", body: string(zipped)})

	f.mu.Lock()
	if len(f.stored) != before {
		t.Errorf("uma recusa guardou arquivos: %v", f.order)
	}
	f.mu.Unlock()
	if n := tempEntries(t); n != temps {
		t.Fatalf("arquivos temporários: %d antes, %d depois", temps, n)
	}
}

// T194, T196 (doc 06 §33.5): the Configuração shows the previous key still
// here, with "Apagar a chave anterior", which sends no path; the modal of a
// new key says the previous one still opens the history.
func TestConfigPreviousRecoveryKey(t *testing.T) {
	s, _, _ := setup(t)
	base := s.Status
	prevPath := "/home/ana/recuperacao-envguard.txt"
	s.Status = func() Status {
		st := base()
		st.RecoveryRecipient = "age1recuperacao"
		st.PreviousRecovery = []string{prevPath}
		return st
	}
	s.SetWindow = func(*Window, int) (string, error) { return "", nil }
	called := 0
	s.RecoveryPrevious = func() (string, error) { called++; return "Chave anterior apagada de " + prevPath + ".", nil }
	u, stop := serve(t, s)
	defer stop()
	page, _ := do(t, http.MethodGet, u+"/configuracao", http.StatusOK)
	for _, want := range []string{
		"Chave anterior em <span class=\"mono\">" + prevPath + "</span>.",
		"Ela não abre os arquivos de agora, mas ainda abre as versões antigas guardadas no histórico do repositório.",
		`action="` + pathOf(u) + `/config/recuperacao/apagar-anterior"`,
		">Apagar a chave anterior</button>",
		"A antiga deixa de abrir os arquivos de agora, mas ainda abre as versões antigas no histórico.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("Configuração sem %q", want)
		}
	}
	form := page[strings.Index(page, "/config/recuperacao/apagar-anterior"):]
	form = form[:strings.Index(form, "</form>")]
	if strings.Contains(form, prevPath) || strings.Count(form, "<input") != 1 {
		t.Error("o formulário manda mais que o token")
	}
	csrf := csrfRe.FindStringSubmatch(page)[1]
	if code, _ := postValues(t, u+"/config/recuperacao/apagar-anterior", url.Values{"csrf": {csrf}}); code != http.StatusOK || called != 1 {
		t.Fatalf("apagar = %d, %d chamadas", code, called)
	}
	if code, _ := postValues(t, u+"/config/recuperacao/apagar-anterior", url.Values{}); code != http.StatusForbidden || called != 1 {
		t.Fatalf("sem token = %d", code)
	}
}

// T190 (doc 06 §33.1): a row's or a card's Exportar… for a file or project
// that is no longer listed marks nothing, never every file.
func TestExportLinkGoneMarksNothing(t *testing.T) {
	s, dir, _ := setup(t)
	id, _ := age.GenerateX25519Identity()
	other := filepath.Join(dir, "loja", ".env.enc")
	writeEnc(t, other, id, "API_KEY="+canary+"\n")
	_ = audit.Open(s.AuditPath).Append("requested", "r3", map[string]any{"op": "run", "file": other})
	s.Export = func(*Window, []string) (string, error) { return "", nil }
	u, stop := serve(t, s)
	defer stop()
	for _, q := range []string{"exportar=" + filepath.Join(dir, "sumiu", ".env.enc"), "exportar_projeto=nao-existe"} {
		page, _ := do(t, http.MethodGet, u+"/projetos?"+q, http.StatusOK)
		got := checkedFiles(page)
		if len(got) == 0 {
			t.Fatalf("%s: o modal não lista arquivos", q)
		}
		for f, on := range got {
			if on {
				t.Errorf("%s: %s marcado", q, f)
			}
		}
	}
}
