package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/export"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/safefiles"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Arquivos seguros (doc 06 §62, R63): files of any type in the vault, encrypted
// to every approved key like the others. They never go to a command, to the
// editor or to a page: they are only downloaded, after a full authentication.

// safeNotEnv refuses the content of a secure file as a variable: the file of
// the vault says what it is, wherever it was copied to.
const safeNotEnv = "este arquivo guarda um arquivo seguro, que nunca vai para um comando nem para o editor; baixe em Segredos → Arquivos seguros"

func hasSafeFile(kvs []envfile.KV) bool {
	return slices.ContainsFunc(kvs, func(kv envfile.KV) bool { return safefiles.IsSecret(kv.Value) })
}

// encKeys reads a protected file to see who opens it. Of a secure file, only the
// header: it has no variables here.
func encKeys(file string) (*envfile.File, error) {
	if safefiles.InDir(file) {
		if enc, _, err := safefiles.Head(file); err == nil {
			return enc, nil
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return envfile.ParseEnc(data)
}

// safeActions are what Segredos → Arquivos seguros asks of the program.
func (a *App) safeActions() *homepage.SafeActions {
	return &homepage.SafeActions{
		List:         a.safeList,
		Store:        a.safeStore,
		Attach:       a.safeAttach,
		Rename:       a.safeRename,
		SetProjects:  a.safeProjects,
		ProjectFiles: a.projectSafe,
		Download: func(w *homepage.Window, id string) (string, string, error) {
			got := ""
			msg, err := a.withHomeWindow(w, "", "nada foi baixado", func(b *App) int {
				res, name, err := b.safeDownload(b.baseCtx(), id)
				got = name
				return b.safeEnd(res, err)
			})
			return got, msg, err
		},
		Replace: func(w *homepage.Window, id string, data []byte) (string, error) {
			return a.withHomeWindow(w, "", "nada mudou", func(b *App) int { return b.safeEnd(b.safeReplace(id, data)) })
		},
		Delete: func(w *homepage.Window, id string) (string, error) {
			return a.withHomeWindow(w, "", "nada foi excluído", func(b *App) int { return b.safeEnd(b.safeDelete(id)) })
		},
	}
}

// safeEnd gives the result of an operation to the window that lent itself.
func (a *App) safeEnd(msg string, err error) int {
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro: %v\n", err)
		return 1
	}
	a.lend.setResult(msg)
	return 0
}

// sizeText is a size for people: "4,2 KB".
func sizeText(n int64) string {
	switch {
	case n < 1000:
		return count(int(n), "byte", "bytes")
	case n < 1000<<10:
		return decimal(float64(n)/(1<<10)) + " KB"
	}
	return decimal(float64(n)/(1<<20)) + " MB"
}

func decimal(v float64) string {
	return strings.Replace(strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0"), ".", ",", 1)
}

// sentText is the day a file was sent: the year only when it is not this one.
func sentText(day string, now time.Time) string {
	t, err := time.Parse(time.DateOnly, day)
	switch {
	case err != nil:
		return ""
	case t.Year() == now.Year():
		return t.Format("02/01")
	}
	return t.Format("02/01/2006")
}

func (a *App) safeList() []homepage.SafeFile {
	dev := a.loadDeviceQuiet()
	var out []homepage.SafeFile
	for _, f := range safefiles.List(a.vaultDir()) {
		out = append(out, homepage.SafeFile{
			ID: f.ID, Name: f.Name, Size: sizeText(f.Size), Sent: sentText(f.Sent, time.Now()),
			NoAccess: dev == nil || !slices.Contains(f.Recipients, dev.Recipient()),
		})
	}
	return out
}

func (a *App) safeAudit(reqID, action, id, name string, size int64) error {
	f := map[string]any{"action": action, "safe_id": id, "safe_name": name}
	if size > 0 {
		f["size"] = size
	}
	if err := audit.Open(a.auditPath()).Append("safe", reqID, f); err != nil {
		return fmt.Errorf("não foi possível gravar a auditoria (%v)", err)
	}
	return nil
}

func safeSummary(f map[string]any) string {
	name, _ := f["safe_name"].(string)
	verb := map[string]string{"safe_sent": "enviado", "safe_downloaded": "baixado", "safe_replaced": "substituído", "safe_deleted": "excluído", "safe_renamed": "renomeado", "safe_projects": "projetos mudados"}
	action, _ := f["action"].(string)
	if v := verb[action]; v != "" {
		return v + ": " + name
	}
	return name
}

// freeSafeName is name, or "nome (2).ext" when there is already one.
func freeSafeName(have []safefiles.File, name string) string {
	used := func(n string) bool {
		return slices.ContainsFunc(have, func(f safefiles.File) bool { return strings.EqualFold(f.Name, n) })
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if base == "" {
		base, ext = name, ""
	}
	for i, n := 2, name; ; i++ {
		if !used(n) {
			return n
		}
		n = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

// safeStore encrypts data in memory and keeps it in the vault, without
// approval: it reveals nothing. The caller wipes data.
func (a *App) safeStore(name string, data []byte) (id, kept string, err error) {
	if name = safefiles.CleanName(name); name == "" {
		return "", "", errors.New("o arquivo não tem um nome que possa ser guardado")
	}
	if len(data) == 0 {
		return "", "", errors.New("está vazio")
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", "", err
	}
	recips, to, err := a.newFileKeys(dev)
	if err != nil {
		return "", "", err
	}
	id = registry.NewID()
	name = freeSafeName(safefiles.List(a.vaultDir()), name)
	sealed, err := safefiles.Seal(id, safefiles.Meta{Name: name, Size: int64(len(data)), Sent: time.Now().Format(time.DateOnly)}, data, recips, to)
	if err != nil {
		return "", "", err
	}
	repo := a.vaultRepo(dev)
	if err := a.ensureVault(repo); err != nil {
		return "", "", err
	}
	// The registry goes first: from the first secure file on, a version that
	// does not know them refuses the vault instead of showing them as a project.
	if reg, _, err := a.loadRegistry(); err != nil {
		return "", "", err
	} else if !reg.Safe {
		if err := a.regUpdate(dev, "projetos: arquivo seguro", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
			reg.Safe = true
			return nil, nil
		}); err != nil {
			return "", "", err
		}
	}
	file := filepath.Join(repo.Dir, filepath.FromSlash(safefiles.EncFile(id)))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", "", fmt.Errorf("erro ao criar a pasta no cofre: %v", err)
	}
	if err := writeFileAtomic(file, sealed, 0o644); err != nil {
		return "", "", fmt.Errorf("erro ao gravar no cofre: %v", err)
	}
	if err := a.safeAudit("", "safe_sent", id, name, int64(len(data))); err != nil {
		_ = os.Remove(file)
		return "", "", fmt.Errorf("%v; nada foi guardado", err)
	}
	a.captured(func(sub *App) int { sub.commitVault(dev, "arquivo seguro", file); return 0 })
	return id, name, nil
}

// safeAttach puts files just sent in projects.
func (a *App) safeAttach(ids, projects []string) error {
	return a.regUpdate(nil, "projetos: arquivos seguros", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		for _, p := range projects {
			if pr := reg.Projects[p]; pr == nil || pr.Into != "" {
				return nil, errors.New("projeto fora da lista")
			}
		}
		for _, p := range projects {
			reg.Projects[p].AttachSafe(ids...)
		}
		return projects, nil
	})
}

func (a *App) safeRename(id, name string) (string, error) {
	f, err := safefiles.Load(a.vaultDir(), id)
	if err != nil {
		return "", err
	}
	clean := safefiles.CleanName(name)
	if clean == "" {
		return "", errors.New("escreva o nome do arquivo")
	}
	if clean == f.Name {
		return "", nil
	}
	others := slices.DeleteFunc(safefiles.List(a.vaultDir()), func(x safefiles.File) bool { return x.ID == id })
	if freeSafeName(others, clean) != clean {
		return "", errors.New("já existe um arquivo seguro com este nome")
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return "", errors.New("não foi possível ler o arquivo do cofre")
	}
	out, err := safefiles.Rename(data, clean)
	if err != nil {
		return "", err
	}
	if err := a.safeAudit("", "safe_renamed", id, clean, 0); err != nil {
		return "", err
	}
	if err := writeFileAtomic(f.Path, out, 0o644); err != nil {
		return "", fmt.Errorf("erro ao gravar no cofre: %v", err)
	}
	a.captured(func(sub *App) int { sub.commitVault(dev, "renomear", f.Path); return 0 })
	return f.Name + " agora se chama " + clean + ".", nil
}

// safeProjects makes projects the ones of the file: it only organizes.
func (a *App) safeProjects(id string, projects []string) (string, error) {
	f, err := safefiles.Load(a.vaultDir(), id)
	if err != nil {
		return "", err
	}
	var names []string
	err = a.regUpdate(nil, "projetos: arquivo seguro", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		for _, p := range projects {
			if pr := reg.Projects[p]; pr == nil || pr.Into != "" {
				return nil, errors.New("projeto fora da lista")
			}
		}
		var changed []string
		for pid, p := range reg.Projects {
			had := slices.Contains(p.Safe, id)
			switch want := slices.Contains(projects, pid); {
			case want && !had:
				p.AttachSafe(id)
			case !want && had:
				p.DetachSafe(id)
			}
			if slices.Contains(p.Safe, id) {
				names = append(names, p.Name)
			}
			if slices.Contains(p.Safe, id) != had {
				changed = append(changed, pid)
			}
		}
		return changed, nil
	})
	if err != nil {
		return "", err
	}
	_ = a.safeAudit("", "safe_projects", id, f.Name, 0)
	if len(names) == 0 {
		return f.Name + " ficou sem projeto.", nil
	}
	slices.Sort(names)
	return f.Name + " está em " + strings.Join(names, ", ") + ".", nil
}

// projectSafe attaches files to a project, or takes one out (drop).
func (a *App) projectSafe(id string, add []string, drop string) (string, error) {
	for _, f := range add {
		if _, err := safefiles.Load(a.vaultDir(), f); err != nil {
			return "", err
		}
	}
	name := ""
	err := a.regUpdate(nil, "projetos: arquivos seguros", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
		p := reg.Projects[id]
		if p == nil || p.Into != "" {
			return nil, errors.New("projeto fora da lista")
		}
		name = p.Name
		p.AttachSafe(add...)
		if drop != "" {
			p.DetachSafe(drop)
		}
		return []string{id}, nil
	})
	if err != nil {
		return "", err
	}
	action := "attach_safe"
	if drop != "" {
		action = "detach_safe"
	}
	_ = audit.Open(a.auditPath()).Append("projects", "", map[string]any{"action": action, "project_id": id, "project_name": name})
	if drop != "" {
		return "O arquivo saiu de " + name + ". Ele continua em Arquivos seguros.", nil
	}
	return count(len(add), "arquivo anexado a ", "arquivos anexados a ") + name + ".", nil
}

// safeAsk is the request of an operation on one secure file.
type safeAsk struct {
	file safefiles.File
	dev  *keystore.Device
	req  *request.Request
	log  *audit.Log
}

func (a *App) safeRequest(op, verb, id string) (*safeAsk, error) {
	f, err := safefiles.Load(a.vaultDir(), id)
	if err != nil {
		return nil, err
	}
	dev, err := keystore.Load(a.devicePath())
	if err != nil {
		return nil, fmt.Errorf("configuração deste computador: %w", err)
	}
	req, err := a.pageReq(request.NewBatchWith(op, []string{f.Path}, []string{"arquivo-seguro", verb, f.Name}, a.reqGit()))
	if err != nil {
		return nil, fmt.Errorf("erro ao preparar pedido: %v", err)
	}
	// It is no file of a project: the page names it and says nothing else.
	req.File, req.FileSHA256, req.ChangedVars, req.Vault = "", "", nil, ""
	req.ProjectRoot, req.GitRemote, req.GitHead, req.GitDirty, req.DirtyFiles = "", "", "", false, nil
	req.EncUncommitted, req.PlainEnvPresent = false, false
	req.Files[0].Label = f.Name
	log := audit.Open(a.auditPath())
	fields := req.AuditFields()
	fields["safe_name"], fields["safe_id"] = f.Name, id
	if err := log.Append("requested", req.ID, fields); err != nil {
		return nil, errors.New("auditoria indisponível")
	}
	return &safeAsk{file: f, dev: dev, req: req, log: log}, nil
}

// approved records the approval and gives the file as it was in the request.
func (s *safeAsk) approved(g *release.Grant) ([]byte, error) {
	// Never the window without a new code: what is approved here leaves the
	// vault or is replaced in it.
	if g == nil || g.Method == release.MethodConfirm {
		return nil, &release.DenyError{Reason: "arquivos seguros exigem autenticação completa"}
	}
	if err := s.log.Append("approved", s.req.ID, g.AuditFields()); err != nil {
		return nil, errors.New("auditoria indisponível")
	}
	data, err := os.ReadFile(s.file.Path)
	if err != nil || sha256Hex(data) != s.req.Files[0].SHA256 {
		return nil, &release.DenyError{Reason: "arquivo alterado após a aprovação"}
	}
	return data, nil
}

// safeDownload gives the file to the browser, once, from memory. name is set
// when it was downloaded.
func (a *App) safeDownload(ctx context.Context, id string) (msg, name string, err error) {
	s, err := a.safeRequest("safe-download", "baixar", id)
	if err != nil {
		return "", "", err
	}
	cont := func(ctx context.Context, g *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
		data, err := s.approved(g)
		if err != nil {
			return "", nil, err
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			return "", nil, err
		}
		key, err := s.dev.AgeIdentity()
		if err != nil {
			return "", nil, err
		}
		plain, err := safefiles.Open(enc, id, key)
		if err != nil {
			return "", nil, err
		}
		x := &export.Session{
			File: &export.File{Name: s.file.Name, Size: sizeText(int64(len(plain))), Data: plain},
			Back: a.lend.handed(),
			Done: func(string, string) error {
				if err := a.safeAudit(s.req.ID, "safe_downloaded", id, s.file.Name, int64(len(plain))); err != nil {
					return errors.New("auditoria indisponível")
				}
				name = s.file.Name
				return nil
			},
		}
		return x.Continue(ctx, g, mount, base)
	}
	_, err = a.exportReleaser(s.dev.Config, cont).Release(ctx, s.req)
	switch {
	case errors.Is(err, export.ErrCancelled):
		_ = s.log.Append("cancelled", s.req.ID, nil)
		return "Nada foi baixado.", "", nil
	case errors.Is(err, export.ErrExpired):
		_ = s.log.Append("expired", s.req.ID, map[string]any{"reason": err.Error()})
		return "", "", err
	case err != nil:
		a.recordReleaseError(s.log, s.req.ID, err)
		return "", "", err
	case name == "":
		return "Nada foi baixado.", "", nil
	}
	return name + " baixado.", name, nil
}

// safeReplace changes the content; the name and the projects stay. data is
// encrypted before the question, and wiped.
func (a *App) safeReplace(id string, data []byte) (string, error) {
	defer func() { clear(data) }()
	if len(data) == 0 {
		return "", errors.New("o arquivo escolhido está vazio")
	}
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	f, err := safefiles.Load(a.vaultDir(), id)
	if err != nil {
		return "", err
	}
	recips, to, err := a.newFileKeys(dev)
	if err != nil {
		return "", err
	}
	size := int64(len(data))
	sealed, err := safefiles.Seal(id, safefiles.Meta{Name: f.Name, Size: size, Sent: time.Now().Format(time.DateOnly)}, data, recips, to)
	clear(data)
	if err != nil {
		return "", err
	}
	s, err := a.safeRequest("safe-replace", "substituir", id)
	if err != nil {
		return "", err
	}
	if err := a.safeApprove(s); err != nil {
		return "", err
	}
	// A key closed while the question was open receives nothing.
	now, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	if cur, _, err := a.newFileKeys(now); err != nil {
		return "", err
	} else if !sameSet(cur, recips) {
		return "", errors.New("quem tem acesso ao cofre mudou enquanto você aprovava; envie o arquivo de novo")
	}
	if err := a.safeAudit(s.req.ID, "safe_replaced", id, f.Name, size); err != nil {
		return "", err
	}
	if err := writeFileAtomic(f.Path, sealed, 0o644); err != nil {
		return "", fmt.Errorf("erro ao gravar no cofre: %v", err)
	}
	a.captured(func(sub *App) int { sub.commitVault(now, "substituir", f.Path); return 0 })
	return f.Name + " foi substituído. O anterior fica no histórico do cofre.", nil
}

// safeApprove asks for the full authentication of s and checks the file.
func (a *App) safeApprove(s *safeAsk) error {
	g, err := a.releaser(s.dev.Config).Release(a.baseCtx(), s.req)
	if err == nil {
		_, err = s.approved(g)
	}
	if err != nil {
		a.recordReleaseError(s.log, s.req.ID, err)
	}
	return err
}

func (a *App) safeDelete(id string) (string, error) {
	s, err := a.safeRequest("safe-delete", "excluir", id)
	if err != nil {
		return "", err
	}
	if err := a.safeApprove(s); err != nil {
		return "", err
	}
	if err := a.safeAudit(s.req.ID, "safe_deleted", id, s.file.Name, 0); err != nil {
		return "", err
	}
	if err := os.Remove(s.file.Path); err != nil {
		return "", fmt.Errorf("não foi possível excluir %s", s.file.Name)
	}
	msg := s.file.Name + " foi excluído. As versões anteriores ficam no histórico do cofre."
	rel, _ := (&vault.Repo{Dir: a.vaultDir()}).Contains(s.file.Path)
	a.captured(func(sub *App) int { sub.commitRels(sub.vaultRepo(s.dev), "excluir "+rel, []string{rel}); return 0 })
	if reg, _, err := a.loadRegistry(); err == nil {
		used := false
		for _, p := range reg.Projects {
			used = used || slices.Contains(p.Safe, id)
		}
		if used {
			if err := a.regUpdate(nil, "projetos: arquivo seguro excluído", func(reg *registry.Registry, _ *registry.Machine) ([]string, error) {
				var changed []string
				for pid, p := range reg.Projects {
					if p.DetachSafe(id) {
						changed = append(changed, pid)
					}
				}
				return changed, nil
			}); err != nil {
				msg += " Ele ainda aparece na lista dos projetos: " + err.Error() + "."
			}
		}
	}
	return msg, nil
}
