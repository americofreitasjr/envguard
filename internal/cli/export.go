package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/export"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Export operations (doc 01 §10.8).
const (
	opExport    = "export"     // one file, from the editor or a row of the home
	opExportAll = "export_all" // several files, from the home index
)

// exportReleaser always authenticates: the reauthentication window never applies
// to an export.
func (a *App) exportReleaser(cfg keystore.Config, cont release.Continuation) release.Releaser {
	if a.ExportReleaser != nil {
		return a.ExportReleaser(cfg, cont)
	}
	return a.defaultReleaser(cfg, cont)
}

// exportFiles asks for a release of op over files, then serves the export page.
// It blocks until the export ends and returns a short result for the terminal.
// Origins of the requests started on a page, first in "Pedido por".
const (
	originHome   = "EnvGuard"
	originEditor = "editor do EnvGuard"
)

func (a *App) exportFiles(ctx context.Context, op string, files []string, origin string) (string, error) {
	if len(files) == 0 {
		return "", errors.New("nenhum arquivo escolhido")
	}
	path := a.devicePath()
	if path == "" {
		return "", errors.New("não foi possível achar a pasta de configuração deste computador")
	}
	dev, err := keystore.Load(path)
	if err != nil {
		return "", fmt.Errorf("configuração deste computador: %w", err)
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		return "", err
	}

	abs := make([]string, 0, len(files))
	parsed := map[string]*envfile.File{}
	for _, f := range files {
		p, err := filepath.Abs(f)
		if err != nil {
			return "", err
		}
		if _, dup := parsed[p]; dup {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("ler %s: %w", p, err)
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			return "", fmt.Errorf("interpretar %s: %w", p, err)
		}
		if keys := enc.PlainKeys(); len(keys) > 0 {
			return "", fmt.Errorf("%s tem valores sem cifra (%s); proteja de novo no EnvGuard: Segredos → Mais ações → Proteger uma pasta", p, strings.Join(keys, ", "))
		}
		if err := a.checkAccess(dev, p, enc); err != nil {
			return "", err
		}
		abs = append(abs, p)
		parsed[p] = enc
	}

	// In the home, the request's git details never wait for git (see
	// newRequest).
	g := a.reqGit()
	req, err := a.exportRequest(op, abs, g)
	if err != nil {
		return "", err
	}
	if op == opExport {
		// A vault file is named by its project, not by the vault folder
		// (achado 60 da bateria de QA).
		if id, k := a.sshKeyOfFile(abs[0]); k != nil {
			req.SetProjectWith("", "", sshkeys.EncFile(id), g)
			req.Project = "chave SSH " + k.Name
		} else if name, ok := a.organizeName(abs[0]); ok {
			req.SetProjectWith("", "", projects.OrganizeDir+"/"+name, g)
			req.Project = organizeLabel
		} else if vf, ok := a.vaultFileOf(abs[0]); ok {
			projectFile := ""
			if vf.Folder != "" {
				projectFile = filepath.Join(vf.Folder, filepath.FromSlash(vf.Rel))
			}
			req.SetProjectWith(vf.Folder, projectFile, vf.Entry+"/"+vf.Rel, g)
			req.Project = vf.Name
		}
	}
	if origin != "" {
		req.Origin = append([]string{origin}, req.Origin...)
		// Started on a page: the folder of the home's process says nothing
		// about the request; the project's folder, when known, does (novo
		// 28 da terceira rodada de QA).
		req.Cwd = req.ProjectRoot
	}
	// The variables each file inherits go along, unless the person unchecks
	// them on the page (doc 06 §54). An origin with a problem stays out, and
	// the page says so: a copy of the file itself is never refused for it.
	inherits := map[string][]inheritedEnv{}
	var inheritNotes []string
	listed := map[string]bool{}
	for _, p := range abs {
		if _, k := a.sshKeyOfFile(p); k != nil {
			continue
		}
		t, err := a.resolveEnc(p)
		if err != nil {
			continue
		}
		envs, err := a.inheritedFor(t, parsed[p].Tag())
		var refs []request.FileRef
		for i := 0; err == nil && i < len(envs); i++ {
			var ref request.FileRef
			ref, err = a.inheritRef(op, envs[i])
			refs = append(refs, ref)
		}
		if err != nil {
			inheritNotes = append(inheritNotes, sentence(err.Error()))
			continue
		}
		inherits[p] = envs
		for _, ref := range refs {
			if !listed[ref.Path] {
				listed[ref.Path] = true
				req.Inherits = append(req.Inherits, ref)
			}
		}
	}
	hashes := map[string]string{}
	if len(req.Files) > 0 {
		for _, fr := range req.Files {
			hashes[fr.Path] = fr.SHA256
		}
	} else {
		hashes[abs[0]] = req.FileSHA256
	}

	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return "", errors.New("auditoria indisponível")
	}

	var result string
	cont := func(ctx context.Context, g *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
		if g == nil || g.Method == release.MethodConfirm {
			return "", nil, &release.DenyError{Reason: "baixar uma cópia exige autenticação completa"}
		}
		if err := log.Append("approved", req.ID, g.AuditFields()); err != nil {
			return "", nil, errors.New("auditoria indisponível")
		}
		var items []export.Item
		var names, inhNames []string
		for _, p := range abs {
			cur, err := os.ReadFile(p)
			if err != nil || sha256Hex(cur) != hashes[p] {
				return "", nil, &release.DenyError{Reason: "arquivo alterado após a aprovação"}
			}
			kvs, err := openValues(parsed[p], id, a.accessName(p, parsed[p]))
			if err != nil {
				return "", nil, err
			}
			if hasSafeFile(kvs) {
				return "", nil, &release.DenyError{Reason: safeNotEnv}
			}
			for i := range kvs {
				kvs[i].Value = sshkeys.Unmark(kvs[i].Value) // the key itself (doc 06 §41.2)
			}
			inh, err := openInherited(inherits[p], id)
			if err != nil {
				return "", nil, err
			}
			more := inheritedOnly(kvs, inh)
			for _, kv := range more {
				inhNames = append(inhNames, kv.Key)
			}
			items = append(items, export.Item{ZipPath: a.zipPath(p), Source: p, Values: kvs, Inherited: more})
			for _, kv := range kvs {
				names = append(names, kv.Key)
			}
		}
		var from []string
		for _, ref := range req.Inherits {
			from = append(from, envName(ref.Label, ref.Tag))
		}
		var s *export.Session
		s = &export.Session{
			Items:         items,
			InheritedFrom: from,
			Notes:         inheritNotes,
			Single:        op == opExport,
			Back:          a.lend.handed(),
			Done: func(format, filename string) error {
				names := names
				if s.WithInherited {
					names = append(slices.Clone(names), inhNames...)
				}
				if err := log.Append("exported", req.ID, map[string]any{
					"format": format, "filename": filename, "files": abs, "vars": dedupeStrings(names),
				}); err != nil {
					return errors.New("auditoria indisponível")
				}
				result = fmt.Sprintf("%s (%s, %s)", filename, formatLabel(format), count(len(abs), "arquivo", "arquivos"))
				return nil
			},
		}
		return s.Continue(ctx, g, mount, base)
	}

	_, err = a.exportReleaser(dev.Config, cont).Release(ctx, req)
	switch {
	case errors.Is(err, export.ErrCancelled):
		_ = log.Append("cancelled", req.ID, nil)
		return "cópia cancelada; nada foi baixado", nil
	case errors.Is(err, export.ErrExpired):
		_ = log.Append("expired", req.ID, map[string]any{"reason": err.Error()})
		return "", err
	case err != nil:
		a.recordReleaseError(log, req.ID, err)
		return "", err
	}
	if result == "" {
		return "nada foi baixado", nil
	}
	return "cópia baixada: " + result, nil
}

// recordReleaseError writes the audit event for a failed release, like releaseFailed,
// without printing (the caller decides where the message goes).
func (a *App) recordReleaseError(log *audit.Log, reqID string, err error) {
	switch {
	case errors.Is(err, release.ErrExpired):
		_ = log.Append("expired", reqID, map[string]any{"reason": err.Error()})
	case errors.Is(err, release.ErrDenied):
		reason := "negado"
		var de *release.DenyError
		if errors.As(err, &de) {
			reason = de.Reason
		}
		_ = log.Append("denied", reqID, map[string]any{"reason": reason})
		a.lend.noteDenied(reason)
	default:
		_ = log.Append("error", reqID, map[string]any{"error": a.failText(err)})
	}
}

func formatLabel(f string) string {
	if f == export.FormatPlain {
		return "texto puro"
	}
	return "cifrado com senha"
}

// zipPath names a file inside the export: "<project>/<path without .enc>".
// A vault file takes the name of its project.
func (a *App) zipPath(file string) string {
	if name, ok := a.organizeName(file); ok {
		// A file waiting in "Arquivos sem projeto" (doc 06 §33.2): no vault path.
		return organizeLabel + "/" + strings.TrimSuffix(name, ".enc")
	}
	if vf, ok := a.vaultFileOf(file); ok {
		return vf.Name + "/" + strings.TrimSuffix(vf.Rel, ".enc")
	}
	dir := filepath.Dir(file)
	root := a.gitSource().Toplevel(dir) // in the home, the git queue's answer (doc 06 §25.8)
	if root == "" {
		root = dir
	}
	rel := projects.RelPath(root, file)
	return filepath.Base(root) + "/" + strings.TrimSuffix(filepath.ToSlash(rel), ".enc")
}

// organizeLabel names the vault's folder of files without a project.
const organizeLabel = "Arquivos sem projeto"

// organizeName is the name of file when it waits in "Arquivos sem projeto".
func (a *App) organizeName(file string) (string, bool) {
	rel, ok := (&vault.Repo{Dir: a.vaultDir()}).Contains(file)
	if !ok {
		return "", false
	}
	name, ok := strings.CutPrefix(rel, projects.OrganizeDir+"/")
	return name, ok && name != "" && !strings.Contains(name, "/")
}

// vaultFile is a file of the vault seen as a project file.
type vaultFile struct {
	Entry  string // the project's folder in the vault
	Rel    string // path inside the project, forward slashes
	Name   string // the project's name
	Folder string // the project's folder on this computer, if any
	Own    bool   // Folder is only of this file (doc 06 §61); it may be ""
}

// vaultFileOf finds the project of a vault file: by the registry (doc 06
// §24), else by the shape of the entry (local/<nome>, host/dono/repo).
func (a *App) vaultFileOf(file string) (vaultFile, bool) {
	rel, ok := (&vault.Repo{Dir: a.vaultDir()}).Contains(file)
	if !ok {
		return vaultFile{}, false
	}
	return a.vaultFileAt(rel)
}

// vaultFileAt is vaultFileOf for a place already known to be in the vault.
func (a *App) vaultFileAt(rel string) (vaultFile, bool) {
	var vf vaultFile
	var reg *registry.Registry
	if r, err := a.readRegistry(); err == nil {
		reg = r
		for _, p := range reg.Projects {
			if p.Into == "" && vault.ValidEntry(p.Entry) && strings.HasPrefix(rel, p.Entry+"/") && len(p.Entry) > len(vf.Entry) {
				vf.Entry, vf.Name = p.Entry, p.Name
			}
		}
	}
	if vf.Entry == "" {
		parts := strings.Split(rel, "/")
		n := 3
		if parts[0] == "local" {
			n = 2
		}
		if len(parts) <= n {
			return vaultFile{}, false
		}
		vf.Entry = strings.Join(parts[:n], "/")
	}
	vf.Rel = strings.TrimPrefix(rel, vf.Entry+"/")
	if vf.Name == "" {
		vf.Name = path.Base(vf.Entry)
	}
	if s, ok := a.regSigner(); ok && reg != nil {
		if m, err := reg.Mine(s); err == nil && m != nil {
			for folder, id := range m.Folders {
				if _, p := reg.Resolve(id); p != nil && p.Entry == vf.Entry && (vf.Folder == "" || folder < vf.Folder) {
					vf.Folder = folder // the same folder every time
				}
			}
			if id := reg.ByEntry(vf.Entry); id != "" {
				if own, ok := reg.FileFolder(m, id, vf.Rel); ok {
					vf.Folder, vf.Own = own, true
				}
			}
		}
	}
	if vf.Folder == "" && !vf.Own {
		if f, ok := a.loadLinks()[vf.Entry]; ok {
			vf.Folder = f
		}
	}
	return vf, true
}

// pageReq names the files of req by their project (FileRef.Label, B3 do
// manual) and marks a request started on the home (the App of the home sends
// the vault, a.send): "Quem pediu" starts with the home, and the folder the
// home was opened in, which says nothing about the request, leaves the

// exportRequest makes the request of an export: one file, or a batch.
func (a *App) exportRequest(op string, abs []string, g request.Git) (*request.Request, error) {
	if op == opExport {
		if len(abs) != 1 {
			return nil, errors.New("a cópia de um arquivo é de um arquivo só")
		}
		req, err := request.NewWith(op, abs[0], nil, g)
		if err != nil {
			return nil, fmt.Errorf("preparar pedido: %w", err)
		}
		return req, nil
	}
	req, err := request.NewBatchWith(op, abs, nil, g)
	if err != nil {
		return nil, fmt.Errorf("preparar pedido: %w", err)
	}
	a.labelFiles(req)
	return req, nil
}

// details (reteste da terceira rodada de QA, item 5).
func (a *App) pageReq(req *request.Request, err error) (*request.Request, error) {
	if err != nil || req == nil {
		return req, err
	}
	a.labelFiles(req)
	if a.send == nil {
		return req, nil
	}
	for _, o := range req.Origin {
		if o == originHome || o == originEditor {
			return req, nil
		}
	}
	req.Origin = append([]string{originHome}, req.Origin...)
	req.Cwd = req.ProjectRoot
	if samePath(req.Cwd, a.vaultDir()) {
		req.Cwd = "" // files of the vault: the vault's folder is not a project
	}
	return req, nil
}

// labelFiles names the files of req by their project (FileRef.Label).
func (a *App) labelFiles(req *request.Request) {
	for i := range req.Files {
		req.Files[i].Label = a.pathLabel(req.Files[i].Path)
	}
}
