package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
	"github.com/americofreitasjr/envguard/internal/wslside"
)

// WSL as an annex of Windows (doc 06 §44). The Windows side asks one
// approval, installs the same version in the WSL, sends the configuration by
// the standard input and gives the key born there access to the vault. Every
// message is signed with the signing key of the Windows side, which the WSL
// keeps from the first one: after that, only it changes the configuration
// there.

// annexConfig is what goes to the WSL. It has no field for a private key nor
// for the secret of the authenticator app (R50, T260).
type annexConfig struct {
	Method               string           `json:"metodo"`
	Issuer               string           `json:"emissor,omitempty"`
	ClientID             string           `json:"cliente,omitempty"`
	ClientSecret         string           `json:"cliente_app,omitempty"` // of the public desktop client
	AllowedEmails        []string         `json:"contas,omitempty"`
	MaxAuthAgeSec        int              `json:"idade_login,omitempty"`
	AllowMissingAuthTime bool             `json:"sem_auth_time,omitempty"`
	TimeoutSec           int              `json:"tempo,omitempty"`
	ReauthWindowSec      int              `json:"janela,omitempty"`
	RecoveryRecipient    string           `json:"recuperacao,omitempty"`
	VaultRemote          string           `json:"cofre,omitempty"`
	DefaultMethod        string           `json:"padrao,omitempty"`
	PasskeyUser          []byte           `json:"usuario,omitempty"`
	Phones               []keystore.Phone `json:"celulares,omitempty"`
	PhoneRelay           string           `json:"retransmissor,omitempty"`
	Windows              string           `json:"windows,omitempty"` // public key of the Windows side
	// Who the person approved on Windows (doc 06 §58).
	Doors     []keystore.Door `json:"acessos,omitempty"`
	DoorsSeen bool            `json:"acessos_conferidos,omitempty"`
}

func annexConfigOf(dev *keystore.Device) annexConfig {
	c := dev.Config
	x := annexConfig{
		Method: c.Method, MaxAuthAgeSec: c.MaxAuthAgeSec, AllowMissingAuthTime: c.AllowMissingAuthTime, TimeoutSec: c.TimeoutSec,
		ReauthWindowSec: c.ReauthWindowSec, RecoveryRecipient: c.RecoveryRecipient, VaultRemote: c.VaultRemote,
		PasskeyUser: c.PasskeyUser, Phones: c.Phones, PhoneRelay: c.PhoneRelay, Windows: dev.Recipient(),
	}
	if c.RecoveryRecipient != "" && !approvedKey(dev, c.RecoveryRecipient) {
		x.RecoveryRecipient = "" // it waits for the person here
	}
	for _, d := range dev.Doors {
		d.Signer = "" // only Windows learns from the other computers
		x.Doors = append(x.Doors, d)
	}
	if len(dev.WSL) > 1 { // each distribution also trusts the others
		for _, e := range dev.WSL {
			x.Doors = append(x.Doors, keystore.Door{Key: e.Recipient})
		}
	}
	x.DoorsSeen = dev.DoorsSeen
	if c.Method == keystore.MethodOIDC {
		x.Issuer, x.ClientID, x.ClientSecret, x.AllowedEmails = c.Issuer, c.ClientID, c.ClientSecret, c.AllowedEmails
		if c.DefaultMethod == keystore.DefaultPhone || c.DefaultMethod == keystore.DefaultLogin {
			x.DefaultMethod = c.DefaultMethod
		}
		return x
	}
	// The secret of the authenticator app stays: from a file of the WSL, it
	// would approve on Windows too (decision 106). There, the phone approves.
	x.Method, x.DefaultMethod = keystore.MethodPhone, keystore.DefaultPhone
	return x
}

// apply puts x in the configuration c of the WSL.
func (x annexConfig) apply(c *keystore.Config) {
	if !bytes.Equal(c.PasskeyUser, x.PasskeyUser) {
		c.Passkeys, c.PreferredPasskey = nil, nil // registered for another user
	}
	c.Method, c.TOTPSecret = x.Method, ""
	c.Issuer, c.ClientID, c.ClientSecret, c.AllowedEmails = x.Issuer, x.ClientID, x.ClientSecret, x.AllowedEmails
	c.MaxAuthAgeSec, c.AllowMissingAuthTime, c.TimeoutSec = x.MaxAuthAgeSec, x.AllowMissingAuthTime, x.TimeoutSec
	c.ReauthWindowSec, c.RecoveryRecipient, c.VaultRemote = x.ReauthWindowSec, x.RecoveryRecipient, x.VaultRemote
	c.DefaultMethod, c.PasskeyUser, c.Phones, c.PhoneRelay = x.DefaultMethod, x.PasskeyUser, x.Phones, x.PhoneRelay
}

func (x annexConfig) check() error {
	if _, err := age.ParseX25519Recipient(x.Windows); err != nil {
		return errors.New("chave do Windows inválida")
	}
	switch x.Method {
	case keystore.MethodPhone:
	case keystore.MethodOIDC:
		if x.ClientID == "" || x.Issuer == "" || len(x.AllowedEmails) == 0 {
			return errors.New("configuração do login incompleta")
		}
	default:
		return errors.New("método de aprovação inválido")
	}
	return nil
}

const (
	annexApply  = "aplicar"  // creates the key, or changes the configuration
	annexFinish = "concluir" // brings the vault, once the key has access
	annexRemove = "remover"  // Desinstalar on Windows

	annexCommand = "__anexo"
)

// annexMessage goes by the standard input of the EnvGuard of the WSL.
type annexMessage struct {
	Action string `json:"acao"`
	Distro string `json:"distro"`
	Serial int64  `json:"serie"`
	Config string `json:"config,omitempty"` // annexConfig, as it was signed
	All    bool   `json:"tudo,omitempty"`   // annexRemove: also the data
	Revoke bool   `json:"acesso,omitempty"` // annexRemove: also the access
	Key    string `json:"chave"`            // public signing key of the Windows side
	Sig    []byte `json:"assinatura"`
}

func (m *annexMessage) signed() []byte {
	b, _ := json.Marshal([]any{"envguard-anexo-v1", m.Action, m.Distro, m.Serial, m.Config, m.All, m.Revoke})
	return b
}

// annexAnswer is the answer, one line of the standard output.
type annexAnswer struct {
	Recipient string `json:"chave,omitempty"`
	Name      string `json:"nome,omitempty"`
	Version   string `json:"versao,omitempty"`
	Error     string `json:"erro,omitempty"`
}

// ---------------------------------------------------------------- WSL side

// cmdAnnex is `envguard __anexo`, started by the Windows side.
func (a *App) cmdAnnex(args []string) int {
	out := a.stdout()
	b := *a
	b.Stdout = a.stderr() // the standard output is only the answer
	ans, err := b.annexReceive(args)
	if err != nil {
		ans.Error = err.Error()
	}
	line, _ := json.Marshal(ans)
	fmt.Fprintf(out, "%s%s\n", wslside.Mark, line)
	if err != nil {
		return 1
	}
	return 0
}

func (a *App) annexReceive(args []string) (ans annexAnswer, err error) {
	id := a.annexID
	if id == "" {
		id = install.Current().ID
	}
	distro, isWSL := strings.CutPrefix(id, "wsl:")
	if len(args) != 0 || !isWSL {
		return ans, errors.New("comando interno do EnvGuard do Windows")
	}
	data, err := io.ReadAll(io.LimitReader(a.stdin(), 1<<20))
	if err != nil {
		return ans, err
	}
	var m annexMessage
	if json.Unmarshal(data, &m) != nil {
		return ans, errors.New("mensagem inválida")
	}
	key, err := base64.StdEncoding.DecodeString(m.Key)
	if err != nil || len(key) != ed25519.PublicKeySize || m.Distro != distro || !ed25519.Verify(key, m.signed(), m.Sig) {
		return ans, errors.New("mensagem inválida")
	}
	path := a.devicePath()
	dev, err := keystore.Load(path)
	switch {
	case os.IsNotExist(err):
		dev = nil
	case err != nil:
		return ans, err
	}
	known := dev != nil && dev.Annex != nil
	if known && (dev.Annex.Key != m.Key || m.Serial <= dev.Annex.Serial) {
		return ans, errors.New("este WSL segue a configuração de outro EnvGuard do Windows, ou a mensagem é antiga")
	}
	if m.Action != annexApply && !known {
		return ans, errors.New("este WSL ainda não usa a configuração do Windows")
	}
	if known {
		// The message counts once, whatever comes of it.
		dev.Annex.Serial = m.Serial
		if err := keystore.Update(path, dev); err != nil {
			return ans, err
		}
	}
	switch m.Action {
	case annexApply:
		dev, err = a.annexApply(path, dev, known, &m)
	case annexFinish:
		err = a.annexVault(dev)
	case annexRemove:
		err = a.annexUninstall(dev, &m)
	default:
		err = errors.New("mensagem inválida")
	}
	if err != nil {
		return ans, err
	}
	return annexAnswer{Recipient: dev.Recipient(), Name: install.Current().Name(), Version: Version}, nil
}

func (a *App) annexApply(path string, dev *keystore.Device, known bool, m *annexMessage) (*keystore.Device, error) {
	var x annexConfig
	if json.Unmarshal([]byte(m.Config), &x) != nil {
		return nil, errors.New("mensagem inválida")
	}
	if err := x.check(); err != nil {
		return nil, err
	}
	mark := &keystore.Annex{Key: m.Key, Serial: m.Serial, Recipient: x.Windows}
	fields := map[string]any{"wsl_config": "do Windows", "phones": len(x.Phones)}
	if dev == nil {
		if x.Method == keystore.MethodPhone && len(x.Phones) == 0 {
			return nil, errors.New("nenhum celular pareado")
		}
		var cfg keystore.Config
		x.apply(&cfg)
		dev, err := keystore.New(cfg)
		if err != nil {
			return nil, err
		}
		dev.Annex, dev.Doors, dev.DoorsSeen = mark, x.Doors, x.DoorsSeen
		if err := keystore.Save(path, dev); err != nil {
			return nil, err
		}
		_ = audit.Open(a.auditPath()).Append("setup", "", map[string]any{"method": x.Method, "recipient": dev.Recipient(), "wsl_config": "do Windows"})
		return dev, nil
	}
	change := func() map[string]any {
		x.apply(&dev.Config)
		dev.Annex, dev.Doors, dev.DoorsSeen = mark, x.Doors, x.DoorsSeen
		return fields
	}
	if !known {
		// A WSL with a setup of its own changes who approves here only with
		// the approval of the method it has.
		if a.authorizeConfig(dev, []string{"wsl", "seguir", "windows"}, change) != 0 {
			return nil, errors.New("este WSL já tinha configuração própria, e a troca não foi aprovada nele")
		}
		return dev, nil
	}
	change()
	if err := keystore.Update(path, dev); err != nil {
		return nil, err
	}
	_ = audit.Open(a.auditPath()).Append("config", "", fields)
	return dev, nil
}

// annexVault brings the vault, or syncs the one already here.
func (a *App) annexVault(dev *keystore.Device) error {
	repo := a.vaultRepo(dev)
	if repo.Exists() {
		var out bytes.Buffer
		b := *a
		b.Stdout, b.Stderr = &out, &out
		if b.vaultSync(nil) != 0 {
			return errors.New(lastError(out.String(), "o cofre do WSL não sincronizou"))
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*vault.GitTimeout)
	defer cancel()
	return vault.Clone(ctx, dev.Config.VaultRemote, repo.Dir)
}

// annexUninstall is Desinstalar, already approved on Windows: the signed
// message is that approval.
func (a *App) annexUninstall(dev *keystore.Device, m *annexMessage) error {
	if m.Revoke && dev.Config.VaultRemote != "" {
		if err := a.annexVault(dev); err != nil {
			return err
		}
	}
	if a.homePort() > 0 {
		_ = a.closeOpenHome()
	}
	b := *a
	b.Releaser = func(keystore.Config) release.Releaser { return approvedOnWindows{} }
	u := newHomeUninstall(&b)
	if a.annexExe != "" {
		u.exe = func() (string, error) { return a.annexExe, nil }
	}
	err := u.runWith(&b, m.All, m.Revoke)
	if err == nil && strings.Contains(u.finished(), "Não foi possível remover") {
		err = errors.New("parte dos arquivos ficou lá")
	}
	return err
}

type approvedOnWindows struct{}

func (approvedOnWindows) Release(context.Context, *request.Request) (*release.Grant, error) {
	return &release.Grant{Method: "windows", AuthTime: time.Now()}, nil
}

// ---------------------------------------------------------------- Windows side

// annexer is the WSL in the EnvGuard of Windows, shared by the copies of App.
type annexer struct {
	run wslside.Runner

	mu     sync.Mutex // one conversation with the WSL at a time
	st     sync.Mutex
	list   []string
	listed time.Time
	errs   map[string]string
}

// annexOf is the annexer, nil where there is no WSL to look for.
func (a *App) annexOf() *annexer {
	if a.annex != nil {
		return a.annex
	}
	if a.WSLRun == nil && (runtime.GOOS != "windows" || a.HomePort < 0) {
		return nil
	}
	run := a.WSLRun
	if run == nil {
		run = wslside.Run
	}
	a.annex = &annexer{run: run, errs: map[string]string{}}
	return a.annex
}

func (x *annexer) fail(distro string, err error) {
	x.st.Lock()
	defer x.st.Unlock()
	delete(x.errs, distro)
	if err != nil {
		x.errs[distro] = err.Error()
	}
}

func (x *annexer) distros() []string {
	x.st.Lock()
	defer x.st.Unlock()
	if time.Since(x.listed) > time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		x.list, _ = wslside.List(ctx, x.run)
		x.listed = time.Now()
	}
	return x.list
}

func configHash(c annexConfig) string {
	b, _ := json.Marshal(c)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

var releaseRE = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`)

// wslTag is the tag of this version, "" for a build that was not published.
func wslTag() string {
	if !releaseRE.MatchString(Version) {
		return ""
	}
	return "v" + strings.TrimPrefix(Version, "v")
}

func sameVersion(a, b string) bool { return strings.TrimPrefix(a, "v") == strings.TrimPrefix(b, "v") }

// annexPending: the WSL still has another configuration or another version.
func annexPending(dev *keystore.Device, e keystore.WSLAnnex) bool {
	return e.Applied != configHash(annexConfigOf(dev)) || wslTag() != "" && !sameVersion(e.Version, Version)
}

// wslBlocked says what is missing on Windows before using the WSL.
func wslBlocked(c keystore.Config) string {
	switch {
	case c.VaultRemote == "":
		return "Antes, conecte o cofre a um repositório privado: é por ele que o WSL recebe os segredos."
	case c.Method != keystore.MethodOIDC && len(c.Phones) == 0:
		return "Antes, pareie o celular: o app autenticador vale só no Windows, e no WSL quem aprova é o celular."
	}
	return ""
}

// wslView is the WSL section of Configuração and the question of Início.
func (a *App) wslView() homepage.WSLView {
	var v homepage.WSLView
	x := a.annexOf()
	dev := a.loadDeviceQuiet()
	if x == nil || dev == nil {
		return v
	}
	v.Blocked = wslBlocked(dev.Config)
	files := a.homeVault().vaultFiles()
	seen := false
	for _, d := range x.distros() {
		r := homepage.WSLDistro{Name: d}
		if e := findAnnex(dev, d); e != nil {
			seen = true
			r.On = true
			r.Pending = annexPending(dev, *e)
			r.NoAccess = countWith(files, e.Recipient) < len(files)
		}
		x.st.Lock()
		if e := x.errs[d]; e != "" {
			r.Error = withPeriod(strings.ToUpper(e[:1]) + e[1:])
		}
		x.st.Unlock()
		v.Distros = append(v.Distros, r)
	}
	v.Ask = len(v.Distros) > 0 && !seen && !dev.Config.NoWSLHint
	return v
}

func findAnnex(dev *keystore.Device, distro string) *keystore.WSLAnnex {
	for i := range dev.WSL {
		if dev.WSL[i].Distro == distro {
			return &dev.WSL[i]
		}
	}
	return nil
}

func (a *App) hideWSLHint() error {
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("este computador ainda não foi configurado")
	}
	dev.Config.NoWSLHint = true
	return keystore.Update(a.devicePath(), dev)
}

// annexWSLFromHome is Usar também no WSL.
func (a *App) annexWSLFromHome(w *homepage.Window, distro string) (string, error) {
	x := a.annexOf()
	if x == nil || !slices.Contains(x.distros(), distro) {
		return "", errors.New("esta distribuição do WSL não foi encontrada")
	}
	return a.withHomeWindow(w, "O EnvGuard já funciona no "+distro+". Abra um terminal novo lá e use "+instance.Command()+" run como aqui.", "o WSL não foi configurado", func(b *App) int {
		if code, err := b.annexWSL(distro); err != nil {
			fmt.Fprintf(b.stderr(), "erro: %v\n", err)
			return max(code, 1)
		} else {
			return code
		}
	})
}

func (a *App) annexWSL(distro string) (int, error) {
	dev := a.loadDevice()
	if dev == nil {
		return 1, errors.New("este computador ainda não foi configurado")
	}
	if why := wslBlocked(dev.Config); why != "" {
		return 1, errors.New(why)
	}
	x := a.annexOf()
	x.mu.Lock()
	defer x.mu.Unlock()
	version, err := a.wslCheck(x, distro, dev.Config.VaultRemote)
	if err != nil {
		return 1, err
	}
	files := a.homeVault().vaultFiles()
	for _, p := range files {
		if enc, _, err := readEnc(p); err == nil && slices.Contains(enc.Recipients, dev.Recipient()) {
			if err := a.checkDoors(dev, enc.Recipients); err != nil {
				return 1, fmt.Errorf("%s: %w", a.labelOf(p), err)
			}
		}
	}
	argv := []string{"wsl", "usar", distro}
	var req *request.Request
	if len(files) > 0 {
		req, err = a.pageReq(request.NewBatchWith("wsl", files, argv, a.reqGit()))
	} else {
		req, err = a.pageReq(request.NewNoFile("wsl", argv))
	}
	if err != nil {
		return 1, err
	}
	var failed error
	code := a.authorizeRequest(req, "config", func() (map[string]any, error) {
		recipient, err := a.annexDo(x, distro, version, req)
		failed = err
		x.fail(distro, err)
		if err != nil {
			return nil, err
		}
		return map[string]any{"wsl": distro, "recipient": recipient}, nil
	})
	return code, failed
}

// annexDo runs after the approval; every step may be repeated.
func (a *App) annexDo(x *annexer, distro, version string, req *request.Request) (string, error) {
	a.lend.step(1)
	if err := a.wslInstall(x, distro, version); err != nil {
		return "", err
	}
	a.lend.step(2)
	e, err := a.annexSend(x, distro)
	if err != nil {
		return "", err
	}
	a.lend.step(3)
	// The access, only now that the key exists there (T262).
	if err := a.grantApproved(e.Recipient, req); err != nil {
		return "", err
	}
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("não foi possível abrir a configuração deste computador")
	}
	repo := a.vaultRepo(dev)
	a.setComputerName(repo, e.Recipient, e.Name)
	a.setVaultRecovery(repo, dev.Config.RecoveryRecipient)
	if a.send != nil {
		o, ok := a.send.syncNow("", 2*vault.GitTimeout)
		if !ok {
			return "", errors.New("o repositório do cofre não respondeu; tente de novo")
		}
		if o.err != nil {
			return "", fmt.Errorf("o acesso do WSL ainda não foi ao repositório do cofre: %w", plainGitError(o.err))
		}
	} else if err := repo.PushQuiet(); err != nil {
		return "", fmt.Errorf("o acesso do WSL ainda não foi ao repositório do cofre: %w", plainGitError(err))
	}
	if _, err := a.annexAsk(x, distro, annexMessage{Action: annexFinish}); err != nil {
		return "", fmt.Errorf("o WSL está configurado, mas não trouxe o cofre: %w", err)
	}
	return e.Recipient, nil
}

// wslCheck runs before the approval: what cannot work is said before it.
func (a *App) wslCheck(x *annexer, distro, remote string) (version string, err error) {
	if strings.ContainsAny(remote, "\r\n\x00") {
		return "", errors.New("o endereço do repositório do cofre é inválido")
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), 90*time.Second)
	defer cancel()
	out, err := wslside.Script(ctx, x.run, distro, wslside.CheckScript(instance.Command(), remote))
	if err != nil {
		return "", fmt.Errorf("o %s não respondeu: %w", distro, err)
	}
	got := map[string]string{}
	for _, l := range wslside.Answers(out) {
		k, v, _ := strings.Cut(l, "=")
		got[k] = v
	}
	switch got["git"] {
	case "ok":
	case "falta":
		return "", fmt.Errorf("falta o git no %[1]s. No terminal do %[1]s, instale-o (no Ubuntu: sudo apt install git) e tente de novo", distro)
	default:
		return "", fmt.Errorf("o git do %[1]s não consegue abrir o repositório do cofre. No terminal do %[1]s, entre na sua conta (no GitHub: gh auth login) e tente de novo", distro)
	}
	if got["curl"] == "falta" && (wslTag() == "" || !sameVersion(got["versao"], Version)) {
		return "", fmt.Errorf("falta o curl no %[1]s. No terminal do %[1]s, instale-o (no Ubuntu: sudo apt install curl) e tente de novo", distro)
	}
	return got["versao"], nil
}

// wslInstall puts this version in the WSL, with the installer of its release.
func (a *App) wslInstall(x *annexer, distro, there string) error {
	if there != "" && (sameVersion(there, Version) || wslTag() == "") {
		return nil
	}
	if wslTag() == "" {
		return errors.New("esta versão do EnvGuard não foi publicada; instale-a no WSL e tente de novo")
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), 4*time.Minute)
	defer cancel()
	out, err := wslside.Script(ctx, x.run, distro, wslside.InstallScript(installerName("sh"), wslTag()))
	if err == nil && slices.Contains(wslside.Answers(out), "instalado") {
		return nil
	}
	if err == nil {
		err = errors.New("o instalador não terminou")
	}
	return fmt.Errorf("o EnvGuard não foi instalado no %s (%v). Confira a conexão e tente de novo", distro, err)
}

// annexAsk signs and sends one message.
func (a *App) annexAsk(x *annexer, distro string, m annexMessage) (annexAnswer, error) {
	var ans annexAnswer
	signer, ok := a.regSigner()
	if !ok {
		return ans, errors.New("não foi possível assinar a mensagem ao WSL")
	}
	m.Distro, m.Serial = distro, time.Now().UnixNano()
	m.Key = base64.StdEncoding.EncodeToString(signer.Key.Public().(ed25519.PublicKey))
	m.Sig = ed25519.Sign(signer.Key, m.signed())
	data, err := json.Marshal(m)
	if err != nil {
		return ans, err
	}
	ctx, cancel := context.WithTimeout(a.baseCtx(), 90*time.Second)
	defer cancel()
	out, err := wslside.Call(ctx, x.run, distro, instance.Command(), annexCommand, data)
	list := wslside.Answers(out)
	if len(list) == 0 || json.Unmarshal([]byte(list[len(list)-1]), &ans) != nil {
		if err == nil {
			err = errors.New("resposta inesperada")
		}
		return ans, fmt.Errorf("o %s não respondeu (%v)", distro, err)
	}
	if ans.Error != "" {
		return ans, errors.New(ans.Error)
	}
	return ans, nil
}

// annexSend sends the configuration of now and records what the WSL has.
func (a *App) annexSend(x *annexer, distro string) (keystore.WSLAnnex, error) {
	var e keystore.WSLAnnex
	dev := a.loadDevice()
	if dev == nil {
		return e, errors.New("este computador ainda não foi configurado")
	}
	cfg := annexConfigOf(dev)
	raw, err := json.Marshal(cfg)
	if err != nil {
		return e, err
	}
	ans, err := a.annexAsk(x, distro, annexMessage{Action: annexApply, Config: string(raw)})
	if err != nil {
		return e, err
	}
	if _, err := age.ParseX25519Recipient(ans.Recipient); err != nil || ans.Recipient == dev.Recipient() || ans.Recipient == dev.Config.RecoveryRecipient {
		return e, errors.New("o WSL respondeu com uma chave inválida")
	}
	e = keystore.WSLAnnex{Distro: distro, Recipient: ans.Recipient, Name: cleanComputerName(ans.Name), Version: ans.Version, Applied: configHash(cfg)}
	if dev = a.loadDevice(); dev == nil {
		return e, errors.New("não foi possível abrir a configuração deste computador")
	}
	if cur := findAnnex(dev, distro); cur != nil {
		*cur = e
	} else {
		dev.WSL = append(dev.WSL, e)
	}
	return e, keystore.Update(a.devicePath(), dev)
}

// grantApproved adds pub to the vault files of req, as they were approved.
func (a *App) grantApproved(pub string, req *request.Request) error {
	dev := a.loadDevice()
	if dev == nil {
		return errors.New("não foi possível abrir a configuração deste computador")
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		return err
	}
	var paths []string
	var outputs [][]byte
	for _, ref := range req.Files {
		cur, err := os.ReadFile(ref.Path)
		if err != nil || sha256Hex(cur) != ref.SHA256 {
			return fmt.Errorf("%s mudou depois da aprovação; tente de novo", a.labelOf(ref.Path))
		}
		enc, err := envfile.ParseEnc(cur)
		if err != nil {
			return fmt.Errorf("não foi possível ler %s: %v", a.labelOf(ref.Path), err)
		}
		if slices.Contains(enc.Recipients, pub) {
			continue
		}
		if err := a.reencryptTo(dev, enc, id, append(slices.Clone(enc.Recipients), pub), pub); err != nil {
			return fmt.Errorf("não foi possível decifrar %s com a chave deste computador; o WSL não recebeu acesso", a.labelOf(ref.Path))
		}
		paths, outputs = append(paths, ref.Path), append(outputs, enc.MarshalEnc())
	}
	if len(paths) == 0 {
		return a.saveDoors(dev, pub)
	}
	if err := audit.Open(a.auditPath()).Append("reencrypted", req.ID, map[string]any{"files": paths, "action": "add", "recipient": pub}); err != nil {
		return fmt.Errorf("não foi possível gravar a auditoria (%v)", err)
	}
	for i, p := range paths {
		if err := writeFileAtomic(p, outputs[i], 0o644); err != nil {
			return err
		}
	}
	a.commitVault(dev, "recipients-add", paths...)
	return a.saveDoors(dev, pub)
}

// annexSync takes to the WSL what changed here: phones, method, version.
// What does not get there stays pending, visible in Configuração (R51).
func (a *App) annexSync() error {
	x := a.annexOf()
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	dev := a.loadDeviceQuiet()
	if dev == nil {
		return nil
	}
	var first error
	for _, e := range dev.WSL {
		if !annexPending(dev, e) {
			x.fail(e.Distro, nil)
			continue
		}
		var err error
		if wslTag() != "" && !sameVersion(e.Version, Version) {
			err = a.wslInstall(x, e.Distro, e.Version)
		}
		// Even with the older version there: a phone removed cannot wait.
		if _, serr := a.annexSend(x, e.Distro); err == nil {
			err = serr
		}
		x.fail(e.Distro, err)
		if err != nil && first == nil {
			first = fmt.Errorf("%s: %w", e.Distro, err)
		}
	}
	return first
}

// annexAfter is annexSync after a change of Configuração that worked.
func (a *App) annexAfter(msg string, err error) (string, error) {
	if err != nil || strings.HasPrefix(msg, "Negado") {
		return msg, err
	}
	if x := a.annexOf(); x == nil {
		return msg, nil
	}
	if serr := a.annexSync(); serr != nil {
		msg = withPeriod(msg) + " O WSL ainda não recebeu a mudança (" + strings.TrimSuffix(serr.Error(), ".") + "). Use Configuração → WSL → Tentar de novo."
	}
	return msg, nil
}

func (a *App) retryWSL() (string, error) {
	if err := a.annexSync(); err != nil {
		return "", err
	}
	return "O WSL está em dia com o Windows.", nil
}

// besides adds to keys, those of a new file of the vault, the other side of
// this computer (Windows or WSL), so that what is created here opens there
// too. A side whose access was taken, from any computer, stays out.
func (a *App) besides(dev *keystore.Device, keys []string) []string {
	var sides []string
	for _, e := range dev.WSL {
		sides = append(sides, e.Recipient)
	}
	if dev.Annex != nil && dev.Annex.Recipient != "" {
		sides = append(sides, dev.Annex.Recipient)
	}
	if len(sides) == 0 {
		return keys
	}
	files := a.homeVault().vaultFiles()
	for _, s := range sides {
		if len(files) == 0 || countWith(files, s) > 0 {
			keys = append(keys, s)
		}
	}
	return dedupeStrings(keys)
}

// forgetWSL: the access of pub was taken here; it is no longer followed.
func (a *App) forgetWSL(pub string) {
	dev := a.loadDeviceQuiet()
	if dev == nil || !slices.ContainsFunc(dev.WSL, func(e keystore.WSLAnnex) bool { return e.Recipient == pub }) {
		return
	}
	dev.WSL = slices.DeleteFunc(dev.WSL, func(e keystore.WSLAnnex) bool { return e.Recipient == pub })
	_ = keystore.Update(a.devicePath(), dev)
}

// annexUninstallAll is the WSL in Desinstalar, already approved here. It says
// what was left there.
func (a *App) annexUninstallAll(dev *keystore.Device, all, revoke bool) (note string) {
	x := a.annexOf()
	if x == nil || len(dev.WSL) == 0 {
		return ""
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, e := range dev.WSL {
		if _, err := a.annexAsk(x, e.Distro, annexMessage{Action: annexRemove, All: all, Revoke: revoke}); err != nil {
			note += " No " + e.Distro + ", o EnvGuard continua instalado (" + strings.TrimSuffix(err.Error(), ".") + "); desinstale por lá."
		} else {
			note += " Saiu também do " + e.Distro + "."
		}
	}
	return note
}
