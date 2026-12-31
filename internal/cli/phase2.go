package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/editor"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// runReleaser is the releaser for run: the click alone inside the
// reauthentication window, the configured method otherwise.
func (a *App) runReleaser(cfg keystore.Config) release.Releaser {
	if c := a.confirmReleaser(cfg, nil); c != nil {
		return c
	}
	return a.releaser(cfg)
}

// releaser always authenticates (login or code); used by recipients and config.
func (a *App) releaser(cfg keystore.Config) release.Releaser {
	if a.Releaser != nil {
		return a.Releaser(cfg)
	}
	return a.defaultReleaser(cfg, nil)
}

func (a *App) editReleaser(cfg keystore.Config, cont release.Continuation) release.Releaser {
	if c := a.confirmReleaser(cfg, cont); c != nil {
		return c
	}
	return a.fullEditReleaser(cfg, cont)
}

// fullEditReleaser always authenticates, also inside the window without
// reauthentication.
func (a *App) fullEditReleaser(cfg keystore.Config, cont release.Continuation) release.Releaser {
	if a.EditReleaser != nil {
		return a.EditReleaser(cfg, cont)
	}
	return a.defaultReleaser(cfg, cont)
}

// defaultReleaser picks the approval method configured on this device: a
// passkey, when there is one (doc 06 §21), with the code or the login as the
// alternative; otherwise the code or the login.
func (a *App) defaultReleaser(cfg keystore.Config, cont release.Continuation) release.Releaser {
	if p := a.passkeyReleaser(cfg, cont); p != nil {
		return p
	}
	return a.baseReleaser(cfg, cont, false)
}

// lastTOTPStep reads the highest authenticator time step already used to approve,
// from the audit log, so each code works only once. No other state is kept.
func (a *App) lastTOTPStep() int64 {
	events, err := audit.ReadAll(a.auditPath())
	if err != nil {
		return 0
	}
	var last int64
	for _, ev := range events {
		if ev.Type != "approved" || ev.Fields["method"] != keystore.MethodTOTP {
			continue
		}
		if v, ok := ev.Fields["totp_step"].(float64); ok && int64(v) > last {
			last = int64(v)
		}
	}
	return last
}

// releaseFailed records and reports a failed release; returns the exit code.
func (a *App) releaseFailed(log *audit.Log, reqID string, err error) int {
	stderr := a.stderr()
	switch {
	case errors.Is(err, release.ErrExpired), errors.Is(err, editor.ErrExpired):
		_ = log.Append("expired", reqID, map[string]any{"reason": err.Error()})
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 3
	case errors.Is(err, release.ErrDenied):
		reason := "negado"
		var de *release.DenyError
		if errors.As(err, &de) {
			reason = de.Reason
		}
		_ = log.Append("denied", reqID, map[string]any{"reason": reason})
		a.lend.noteDenied(reason)
		fmt.Fprintln(stderr, deniedLine(reason))
		return 3
	default:
		text := a.failText(err)
		_ = log.Append("error", reqID, map[string]any{"error": text})
		fmt.Fprintf(stderr, "erro: %s\n", text)
		return 1
	}
}

// failText is a failed operation as the audit and the terminal say it: an
// operation cancelled (Cancelar essa operação on the home, or Ctrl+C) is
// written in Portuguese where it happens, never "context canceled".
func (a *App) failText(err error) string {
	if errors.Is(err, context.Canceled) {
		if a.lend != nil {
			return "cancelada no EnvGuard"
		}
		return "cancelada no terminal"
	}
	return err.Error()
}

func auditFailed(w interface{ Write([]byte) (int, error) }, err error) int {
	fmt.Fprintf(w, "erro: não foi possível gravar a auditoria (%v); operação cancelada\n", err)
	return 1
}

// ---------------------------------------------------------------- edit

func (a *App) cmdEdit(args []string) int {
	stderr := a.stderr()
	fset := a.flagSet("edit")
	file := fset.String("f", ".env.enc", "arquivo .env.enc")
	if err := a.parseFlags(fset, args); err != nil {
		return 2
	}
	if fset.NArg() > 1 {
		fmt.Fprintln(stderr, "erro: argumentos em excesso")
		return 2
	}
	if fset.NArg() == 1 {
		if looksLikeTag(fset.Arg(0)) || isProjectRef(fset.Arg(0)) {
			if flagSet(fset, "f") {
				fmt.Fprintln(stderr, "erro: use o ambiente ou -f, não os dois")
				return 2
			}
			if a.loadDevice() == nil {
				return 1
			}
			t, _, err := a.pickNamed(*file, fset.Arg(0), false, "edit")
			if err != nil {
				fmt.Fprintf(stderr, "erro: %v\n", err)
				return 1
			}
			return a.editFile(editPath(t), "")
		}
		*file = fset.Arg(0)
	} else if !flagSet(fset, "f") {
		// Without a tag: the folder's default, else .env.enc (doc 06 §22.2,
		// decision 41: run and edit behave the same).
		t, byDefault, err := a.pickEnc(*file, "", false, "edit")
		if err == nil {
			return a.editWith(editPath(t), "", byDefault, "")
		}
		if hint := a.noDefaultHint("edit"); hint != "" {
			fmt.Fprintf(stderr, "erro: %s\n", hint)
			return 1
		}
		return a.editFile(*file, "")
	}
	if a.loadDevice() == nil {
		return 1
	}
	t, err := a.resolveNamed(*file)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	return a.editFile(editPath(t), "")
}

// editPath is the path to give editFile for t: the place in the project, so the
// vault file keeps its project details on the approval page.
func editPath(t encTarget) string {
	if t.ProjectFile != "" {
		return t.ProjectFile
	}
	return t.Path
}

// editFile runs the edit flow for one file; origin, when set, is shown first in
// the heuristic origin (e.g. originHome).
func (a *App) editFile(path, origin string) int { return a.editWith(path, origin, false, "") }

// editWith is editFile; byDefault says the file is the folder's default,
// chosen by edit without a tag (doc 06 §22.4). key, when set, is the variable
// the editor opens at (doc 06 §27.4): a name, passed by the process.
func (a *App) editWith(path, origin string, byDefault bool, key string) int {
	// Editar em… and an export from the editor write while this editor does.
	mu, b := new(sync.Mutex), *a
	b.Stdout, b.Stderr = &lockedWriter{mu, a.stdout()}, &lockedWriter{mu, a.stderr()}
	return b.editLocked(path, origin, byDefault, key)
}

// lockedWriter lets two operations of the same App write to w.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (a *App) editLocked(path, origin string, byDefault bool, key string) int {
	stderr, stdout := a.stderr(), a.stdout()
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	target, err := a.resolveEnc(path)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if target.Twin != "" {
		fmt.Fprintf(stderr, "aviso: %s\n", twinWarning(target))
	}
	// Doc 05 §5: bring the vault up to date first, so the edit starts from the
	// latest version.
	if target.InVault && !a.pullBeforeEdit(dev) {
		return 1
	}
	file := &target.Path
	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s\n", readErr(*file, err))
		return 1
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", *file, err)
		return 1
	}
	if keys := enc.PlainKeys(); len(keys) > 0 {
		fmt.Fprintf(stderr, "erro: %s contém valores sem cifra (%s); proteja de novo no EnvGuard: Segredos → Mais ações → Proteger uma pasta\n", *file, strings.Join(keys, ", "))
		return 1
	}
	if err := a.checkAccess(dev, *file, enc); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	recips, err := a.recipientsOf(dev, enc.Recipients)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s: %v\n", a.fileLabel(target, ""), err)
		return 1
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		fmt.Fprintf(stderr, "erro ao carregar identidade: %v\n", err)
		return 1
	}
	req, err := a.newRequest("edit", target, nil)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao preparar pedido: %v\n", err)
		return 1
	}
	if origin == "" {
		a.markDefault(req, target, byDefault)
	}
	// What the file inherits is shown too, read only (doc 06 §54). A problem
	// there never keeps the person from editing the file itself.
	envs, inheritErr := a.addInherited(req, target)
	if inheritErr != nil {
		envs, req.Inherits, req.InheritNew, req.InheritLost = nil, nil, nil, nil
	}
	if origin != "" {
		req.Origin = append([]string{origin}, req.Origin...)
		req.Cwd = req.ProjectRoot // the home's own folder says nothing here
	}
	absFile, _ := filepath.Abs(*file)
	ctx, stop := signal.NotifyContext(a.baseCtx(), os.Interrupt)
	defer stop()
	var exports sync.WaitGroup
	var exportBusy atomic.Bool
	defer exports.Wait() // an export opened from the editor finishes before we exit
	if req.FileSHA256 != sha256Hex(data) {
		fmt.Fprintln(stderr, "erro: o arquivo mudou enquanto o pedido era preparado; tente de novo")
		return 1
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}

	var changes editor.Changes
	saved := false
	cont := func(ctx context.Context, g *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
		if err := log.Append("approved", req.ID, g.AuditFields()); err != nil {
			return "", nil, errors.New("auditoria indisponível")
		}
		cur, err := os.ReadFile(*file)
		if err != nil || sha256Hex(cur) != req.FileSHA256 {
			return "", nil, &release.DenyError{Reason: "arquivo alterado após a aprovação"}
		}
		kvs, err := openValues(enc, id, a.accessName(*file, enc))
		if err != nil {
			return "", nil, err
		}
		if why := notEnv(kvs); why != "" {
			return "", nil, &release.DenyError{Reason: why}
		}
		values := make(map[string]string, len(kvs))
		for _, kv := range kvs {
			values[kv.Key] = kv.Value
		}
		inh, err := openInherited(envs, id)
		if err != nil {
			return "", nil, err
		}
		// Editar em…: the origin opens in another window, with its own
		// approval, while this editor stays open.
		openOrigin := func(e inheritedEnv, key string) error {
			if !exportBusy.CompareAndSwap(false, true) {
				return errors.New("já existe outro pedido aberto por este editor; termine ou feche o outro antes")
			}
			exports.Add(1)
			own := *a
			own.lend = nil
			go func() {
				defer exports.Done()
				defer exportBusy.Store(false)
				own.editWith(e.Path, originEditor, false, key)
			}()
			return nil
		}
		var inherited []editor.Inherited
		for _, kv := range inh {
			inherited = append(inherited, editor.Inherited{Key: kv.Key, Value: kv.Value, From: kv.From.Label(),
				Open: func() error { return openOrigin(kv.From, kv.Key) }})
		}
		note := ""
		if inheritErr != nil {
			note = sentence(inheritErr.Error())
		}
		s := &editor.Session{
			Inherited: inherited, InheritNote: note,
			Export: func() error {
				if !exportBusy.CompareAndSwap(false, true) {
					return errors.New("já existe outro pedido aberto por este editor; termine ou feche o outro antes")
				}
				exports.Add(1)
				// The export of the editor opens in a new window, even when
				// the editor is in the home's window (doc 06 §27.3).
				own := *a
				own.lend = nil
				go func() {
					defer exports.Done()
					defer exportBusy.Store(false)
					msg, err := own.exportFiles(ctx, opExport, []string{absFile}, originEditor)
					if err != nil {
						fmt.Fprintf(stderr, "cópia dos segredos: %v\n", err)
						return
					}
					fmt.Fprintf(stderr, "EnvGuard: %s\n", msg)
				}()
				return nil
			},
			FileLabel: filepath.Base(*file),
			Project:   editProject(req.Project, target),
			Key:       key,
			Back:      a.lend.handed(),
			// The home's notice of the open operation shows when the editor
			// really closes (doc 06 §29.8).
			Deadline: a.lend.setDeadline,
			File:     enc,
			Values:   values,
			Recips:   recips,
			Save: func(newData []byte, ch editor.Changes) error {
				cur, err := os.ReadFile(*file)
				if err != nil || sha256Hex(cur) != req.FileSHA256 {
					return errors.New("o arquivo foi alterado por outro processo durante a edição")
				}
				if err := log.Append("edited", req.ID, map[string]any{
					"added": ch.Added, "changed": ch.Changed, "removed": ch.Removed,
				}); err != nil {
					return errors.New("auditoria indisponível")
				}
				if err := writeFileAtomic(*file, newData, 0o644); err != nil {
					_ = log.Append("error", req.ID, map[string]any{"error": err.Error()})
					return err
				}
				changes, saved = ch, true
				return nil
			},
		}
		return s.Continue(ctx, g, mount, base)
	}

	releaser := a.editReleaser(dev.Config, cont)
	if len(req.InheritNew) > 0 {
		releaser = a.fullEditReleaser(dev.Config, cont) // as in run (doc 06 §54, R57)
	}
	if origin == "" { // from the terminal; the home's own edits do not notify (§19.1)
		releaser = withNotice(releaser, a.approvalNotice(dev.Config, req))
	}
	_, err = releaser.Release(ctx, req)
	if errors.Is(err, editor.ErrCancelled) {
		_ = log.Append("cancelled", req.ID, nil)
		fmt.Fprintln(stdout, "Edição cancelada; nada foi alterado.")
		return 0
	}
	if err != nil {
		return a.releaseFailed(log, req.ID, err)
	}
	if !saved {
		fmt.Fprintln(stdout, "Nenhuma alteração.")
		return 0
	}
	if target.InVault {
		a.commitVault(dev, "edit", *file)
	}
	fmt.Fprintf(stdout, "Salvo %s. Adicionadas: %s. Alteradas: %s. Removidas: %s.\n", a.fileLabel(target, req.Project),
		listOrNone(changes.Added), listOrNone(changes.Changed), listOrNone(changes.Removed))
	a.lend.setResult(savedSentence(editProject(req.Project, target), *file, changes))
	return 0
}

// savedSentence is the home's sentence after a save (doc 06 §31.3): the
// project, the file and the counts; only names and numbers, never values.
func savedSentence(project, file string, ch editor.Changes) string {
	name := strings.TrimSuffix(filepath.Base(file), ".enc")
	where := name
	if project != "" {
		where = project + " (" + name + ")"
	}
	var parts []string
	for _, c := range []struct {
		n         int
		one, many string
	}{
		{len(ch.Changed), "alterada", "alteradas"},
		{len(ch.AddedOnly()), "nova", "novas"},
		{len(ch.Renamed), "renomeada", "renomeadas"},
		{len(ch.RemovedOnly()), "removida", "removidas"},
	} {
		switch {
		case c.n == 1:
			parts = append(parts, "1 "+c.one)
		case c.n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.many))
		}
	}
	counts := ""
	if len(parts) > 0 {
		counts = ": " + strings.Join(parts, ", ")
	}
	return "Salvo em " + where + counts + ". Reinicie o comando para usar os valores novos."
}

// editProject is the project shown in the editor's header (achado 67 da
// bateria de QA): the registry's name, else the project's folder.
func editProject(name string, t encTarget) string {
	if name != "" {
		return name
	}
	if t.ProjectDir != "" {
		return filepath.Base(t.ProjectDir)
	}
	return ""
}

func listOrNone(s []string) string {
	if len(s) == 0 {
		return "nenhuma"
	}
	return strings.Join(s, ", ")
}

// ---------------------------------------------------------------- recipients

func (a *App) cmdRecipients(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(a.stderr(), "erro: uso: envguard recipients list|add|remove")
		return 2
	}
	switch args[0] {
	case "list":
		return a.recipientsList(args[1:])
	case "add", "remove":
		return a.recipientsChange(args[0], args[1:])
	default:
		fmt.Fprintf(a.stderr(), "erro: subcomando desconhecido: %s\n", args[0])
		return 2
	}
}

func (a *App) recipientsList(args []string) int {
	fset := a.flagSet("recipients list")
	file := fset.String("f", ".env.enc", "arquivo .env.enc")
	if err := a.parseFlags(fset, args); err != nil {
		return 2
	}
	if t, err := a.resolveEnc(*file); err == nil {
		*file = t.Path
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro: %s\n", readErr(*file, err))
		return 1
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro ao interpretar %s: %v\n", *file, err)
		return 1
	}
	var self, recovery string
	if dev, err := keystore.Load(a.devicePath()); err == nil {
		self, recovery = dev.Recipient(), dev.Config.RecoveryRecipient
	}
	for _, r := range enc.Recipients {
		label := ""
		switch r {
		case self:
			label = "  (este computador)"
		case recovery:
			label = "  (recuperação)"
		}
		fmt.Fprintf(a.stdout(), "%s%s\n", r, label)
	}
	return 0
}

// findEncFiles walks root for .env.enc and .env.*.enc, skipping heavy or VCS dirs.
func findEncFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", ".venv", "venv", "dist", "build":
				if p != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		n := d.Name()
		if n == ".env.enc" || (strings.HasPrefix(n, ".env.") && strings.HasSuffix(n, ".enc")) {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

func loadIdentityFile(path string) (age.Identity, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ids, err := age.ParseIdentities(f)
	if err != nil {
		return nil, errors.New("arquivo de identidade inválido")
	}
	if len(ids) == 0 {
		return nil, errors.New("nenhuma identidade no arquivo")
	}
	return ids[0], nil
}

// thisComputerMark, after the key in the Argv of recipients-remove, says the
// key is this computer's (the uninstall's "Tirar o acesso deste computador").
const thisComputerMark = "este-computador"

type recipientPlan struct {
	path    string
	data    []byte
	newList []string
}

func (a *App) recipientsChange(action string, args []string) int {
	stderr, stdout := a.stderr(), a.stdout()
	fset := a.flagSet("recipients " + action)
	file := fset.String("f", ".env.enc", "arquivo .env.enc")
	all := fset.String("all", "", "aplica a todos os .env.enc e .env.*.enc sob este diretório")
	wholeVault := fset.Bool("cofre", false, "aplica a todos os arquivos do cofre")
	identity := fset.String("identity", "", "arquivo de identidade age para decifrar (ex.: chave de recuperação)")
	name := fset.String("nome", "", "nome do outro computador, para a aprovação mostrar")
	if err := a.parseFlags(fset, args); err != nil {
		return 2
	}
	// Accept flags both before and after the public key.
	rest := fset.Args()
	if len(rest) == 0 {
		fmt.Fprintf(stderr, "erro: uso: envguard recipients %s <age1...> [-f arquivo | --all diretório] [--identity arquivo]\n", action)
		return 2
	}
	pub := rest[0]
	if err := a.parseFlags(fset, rest[1:]); err != nil {
		return 2
	}
	if fset.NArg() > 0 {
		fmt.Fprintln(stderr, "erro: argumentos em excesso")
		return 2
	}
	if _, err := age.ParseX25519Recipient(pub); err != nil {
		fmt.Fprintln(stderr, "erro: chave pública age inválida")
		return 2
	}

	var files []string
	switch {
	case *wholeVault && *all != "":
		fmt.Fprintln(stderr, "erro: use --cofre ou --all, não os dois")
		return 2
	case *wholeVault:
		repo := &vault.Repo{Dir: a.vaultDir()}
		if !repo.Exists() {
			fmt.Fprintf(stderr, "erro: o cofre não existe em %s\n", repo.Dir)
			return 1
		}
		for _, rel := range repo.Files() {
			files = append(files, filepath.Join(repo.Dir, filepath.FromSlash(rel)))
		}
		if len(files) == 0 {
			fmt.Fprintln(stdout, "O cofre não tem arquivos.")
			return 0
		}
	case *all == "":
		t, err := a.resolveEnc(*file)
		if err != nil {
			fmt.Fprintf(stderr, "erro: %v\n", err)
			return 1
		}
		files = []string{t.Path}
	}
	if *all != "" {
		found, err := findEncFiles(*all)
		if err != nil {
			fmt.Fprintf(stderr, "erro ao procurar arquivos: %v\n", err)
			return 1
		}
		files = found
	}

	var id age.Identity
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	if *wholeVault {
		// Achados 77 e 78 da bateria de QA: the recovery key is not a
		// computer, and a key that already has (or never had) access
		// changes nothing; no approval is asked.
		if dev.Config.RecoveryRecipient == pub && (action == "add" || approvedKey(dev, pub)) {
			fmt.Fprintf(stderr, "erro: %v\n", errRecoveryKey)
			return 1
		}
		if slices.Contains(oldRecoveries(dev), pub) {
			fmt.Fprintf(stderr, "erro: %v\n", errOldRecovery)
			return 1
		}
		switch n := countWith(files, pub); {
		case action == "add" && n == len(files) && approvedKey(dev, pub):
			fmt.Fprintln(stdout, "Essa chave já tem acesso ao cofre; nada foi feito.")
			return 0
		case action == "remove" && n == 0:
			fmt.Fprintln(stderr, "erro: essa chave não tem acesso ao cofre; nada foi feito")
			return 1
		}
	}
	if *identity != "" {
		var err error
		if id, err = loadIdentityFile(*identity); err != nil {
			fmt.Fprintf(stderr, "erro em --identity: %v\n", err)
			return 1
		}
	}
	argv := []string{"recipients", action, pub}
	if action == "remove" && pub == dev.Recipient() {
		// The approval says it is this computer's own key (achado 79 da
		// bateria de QA): Argv[2] stays the key, as the page reads it.
		argv = append(argv, thisComputerMark)
	}
	// Taking out a key nobody approved takes them all out: nothing is
	// encrypted again to another of them (doc 06 §58).
	out := []string{pub}
	acc := &request.Access{}
	if action == "remove" {
		if !approvedKey(dev, pub) {
			for _, k := range a.strangersOf(dev, files) {
				if !slices.Contains(out, k) {
					out = append(out, k)
				}
			}
		}
		acc.Leave = a.holders(dev, out...)
		acc.Stay = a.whoOpens(dev, files, out...)
	} else {
		acc.Add = []request.Holder{{Name: cleanComputerName(*name), Key: pub}}
		acc.Stay = a.whoOpens(dev, files, pub)
		if *identity != "" && pub == dev.Recipient() {
			// A new computer opening the vault with the recovery key knows
			// nobody yet: the approval shows who else stays.
			acc.Stay = append(acc.Stay, a.holders(dev, a.strangersOf(dev, files)...)...)
		}
	}
	if *wholeVault && action == "remove" && pub == dev.Recipient() && a.lastDoor(dev) {
		fmt.Fprintf(stderr, "erro: %v\n", errLastDoor)
		return 1
	}
	var before func() error
	if action == "add" && pub != dev.Recipient() {
		before = func() error {
			openDoor(dev, pub, a.signerSeen(pub), time.Now().UnixMilli())
			return keystore.Update(a.devicePath(), dev)
		}
	}
	code := a.reencrypt(dev, id, "recipients-"+action, argv, files,
		map[string]any{"action": action, "recipient": pub},
		func(cur []string) []string {
			if action == "add" {
				if slices.Contains(cur, pub) {
					return cur
				}
				return append(slices.Clone(cur), pub)
			}
			return slices.DeleteFunc(slices.Clone(cur), func(r string) bool { return slices.Contains(out, r) })
		}, acc, before)
	if code != 0 || pub == dev.Recipient() {
		return code
	}
	now := time.Now().UnixMilli()
	switch {
	case action == "add":
		openDoor(dev, pub, a.signerSeen(pub), now) // also when no file needed it
	case *wholeVault:
		for _, k := range out {
			closeDoor(dev, k, now)
		}
	default:
		return 0 // out of some files only: it still opens the others
	}
	if err := a.saveDoors(dev, out...); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	return 0
}

// reencrypt changes the keys of files with one approval: edit gives the new key
// list for each file (the same list means nothing to do). id decrypts; nil means
// this computer's key. Everything is re-encrypted in memory before writing.
// acc is what the approval shows about who opens them: with the keys approved
// before, the only ones that may be in the new lists (doc 06 §58). before, when
// given, saves the keys that come in, after the approval and before any file
// changes: if the computer stops in between, a file never has a key this
// computer does not know. An error puts the configuration back.
func (a *App) reencrypt(dev *keystore.Device, id age.Identity, op string, argv, files []string, auditFields map[string]any, edit func([]string) []string, acc *request.Access, before func() error) int {
	granted := acc.Granted()
	stderr, stdout := a.stderr(), a.stdout()
	var plans []recipientPlan
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintf(stderr, "erro: %s\n", readErr(p, err))
			return 1
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", p, err)
			return 1
		}
		newList := edit(enc.Recipients)
		if slices.Equal(newList, enc.Recipients) && !slices.ContainsFunc(granted, func(k string) bool { return slices.Contains(newList, k) && !approvedKey(dev, k) }) {
			fmt.Fprintf(stdout, "%s: nada a fazer\n", p)
			continue
		}
		if err := a.checkDoors(dev, newList, granted...); err != nil {
			fmt.Fprintf(stderr, "erro: %s: %v\n", a.labelOf(p), err)
			return 1
		}
		if len(newList) == 0 {
			fmt.Fprintf(stderr, "erro: %s ficaria sem nenhuma chave com acesso\n", p)
			return 1
		}
		plans = append(plans, recipientPlan{path: p, data: data, newList: newList})
	}
	if len(plans) == 0 {
		fmt.Fprintln(stdout, "Nenhum arquivo para alterar.")
		return 0
	}
	if id == nil {
		x, err := dev.AgeIdentity()
		if err != nil {
			fmt.Fprintf(stderr, "erro ao carregar identidade: %v\n", err)
			return 1
		}
		id = x
	}

	paths := make([]string, len(plans))
	for i, pl := range plans {
		paths[i] = pl.path
	}
	req, err := a.pageReq(request.NewBatchWith(op, paths, argv, a.reqGit()))
	if err != nil {
		fmt.Fprintf(stderr, "erro ao preparar pedido: %v\n", err)
		return 1
	}
	req.Access = acc
	for i, ref := range req.Files {
		if ref.SHA256 != sha256Hex(plans[i].data) {
			fmt.Fprintln(stderr, "erro: um arquivo mudou enquanto o pedido era preparado; tente de novo")
			return 1
		}
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	ctx, stop := signal.NotifyContext(a.baseCtx(), os.Interrupt)
	defer stop()
	grant, err := a.releaser(dev.Config).Release(ctx, req)
	if err != nil {
		return a.releaseFailed(log, req.ID, err)
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}

	outputs := make([][]byte, len(plans))
	for i, pl := range plans {
		cur, err := os.ReadFile(pl.path)
		if err != nil || sha256Hex(cur) != req.Files[i].SHA256 {
			_ = log.Append("denied", req.ID, map[string]any{"reason": "arquivo alterado após a aprovação", "file": pl.path})
			fmt.Fprintln(stderr, deniedLine(pl.path+" foi alterado após a aprovação"))
			return 3
		}
		enc, err := envfile.ParseEnc(cur)
		if err != nil {
			fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", pl.path, err)
			return 1
		}
		if err := a.reencryptTo(dev, enc, id, pl.newList, granted...); err != nil {
			_ = log.Append("error", req.ID, map[string]any{"error": "não foi possível decifrar", "file": pl.path})
			why := ""
			if s := (*strangeKeys)(nil); errors.As(err, &s) {
				why = " (" + s.Error() + ")"
			}
			fmt.Fprintf(stderr, "erro: não foi possível decifrar %s com esta chave%s; nada foi gravado\n", pl.path, why)
			return 1
		}
		if err := opensNow(dev, enc); err != nil {
			_ = log.Append("error", req.ID, map[string]any{"error": "o resultado não abre neste computador", "file": pl.path})
			fmt.Fprintf(stderr, "erro: %s não abriria neste computador; nada foi gravado\n", a.labelOf(pl.path))
			return 1
		}
		outputs[i] = enc.MarshalEnc()
	}
	fields := map[string]any{"files": paths}
	for k, v := range auditFields {
		fields[k] = v
	}
	if err := log.Append("reencrypted", req.ID, fields); err != nil {
		return auditFailed(stderr, err)
	}
	was := *dev
	was.Doors = slices.Clone(dev.Doors)
	if before != nil {
		if err := before(); err != nil {
			*dev = was
			fmt.Fprintf(stderr, "erro: %v; nada foi gravado\n", err)
			return 1
		}
	}
	originals := make([][]byte, len(plans))
	for i, pl := range plans {
		originals[i] = pl.data
	}
	if err := writeAll(paths, originals, outputs); err != nil {
		if before != nil {
			*dev = was
			_ = keystore.Update(a.devicePath(), dev)
		}
		_ = log.Append("error", req.ID, map[string]any{"error": err.Error(), "files": paths})
		fmt.Fprintf(stderr, "erro ao gravar: %v\n", err)
		return 1
	}
	for _, pl := range plans {
		label := pl.path
		if l := a.pathLabel(pl.path); l != "" {
			label = l // never the vault's folder (B6 do manual)
		}
		fmt.Fprintf(stdout, "%s: acesso atualizado (%s)\n", label, count(len(pl.newList), "chave com acesso", "chaves com acesso"))
	}
	a.commitVault(dev, op, paths...)
	return 0
}

// ---------------------------------------------------------------- recovery

func (a *App) cmdRecovery(args []string) int {
	stderr, stdout := a.stderr(), a.stdout()
	if len(args) == 0 || args[0] != "create" {
		fmt.Fprintln(stderr, "erro: uso: envguard recovery create --out <arquivo>")
		return 2
	}
	fset := a.flagSet("recovery create")
	out := fset.String("out", "", "onde gravar a chave de recuperação (leve para fora da máquina depois)")
	force := fset.Bool("force", false, "substitui a chave de recuperação já registrada neste computador")
	if err := a.parseFlags(fset, args[1:]); err != nil {
		return 2
	}
	if *out == "" || fset.NArg() > 0 {
		fmt.Fprintln(stderr, "erro: uso: envguard recovery create --out <arquivo>")
		return 2
	}
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	if dev.Annex != nil {
		fmt.Fprintf(stderr, "erro: %v\n", errOnWindows)
		return 1
	}
	if dev.Config.RecoveryRecipient != "" && !*force {
		fmt.Fprintf(stderr, "erro: este computador já tem chave de recuperação (%s); use --force para substituir\n", dev.Config.RecoveryRecipient)
		return 1
	}
	// The key made here opens everything protected from now on: without the
	// approval, any program of this computer could make one for itself (doc
	// 06 §58).
	var pub string
	if code := a.approveRecovery(dev, func() (err error) {
		pub, err = a.writeRecovery(dev, *out)
		return err
	}); code != 0 {
		return code
	}
	fmt.Fprintf(stdout, "Chave de recuperação gravada em %s\n", *out)
	fmt.Fprintf(stdout, "Chave pública de recuperação: %s\n", pub)
	fmt.Fprintln(stdout, "Novos `envguard init` já incluem essa chave. Para projetos existentes:")
	fmt.Fprintf(stdout, "  envguard recipients add %s --all <diretório dos projetos>\n", pub)
	fmt.Fprintln(stderr, "aviso: leve o arquivo para fora da máquina e apague-o daqui; enquanto estiver no disco, o agente pode lê-lo")
	return 0
}

// writeRecovery creates a new recovery identity, writes it to path (0600, never
// overwriting) and records its public key on the device.
func (a *App) writeRecovery(dev *keystore.Device, path string) (string, error) {
	pub, err := writeRecoveryFile(path)
	if err != nil {
		return "", err
	}
	dev.Config.RecoveryRecipient, dev.Config.RecoveryFile = pub, path
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("atualizar a configuração deste computador: %w", err)
	}
	_ = audit.Open(a.auditPath()).Append("recovery_created", "", map[string]any{"recipient": pub})
	return pub, nil
}

// writeRecoveryFile creates a new recovery identity in path (0600, never over an
// existing file) and returns its public key. The device is not changed.
func writeRecoveryFile(path string) (string, error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", err
	}
	pub := id.Recipient().String()
	content := []byte("# EnvGuard — chave de RECUPERAÇÃO.\n" +
		"# Guarde fora desta máquina (papel ou cofre) e apague este arquivo daqui.\n" +
		"# public key: " + pub + "\n" + id.String() + "\n")
	defer wipeBytes(content)
	if err := writeKeyFile(path, content); err != nil {
		return "", err
	}
	if !recoveryKeyOf(path, pub) {
		os.Remove(path)
		return "", fmt.Errorf("a chave gravada em %s não foi lida de volta; escolha outro lugar", path)
	}
	return pub, nil
}

// ---------------------------------------------------------------- eventlog

func (a *App) cmdEventlog(args []string) int {
	if len(args) != 1 || args[0] != "install" {
		fmt.Fprintln(a.stderr(), "erro: uso: envguard eventlog install (como administrador, no Windows)")
		return 2
	}
	if !audit.EventLogSupported {
		fmt.Fprintln(a.stderr(), "erro: o Event Log só existe no Windows")
		return 1
	}
	if err := audit.InstallEventSource(); err != nil {
		fmt.Fprintf(a.stderr(), "erro ao registrar a fonte %q (execute como administrador): %v\n", audit.EventSource, err)
		return 1
	}
	fmt.Fprintf(a.stdout(), "Fonte %q registrada. Cada evento da auditoria também irá para o log Application.\n", audit.EventSource)
	return 0
}
