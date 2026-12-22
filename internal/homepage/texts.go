package homepage

import (
	"io"
	"os"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/logpage"
)

// startLines are the lines the home writes when it starts (achados 1 e 91 da
// bateria de QA): the time in words ("30 minutos", "12 horas"), the window
// when the page is in the application window that the home follows, and
// Ctrl+C only when someone reads them in a terminal (the home apart from the
// terminal writes to home.log).
func startLines(url string, inWindow bool, left time.Duration, terminal bool) string {
	if inWindow {
		return "EnvGuard: aberto na janela do EnvGuard: " + url + "\n" +
			"Fechar a janela fecha o EnvGuard; se ela ficar aberta, ele fecha sozinho em " + logpage.DurationLabel(left) + "."
	}
	line := "EnvGuard: aberto no navegador: " + url + "\n" +
		"A página fica disponível por " + logpage.DurationLabel(left)
	if terminal {
		return line + "; Ctrl+C encerra antes."
	}
	return line + "."
}

// isTerminal reports whether w is a terminal (a character device), where
// Ctrl+C reaches the home. home.log and pipes are not.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// plural: see logpage.Plural.
var plural = logpage.Plural

// scanNotes says the notes of the index in words: "varredura de X: stat X:
// no such file or directory" is "Não foi possível procurar em X: a pasta não
// existe." (achado 27). Other notes pass as they are.
func scanNotes(notes []string) []string {
	out := make([]string, 0, len(notes))
	for _, n := range notes {
		rest, ok := strings.CutPrefix(n, "varredura de ")
		if !ok {
			out = append(out, n)
			continue
		}
		dir, cause, _ := strings.Cut(rest, ": ")
		why := "não foi possível ler a pasta"
		switch low := strings.ToLower(cause); {
		case strings.Contains(low, "no such file"), strings.Contains(low, "cannot find"):
			why = "a pasta não existe"
		case strings.Contains(low, "permission denied"), strings.Contains(low, "access is denied"):
			why = "sem permissão para ler a pasta"
		case strings.Contains(low, "not a directory"):
			why = "não é uma pasta"
		}
		out = append(out, "Não foi possível procurar em "+dir+": "+why+".")
	}
	return out
}
