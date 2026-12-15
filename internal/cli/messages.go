package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// readErr descreve, em português e com o próximo passo quando houver, uma
// falha ao ler um arquivo. Nunca inclui o conteúdo do arquivo.
func readErr(path string, err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if strings.HasSuffix(path, ".enc") {
			return fmt.Sprintf("%s não existe nesta pasta. Os arquivos do cofre aparecem em: envguard home", path)
		}
		return fmt.Sprintf("%s não existe", path)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Sprintf("sem permissão para ler %s", path)
	default:
		return fmt.Sprintf("não foi possível ler %s (%v)", path, err)
	}
}
