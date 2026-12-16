package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/projects"
)

// Enviar arquivos (doc 06 §14): a .env sent from the home never touches the
// disk in plaintext. The bytes reach init or encrypt from memory, as if the file
// were in the chosen folder, and nothing is removed afterwards (the original
// file is wherever the browser read it from).

// uploadCheck says what protecting a sent file into dir, as enc, will do:
// "novo" or "juntar: N novas, M substituídas". It changes nothing.
func (a *App) uploadCheck(dir, enc string, names []string) (string, string, error) {
	dir, err := checkFolder(dir)
	if err != nil {
		return "", "", err
	}
	if enc != filepath.Base(enc) || !projects.IsEncName(enc) {
		return dir, "", errors.New("nome protegido inválido: use .env.enc ou .env.<nome>.enc")
	}
	child, _, _ := a.inFolder(dir)
	existing, err := child.resolveEnc(enc)
	if err != nil {
		return dir, "novo", nil
	}
	data, err := os.ReadFile(existing.Path)
	if err != nil {
		return dir, "", fmt.Errorf("não foi possível ler o arquivo protegido %s: %v", enc, err)
	}
	f, err := envfile.ParseEnc(data)
	if err != nil {
		return dir, "", fmt.Errorf("o arquivo protegido %s não pôde ser lido: %v", enc, err)
	}
	have := map[string]bool{}
	for _, n := range namesFromVars(f.Vars()) {
		have[n] = true
	}
	added, replaced := 0, 0
	for _, n := range names {
		if have[n] {
			replaced++
		} else {
			added++
		}
	}
	return dir, fmt.Sprintf("juntar: %s, %s", plural(added, "nova", "novas"), plural(replaced, "substituída", "substituídas")), nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// uploadProtect encrypts data (a .env sent from the home) into dir as enc: init
// when there is no protected file yet, otherwise encrypt, which joins the
// variables. Like Proteger, it needs no approval: encrypting reveals nothing.
func (a *App) uploadProtect(dir, enc string, data []byte) (string, error) {
	dir, status, err := a.uploadCheck(dir, enc, nil)
	if err != nil {
		return "", err
	}
	child, out, errb := a.inFolder(dir)
	plain := strings.TrimSuffix(enc, ".enc")
	child.plainMem = map[string][]byte{plain: data}
	code := 0
	if status == "novo" {
		code = child.cmdInit([]string{"--yes", plain})
	} else {
		code = child.cmdEncrypt([]string{"--yes", plain})
	}
	msg := strings.TrimSpace(out.String())
	warn := strings.TrimSpace(errb.String())
	if code != 0 {
		return "", errors.New(strings.TrimPrefix(warn, "erro: "))
	}
	if warn != "" {
		msg += " " + warn
	}
	return strings.ReplaceAll(strings.TrimSpace(msg), "\n", " "), nil
}
