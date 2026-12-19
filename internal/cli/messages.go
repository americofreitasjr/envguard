package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode"
)

// readErr descreve, em português e com o próximo passo quando houver, uma
// falha ao ler um arquivo. Nunca inclui o conteúdo do arquivo.
func readErr(path string, err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if strings.HasSuffix(path, ".enc") {
			return fmt.Sprintf("%s não existe nesta pasta. Os arquivos do cofre aparecem na home: envguard", path)
		}
		return fmt.Sprintf("%s não existe", path)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Sprintf("sem permissão para ler %s", path)
	default:
		return fmt.Sprintf("não foi possível ler %s (%v)", path, err)
	}
}

// argvLine writes a command of the audit as a shell reads it: each argument
// with spaces or special characters in quotes, so that one argument cannot
// look like two, and control characters (a new line) in the $'…' form of
// bash and zsh, so that the event stays on one line.
func argvLine(v any) string {
	var argv []string
	switch t := v.(type) {
	case []string:
		argv = t
	case []any:
		for _, x := range t {
			argv = append(argv, fmt.Sprint(x))
		}
	case nil:
		return ""
	default:
		return oneLine(fmt.Sprint(v))
	}
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = shellWord(a)
	}
	return strings.Join(parts, " ")
}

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

// oneLine keeps a line of envguard log on one line: control characters of
// names and reasons are written as \xHH.
func oneLine(s string) string {
	if !strings.ContainsFunc(s, isLineBreaker) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if isLineBreaker(r) {
			b.WriteString(escapeRune(r))
			continue
		}
		b.WriteRune(r)
	}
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
