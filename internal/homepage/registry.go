package homepage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// maxProjectName is the longest project name Renomear accepts.
const maxProjectName = 80

// Projetos com nome, pastas por máquina e registro no cofre (doc 06 §24):
// the Projetos page groups files by project of the registry; each project
// lists its folders (this machine's first, the others for information).

// RegFolder is one folder of a project.
type RegFolder struct {
	Machine string // name of the machine
	Path    string
	Mine    bool // a folder of this machine: it can be removed
	Own     bool // only of some files of the project (doc 06 §61)
}

// RegProject is one project of the registry.
type RegProject struct {
	ID, Name, Entry string
	Default         string
	Folders         []RegFolder
	Machines        int       // machines with a folder
	Here            bool      // this machine has a folder
	Inherits        bool      // it inherits variables from other projects (doc 06 §54)
	Keys            []string  // SSH keys attached, by id (doc 06 §59)
	Slug            string    // the name in envguard run, "" when it cannot be used
	Files           []RegFile // the ones with an application or a folder of their own (doc 06 §61)
	Safe            []string  // secure files attached, by id (doc 06 §62)
	Unsigned        bool      // the project's signature does not check: warn
	// Effective is the file envguard run uses without a tag: the marked
	// default, else the project's .env.enc, else none. Filled by the page
	// for the Juntar modal, as the CLI decides it (achados 1 e 3 da quarta
	// rodada de QA).
	Effective string
}

// MigrateRow is one project the migration will write (doc 06 §24.8).
type MigrateRow struct {
	Entry    string
	Name     string
	Folders  []string // folders of this machine
	Defaults []string // defaults marked in those folders; more than one: choose
	Default  string
	Exists   bool // the project is already in the registry (another machine)
}

// MigratePlan is the conference screen of the migration.
type MigratePlan struct {
	Rows []MigrateRow
}

// RegView is what the registry says, for the pages.
type RegView struct {
	Projects []RegProject
	Tampered bool // this machine's section was changed outside EnvGuard
	Migrate  *MigratePlan
	Unread   string // why the projects could not be read: never shown as if there were none
}

// regView reads the registry callback, or nothing.
func (s *Server) regView() RegView {
	if s.Registry == nil {
		return RegView{}
	}
	return s.Registry()
}

func (s *Server) regProject(id string) *RegProject {
	v := s.regView()
	for i := range v.Projects {
		if v.Projects[i].ID == id {
			return &v.Projects[i]
		}
	}
	return nil
}

// reopenKey marks, in the request, the modal a failed action reopens: the
// error shows inside it, with what was typed, instead of closing it.
type reopenKey struct{}

// regAction is action for the modals of a project (Renomear, Juntar,
// Adicionar pasta): an error reopens the modal (see fillRegistryModals).
func (s *Server) regAction(host, base, modal string, fn func(r *http.Request) (string, error)) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		msg, err := fn(r)
		if err != nil && err != errNotFound {
			*r = *r.WithContext(context.WithValue(r.Context(), reopenKey{}, modal))
		}
		return msg, err
	})
}

// fillRegistryModals reopens the modal of a failed project action.
func (s *Server) fillRegistryModals(d *pageData, r *http.Request) {
	modal, _ := r.Context().Value(reopenKey{}).(string)
	if modal == "" || r.Method != http.MethodPost {
		return
	}
	id := r.PostFormValue("projeto")
	switch modal {
	case "renomear":
		if p := s.regProject(id); p != nil {
			typed := *p
			typed.Name = r.PostFormValue("nome")
			d.Rename = &typed
		}
	case "juntar":
		if p := s.regProject(id); p != nil {
			d.setJoin(p, s.regView().Projects)
		}
	case "herdar":
		d.Herdar = s.inheritModal(id, inheritChoice(r))
	case "pasta":
		d.Picker = s.buildPicker(url.Values{"escolher": {"projeto"}, "projeto": {id}, "em": {r.PostFormValue("pasta")}})
	}
}

// checkProjectName refuses the name of project id ("" for a new one) when it
// is too long or already another project's.
func (s *Server) checkProjectName(id, name string) error {
	// A longer name is refused with the reason; the field has no maxlength,
	// which would cut a pasted name without a word (achados novo 7 e 9 da
	// quarta rodada de QA).
	if n := utf8.RuneCountInString(name); n > maxProjectName {
		return fmt.Errorf("o nome pode ter até %d caracteres; este tem %d", maxProjectName, n)
	}
	// Ligar and Conferir choose the project by name: two with the same name
	// could not be told apart.
	for _, p := range s.regView().Projects {
		if p.ID != id && strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return errors.New("já existe um projeto chamado " + p.Name + "; escolha outro nome")
		}
	}
	return nil
}

func (s *Server) renameProject(host, base string) http.HandlerFunc {
	return s.regAction(host, base, "renomear", func(r *http.Request) (string, error) {
		if s.RenameProject == nil || !s.status().Configured {
			return "", errNotFound
		}
		id := r.PostFormValue("projeto")
		if s.regProject(id) == nil {
			return "", errors.New("projeto fora da lista")
		}
		name := strings.TrimSpace(r.PostFormValue("nome"))
		if err := s.checkProjectName(id, name); err != nil {
			return "", err
		}
		// The same name again (a second click, a form sent twice) changes
		// nothing: never "X agora se chama X" (achado 15 da quarta rodada).
		if p := s.regProject(id); p != nil && p.Name == name {
			return "O projeto já se chama " + name + ".", nil
		}
		return s.RenameProject(id, name)
	})
}

func (s *Server) joinProject(host, base string) http.HandlerFunc {
	return s.regAction(host, base, "juntar", func(r *http.Request) (string, error) {
		if s.JoinProject == nil || !s.status().Configured {
			return "", errNotFound
		}
		into, from := r.PostFormValue("projeto"), r.PostFormValue("outro")
		if s.regProject(into) == nil || s.regProject(from) == nil {
			return "", errors.New("escolha o projeto na lista")
		}
		if into == from {
			return "", errors.New("escolha outro projeto")
		}
		// The CLI's message already says which default stayed (one project
		// has one default, doc 06 §24.5); the page adds nothing, so that the
		// two never disagree (achados 1 e 3 da quarta rodada de QA).
		return s.JoinProject(into, from)
	})
}

// setJoin opens the Juntar modal for p, with the default each project uses
// now: the marked one, else its .env.enc listed on the page.
func (d *pageData) setJoin(p *RegProject, all []RegProject) {
	enc := map[string]bool{}
	for _, g := range d.AllGroups {
		if g.Project == nil {
			continue
		}
		for _, rw := range g.Rows {
			if rw.Base == ".env.enc" && !rw.Missing {
				enc[g.Project.ID] = true
			}
		}
	}
	effective := func(p RegProject) RegProject {
		p.Effective = p.Default
		if p.Effective == "" && enc[p.ID] {
			p.Effective = ".env.enc"
		}
		return p
	}
	j := effective(*p)
	d.Join, d.JoinOthers = &j, nil
	for _, o := range all {
		if o.ID != p.ID {
			d.JoinOthers = append(d.JoinOthers, effective(o))
		}
	}
}

func (s *Server) addFolder(host, base string) http.HandlerFunc {
	return s.regAction(host, base, "pasta", func(r *http.Request) (string, error) {
		if s.AddFolder == nil || !s.status().Configured {
			return "", errNotFound
		}
		id := r.PostFormValue("projeto")
		if s.regProject(id) == nil {
			return "", errors.New("projeto fora da lista")
		}
		dir, err := pickerDir(r.PostFormValue("pasta"))
		if err != nil {
			return "", err
		}
		if err := pickerSafe(dir); err != nil {
			return "", err
		}
		if tooWide(dir) {
			return "", errTooWide
		}
		if names := s.folderContains(dir, id); len(names) > 0 {
			return "", errContains(dir, names)
		}
		// A folder of another project changes hands only when the picker's
		// confirmation, which names that project, was sent (doc 06 §24.6).
		if owner, name := s.folderOwner(dir, id); owner != "" && r.PostFormValue("tirar") != owner {
			return "", errors.New(dir + " já é uma pasta de " + name + ". Para trocá-la de projeto, confirme abaixo.")
		}
		return s.AddFolder(id, dir)
	})
}

func (s *Server) removeFolder(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if s.RemoveFolder == nil || !s.status().Configured {
			return "", errNotFound
		}
		dir := r.PostFormValue("pasta")
		found := false
		for _, p := range s.regView().Projects {
			for _, f := range p.Folders {
				found = found || (f.Mine && f.Path == dir)
			}
		}
		if !found {
			return "", errors.New("pasta fora da lista")
		}
		return s.RemoveFolder(dir)
	})
}

func (s *Server) migrate(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		v := s.regView()
		if s.Migrate == nil || v.Migrate == nil || !s.status().Configured {
			return "", errNotFound
		}
		choice := map[string]string{}
		for _, row := range v.Migrate.Rows {
			if len(row.Defaults) > 1 {
				c := r.PostFormValue("padrao:" + row.Entry)
				ok := false
				for _, d := range row.Defaults {
					ok = ok || d == c
				}
				if !ok {
					return "", errors.New("escolha o ambiente padrão de " + row.Name)
				}
				choice[row.Entry] = c
			}
		}
		return s.Migrate(choice)
	})
}

func (s *Server) resign(host, base string) http.HandlerFunc {
	return s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.Resign == nil || !s.regView().Tampered {
			return "", errNotFound
		}
		// Inside the lock of the home, in its window (doc 06 §29.2, §29.3).
		return s.lend(r.Context(), w, base, projectsPage(r), "A aprovação abriu numa nova janela. Depois de aprovar, as pastas deste computador voltam a valer.", opKind{what: "gravar de novo as pastas deste computador"}, s.Resign)
	})
}
