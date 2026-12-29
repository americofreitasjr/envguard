package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
)

// Proteger um projeto (doc 06 §13.1): the home runs the same init/encrypt as the
// terminal, for the folder the person chose. Encrypting reveals nothing, so it
// needs no approval, like init.

// inFolder is a copy of the app working in dir, with its output captured.
func (a *App) inFolder(dir string) (*App, *bytes.Buffer, *bytes.Buffer) {
	var out, errb bytes.Buffer
	child := *a
	child.Getwd = func() (string, error) { return dir, nil }
	child.Stdin = strings.NewReader("")
	child.Stdout, child.Stderr = &out, &errb
	child.page = true
	return &child, &out, &errb
}

func checkFolder(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", errors.New("informe a pasta do projeto")
	}
	if strings.HasPrefix(dir, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
		}
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("use o caminho completo da pasta (por exemplo, /home/voce/src/site ou C:\\src\\site)")
	}
	dir = filepath.Clean(dir)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s não é uma pasta", dir)
	}
	return dir, nil
}

// theVars is "a variável" or "as N variáveis" (achados 13, 45 e 140 da
// bateria de QA).
func theVars(n int) string {
	if n == 1 {
		return "a variável"
	}
	return fmt.Sprintf("as %d variáveis", n)
}

// errAlreadyProtected: the folder has a protected file and no .env to add.
var errAlreadyProtected = errors.New("este projeto já está protegido. Para mudar valores, use Editar valores no projeto")

// taggedProtected: the folder has no .env.enc, but has files with a tag (from
// Enviar): it counts as protected (doc 06 §30.13).
type taggedProtected struct{ tags []string }

func (e taggedProtected) Error() string {
	return fmt.Sprintf("este projeto já está protegido (%s). Para mudar valores, use Editar valores no projeto", strings.Join(e.tags, ", "))
}

func (e taggedProtected) Is(target error) bool { return target == errAlreadyProtected }

// terminal is the sentence of init in the terminal (doc 06 §30.13).
func (e taggedProtected) terminal() string {
	return fmt.Sprintf("este projeto já está protegido (%s). Para usar: envguard run %s -- <comando>", strings.Join(e.tags, ", "), e.tags[0])
}

// protectPlan says what Proteger will do in dir, without changing anything.
// Its errors are whole sentences, for the home's modal.
func (a *App) protectPlan(dir string) (homepage.ProtectPlan, error) {
	plan, err := a.planProtect(dir)
	return plan, sentenceErr(err)
}

func (a *App) planProtect(dir string) (homepage.ProtectPlan, error) {
	dir, err := checkFolder(dir)
	plan := homepage.ProtectPlan{Dir: dir}
	if err != nil {
		return plan, err
	}
	if err := a.filesOnly(dir); err != nil {
		return plan, err
	}
	child, _, _ := a.inFolder(dir)
	existing, encErr := child.resolveEnc(".env.enc")
	hasEnc := encErr == nil
	plainPath := filepath.Join(dir, ".env")
	if data, err := os.ReadFile(plainPath); err == nil {
		f, err := envfile.ParsePlain(data)
		if err != nil {
			return plan, fmt.Errorf("o .env desta pasta não pôde ser lido como .env: %v", err)
		}
		n := len(namesFromVars(f.Vars()))
		if hasEnc {
			where := existing.VaultRel
			if where == "" {
				where = existing.Path
			}
			if vf, ok := a.vaultFileOf(existing.Path); ok {
				where = vf.Name + " · " + vf.Rel // never the vault's folder
			}
			names := namesFromVars(f.Vars())
			if enc, _, err := readEnc(existing.Path); err == nil {
				// The names are not encrypted: the plan says which values
				// of the vault the .env of the folder replaces.
				have := map[string]bool{}
				for _, k := range namesFromVars(enc.Vars()) {
					have[k] = true
				}
				for _, k := range names {
					if have[k] {
						plan.Replaced = append(plan.Replaced, k)
					}
				}
			}
			step := fmt.Sprintf("Juntar %s do .env ao arquivo protegido (%s)", theVars(n), where)
			if r := len(plan.Replaced); r > 0 {
				step += fmt.Sprintf(": %d %s, %d %s", n-r, plural(n-r, "nova", "novas"), r, plural(r, "substituída", "substituídas"))
			}
			plan.Steps = append(plan.Steps, step)
		} else {
			plan.Steps = append(plan.Steps, fmt.Sprintf("Cifrar %s do .env e guardar no cofre", theVars(n)))
		}
		plan.Steps = append(plan.Steps, "Apagar o .env em texto puro desta pasta")
	} else if hasEnc {
		return plan, errAlreadyProtected
	} else if files := child.projectFiles(dir); len(files) > 0 {
		if tags := tagList(files); len(tags) > 0 {
			return plan, taggedProtected{tags: tags}
		}
		return plan, errAlreadyProtected
	} else if tpl := child.findEnvTemplate(); tpl != "" {
		plan.Steps = append(plan.Steps, fmt.Sprintf("Começar a partir do %s (o %s continua como está; troque os valores de exemplo no editor)", tpl, tpl))
	} else {
		return plan, homepage.ErrNoEnv
	}
	if gi, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); !strings.Contains(string(gi), "!.env.enc") {
		plan.Steps = append(plan.Steps, "Fazer o git ignorar o .env (.gitignore)")
	}
	// In the home, git's answers come from the git queue (doc 06 §25.8).
	if hook := hookPathIn(a.gitSource(), dir); hook != "" {
		if _, err := os.Stat(hook); err != nil {
			plan.Steps = append(plan.Steps, "Instalar a verificação antes de cada commit (hook de pre-commit)")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
		// The file of Proteger is .env.enc; its real tag, if it is not the
		// one run uses without a tag (doc 06 §30.7).
		tag := ""
		if hasEnc {
			if enc, _, err := readEnc(existing.Path); err == nil {
				tag = enc.Tag()
			}
		}
		run := strings.TrimSuffix(child.runExample(dir, ".env.enc", tag), " <comando>")
		plan.Hint = "Depois, nos scripts do package.json, use " + run + " antes do comando (por exemplo: " + run + " nest start --watch)."
	}
	return plan, nil
}

// protectInGit is protect run by the git queue (doc 06 §25.8): init asks git
// about the project and installs its hook.
func (a *App) protectInGit(dir string) (string, error) {
	return a.pageGit(func(b *App) (string, error) { return b.protect(dir) })
}

// protect runs init (or encrypt, when the project already has a protected file).
func (a *App) protect(dir string) (string, error) {
	plan, err := a.protectPlan(dir)
	if err != nil {
		return "", err
	}
	child, out, errb := a.inFolder(plan.Dir)
	code := 0
	if _, err := child.resolveEnc(".env.enc"); err == nil {
		code = child.cmdEncrypt([]string{"--yes"})
	} else {
		code = child.cmdInit([]string{"--yes"})
	}
	warn := strings.TrimSpace(errb.String())
	if code != 0 {
		return "", sentenceErr(errors.New(strings.TrimPrefix(warn, "erro: ")))
	}
	// A short box (doc 06 §30.7): "<projeto> protegido", the command to copy
	// with the folder and the file's real tag, and the notes in lines.
	box := homepage.ProtectedBox{Name: child.projectLabel(plan.Dir)}
	tag := ""
	if t, err := child.resolveEnc(".env.enc"); err == nil {
		if enc, _, err := readEnc(t.Path); err == nil {
			tag = enc.Tag()
		}
	}
	box.Command = "cd " + homepage.ShellDir(plan.Dir) + " && " + child.runExample(plan.Dir, ".env.enc", tag)
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "", strings.HasPrefix(line, "Próximo passo:"):
		case strings.HasPrefix(line, "Feito: "):
			// It starts with the project's name, as written: never
			// "Loja-api" for loja-api (achado 5 das telas da rc.11).
			box.Notes = append(box.Notes, withPeriod(strings.TrimPrefix(line, "Feito: ")))
		default:
			box.Notes = append(box.Notes, sentence(strings.TrimPrefix(line, "Atenção: ")))
		}
	}
	// The terminal's "aviso:" lines become lines of the box.
	for _, line := range strings.Split(warn, "\n") {
		if line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "aviso: ")); line != "" {
			box.Notes = append(box.Notes, sentence(line))
		}
	}
	return box.String(), nil
}

// runExample is how to run with the file name of the project in dir (doc 06
// §30.7, R28): without a tag when it is the file run uses without one, else
// with its tag, else with -f. Never a tag the project does not have.
func (a *App) runExample(dir, name, tag string) string {
	if fd := a.folderDefault(dir); (fd.File != nil && fd.File.Name == name) || (fd.File == nil && name == ".env.enc") {
		return "envguard run -- <comando>"
	}
	if tag != "" {
		return "envguard run " + tag + " -- <comando>"
	}
	return "envguard run -f " + homepage.ShellArg(name) + " -- <comando>"
}

// projectLabel is the name of the project in dir: the registry's, else the
// folder's.
func (a *App) projectLabel(dir string) string {
	if lk := a.regFind(dir); lk.Project != nil && lk.Project.Name != "" {
		return lk.Project.Name
	}
	return filepath.Base(dir)
}

// saidErr is an error said as a sentence; errors.Is still finds the cause.
type saidErr struct {
	msg   string
	cause error
}

func (e *saidErr) Error() string { return e.msg }
func (e *saidErr) Unwrap() error { return e.cause }

// sentenceErr makes err a whole sentence: capital letter and final period.
func sentenceErr(err error) error {
	if err == nil {
		return nil
	}
	return &saidErr{sentence(err.Error()), err}
}
