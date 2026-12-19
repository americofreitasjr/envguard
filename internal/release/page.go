package release

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/americofreitasjr/envguard/internal/request"
)

// opNames name each operation in Portuguese: the page never shows the internal
// name (edit, export, update…).
var opNames = map[string]string{
	"run":                "uso dos segredos",
	"edit":               "edição",
	"export":             "exportação",
	"export_all":         "exportação",
	"delete":             "exclusão",
	"config":             "mudança de configuração",
	"projects":           "registro de projetos",
	"recipients-add":     "acesso para outro computador",
	"recipients-remove":  "retirada de acesso",
	"recovery-new":       "nova chave de recuperação",
	"recipients-recover": "abertura com a chave de recuperação",
	"vault-remove":       "remoção do cofre",
	"passkey-add":        "cadastro de passkey",
	"passkey-remove":     "remoção de passkey",
	"update":             "atualização",
	"uninstall":          "desinstalação",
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
func configChange(req *request.Request) (key, value string) {
	switch configKind(req) {
	case "remote":
		return "ENDEREÇO DO REPOSITÓRIO", hidePassword(req.Argv[2])
	case "reauth":
		return "SEM NOVO CÓDIGO OU LOGIN POR", req.Argv[2]
	}
	return "", ""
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

// cmdline writes the command as a shell would read it: each argument with
// spaces or special characters goes in single quotes, so that the person sees
// where each one begins and ends ('test -n "$TOKEN" && echo tem' is one).
func cmdline(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = shellQuote(visible(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	plain := true
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_@%+=:,./-", r)) {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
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
	return visible(dir + " · " + base)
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
var homeVerbs = map[string]string{"edit": "Editar", "export": "Exportar", "export_all": "Exportar", "delete": "Excluir", "vault-remove": "Remover do cofre"}

// requestLine is the "PEDIDO" line of a request from the home's window (doc
// 06 §27.3): what is done, to which file, of which project ("Editar
// dev.env.enc · loja-api"); the subject when there is no file to name.
func requestLine(d *approveData) string {
	verb := homeVerbs[d.Op]
	name := d.FileName
	if name == "" && len(d.Files) == 1 {
		name = fileLabel(d.Files[0].Path)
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
