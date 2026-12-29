package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/registry"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/sshkeys"
	"github.com/americofreitasjr/envguard/internal/vault"
	"golang.org/x/crypto/ssh"
)

// Chaves SSH (doc 06 §41): the keys and the servers in the vault, and
// envguard ssh. The screens are in sshhome.go.

const sshWhere = "EnvGuard → Segredos → Chaves SSH"

// sshNotEnv refuses an SSH key as a variable of a command or in the editor
// (§41.2): it only signs, through the agent.
const sshNotEnv = "este arquivo guarda uma chave SSH, que nunca vai para um comando nem para o editor; use envguard ssh"

// notEnv says why the values of a file are never variables; "" when they are.
func notEnv(kvs []envfile.KV) string {
	switch {
	case hasSSHKey(kvs):
		return sshNotEnv
	case hasSafeFile(kvs):
		return safeNotEnv
	}
	return ""
}

func hasSSHKey(kvs []envfile.KV) bool {
	for _, kv := range kvs {
		if sshkeys.IsSecret(kv.Value) {
			return true
		}
	}
	return false
}

// sshKeyOfFile is the SSH key stored in file, a file of the vault.
func (a *App) sshKeyOfFile(file string) (string, *sshkeys.Key) {
	rel, ok := (&vault.Repo{Dir: a.vaultDir()}).Contains(file)
	if !ok || !sshkeys.InDir(rel) {
		return "", nil
	}
	id := strings.TrimSuffix(strings.TrimPrefix(rel, sshkeys.Dir+"/"), ".env.enc")
	st, err := sshkeys.Load(a.vaultDir())
	if err != nil {
		return "", nil
	}
	return id, st.Keys[id]
}

// sshStore is the store of the vault and this computer's signer.
func (a *App) sshStore() (*sshkeys.Store, registry.Signer, error) {
	me, ok := a.regSigner()
	if !ok {
		return nil, me, a.signerError()
	}
	st, err := sshkeys.Load(a.vaultDir())
	return st, me, err
}

// sshUpdate changes ssh.json and commits it with files (relative to the
// vault). The signatures of what change did not touch stay as they were.
func (a *App) sshUpdate(dev *keystore.Device, msg string, files []string, change func(*sshkeys.Store, registry.Signer) error) error {
	repo := a.vaultRepo(dev)
	if err := a.ensureVault(repo); err != nil {
		return err
	}
	unlock := a.lockVault()
	st, me, err := a.sshStore()
	if err == nil {
		err = change(st, me)
	}
	var data []byte
	if err == nil {
		data, err = st.Marshal()
	}
	if err == nil {
		if err = writeFileAtomic(filepath.Join(repo.Dir, sshkeys.File), data, 0o644); err != nil {
			err = fmt.Errorf("não foi possível gravar no cofre: %v", err)
		}
	}
	unlock()
	if err != nil {
		return err
	}
	a.commitRels(repo, msg, append([]string{sshkeys.File}, files...))
	return nil
}

// sshServer is a server ready to connect: checked signatures, key and
// identity.
type sshServer struct {
	ID     string
	Server sshkeys.Server
	Key    sshkeys.Key
	Host   ssh.PublicKey
	From   string       // recorded by another computer, not yet approved here
	Via    []*sshServer // the servers in the way, the first one first (§63)
}

func (v *sshServer) target() sshkeys.Target {
	return sshkeys.Target{Addr: v.Server.Addr, Port: v.Server.Port, User: v.Server.User, Host: v.Host}
}

func (v *sshServer) info() *request.SSH {
	return &request.SSH{Server: v.Server.Name, User: v.Server.User, Addr: v.Server.Addr, Port: v.Server.Port,
		HostKey: ssh.FingerprintSHA256(v.Host), Key: v.Key.Name, KeyFP: sshkeys.Fingerprint(v.Key.Public), From: v.From, Via: sshHops(v.Via)}
}

func sshHops(via []*sshServer) []request.SSHHop {
	var out []request.SSHHop
	for _, h := range via {
		out = append(out, request.SSHHop{Server: h.Server.Name, User: h.Server.User, Addr: h.Server.Addr, Port: h.Server.Port,
			HostKey: ssh.FingerprintSHA256(h.Host), Key: h.Key.Name, KeyFP: sshkeys.Fingerprint(h.Key.Public)})
	}
	return out
}

// sshResolve reads a server by id, with the ones in its way, and refuses one
// nobody signed (R45).
func (a *App) sshResolve(st *sshkeys.Store, me registry.Signer, id string) (*sshServer, error) {
	v, err := a.sshResolveOne(st, me, id)
	if err != nil {
		return nil, err
	}
	route, err := st.Route(id)
	if err != nil {
		return nil, err
	}
	for _, hid := range route {
		h, err := a.sshResolveOne(st, me, hid)
		if err != nil {
			return nil, fmt.Errorf("no caminho de %s: %w", v.Server.Name, err)
		}
		if v.From == "" {
			v.From = h.From
		}
		v.Via = append(v.Via, h)
	}
	return v, nil
}

func (a *App) sshResolveOne(st *sshkeys.Store, me registry.Signer, id string) (*sshServer, error) {
	v := st.Servers[id]
	if v == nil {
		return nil, errors.New("este servidor não está mais na lista")
	}
	k := st.Keys[v.Key]
	if k == nil {
		return nil, fmt.Errorf("a chave de %s não está no cofre; escolha outra em %s", v.Name, sshWhere)
	}
	vt, by := st.ServerTrust(id, me)
	kt, kby := st.KeyTrust(v.Key, me)
	if vt == sshkeys.Untrusted || kt == sshkeys.Untrusted {
		return nil, fmt.Errorf("os dados de %s foram alterados fora do EnvGuard; nada foi conectado. Exclua e cadastre de novo em %s", v.Name, sshWhere)
	}
	if err := sshkeys.CheckServer(v); err != nil {
		return nil, err
	}
	host, err := sshkeys.ParsePublic(v.HostKey)
	if err != nil {
		return nil, fmt.Errorf("a identificação salva de %s é inválida; confira em %s", v.Name, sshWhere)
	}
	if _, err := sshkeys.ParsePublic(k.Public); err != nil {
		return nil, fmt.Errorf("a chave %s é inválida", k.Name)
	}
	out := &sshServer{ID: id, Server: *v, Key: *k, Host: host}
	if vt == sshkeys.Foreign {
		out.From = a.computerName(by)
	} else if kt == sshkeys.Foreign {
		out.From = a.computerName(kby)
	}
	return out, nil
}

// computerName names another computer of the vault.
func (a *App) computerName(recipient string) string {
	if n := registry.CleanName(loadComputerNames(a.vaultDir())[recipient]); n != "" {
		return n
	}
	if len(recipient) > 6 {
		return "chave que termina em " + recipient[len(recipient)-6:]
	}
	return "sem nome"
}

// errHostChanged stops before the approval (T249).
func errHostChanged(name string) error {
	return fmt.Errorf("a identificação de %s mudou desde que ele foi cadastrado; nada foi pedido nem enviado. Se o servidor foi reinstalado, confira em %s → Conferir a identificação", name, sshWhere)
}

// sshCheckHost compares the server's identity now with the saved one. Behind
// others, only the first can be asked before the approval: sshReach checks
// the rest.
func (a *App) sshCheckHost(ctx context.Context, v *sshServer) error {
	if len(v.Via) > 0 {
		v = v.Via[0]
	}
	now, err := sshkeys.ProbeType(ctx, v.Server.Addr, v.Server.Port, v.Host)
	if err != nil {
		return err
	}
	if sshkeys.PublicLine(now) != sshkeys.PublicLine(v.Host) {
		return errHostChanged(v.Server.Name)
	}
	return nil
}

// sshEnc is the encrypted file of a key, checked to open on this computer.
func (a *App) sshEnc(dev *keystore.Device, id, name string) (string, error) {
	file := filepath.Join(a.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id)))
	if _, err := os.Stat(file); err != nil {
		return "", fmt.Errorf("a chave %s não está no cofre deste computador; sincronize em EnvGuard → Cofre", name)
	}
	if !hasRecipient(file, dev.Recipient()) {
		return "", fmt.Errorf("este computador ainda não abre a chave %s; no computador que a guardou, use EnvGuard → Cofre → Dar acesso a outro computador", name)
	}
	return file, nil
}

// sshFiles are the encrypted files a connection needs: file, of the key that
// enters v, and the ones of the servers in the way.
func (a *App) sshFiles(dev *keystore.Device, v *sshServer, file string) ([]string, error) {
	var files []string
	if file != "" {
		files = append(files, file)
	}
	for _, h := range v.Via {
		f, err := a.sshEnc(dev, h.Server.Key, h.Key.Name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(files, f) {
			files = append(files, f)
		}
	}
	return files, nil
}

// sshOpenOf is sshOpenKey with the hash the request has for file.
func (a *App) sshOpenOf(dev *keystore.Device, req *request.Request, file, public string) (*sshkeys.Private, error) {
	for _, f := range req.Files {
		if f.Path == file {
			return a.sshOpenKey(dev, file, f.SHA256, public)
		}
	}
	return nil, errors.New("a chave não está no pedido aprovado; nada foi usado")
}

// sshPath enters the servers in the way of v, after the approval; nil when
// there are none. The caller closes it.
func (a *App) sshPath(ctx context.Context, dev *keystore.Device, req *request.Request, via []*sshServer) (*sshkeys.Path, error) {
	var hops []sshkeys.Hop
	for _, h := range via {
		file, err := a.sshEnc(dev, h.Server.Key, h.Key.Name)
		var key *sshkeys.Private
		if err == nil {
			key, err = a.sshOpenOf(dev, req, file, h.Key.Public)
		}
		if err != nil {
			for _, x := range hops {
				x.Key.Wipe()
			}
			return nil, err
		}
		hops = append(hops, sshkeys.Hop{Name: h.Server.Name, Target: h.target(), Key: key})
	}
	return sshkeys.OpenPath(ctx, hops)
}

// sshReach is sshPath, and the identity of v seen from the end of it.
func (a *App) sshReach(ctx context.Context, dev *keystore.Device, req *request.Request, v *sshServer) (*sshkeys.Path, error) {
	path, err := a.sshPath(ctx, dev, req, v.Via)
	if err != nil || path == nil {
		return path, err
	}
	now, err := sshkeys.ProbeThrough(ctx, path, v.Server.Addr, v.Server.Port, v.Host)
	if err == nil && sshkeys.PublicLine(now) != sshkeys.PublicLine(v.Host) {
		err = errHostChanged(v.Server.Name)
	}
	if err != nil {
		path.Close()
		return nil, err
	}
	return path, nil
}

// sshOptions are the options of v a connection uses now, and the ports left
// out because something on this computer already has them (§63.3).
func sshOptions(v *sshServer) (o sshkeys.Options, busy []string) {
	o = v.Server.Options
	o.Forwards = nil
	for _, f := range v.Server.Forwards {
		if sshkeys.PortFree(f.Local) {
			o.Forwards = append(o.Forwards, f)
		} else {
			busy = append(busy, strconv.Itoa(f.Local))
		}
	}
	if o.Socks != 0 && !sshkeys.PortFree(o.Socks) {
		busy, o.Socks = append(busy, strconv.Itoa(o.Socks)), 0
	}
	return o, busy
}

// portsBusy says that ports are taken: "a porta 5433 já está em uso…".
func portsBusy(ports []string) string {
	if len(ports) == 1 {
		return "a porta " + ports[0] + " já está em uso neste computador"
	}
	return "as portas " + strings.Join(ports[:len(ports)-1], ", ") + " e " + ports[len(ports)-1] + " já estão em uso neste computador"
}

// sshOpenKey decrypts a key after the approval: the file is the one of the
// request and the pair of the public key shown.
func (a *App) sshOpenKey(dev *keystore.Device, file, sha, public string) (*sshkeys.Private, error) {
	data, err := os.ReadFile(file)
	if err != nil || sha256Hex(data) != sha {
		return nil, errors.New("a chave mudou depois da aprovação; nada foi usado")
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		return nil, errors.New("o arquivo desta chave no cofre está corrompido")
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		return nil, err
	}
	kvs, err := enc.DecryptAll(id)
	if err != nil {
		return nil, errors.New("não foi possível abrir a chave neste computador")
	}
	return sshkeys.Open(kvs, public)
}

// sshRequest is the request of an SSH operation over the files of keys.
func (a *App) sshRequest(op string, files, argv []string, info *request.SSH) (*request.Request, error) {
	var req *request.Request
	var err error
	if len(files) == 0 {
		req, err = request.NewNoFile(op, argv)
	} else {
		req, err = request.NewBatchWith(op, files, argv, a.reqGit())
	}
	if req, err = a.pageReq(req, err); err != nil {
		return nil, fmt.Errorf("erro ao preparar pedido: %v", err)
	}
	// The vault's git says nothing about this request.
	req.File, req.FileSHA256 = "", ""
	req.ProjectRoot, req.GitRemote, req.GitHead, req.GitDirty, req.DirtyFiles = "", "", "", false, nil
	req.ChangedVars, req.EncUncommitted, req.PlainEnvPresent, req.Tag = nil, false, false, ""
	req.SSH = info
	return req, nil
}

// sshAudit writes an event of the SSH keys.
func (a *App) sshAudit(reqID, action string, fields map[string]any) error {
	f := map[string]any{"action": action}
	for k, v := range fields {
		f[k] = v
	}
	if err := audit.Open(a.auditPath()).Append("ssh", reqID, f); err != nil {
		return fmt.Errorf("não foi possível gravar a auditoria (%v)", err)
	}
	return nil
}

func sshSummary(f map[string]any) string {
	name := func(k string) string { s, _ := f[k].(string); return s }
	srv, key := name("server"), name("ssh_key")
	switch f["action"] {
	case "ssh_created":
		return "chave criada: " + key
	case "ssh_brought":
		return "chave trazida: " + key
	case "ssh_deleted":
		return "chave excluída: " + key
	case "ssh_file_deleted":
		return "arquivo da chave apagado: " + key
	case "ssh_server":
		return "servidor cadastrado: " + srv
	case "ssh_server_removed":
		return "servidor removido: " + srv
	case "ssh_tested":
		if f["ok"] == true {
			return "conexão testada: " + srv
		}
		return "teste que não conectou: " + srv
	case "ssh_installed":
		return "chave " + key + " instalada em " + srv
	case "ssh_old_removed":
		return "chave " + name("old_key") + " tirada de " + srv
	case "ssh_host":
		return "nova identificação aceita: " + srv
	}
	return ""
}

// sshAdopt records this computer's signature after an approval here (T250).
func (a *App) sshAdopt(dev *keystore.Device, v *sshServer) {
	for _, h := range v.Via {
		a.sshAdoptOne(dev, h)
	}
	a.sshAdoptOne(dev, v)
}

func (a *App) sshAdoptOne(dev *keystore.Device, v *sshServer) {
	if v.From == "" {
		return
	}
	err := a.sshUpdate(dev, "ssh: servidor conferido", nil, func(st *sshkeys.Store, me registry.Signer) error {
		// Only what was approved: the item must still be the same.
		cur, err := a.sshResolveOne(st, me, v.ID)
		if err != nil {
			return err
		}
		if !cur.Server.Same(&v.Server) || cur.Key.Public != v.Key.Public {
			return errors.New("os dados mudaram")
		}
		st.AdoptServer(v.ID, me)
		return nil
	})
	if err != nil {
		fmt.Fprintf(a.stderr(), "aviso: a aprovação deste servidor não ficou gravada neste computador (%v)\n", err)
	}
}

// ---------------------------------------------------------------- envguard ssh

func (a *App) cmdSSH(args []string) int {
	stderr := a.stderr()
	name, command, open, tunnel := "", []string(nil), true, false
	if len(args) > 0 && isTunnelFlag(args[0]) {
		tunnel, args = true, args[1:]
	} else if len(args) == 2 && isTunnelFlag(args[1]) {
		tunnel, args = true, args[:1]
	}
	for i, arg := range args {
		if arg == "--" {
			command, args, open = args[i+1:], args[:i], false
			break
		}
	}
	cmd := instance.Command()
	switch {
	case tunnel && (len(args) != 1 || !open || strings.HasPrefix(args[0], "-")):
		fmt.Fprintf(stderr, "erro: uso: %s ssh --tunel <servidor>, sem comando\n", cmd)
		return 2
	case len(args) > 0 && strings.HasPrefix(args[0], "-"):
		fmt.Fprintf(stderr, "erro: opção desconhecida; uso: %s ssh <servidor> [comando]\n", cmd)
		return 2
	case len(args) > 1 && !open:
		fmt.Fprintf(stderr, "erro: uso: %s ssh <servidor> -- <comando>\n", cmd)
		return 2
	case len(args) > 1:
		// As in ssh: what follows the server is the command. The approval
		// shows it exactly.
		name, command, open = args[0], args[1:], false
	case len(args) == 1:
		name = args[0]
	case !open:
		fmt.Fprintf(stderr, "erro: falta o nome do servidor; uso: %s ssh <servidor> [comando]\n", cmd)
		return 2
	}
	if !open && strings.TrimSpace(sshkeys.CommandLine(command)) == "" {
		fmt.Fprintln(stderr, "erro: nenhum comando após --")
		return 2
	}
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	if name == "" {
		a.vaultNews() // the list is of all computers (doc 06 §64)
	}
	st, me, err := a.sshStore()
	if err == nil && name != "" {
		if id, ferr := st.FindServer(name); ferr == nil && id == "" && a.vaultNews() {
			st, me, err = a.sshStore()
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if name == "" {
		return a.sshList(st, me)
	}
	id, err := st.FindServer(name)
	if err == nil && id == "" {
		err = fmt.Errorf("não há um servidor com o nome %s; veja os nomes com %s ssh ou cadastre em %s", name, cmd, sshWhere)
	}
	var v *sshServer
	if err == nil {
		v, err = a.sshResolve(st, me, id)
	}
	file := ""
	if err == nil {
		file, err = a.sshEnc(dev, v.Server.Key, v.Key.Name)
	}
	var files []string
	if err == nil {
		files, err = a.sshFiles(dev, v, file)
	}
	// The ports open with a session or alone, never with a command.
	var opts sshkeys.Options
	if err == nil {
		var busy []string
		opts, busy = sshOptions(v)
		switch {
		case !open:
			opts.Forwards, opts.Socks = nil, 0
		case tunnel && !v.Server.Tunnels():
			err = fmt.Errorf("%s não tem portas para trazer; escolha em %s → Editar → Mais opções", v.Server.Name, sshWhere)
		case tunnel && len(busy) > 0:
			err = fmt.Errorf("%s, talvez por outra conexão aberta; nada foi pedido", portsBusy(busy))
		case len(busy) > 0:
			fmt.Fprintf(stderr, "EnvGuard: %s; a conexão abre sem %s.\n", portsBusy(busy), map[bool]string{true: "esse túnel", false: "esses túneis"}[len(busy) == 1])
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// Everything that can fail without the key fails before the approval.
	program := ""
	if err == nil {
		program, err = sshkeys.FindSSH(ctx)
	}
	if err == nil {
		err = a.sshCheckHost(ctx, v)
	}
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}

	info := v.info()
	info.Tunnel, info.Socks = tunnel, opts.Socks
	for _, f := range opts.Forwards {
		info.Ports = append(info.Ports, request.SSHPort{Local: f.Local, Dest: f.Dest()})
	}
	argv := []string{"ssh", v.Server.Name}
	if tunnel {
		argv = []string{"ssh", "--tunel", v.Server.Name}
	}
	if !open {
		info.Command = sshkeys.CommandLine(command)
		argv = append(append(argv, "--"), command...)
	}
	req, err := a.sshRequest("ssh", files, argv, info)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	// Always the full authentication: the window without a new code does not
	// count for ssh (decision 94).
	grant, err := withNotice(a.releaser(dev.Config), a.approvalNotice(dev.Config, req)).Release(ctx, req)
	if err != nil {
		return a.releaseFailed(log, req.ID, err)
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	fail := func(err error, code int) int {
		_ = log.Append("error", req.ID, map[string]any{"error": err.Error()})
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return code
	}
	by := ""
	if len(info.Via) > 0 {
		by = ", por " + strings.Join(info.ViaNames(), " e ")
	}
	fmt.Fprintf(stderr, "EnvGuard: aprovado; conectando em %s%s…\n", v.Server.Name, by)
	path, err := a.sshReach(ctx, dev, req, v)
	if err != nil {
		return fail(err, 1)
	}
	defer path.Close()
	key, err := a.sshOpenOf(dev, req, file, v.Key.Public)
	if err != nil {
		return fail(err, 1)
	}
	stop() // from here Ctrl+C belongs to the ssh
	var tunnelsUp atomic.Bool
	s := &sshkeys.Session{
		SSH: program, ID: v.ID, Target: v.target(), Command: command,
		Stdin: a.stdin(), Stdout: a.stdout(), Stderr: stderr, Env: os.Environ(),
		Path: path, Options: opts, TunnelOnly: tunnel,
		Opened: func() {
			tunnelsUp.Store(true)
			fmt.Fprintf(stderr, "EnvGuard: %s em 127.0.0.1: %s. Ctrl+C fecha.\n", map[bool]string{true: "portas abertas", false: "porta aberta"}[info.Many()], info.Locals())
		},
		Started: func(int) error {
			if err := log.Append("executed", req.ID, map[string]any{"argv": argv, "server": v.Server.Name, "ssh_key": v.Key.Name}); err != nil {
				return fmt.Errorf("não foi possível gravar a auditoria (%v); operação cancelada", err)
			}
			return nil
		},
	}
	code, err := s.Run(context.Background(), key)
	switch {
	case errors.Is(err, sshkeys.ErrNotSigned):
		_ = log.Append("exited", req.ID, map[string]any{"code": code, "login": "não pedido"})
		fmt.Fprintf(stderr, "EnvGuard: a conexão com %s não chegou ao login; a chave não foi usada.\n", v.Server.Name)
		return code
	case err != nil:
		return fail(err, max(code, 1))
	}
	fields := map[string]any{"code": code, "server": v.Server.Name}
	reached := code != 255 || tunnelsUp.Load()
	if !reached {
		fmt.Fprintf(stderr, "EnvGuard: se o servidor recusou a chave, instale-a em %s → Instalar no servidor.\n", sshWhere)
	}
	_ = log.Append("exited", req.ID, fields)
	if reached {
		// The connection worked: it counts as Testar a conexão.
		_ = a.sshAudit(req.ID, "ssh_tested", map[string]any{"server": v.Server.Name, "server_id": v.ID, "ssh_key": v.Key.Name, "key_id": v.Server.Key, "public": v.Key.Public, "ok": true})
		a.sshAdopt(dev, v)
	}
	return code
}

// isTunnelFlag accepts the word with and without the accent.
func isTunnelFlag(s string) bool { return s == "--tunel" || s == "--túnel" }

// sshList prints the servers, for envguard ssh without a name.
func (a *App) sshList(st *sshkeys.Store, me registry.Signer) int {
	out := a.stdout()
	ids := st.ServerIDs("")
	if len(ids) == 0 {
		fmt.Fprintf(out, "Nenhum servidor cadastrado. Cadastre em %s (%s).\n", sshWhere, instance.Command())
		return 0
	}
	width := 0
	for _, id := range ids {
		width = max(width, len(st.Servers[id].Name))
	}
	fmt.Fprintf(out, "Servidores (%s ssh <servidor>):\n", instance.Command())
	for _, id := range ids {
		v := st.Servers[id]
		note := ""
		switch t, _ := st.ServerTrust(id, me); t {
		case sshkeys.Untrusted:
			note = "  (alterado fora do EnvGuard: não conecta)"
		case sshkeys.Foreign:
			note = "  (cadastrado em outro computador)"
		}
		port := ""
		if v.Port != 22 {
			port = fmt.Sprintf(":%d", v.Port)
		}
		// The file comes from the repository: no control characters here.
		if via := st.Servers[v.Via]; via != nil {
			note = "  (por " + registry.CleanName(via.Name) + ")" + note
		}
		fmt.Fprintf(out, "  %-*s  %s\n", width, registry.CleanName(v.Name), registry.CleanName(v.User+"@"+v.Addr+port)+note)
	}
	return 0
}

// ---------------------------------------------------------------- keys

// recipientsForNew are the keys that open a new file of the vault.
func recipientsForNew(dev *keystore.Device) []string {
	out := []string{dev.Recipient()}
	if dev.Config.RecoveryRecipient != "" {
		out = append(out, dev.Config.RecoveryRecipient)
	}
	return out
}

// sshAddKey stores a private key, only encrypted, and wipes it.
func (a *App) sshAddKey(p *sshkeys.Private, name string, brought bool) (string, error) {
	defer p.Wipe()
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	if name = registry.CleanName(name); name == "" {
		return "", errors.New("dê um nome para a chave")
	}
	public := p.Public()
	to := a.doorsForNew(dev, recipientsForNew(dev))
	if err := a.checkDoors(dev, to); err != nil {
		return "", err
	}
	data, err := p.Seal(to)
	if err != nil {
		return "", err
	}
	id := registry.NewID()
	file := filepath.Join(a.vaultDir(), filepath.FromSlash(sshkeys.EncFile(id)))
	action := "ssh_created"
	if brought {
		action = "ssh_brought"
	}
	err = a.sshUpdate(dev, "ssh: chave", []string{sshkeys.EncFile(id)}, func(st *sshkeys.Store, me registry.Signer) error {
		for _, k := range st.Keys {
			if k.Public == public {
				return fmt.Errorf("esta chave já está no cofre, com o nome %s", k.Name)
			}
			if strings.EqualFold(k.Name, name) {
				return fmt.Errorf("já existe uma chave com o nome %s", name)
			}
		}
		if err := writeFileAtomic(file, data, 0o644); err != nil {
			return fmt.Errorf("não foi possível gravar no cofre: %v", err)
		}
		if err := a.sshAudit("", action, map[string]any{"ssh_key": name, "key_id": id, "public": public}); err != nil {
			_ = os.Remove(file)
			return fmt.Errorf("%v; nada foi guardado", err)
		}
		st.Keys[id] = &sshkeys.Key{Name: name, Public: public, Brought: brought, Created: time.Now().Format("2006-01-02")}
		st.SignKey(id, me)
		return nil
	})
	return id, err
}

// ---------------------------------------------------------------- history

// sshHistory is what the audit of this computer says of the servers: no new
// state is kept for it.
type sshHistory struct {
	tested  map[string]bool        // public keys that already entered some server
	pending map[string]*sshPending // by server id
	okAt    map[string]string      // server id → public key of the last good test
}

// sshPending is a key change in progress on a server (§41.2.1).
type sshPending struct {
	NewID     string
	OldName   string
	OldPublic string
	Tested    bool // the new key already entered
}

func (a *App) sshHistory() sshHistory {
	h := sshHistory{tested: map[string]bool{}, pending: map[string]*sshPending{}, okAt: map[string]string{}}
	events, err := audit.ReadAll(a.auditPath())
	if err != nil {
		return h
	}
	for _, ev := range events {
		if ev.Type != "ssh" {
			continue
		}
		str := func(k string) string { s, _ := ev.Fields[k].(string); return s }
		id := str("server_id")
		switch str("action") {
		case "ssh_tested":
			if ev.Fields["ok"] == true {
				h.tested[str("public")] = true
				h.okAt[id] = str("public")
				if p := h.pending[id]; p != nil && p.NewID == str("key_id") {
					p.Tested = true
				}
			}
		case "ssh_installed":
			h.pending[id] = &sshPending{NewID: str("key_id"), OldName: str("old_key"), OldPublic: str("old_public")}
		case "ssh_old_removed", "ssh_server_removed":
			delete(h.pending, id)
		}
	}
	return h
}

// localCopies maps a public key to the private key file in ~/.ssh.
func localCopies() (map[string]sshkeys.LocalKey, []sshkeys.LocalKey) {
	list := sshkeys.LocalKeys(sshkeys.UserDir())
	m := map[string]sshkeys.LocalKey{}
	for _, k := range list {
		if k.Public != "" {
			if _, dup := m[k.Public]; !dup {
				m[k.Public] = k
			}
		}
	}
	return m, list
}

// sshDeleteFile deletes the key's file in ~/.ssh, when the person asks: only
// after a connection that worked, and never the key the vault's git uses
// (T252).
func (a *App) sshDeleteFile(keyID string) (string, error) {
	dev, err := a.homeDevice()
	if err != nil {
		return "", err
	}
	st, me, err := a.sshStore()
	if err != nil {
		return "", err
	}
	k := st.Keys[keyID]
	if t, _ := st.KeyTrust(keyID, me); k == nil || t == sshkeys.Untrusted {
		return "", errors.New("esta chave não está mais no cofre")
	}
	if _, err := a.sshEnc(dev, keyID, k.Name); err != nil {
		return "", err
	}
	copies, _ := localCopies()
	local, ok := copies[k.Public]
	if !ok {
		return "", errors.New("não há um arquivo desta chave na pasta .ssh")
	}
	if !a.sshHistory().tested[k.Public] {
		return "", errors.New("teste a conexão com um servidor antes de apagar o arquivo")
	}
	if why, err := a.sshGitUses(dev, local.Path); err != nil {
		return "", errors.New("não deu para confirmar se o cofre usa este arquivo; tente de novo em instantes")
	} else if why != "" {
		return "", errors.New(why)
	}
	if err := a.sshAudit("", "ssh_file_deleted", map[string]any{"ssh_key": k.Name, "key_id": keyID, "filename": local.Name}); err != nil {
		return "", fmt.Errorf("%v; nada foi apagado", err)
	}
	if err := os.Remove(local.Path); err != nil {
		return "", fmt.Errorf("não foi possível apagar %s: %v", local.Name, err)
	}
	return "Arquivo " + local.Name + " apagado. A chave " + k.Name + " continua no cofre. Cópias e backups antigos do arquivo não foram alterados.", nil
}

// sshGitUses says why a key file cannot go: the vault's git may need it
// (§41.7). In doubt, it stays.
func (a *App) sshGitUses(dev *keystore.Device, file string) (string, error) {
	repo := a.vaultRepo(dev)
	if repo.Remote == "" {
		return "", nil
	}
	// The page never waits for git: the git queue asks (doc 06 §25.8).
	return a.pageGit(func(*App) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		address, own := repo.GitAddress(ctx)
		if sshkeys.SSHHost(address) != "" && own || sshkeys.ReadConfig(sshkeys.UserDir()).GitUses(address, file) {
			return "o repositório do cofre é acessado por SSH e pode depender deste arquivo; sem ele, o cofre não sincroniza", nil
		}
		return "", nil
	})
}

// validHostKey reads the identity that came back from the page.
func validHostKey(line string) (ssh.PublicKey, error) {
	k, err := sshkeys.ParsePublic(line)
	if err != nil {
		return nil, errors.New("identificação do servidor inválida")
	}
	return k, nil
}

func sortedNames(st *sshkeys.Store, ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, st.Servers[id].Name)
	}
	sort.Strings(out)
	return out
}

// sshRelease is authorizeRequest for the SSH operations: always the full
// authentication, and the result of fn is what the page says.
func (a *App) sshRelease(req *request.Request, fn func(req *request.Request) (string, error)) int {
	stderr := a.stderr()
	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	grant, err := a.releaser(dev.Config).Release(a.baseCtx(), req)
	if err != nil {
		return a.releaseFailed(log, req.ID, err)
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return auditFailed(stderr, err)
	}
	msg, err := fn(req)
	if err != nil {
		_ = log.Append("error", req.ID, map[string]any{"error": err.Error()})
		return a.sshFail(err)
	}
	fmt.Fprintln(a.stdout(), msg)
	return 0
}
