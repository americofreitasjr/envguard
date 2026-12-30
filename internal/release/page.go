package release

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
)

// machine is this computer's name as the person gave it in the setup
// ("Notebook da Ana"), the same the home shows (achados 47 e 10 da QA).
var machine string

// SetMachine sets the name of this computer shown on the approval pages: in
// the window title, before the folder and in the details. The CLI calls it
// with the name given in the setup before asking for an approval; without
// it, the pages use the system's name ("DEV-2024 · Linux").
func SetMachine(name string) {
	machine = strings.TrimSpace(name)
	if machine != "" {
		instance.SetWhere(machine)
	}
}

// Machine is the name of this computer on the pages: the one given in the
// setup, else the system's.
func Machine() string {
	if machine != "" {
		return machine
	}
	return install.Current().Name()
}

// hostUser is the "Computador" line of the details: the name given in the
// setup next to the system's, which the request carries.
func hostUser(req *request.Request) string {
	hu := req.Host + " / " + req.User
	if machine != "" && machine != req.Host {
		return machine + " · " + hu
	}
	return hu
}

// runFolder is the folder where a run's command runs, when it is not the
// project's folder (a run in a subfolder, achado 12 da QA); "" otherwise.
func runFolder(req *request.Request) string {
	if req.Op != "run" || req.Cwd == "" || (req.ProjectRoot == "" && req.Vault == "") {
		return ""
	}
	if strings.TrimRight(req.Cwd, `/\`) == strings.TrimRight(req.ProjectRoot, `/\`) {
		return ""
	}
	return req.Cwd
}

// opNames name each operation in Portuguese: the page never shows the internal
// name (edit, export, update…).
var opNames = map[string]string{
	"run":                 "uso dos segredos",
	"edit":                "edição",
	"export":              "cópia dos segredos",
	"export_all":          "cópia dos segredos",
	"rotate":              "troca das chaves",
	"delete":              "exclusão",
	"config":              "mudança de configuração",
	"projects":            "registro de projetos",
	"recipients-add":      "acesso para outro computador",
	"recipients-remove":   "retirada de acesso",
	"recovery-new":        "nova chave de recuperação",
	"recovery-close":      "fechamento da chave de recuperação anterior",
	"recipients-complete": "acesso completado",
	"access-check":        "conferência de quem tem acesso",
	"recipients-recover":  "abertura com a chave de recuperação",
	"vault-remove":        "remoção do cofre",
	"passkey-add":         "cadastro de passkey",
	"passkey-remove":      "remoção de passkey",
	"phone-add":           "pareamento de celular",
	"phone-remove":        "remoção de celular",
	"phone-lost":          "troca do celular",
	"wsl":                 "uso no WSL",
	"uninstall":           "desinstalação",
	"ssh":                 "conexão SSH",
	"ssh-test":            "teste de conexão SSH",
	"ssh-read":            "leitura da identificação de um servidor",
	"ssh-install":         "instalação de chave SSH",
	"ssh-remove-old":      "retirada de chave SSH do servidor",
	"ssh-host":            "nova identificação de servidor",
	"ssh-delete":          "exclusão de chave SSH",
	"ssh-file-delete":     "exclusão do arquivo de uma chave SSH",
	"safe-download":       "cópia de um arquivo seguro",
	"safe-replace":        "troca de um arquivo seguro",
	"safe-delete":         "exclusão de um arquivo seguro",
}

// opName is the operation's name for the title ("Aprovar edição") and the
// details.
func opName(op string) string {
	if n, ok := opNames[op]; ok {
		return n
	}
	return "pedido"
}

// configKind says which configuration a "config" request changes, from its
// argv: "remote" (vault remote <endereço>), "reauth" (config reauth <tempo>)
// or "".
func configKind(req *request.Request) string {
	if req.Op != "config" || len(req.Argv) < 3 {
		return ""
	}
	switch {
	case req.Argv[0] == "vault" && req.Argv[1] == "remote":
		return "remote"
	case req.Argv[0] == "config" && req.Argv[1] == "reauth":
		return "reauth"
	}
	return ""
}

// configChange is what a configuration change sets, to show on the page.
// words names how this computer authenticates ("código ou passkey"), the
// same words the home uses for the interval (achados 0, 4 e 6 da quarta
// rodada de QA).
func configChange(req *request.Request, words string) (key, value string) {
	switch configKind(req) {
	case "remote":
		return "ENDEREÇO DO REPOSITÓRIO", hidePassword(req.Argv[2])
	case "reauth":
		// Asking at every request ("0", or "a cada pedido" as the CLI
		// writes it) reads "NOVO CÓDIGO: A cada pedido", never "sem novo
		// código por a cada pedido".
		if everyRequest(req.Argv[2]) {
			return "NOVO " + strings.ToUpper(words), "A cada pedido"
		}
		return "SEM NOVO " + strings.ToUpper(words) + " POR", req.Argv[2]
	}
	return "", ""
}

// everyRequest says whether an interval asks at every request: "0", "0s",
// "a cada pedido", "a cada solicitação".
func everyRequest(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "0" || strings.HasPrefix(v, "0 ") || v == "0s" || strings.HasPrefix(v, "a cada")
}

// authWords names, in the order código, login, passkey, the ways the page
// accepts: "código", "login", "código ou passkey".
func authWords(d *approveData) string {
	var w []string
	if d.TOTP || d.PasskeyCode {
		w = append(w, "código")
	}
	if !d.TOTP && (len(d.Passkeys) == 0 || d.PasskeyLogin) {
		w = append(w, "login")
	}
	if len(d.Passkeys) > 0 {
		w = append(w, "passkey")
	}
	return strings.Join(w, " ou ")
}

// MethodWords names the methods configured on this computer, for the terminal
// and the pages that do not ask for them: "código" (app autenticador),
// "login" (Google), with " ou passkey" when there is one.
func MethodWords(cfg keystore.Config) string {
	w := "login"
	switch cfg.Method {
	case keystore.MethodTOTP:
		w = "código"
	case keystore.MethodPhone:
		w = "celular"
	}
	if len(cfg.Passkeys) > 0 {
		w += " ou passkey"
	}
	return w
}

// MethodAsk is MethodWords with the article: "o código do app", "o login ou
// a passkey".
func MethodAsk(cfg keystore.Config) string {
	w := "o login"
	switch cfg.Method {
	case keystore.MethodTOTP:
		w = "o código do app"
	case keystore.MethodPhone:
		w = "o celular"
	}
	if len(cfg.Passkeys) > 0 {
		w += " ou a passkey"
	}
	return w
}

// setAuthWords writes the configuration change and the subject with the
// words of the methods the page shows: called after the page is decorated.
func setAuthWords(d *approveData, req *request.Request) {
	words := authWords(d)
	d.ChangeKey, d.ChangeValue = configChange(req, words)
	if configKind(req) == "reauth" {
		d.Subject = "Mudar o tempo sem novo " + words
	}
}

// hidePassword hides a password written in the address (https://nome:senha@…).
func hidePassword(addr string) string {
	u, err := url.Parse(addr)
	if err != nil || u.User == nil {
		return addr
	}
	if _, ok := u.User.Password(); ok {
		return u.Redacted()
	}
	return addr
}

// cmdline writes the command as a shell would read it, as envguard log
// does: each argument with spaces or special characters goes in single
// quotes, so that the person sees where each one begins and ends ('test -n
// "$TOKEN" && echo tem' is one), and one with a control character (a new
// line) in the $'…' form of bash and zsh: $'x\ny' (achado 11 da quarta
// rodada de QA).
func cmdline(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = shellWord(a)
	}
	return strings.Join(parts, " ")
}

// shellWord is the same as the CLI's (internal/cli/messages.go).
func shellWord(s string) string {
	if s == "" {
		return "''"
	}
	plain, control := true, false
	for _, r := range s {
		switch {
		case isLineBreaker(r):
			control, plain = true, false
		case !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_@%+=:,./-", r)):
			plain = false
		}
	}
	if plain {
		return s
	}
	if !control {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	var b strings.Builder
	b.WriteString("$'")
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\'':
			b.WriteString(`\'`)
		case isLineBreaker(r):
			b.WriteString(escapeRune(r))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("'")
	return b.String()
}

func isLineBreaker(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029
}

func escapeRune(r rune) string {
	if r < 0x80 {
		return fmt.Sprintf(`\x%02X`, r)
	}
	return fmt.Sprintf(`\u%04X`, r)
}

// fileLabel names a file of a list by its project (the folder that holds it)
// and its name, instead of the whole path inside the vault: "loja-api ·
// .env.enc". The whole path stays in the details.
func fileLabel(path string) string {
	p := strings.TrimRight(path, `/\`)
	i := strings.LastIndexAny(p, `/\`)
	if i < 0 {
		return visible(p)
	}
	base, dir := p[i+1:], p[:i]
	if j := strings.LastIndexAny(dir, `/\`); j >= 0 {
		dir = dir[j+1:]
	}
	if dir == "" {
		return visible(base)
	}
	if dir == "a-organizar" {
		dir = "Arquivos sem projeto" // the vault's folder of files without a project
	}
	return visible(dir + " · " + base)
}

// refLabel names a file of a list: the label the CLI sent ("Projeto ·
// arquivo", with the project's current name), or else fileLabel of the path.
func refLabel(f request.FileRef) string {
	if strings.TrimSpace(f.Label) != "" {
		return visible(f.Label)
	}
	return fileLabel(f.Path)
}

// secondsLeft is how long, in whole seconds, until deadline (0 if past).
func secondsLeft(deadline time.Time) int {
	s := int(time.Until(deadline) / time.Second)
	if s < 0 {
		return 0
	}
	return s
}

// homeVerbs start the "PEDIDO" line of a request that came from the home.
var homeVerbs = map[string]string{"edit": "Editar", "export": "Baixar uma cópia de", "export_all": "Baixar uma cópia de", "rotate": "Trocar as chaves de", "delete": "Excluir", "vault-remove": "Excluir do cofre", "safe-download": "Baixar", "safe-replace": "Substituir", "safe-delete": "Excluir"}

// requestLine is the "PEDIDO" line of a request from the home's window (doc
// 06 §27.3): what is done, to which file, of which project ("Editar
// dev.env.enc · loja-api"); the subject when there is no file to name.
func requestLine(d *approveData) string {
	verb := homeVerbs[d.Op]
	name := d.FileName
	if name == "" && len(d.Files) == 1 {
		name = refLabel(d.Files[0])
	} else if name == "" && len(d.Files) > 1 {
		name = fmt.Sprintf("%d arquivos", len(d.Files))
	}
	if verb == "" || name == "" {
		return d.Subject
	}
	line := verb + " " + name
	if d.Project != "" && d.FileName != "" {
		line += " · " + d.Project
	}
	return line
}
