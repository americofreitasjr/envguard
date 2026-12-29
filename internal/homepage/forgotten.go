package homepage

import (
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/projects"
)

// .env esquecido na pasta do projeto (doc 06 §31.7): the plain .env that
// matters is the one left in a folder of this computer of a project of the
// registry, not one next to the copy in the vault. Only the names of the
// folder are read: no subfolders, no links, no content, no git.

// forgotten is a project with plain .env files in its folders here.
type forgotten struct {
	ID, Name string
	Names    []string // .env, .env.local…: sorted, without repeats
	// EnvDir is the folder with a ".env", which Proteger takes; "" when the
	// files have other names, which go by Adicionar arquivo…
	EnvDir string
}

// plainEnvNames lists the plain .env files of dir: regular files (never a
// link), .env or .env.<algo>, not .enc and not a model.
func plainEnvNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && envfile.IsPlainName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// forgottenEnvs are the projects of the registry with a plain .env in a
// folder of this computer.
func (s *Server) forgottenEnvs() []forgotten {
	var out []forgotten
	for _, p := range s.regView().Projects {
		f := forgotten{ID: p.ID, Name: p.Name}
		seen := map[string]bool{}
		for _, fo := range p.Folders {
			if !fo.Mine {
				continue
			}
			for _, n := range plainEnvNames(fo.Path) {
				if n == ".env" && f.EnvDir == "" && !fo.Own {
					f.EnvDir = fo.Path
				}
				if !seen[n] {
					seen[n] = true
					f.Names = append(f.Names, n)
				}
			}
		}
		if len(f.Names) > 0 {
			sort.Strings(f.Names)
			out = append(out, f)
		}
	}
	return out
}

// Other is the first name that is not ".env": the one to choose in
// Adicionar arquivo…
func (f forgotten) Other() string {
	for _, n := range f.Names {
		if n != ".env" || f.EnvDir == "" {
			return n
		}
	}
	return ""
}

// item is the line of the Início (doc 06 §31.7).
func (f forgotten) item(base string) checkItem {
	it := checkItem{Bad: true, Title: ".env sem proteção em " + f.Name}
	if len(f.Names) == 1 {
		it.Text = "Um agente de IA consegue ler esse arquivo (" + f.Names[0] + ")."
	} else {
		it.Text = "Um agente de IA consegue ler esses arquivos (" + strings.Join(f.Names, ", ") + ")."
	}
	if f.EnvDir != "" {
		// Proteger takes only the .env: the other names go by Adicionar
		// arquivo…
		if o := f.Other(); o != "" {
			it.Text += " Para " + o + ", use Anexar → Enviar outros arquivos no projeto."
		}
		it.Link, it.Label = base+"/projetos?proteger="+url.QueryEscape(f.EnvDir)+"#proteger", "Proteger"
		return it
	}
	it.Text += " Use Enviar arquivos e escolha " + f.Other() + "."
	it.Link, it.Label = base+"/projetos?projeto="+url.QueryEscape(f.ID)+"&enviar_para="+url.QueryEscape(f.ID)+"#enviar", "Enviar arquivos"
	return it
}

// extraWarnings counts the forgotten files that no line of the index shows
// with the ".env em texto puro" badge already (the twin of a vault file):
// they join the count of "Com aviso".
func extraWarnings(fs []forgotten, list []projects.Project, reg []RegProject) int {
	twins := map[string]bool{}
	for _, p := range list {
		if p.PlainEnv && !p.Missing {
			if id := projectOf(reg, toRow(p)); id != "" {
				twins[id+"\n"+strings.TrimSuffix(baseName(p.Rel), ".enc")] = true
			}
		}
	}
	n := 0
	for _, f := range fs {
		for _, name := range f.Names {
			if !twins[f.ID+"\n"+name] {
				n++
			}
		}
	}
	return n
}

func baseName(rel string) string {
	rel = strings.ReplaceAll(rel, `\`, "/")
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[i+1:]
	}
	return rel
}
