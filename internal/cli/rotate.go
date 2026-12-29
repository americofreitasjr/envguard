package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/rotate"
)

// Trocar todas as chaves (doc 06 §57, R59): one approval, always with the
// full authentication, opens a page with every variable of the chosen
// projects; the person decides each one, and a new value only reaches the
// projects when its box is marked.
//
// What was decided stays in a file of this computer, encrypted to its key
// and signed by it, until the person ends the list. It is not in the vault:
// versions before this one take a repository with a file they do not know for
// something that is not a vault.

const opRotate = "rotate"

// rotationFile is next to the audit.
func (a *App) rotationFile() string {
	p := a.auditPath()
	if p == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "roteiro-de-troca.json")
}

// rotationDoc is that file: the paths and the numbers are readable, for the
// page that offers to continue; names and values are in Data.
type rotationDoc struct {
	V           int
	Files       []string
	Total, Done int
	Data        []byte // age
	Sig         []byte `json:",omitempty"`
}

func (d rotationDoc) message() []byte {
	d.Sig = nil
	b, _ := json.Marshal(d)
	return append([]byte("envguard roteiro v1\n"), b...)
}

var errRotationOther = errors.New("o roteiro guardado não abre neste computador: a chave do computador mudou ou o arquivo foi alterado fora do EnvGuard. Descarte o roteiro e comece outro")

// readRotation reads the file; nil without one.
func (a *App) readRotation() (*rotationDoc, error) {
	data, err := os.ReadFile(a.rotationFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d rotationDoc
	if json.Unmarshal(data, &d) != nil || d.V != 1 {
		return nil, errRotationOther
	}
	return &d, nil
}

// openRotation opens what d has. A file this computer did not sign is
// refused: another program could put in it a "new" value it knows.
func openRotation(d *rotationDoc, dev *keystore.Device) (*rotate.Plan, error) {
	key, ok := dev.SignPrivate()
	id, err := dev.AgeIdentity()
	if !ok || err != nil || !ed25519.Verify(key.Public().(ed25519.PublicKey), d.message(), d.Sig) {
		return nil, errRotationOther
	}
	r, err := age.Decrypt(bytes.NewReader(d.Data), id)
	if err != nil {
		return nil, errRotationOther
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, errRotationOther
	}
	p := &rotate.Plan{}
	if json.Unmarshal(data, p) != nil {
		return nil, errRotationOther
	}
	return p, nil
}

// saveRotation writes the plan to the key of this computer (and to, when it
// is changing).
func (a *App) saveRotation(dev *keystore.Device, p *rotate.Plan, to ...string) error {
	fail := errors.New("não foi possível guardar o roteiro neste computador; nada mudou")
	key, ok := dev.SignPrivate()
	if !ok {
		return fail
	}
	recips, err := a.recipientsOf(dev, append([]string{dev.Recipient()}, to...), to...)
	if err != nil {
		return fail
	}
	plain, err := json.Marshal(p)
	if err != nil {
		return fail
	}
	defer clear(plain)
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, recips...)
	if err != nil {
		return fail
	}
	if _, err := w.Write(plain); err != nil {
		return fail
	}
	if err := w.Close(); err != nil {
		return fail
	}
	c := p.Counts()
	d := rotationDoc{V: 1, Files: p.Files, Total: c.Total, Done: c.Done, Data: buf.Bytes()}
	d.Sig = ed25519.Sign(key, d.message())
	data, err := json.Marshal(d)
	if err != nil {
		return fail
	}
	if err := writeFileAtomic(a.rotationFile(), data, 0o600); err != nil {
		return fail
	}
	return nil
}

// rekeyRotation lets the key to open the plan too, before this computer
// changes to it (Perdi o celular, doc 06 §46). A plan that does not open is
// left as it is.
func (a *App) rekeyRotation(dev *keystore.Device, to string) {
	if d, err := a.readRotation(); err == nil && d != nil {
		if p, err := openRotation(d, dev); err == nil {
			_ = a.saveRotation(dev, p, to)
		}
	}
}

// rotation is one open page.
type rotation struct {
	a      *App
	dev    *keystore.Device
	id     age.Identity
	log    *audit.Log
	reqID  string
	hashes map[string]string // what each file must be now
}

// rotateFiles asks for the approval over files (or those of the plan already
// open, with none) and serves the page until the person leaves it.
func (a *App) rotateFiles(ctx context.Context, files []string) (string, error) {
	dev, err := keystore.Load(a.devicePath())
	if err != nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if dev.EnsureSignKey() {
		if err := keystore.Update(a.devicePath(), dev); err != nil {
			return "", errors.New("não foi possível gravar a configuração deste computador")
		}
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		return "", err
	}
	unlock, ok, err := audit.TryLockFile(a.rotationFile() + ".aberto")
	if err != nil {
		return "", errors.New("não foi possível abrir o roteiro neste computador")
	}
	if !ok {
		return "", errors.New("o roteiro já está aberto em outra janela")
	}
	defer unlock()
	doc, err := a.readRotation()
	if err != nil {
		return "", err
	}
	if doc != nil {
		if len(files) > 0 {
			return "", errors.New("já existe um roteiro em andamento. Continue ou descarte ele antes de começar outro")
		}
		files = doc.Files
	}
	if len(files) == 0 {
		return "", errors.New("escolha pelo menos um projeto")
	}

	var paths, notes []string
	parsed, sums, envs := map[string]*envfile.File{}, map[string]string{}, map[string]string{}
	add := func(p string) {
		if _, dup := parsed[p]; dup {
			return
		}
		enc, data, err := readEnc(p)
		skip := func(why string) {
			parsed[p] = nil
			project, env := a.rotationPlace(p, "")
			notes = append(notes, fmt.Sprintf("%s ficou de fora: %s. Troque as chaves dele à parte.", envName(project, env), why))
		}
		switch {
		case err != nil:
			skip("o arquivo não foi encontrado ou não abre")
		case len(enc.PlainKeys()) > 0:
			skip("há valores sem cifra; proteja de novo")
		case !slices.Contains(enc.Recipients, dev.Recipient()):
			skip("este computador não tem acesso a ele")
		default:
			parsed[p], sums[p], envs[p] = enc, sha256Hex(data), enc.Tag()
			paths = append(paths, p)
		}
	}
	for _, f := range files {
		p, err := filepath.Abs(f)
		if err != nil {
			return "", err
		}
		if _, k := a.sshKeyOfFile(p); k != nil {
			continue
		}
		add(p)
		// A variable that comes from another project is changed there, so
		// the origin is in the list too.
		if enc := parsed[p]; enc != nil {
			if t, err := a.resolveEnc(p); err == nil {
				from, err := a.inheritedFor(t, enc.Tag())
				if err != nil {
					notes = append(notes, sentence(err.Error()))
				}
				for _, e := range from {
					add(e.Path)
				}
			}
		}
	}
	if len(paths) == 0 {
		return "", errors.New("nenhum dos arquivos escolhidos abre neste computador")
	}
	// Before the values are shown: a new one never goes to a key nobody
	// approved (doc 06 §58).
	for _, p := range paths {
		if err := a.checkDoors(dev, parsed[p].Recipients); err != nil {
			return "", fmt.Errorf("%s: %w", a.pathLabel(p), err)
		}
	}
	req, err := a.pageReq(request.NewBatchWith(opRotate, paths, nil, a.reqGit()))
	if err != nil {
		return "", fmt.Errorf("preparar pedido: %w", err)
	}
	for _, f := range req.Files {
		if f.SHA256 != sums[f.Path] {
			return "", errors.New("um arquivo mudou enquanto o pedido era preparado; tente de novo")
		}
	}
	if !slices.Contains(req.Origin, originHome) {
		req.Origin = append([]string{originHome}, req.Origin...)
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return "", errors.New("auditoria indisponível")
	}

	r := &rotation{a: a, dev: dev, id: id, log: log, reqID: req.ID, hashes: sums}
	result := ""
	var plan *rotate.Plan
	cont := func(ctx context.Context, g *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
		if g == nil || g.Method == release.MethodConfirm {
			return "", nil, &release.DenyError{Reason: "trocar todas as chaves exige autenticação completa"}
		}
		if err := log.Append("approved", req.ID, g.AuditFields()); err != nil {
			return "", nil, errors.New("auditoria indisponível")
		}
		var vars []rotate.Var
		for _, p := range paths {
			if cur, err := os.ReadFile(p); err != nil || sha256Hex(cur) != sums[p] {
				return "", nil, &release.DenyError{Reason: "arquivo alterado após a aprovação"}
			}
			kvs, err := parsed[p].DecryptAll(id)
			if err != nil {
				return "", nil, fmt.Errorf("abrir %s: %w", a.pathLabel(p), err)
			}
			if why := notEnv(kvs); why != "" {
				return "", nil, &release.DenyError{Reason: why}
			}
			for _, kv := range kvs {
				vars = append(vars, rotate.Var{File: p, Key: kv.Key, Value: kv.Value})
			}
		}
		p := &rotate.Plan{}
		if doc != nil {
			var err error
			if p, err = openRotation(doc, dev); err != nil {
				return "", nil, err
			}
		}
		p.Files = files
		for _, it := range p.Update(vars) {
			// The change of this line stopped in the middle: back to the old
			// one everywhere, and the person marks it again.
			if err := r.apply(it, it.Old, "desfeita"); err != nil {
				return "", nil, err
			}
			it.Done = false
		}
		if err := a.saveRotation(dev, p); err != nil {
			return "", nil, err
		}
		plan = p
		heirs := map[string][]string{}
		s := &rotate.Session{
			Plan:  p,
			Notes: notes,
			Where: func(f string) (string, string) { return a.rotationPlace(f, envs[f]) },
			Heirs: func(f string) []string {
				if _, ok := heirs[f]; !ok {
					heirs[f] = a.heirs(f)
				}
				return heirs[f]
			},
			Save: func(p *rotate.Plan) error { return a.saveRotation(dev, p) },
			Apply: func(it *rotate.Item, to string) error {
				what := "trocada"
				if to == it.Old {
					what = "voltou à antiga"
				}
				return r.apply(it, to, what)
			},
			Finish: func(c rotate.Counts, left []string) error {
				how := "concluído"
				if len(left) > 0 {
					how = "encerrado"
				}
				if err := log.Append("rotation", req.ID, map[string]any{"result": how, "rotated_count": c.Changed, "kept_count": c.Kept, "left": left}); err != nil {
					return errors.New("auditoria indisponível")
				}
				if err := os.Remove(a.rotationFile()); err != nil && !os.IsNotExist(err) {
					return errors.New("não foi possível apagar o roteiro deste computador; tente de novo")
				}
				result = "Roteiro " + how + ": " + rotate.Summary(c)
				return nil
			},
			Back:     a.lend.handed(),
			Deadline: a.lend.setDeadline,
		}
		return s.Continue(ctx, g, mount, base)
	}
	_, err = a.exportReleaser(dev.Config, cont).Release(ctx, req)
	switch {
	case plan != nil && result == "" && (err == nil || errors.Is(err, rotate.ErrPaused) || errors.Is(err, context.Canceled)):
		c := plan.Counts()
		return fmt.Sprintf("Roteiro guardado: %d de %d chaves conferidas. Continue quando quiser.", c.Done, c.Total), nil
	case err != nil:
		a.recordReleaseError(log, req.ID, err)
		return "", err
	}
	return result, nil
}

// rotationPlace names a file for the person: project and environment.
func (a *App) rotationPlace(file, env string) (string, string) {
	if name, ok := a.organizeName(file); ok {
		return organizeLabel, strings.TrimSuffix(name, ".enc")
	}
	if env == "" {
		env = strings.TrimSuffix(filepath.Base(file), ".enc")
	}
	if vf, ok := a.vaultFileOf(file); ok {
		return vf.Name, env
	}
	dir := filepath.Dir(file)
	if lk := a.regFind(dir); lk.Project != nil {
		return lk.Project.Name, env
	}
	return filepath.Base(dir), env
}

// apply writes the value to in every file of the item, all or none. Each
// file must be the one approved, or as this page left it.
func (r *rotation) apply(it *rotate.Item, to, what string) error {
	type change struct {
		path          string
		before, after []byte
	}
	defer r.a.lockVault()()
	var list []change
	for _, p := range it.Files {
		name := r.a.pathLabel(p)
		data, err := os.ReadFile(p)
		if err != nil || sha256Hex(data) != r.hashes[p] {
			return fmt.Errorf("%s mudou fora deste roteiro. Nada mudou nos projetos. Clique em Continuar depois e abra o roteiro de novo", name)
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			return fmt.Errorf("não foi possível ler %s; nada mudou nos projetos", name)
		}
		i := slices.IndexFunc(enc.Vars(), func(l envfile.Line) bool { return l.Key == it.Key })
		if i < 0 {
			return fmt.Errorf("%s não tem mais %s; nada mudou nos projetos", name, it.Key)
		}
		now, err := envfile.DecryptValue(enc.Vars()[i].Value, r.id)
		switch {
		case err != nil:
			return fmt.Errorf("não foi possível abrir %s; nada mudou nos projetos", name)
		case now == to:
			continue
		case now != it.Old && now != it.New:
			return fmt.Errorf("%s tem outro valor em %s; nada mudou nos projetos", it.Key, name)
		}
		recips, err := r.a.recipientsOf(r.dev, enc.Recipients)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := enc.Set(it.Key, to, recips); err != nil {
			return fmt.Errorf("não foi possível cifrar %s; nada mudou nos projetos", name)
		}
		list = append(list, change{p, data, enc.MarshalEnc()})
	}
	if len(list) == 0 {
		return nil
	}
	paths := make([]string, len(list))
	for i, c := range list {
		paths[i] = c.path
	}
	if err := r.log.Append("rotated", r.reqID, map[string]any{"vars": []string{it.Key}, "files": paths, "result": what}); err != nil {
		return errors.New("auditoria indisponível; nada mudou nos projetos")
	}
	for i, c := range list {
		if err := rotateWrite(c.path, c.after); err != nil {
			for _, b := range list[:i] {
				_ = writeFileAtomic(b.path, b.before, 0o644)
			}
			_ = r.log.Append("error", r.reqID, map[string]any{"error": err.Error()})
			return fmt.Errorf("não foi possível gravar %s; nada mudou nos projetos", r.a.pathLabel(c.path))
		}
	}
	for _, c := range list {
		r.hashes[c.path] = sha256Hex(c.after)
	}
	r.a.commitVault(r.dev, opRotate, paths...)
	return nil
}

// rotateWrite writes a file of a change; a test makes it fail.
var rotateWrite = func(path string, data []byte) error { return writeFileAtomic(path, data, 0o644) }

// ---------------------------------------------------------------- the home

// rotateFromHome is Começar and Continuar on the home.
func (a *App) rotateFromHome(ctx context.Context, w *homepage.Window, files []string) (string, error) {
	l := &homeLend{win: w}
	b := *a
	b.lend = l
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(w.Context(), cancel)()
	msg, err := b.rotateFiles(ctx, files)
	if r := l.deniedText(); r != "" {
		return r, nil
	}
	if err != nil {
		fmt.Fprintf(a.stderr(), "trocar todas as chaves: %v\n", err)
		return "", err
	}
	fmt.Fprintf(a.stderr(), "EnvGuard: %s\n", msg)
	return msg, nil
}

// dropRotation is Descartar on the home, for a plan that will not go on. It
// reveals nothing and changes no project.
func (a *App) dropRotation() (string, error) {
	unlock, ok, err := audit.TryLockFile(a.rotationFile() + ".aberto")
	if err != nil || !ok {
		return "", errors.New("o roteiro está aberto em outra janela; feche antes")
	}
	defer unlock()
	if err := audit.Open(a.auditPath()).Append("rotation", "", map[string]any{"result": "descartado"}); err != nil {
		return "", errors.New("auditoria indisponível")
	}
	if err := os.Remove(a.rotationFile()); err != nil && !os.IsNotExist(err) {
		return "", errors.New("não foi possível apagar o roteiro deste computador")
	}
	return "Roteiro descartado. O que já tinha sido marcado continua valendo.", nil
}

// rotationShown is how long the page says how the last one ended.
const rotationShown = 7 * 24 * time.Hour

func (a *App) rotationView() homepage.RotationView {
	var v homepage.RotationView
	d, err := a.readRotation()
	if err != nil {
		v.Open, v.Broken = true, true
		return v
	}
	if d != nil {
		v.Open, v.Total, v.Done = true, d.Total, d.Done
		return v
	}
	events, err := audit.ReadAll(a.auditPath())
	if err != nil {
		return v
	}
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Type != "rotation" {
			continue
		}
		if how, _ := ev.Fields["result"].(string); how != "concluído" || time.Since(ev.Time) > rotationShown {
			break
		}
		changed, _ := ev.Fields["rotated_count"].(float64)
		kept, _ := ev.Fields["kept_count"].(float64)
		v.Ended = ev.Time.Local().Format("02/01/2006")
		v.Result = rotate.Summary(rotate.Counts{Changed: int(changed), Kept: int(kept)})
		break
	}
	return v
}
