// Package logpage serves the audit log as a read-only local web page
// (envguard log --web): 127.0.0.1, random path, GET only, no scripts.
package logpage

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/webui"
)

//go:embed logpage.html
var pageHTML string

// Fragments defines "audit-css" (styles scoped to .audit) and "audit-body"
// (status, filters and table), shared by this page and the home.
//
//go:embed audit.html
var Fragments string

var pageTmpl = template.Must(template.Must(template.New("log").Funcs(webui.Funcs()).Parse(pageHTML)).Parse(Fragments))

// DefaultLimit is how many events the page shows when no limit is chosen.
const DefaultLimit = 200

type Server struct {
	Path        string // audit JSONL
	OpenBrowser func(url string) error
	Out         io.Writer
	Timeout     time.Duration // default 30 minutes
	// Summary is the one-line description of an event (same as envguard log).
	Summary func(ev audit.Event) string
	// HomeURL, when set, adds a link back to envguard home.
	HomeURL string
}

type row struct {
	Time      string
	Type      string
	TypeLabel string
	Class     string
	RequestID string
	ShortID   string
	Summary   string
	Fields    []field
}

type field struct{ Key, Value string }

type pageData struct {
	Base      string
	Rows      []row
	Total     int
	Shown     int
	Types     []field // Key: type, Value: label
	Type      string
	Query     string
	Request   string
	Limit     int
	VerifyOK  bool
	VerifyMsg string
	Path      string
	Updated   string
	HomeURL   string
}

var typeLabels = map[string]string{
	"requested":        "pedido",
	"approved":         "aprovado",
	"denied":           "negado",
	"expired":          "expirou",
	"executed":         "executado",
	"exited":           "terminou",
	"error":            "erro",
	"setup":            "configuração inicial",
	"config":           "configuração",
	"edited":           "editado",
	"cancelled":        "cancelado",
	"encrypt":          "cifrado",
	"init":             "protegido",
	"recovery_created": "recuperação criada", "access": "acesso conferido",
	"reencrypted":      "acesso alterado",
	"deleted":          "excluído",
	"exported":         "cópia baixada",
	"organize":         "organizado",
	"tag":              "ambiente trocado",
	"rename":           "renomeado",
	"vault":            "cofre",
	"projects":         "projetos",
	"updated":          "atualizado",
	"uninstalled":      "desinstalado",
	"original_removed": "original apagado",
	"reverted":         "desfeito",
	"ssh":              "chave SSH",
	"safe":             "arquivo seguro",
	"rotated":          "chave trocada",
	"rotation":         "troca das chaves",
}

// fieldLabels names the audit fields in the details (achado A9 do manual);
// a field without a label shows its key.
var fieldLabels = map[string]string{
	"action": "ação", "added": "adicionadas", "argv": "comando", "auth_time": "hora do login",
	"changed": "alteradas", "changed_vars": "variáveis alteradas", "code": "código de saída",
	"cwd": "diretório", "email": "e-mail", "emails": "e-mails", "enc_uncommitted": "cifrado não commitado",
	"entry": "pasta no cofre", "error": "erro", "file": "arquivo", "filename": "nome do arquivo", "file_sha256": "hash do arquivo",
	"files": "arquivos", "folder": "pasta", "format": "formato", "from": "de", "git_dirty": "git com alterações",
	"git_head": "commit do git", "git_remote": "remote do git", "issuer": "emissor do login",
	"merged": "somado a um arquivo com o mesmo nome", "method": "método", "mode": "modo", "new_recovery": "recuperação nova",
	"nonce": "nonce", "op": "operação", "origin_heuristic": "pedido por", "plain_env_present": ".env em texto puro presente",
	"previous": "anterior", "previous_folder": "pasta anterior", "previous_reauth_window_sec": "intervalo anterior (s)",
	"previous_vault_remote": "repositório anterior", "project": "projeto", "project_root": "pasta do projeto",
	"pulled": "trazido", "pushed": "enviado", "reason": "motivo", "reauth_window_sec": "intervalo sem novo código (s)",
	"recipient": "chave", "recipients": "chaves", "recovery": "recuperação", "removed": "removidas",
	"replaced": "substituídas", "replaces_process": "substitui o processo", "request_hash": "hash do pedido",
	"result": "resultado", "subject": "conta", "system_vars": "variáveis do sistema trocadas", "tag": "ambiente", "to": "para", "totp": "app autenticador",
	"totp_step": "janela do código", "twin": "arquivo gêmeo", "var_count": "variáveis", "vars": "variáveis",
	"vault": "no cofre", "vault_remote": "repositório do cofre", "version": "versão", "where": "onde",
	// registro de projetos e configuração da home (achados 86 e 106)
	"project_id": "projeto (identificador)", "project_name": "projeto", "from_project": "projeto juntado", "from_name": "projeto juntado (nome)",
	"moved": "movidos", "folders": "pastas", "projects": "projetos", "default_folder": "pasta (padrão)",
	"app_window": "janela própria", "previous_app_window": "janela própria (antes)", "app_window_cleared": "janela limpa",
	"approval_notice": "avisos de aprovação", "approval_notice_windows": "avisos do Windows",
	"passkey_added": "passkey cadastrada", "passkey_removed": "passkey removida", "passkey_preferred": "passkey padrão", "default_method": "padrão na aprovação",
	"phone_added": "celular pareado", "phone_relinked": "celular religado", "phone_removed": "celular removido", "phone_swapped": "celular trocado", "phones_removed": "celulares que saíram",
	"passkey_name": "nome da passkey", "keys": "chaves", "status": "estado",
	"rotated_count": "trocadas", "kept_count": "mantidas", "left": "sem conferir",
	// achado novo 35
	"prefer": "manteve", "project_ids": "projetos (identificadores)", "moved_from": "movidos de",
	"passkey_kind": "tipo da passkey",
	// chaves SSH (doc 06 §41)
	"server": "servidor", "server_id": "servidor (identificador)", "ssh_user": "usuário no servidor", "address": "endereço", "ssh_key": "chave SSH", "key_id": "chave (identificador)", "public": "chave pública",
	"host_key": "identificação do servidor", "new_host_key": "identificação nova", "old_key": "chave antiga", "old_public": "chave pública antiga", "ok": "deu certo", "servers": "servidores", "login": "login",
	// arquivos seguros (doc 06 §62)
	"safe_name": "arquivo seguro", "safe_id": "arquivo seguro (identificador)", "size": "tamanho (bytes)",
}

// projectOnlyFields are the fields of a request that describe the command
// and the project's folder: shown only for run and edit.
var projectOnlyFields = map[string]bool{"argv": true, "enc_uncommitted": true, "git_dirty": true, "git_head": true, "git_remote": true, "plain_env_present": true}

// typeFieldLabels names a field whose meaning depends on the event: "merged"
// of a sync of the vault is not the one of a file linked from A organizar
// (reteste: never "juntado", which is Juntar projetos).
var typeFieldLabels = map[string]map[string]string{
	"vault": {"merged": "alterações dos dois lados combinadas"},
}

// opLabels names the operations of a request ("op"), as the summary does.
var opLabels = map[string]string{
	"run": "rodar um comando", "edit": "editar", "rotate": "trocar todas as chaves", "export": "baixar uma cópia", "export_all": "baixar uma cópia", "delete": "excluir",
	"config": "mudar a configuração", "recipients-add": "dar acesso a outro computador",
	"recipients-remove": "tirar o acesso de um computador", "recipients-recover": "abrir o cofre com a chave de recuperação",
	"recovery-new": "criar outra chave de recuperação", "recovery-close": "fechar a chave de recuperação anterior", "recipients-complete": "completar o acesso", "access-check": "conferir quem tem acesso", "vault-remove": "excluir um projeto do cofre",
	"update": "atualizar o EnvGuard", "uninstall": "desinstalar o EnvGuard",
	"passkey-add": "cadastrar uma passkey", "passkey-remove": "remover uma passkey", "phone-add": "parear um celular", "phone-remove": "remover um celular", "phone-lost": "trocar o celular perdido", "wsl": "usar também no WSL", "projects": "gravar as pastas de novo",
	"ssh": "conectar por SSH", "ssh-test": "testar uma conexão SSH", "ssh-read": "ler a identificação de um servidor", "ssh-install": "instalar uma chave SSH", "ssh-remove-old": "tirar uma chave SSH do servidor", "ssh-host": "aceitar a nova identificação de um servidor", "ssh-delete": "excluir uma chave SSH", "ssh-file-delete": "apagar o arquivo de uma chave SSH",
	"safe-download": "baixar um arquivo seguro", "safe-replace": "substituir um arquivo seguro", "safe-delete": "excluir um arquivo seguro",
}

// keyValueLabels names, by field, values written in English (achado novo 35).
var keyValueLabels = map[string]map[string]string{
	"op":           opLabels,
	"method":       {"totp": "app autenticador", "oidc": "login Google", "passkey": "passkey", "confirm": "clique, sem novo código", "windows": "aprovado no Windows", "recuperacao": "chave de recuperação"},
	"prefer":       {"ours": "os valores daqui", "theirs": "os do outro computador"},
	"passkey_kind": {"computador": "este computador", "celular": "celular", "chave": "chave física"},
}

// actionLabels names the values of the field "action" (achados 86 e 106).
var actionLabels = map[string]string{
	"add": "dar acesso", "remove": "remover", "sync": "sincronizar", "move": "mover para o cofre",
	"link": "escolher a pasta", "recover": "recuperar o computador", "recovery": "nova chave de recuperação",
	"migrate": "migrar projetos", "rename": "renomear", "join": "juntar projetos", "create": "projeto criado", "delete": "projeto excluído", "confirm": "nome conferido", "attach_key": "chave SSH anexada", "detach_key": "chave SSH tirada", "key_projects": "projetos da chave SSH", "detach_file": "arquivo tirado do projeto", "add_folder": "pasta adicionada",
	"remove_folder": "pasta removida", "resign": "gravar de novo",
	"ssh_created": "chave criada", "ssh_brought": "chave trazida", "ssh_deleted": "chave excluída", "ssh_file_deleted": "arquivo da chave apagado", "ssh_server": "servidor cadastrado", "ssh_server_removed": "servidor removido",
	"ssh_tested": "conexão testada", "ssh_installed": "chave instalada no servidor", "ssh_old_removed": "chave antiga tirada do servidor", "ssh_host": "nova identificação aceita",
	"ssh_not_installed": "chave não instalada no servidor", "ssh_change": "troca de chave começada", "ssh_change_cancelled": "troca de chave cancelada", "ssh_renamed": "chave renomeada", "ssh_key_chosen": "chave do servidor escolhida",
	"safe_sent": "enviado", "safe_downloaded": "baixado", "safe_replaced": "substituído", "safe_deleted": "excluído", "safe_renamed": "renomeado", "safe_projects": "projetos do arquivo", "attach_safe": "arquivo seguro anexado", "detach_safe": "arquivo seguro tirado",
}

// valueLabels names other values written in English.
var valueLabels = map[string]string{"registered": "registrado", "context canceled": "cancelada no EnvGuard"}

// DurationLabel says a duration for people, in minutes and hours: "30
// minutos", "1 hora", "12 horas", "1 hora e 30 minutos" (never "30m0s").
func DurationLabel(d time.Duration) string {
	d = d.Round(time.Minute)
	if d < time.Minute {
		return "menos de 1 minuto"
	}
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	switch {
	case h == 0:
		return Plural(m, "minuto", "minutos")
	case m == 0:
		return Plural(h, "hora", "horas")
	}
	return Plural(h, "hora", "horas") + " e " + Plural(m, "minuto", "minutos")
}

// TypeLabel names an audit event type for people.
func TypeLabel(t string) string {
	if l := typeLabels[t]; l != "" {
		return l
	}
	return t
}

func typeClass(t string) string {
	switch t {
	case "approved", "setup":
		return "ok"
	case "denied", "error":
		return "bad"
	case "expired":
		return "warn"
	}
	return ""
}

// Run serves the page until ctx ends or the timeout passes.
func (s *Server) Run(ctx context.Context) error {
	out := s.Out
	if out == nil {
		out = os.Stderr
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	token, err := randomHex(32)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host := l.Addr().String()
	base := "/l/" + token
	url := "http://" + host + base

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		SetHeaders(w)
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc(base, s.Handler(host, base))

	server := &http.Server{Handler: instance.Mark(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(l) }()
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(c)
		cancel()
		_ = l.Close() // Serve may not have started yet; then Shutdown leaves l open
	}()

	fmt.Fprintf(out, "EnvGuard: auditoria no navegador: %s\n", url)
	fmt.Fprintf(out, "A página fica disponível por %s; Ctrl+C encerra antes.\n", DurationLabel(timeout))
	if s.OpenBrowser != nil {
		if err := s.OpenBrowser(url); err != nil {
			fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(timeout):
	}
	return nil
}

// CSP is the Content-Security-Policy of the page: no script at all.
const CSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// SetHeaders sets the security headers shared by the read-only local pages.
func SetHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", CSP)
}

// Handler serves the page at base: GET only, and only for the expected Host.
func (s *Server) Handler(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		SetHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host { // DNS rebinding
			w.WriteHeader(http.StatusForbidden)
			return
		}
		d := s.build(r, base)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pageTmpl.Execute(w, d)
	}
}

// Data is what "audit-body" renders for the request, with links under base.
func (s *Server) Data(r *http.Request, base string) any { return s.build(r, base) }

func (s *Server) build(r *http.Request, base string) pageData {
	q := r.URL.Query()
	d := pageData{
		Base:    base,
		Type:    q.Get("tipo"),
		Query:   strings.TrimSpace(q.Get("q")),
		Request: strings.TrimSpace(q.Get("pedido")),
		Limit:   DefaultLimit,
		Path:    s.Path,
		Updated: time.Now().Format("02/01/2006 15:04:05"),
		HomeURL: s.HomeURL,
	}
	if n, err := strconv.Atoi(q.Get("n")); err == nil && n > 0 {
		d.Limit = n
	}
	if count, err := audit.Verify(s.Path); err != nil {
		d.VerifyMsg = "Auditoria inválida: " + err.Error()
	} else {
		d.VerifyOK = true
		d.VerifyMsg = "Auditoria íntegra: " + Plural(count, "evento", "eventos") + ", cadeia de hashes conferida."
	}
	events, err := audit.ReadAll(s.Path)
	if err != nil {
		d.VerifyOK = false
		d.VerifyMsg = "Não foi possível ler a auditoria: " + err.Error()
	}
	d.Total = len(events)
	seen := map[string]bool{}
	for _, ev := range events {
		seen[ev.Type] = true
	}
	for t := range seen {
		label := typeLabels[t]
		if label == "" {
			label = t
		}
		d.Types = append(d.Types, field{Key: t, Value: label})
	}
	sort.Slice(d.Types, func(i, j int) bool { return d.Types[i].Value < d.Types[j].Value })

	for i := len(events) - 1; i >= 0 && len(d.Rows) < d.Limit; i-- {
		ev := events[i]
		if d.Type != "" && ev.Type != d.Type {
			continue
		}
		if d.Request != "" && ev.RequestID != d.Request {
			continue
		}
		rw := s.row(ev)
		if d.Query != "" && !matches(rw, d.Query) {
			continue
		}
		d.Rows = append(d.Rows, rw)
	}
	d.Shown = len(d.Rows)
	return d
}

func (s *Server) row(ev audit.Event) row {
	rw := row{
		Time:      ev.Time.Local().Format("02/01/2006 15:04:05"),
		Type:      ev.Type,
		TypeLabel: typeLabels[ev.Type],
		Class:     typeClass(ev.Type),
		RequestID: ev.RequestID,
	}
	if rw.TypeLabel == "" {
		rw.TypeLabel = ev.Type
	}
	if len(ev.RequestID) > 8 {
		rw.ShortID = ev.RequestID[:8]
	} else {
		rw.ShortID = ev.RequestID
	}
	if s.Summary != nil {
		rw.Summary = s.Summary(ev)
	}
	if w := windowSummary(ev); w != "" {
		rw.Summary = w
	}
	if rw.Summary == "" {
		rw.Summary = fallbackSummary(ev)
	}
	rw.Summary = vaultParts(rw.Summary)
	if l := valueLabels[rw.Summary]; l != "" {
		rw.Summary = l
	}
	keys := make([]string, 0, len(ev.Fields))
	for k := range ev.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// The command line and the state of the project's git say something
	// only for run and edit: for the operations of the home they are the
	// internal arguments (achado do teste da rc.14).
	op, _ := ev.Fields["op"].(string)
	homeOp := op != "" && op != "run" && op != "edit" && op != "ssh"
	for _, k := range keys {
		if homeOp && projectOnlyFields[k] {
			continue
		}
		label := typeFieldLabels[ev.Type][k]
		if label == "" {
			label = fieldLabels[k]
		}
		if label == "" {
			label = k
		}
		value := fieldValue(ev.Fields[k])
		if value == "" {
			continue // an empty field says nothing (achado 86)
		}
		if k == "action" && actionLabels[value] != "" {
			value = actionLabels[value]
		} else if l := keyValueLabels[k][value]; l != "" {
			value = l
		} else if valueLabels[value] != "" {
			value = valueLabels[value]
		}
		rw.Fields = append(rw.Fields, field{Key: label, Value: value})
	}
	return rw
}

// fallbackSummary is the Resumo of an event the summary leaves empty
// (achado novo 35): what was done ("sincronizar") and on how many files.
func fallbackSummary(ev audit.Event) string {
	var parts []string
	if a, ok := ev.Fields["action"].(string); ok && a != "" {
		if l := actionLabels[a]; l != "" {
			a = l
		}
		parts = append(parts, a)
	}
	switch n := ev.Fields["files"].(type) {
	case []any:
		if len(n) > 0 {
			parts = append(parts, Plural(len(n), "arquivo", "arquivos"))
		}
	case float64:
		if n > 0 {
			parts = append(parts, Plural(int(n), "arquivo", "arquivos"))
		}
	}
	if r, ok := ev.Fields["vault_remote"].(string); ok && r != "" && len(parts) == 0 {
		parts = append(parts, "repositório do cofre: "+r)
	}
	return strings.Join(parts, " · ")
}

// windowSummary is the Resumo of a change of the interval without a new
// code: "sem novo código por 5 minutos", "novo código a cada pedido" (never
// "reautenticar depois de a cada pedido"; B7 do manual).
func windowSummary(ev audit.Event) string {
	if ev.Type != "config" {
		return ""
	}
	v, ok := ev.Fields["reauth_window_sec"].(float64)
	if !ok {
		return ""
	}
	if v <= 0 {
		return "novo código a cada pedido"
	}
	return "sem novo código por " + DurationLabel(time.Duration(v)*time.Second)
}

// vaultParts names each part of a summary that is a place in the vault of a
// project without a registry ("local/loja-api/.env.enc") by the project and
// the file: "loja-api · .env.enc" (achado 12 da quarta rodada de QA).
func vaultParts(text string) string {
	parts := strings.Split(text, " · ")
	for i, part := range parts {
		rest, ok := strings.CutPrefix(part, "local/")
		if !ok || rest == "" || strings.Contains(part, " ") {
			continue
		}
		if name, file, ok := strings.Cut(rest, "/"); ok && name != "" && file != "" {
			parts[i] = name + " · " + file
		} else {
			parts[i] = strings.TrimSuffix(rest, "/")
		}
	}
	return strings.Join(parts, " · ")
}

// Plural is "0 arquivos", "1 arquivo", "2 arquivos": never "arquivo(s)".
// It is the only copy: the home and the terminal use it too.
func Plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// fieldValue writes a field for people: a list as its items separated by
// commas, an object as "nome: valor" pairs, a number without exponent (never
// JSON; B7 do manual and achado 12 da quarta rodada de QA).
func fieldValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "sim"
		}
		return "não"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []string:
		return strings.Join(x, ", ")
	case []any:
		items := make([]string, 0, len(x))
		for _, it := range x {
			if s := fieldValue(it); s != "" {
				items = append(items, s)
			}
		}
		return strings.Join(items, ", ")
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		items := make([]string, 0, len(keys))
		for _, k := range keys {
			label := fieldLabels[k]
			if label == "" {
				label = k
			}
			if s := fieldValue(x[k]); s != "" {
				items = append(items, label+": "+s)
			}
		}
		return strings.Join(items, "; ")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func matches(rw row, q string) bool {
	q = strings.ToLower(q)
	if strings.Contains(strings.ToLower(rw.Summary), q) || strings.Contains(strings.ToLower(rw.TypeLabel), q) || strings.HasPrefix(rw.RequestID, q) {
		return true
	}
	for _, f := range rw.Fields {
		if strings.Contains(strings.ToLower(f.Value), q) {
			return true
		}
	}
	return false
}

func randomHex(chars int) (string, error) {
	b := make([]byte, chars/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
