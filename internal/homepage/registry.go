package homepage

import (
	"errors"
	"net/http"
	"strings"
)

// Projetos com nome, pastas por máquina e registro no cofre (doc 06 §24):
// the Projetos page groups files by project of the registry; each project
// lists its folders (this machine's first, the others for information).

// RegFolder is one folder of a project.
type RegFolder struct {
	Machine string // name of the machine
	Path    string
	Mine    bool // a folder of this machine: it can be removed
}

// RegProject is one project of the registry.
type RegProject struct {
	ID, Name, Entry string
	Default         string
	Folders         []RegFolder
	Machines        int  // machines with a folder
	Here            bool // this machine has a folder
	Unsigned        bool // the project's signature does not check: warn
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

func (s *Server) renameProject(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if s.RenameProject == nil || !s.status().Configured {
			return "", errNotFound
		}
		id := r.PostFormValue("projeto")
		if s.regProject(id) == nil {
			return "", errors.New("projeto fora da lista")
		}
		return s.RenameProject(id, strings.TrimSpace(r.PostFormValue("nome")))
	})
}

func (s *Server) joinProject(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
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
		return s.JoinProject(into, from)
	})
}

func (s *Server) addFolder(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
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
					return "", errors.New("escolha o padrão de " + row.Name)
				}
				choice[row.Entry] = c
			}
		}
		return s.Migrate(choice)
	})
}

func (s *Server) resign(host, base string) http.HandlerFunc {
	return s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if s.Resign == nil || !s.regView().Tampered {
			return "", errNotFound
		}
		go s.Resign()
		return "A aprovação abriu numa nova janela. Depois de aprovar, as pastas deste computador voltam a valer.", nil
	})
}
