package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/logpage"
	"github.com/americofreitasjr/envguard/internal/notify"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/runner"
	"github.com/americofreitasjr/envguard/internal/vault"
	"github.com/americofreitasjr/envguard/internal/winmode"
	"github.com/americofreitasjr/envguard/internal/wslside"
)

var Version = "0.1.0-dev"

// Official OAuth client of the release binaries, injected at build time via
// -ldflags -X (GitHub secrets), never committed. Google treats the secret of a
// desktop ("installed") client as non-confidential: it ships inside every copy of
// the app, and the login redirect only goes to 127.0.0.1 on the user's machine.
// Empty in source builds: those need --client-file.
var (
	DefaultClientID     = ""
	DefaultClientSecret = ""
)

const googleIssuer = "https://accounts.google.com"

type App struct {
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	DevicePath string
	AuditPath  string
	Releaser   func(cfg keystore.Config) release.Releaser
	// EditReleaser builds the releaser for `edit`; nil => OIDC with the editor continuation.
	EditReleaser func(cfg keystore.Config, cont release.Continuation) release.Releaser
	// ExportReleaser builds the releaser for exports; nil => the configured method,
	// always with full authentication.
	ExportReleaser func(cfg keystore.Config, cont release.Continuation) release.Releaser
	// BaseReleaser builds the releaser of the method configured, without
	// passkeys: registering and removing a passkey (doc 06 §21.2); nil =>
	// the code or the login.
	BaseReleaser func(cfg keystore.Config, cont release.Continuation) release.Releaser
	// PhoneSend and PhoneHTTP reach the phones (doc 06 §39.5): the notice
	// service and the relay. nil => Web Push and the default client.
	PhoneSend phone.Sender
	PhoneHTTP *http.Client
	// PhonePage is where the app of the phone is published, to compare with
	// the one in this program (R40); "" => phone.PageURL, "-" => no check.
	PhonePage string
	// PhonePoll is how often the relay is asked (0 => 2 s).
	PhonePoll time.Duration
	// PhoneQuiet replaces, in tests, the wait for the phone alone.
	PhoneQuiet time.Duration
	Exec       func(argv, env []string) (int, error)
	Getwd      func() (string, error)
	// OpenBrowser and Now are used by the setup page; nil means the defaults.
	OpenBrowser func(url string) error
	Now         func() time.Time
	// VaultPath is the vault folder (doc 05); empty means vault.DefaultDir.
	VaultPath string
	// HomePort is the fixed port that keeps one home per computer; 0 means
	// the default, negative turns it off (tests).
	HomePort int
	// WindowsExe is the Windows envguard.exe seen from the WSL (doc 06 §20.3);
	// empty means the one in /mnt/c, if any (never in tests).
	WindowsExe string
	// Notify shows an approval notice (doc 06 §19); nil uses the system's.
	Notify func(ctx context.Context, n notify.Notice) error
	// NoticeEnv and WSLState override what the Avisos section detects (tests).
	NoticeEnv *notify.Env
	WSLState  func() (notify.WSLState, bool)

	// WSLRun reaches the WSL from Windows (doc 06 §44); nil => wsl.exe, never
	// in tests. annex is its state. annexID and annexExe replace, in tests, the
	// installation and the executable of the WSL side.
	WSLRun            wslside.Runner
	annex             *annexer
	annexID, annexExe string

	// Window is envguardw.exe (doc 06 §27.6): without a terminal, only the
	// home, the setup page and the notice link run.
	Window bool

	// plainMem holds a .env sent from the home (doc 06 §14), by file name: init
	// and encrypt read it instead of the disk and never remove a file.
	plainMem map[string][]byte

	// reg caches the project registry of the vault (doc 06 §24).
	reg *regCache
	// send is the git queue of the home (doc 06 §25.2 and §25.8): the only
	// thing in the home that runs git; nil in the other commands.
	send *gitQueue
	// gitLive: this copy runs in the git queue and asks git itself; gitSure:
	// a page action that asks the git queue what its answers lack (sure).
	gitLive, gitSure bool
	// lend is the home's window lent to an action started on the home (doc
	// 06 §27.3): its approval page goes there; nil elsewhere.
	lend *homeLend
	// follow: this process is the new version after an update, which takes
	// the old home's window (home --seguir-atualizacao, doc 06 §29.2).
	follow *followChild
	// homeAfterSetup replaces opening the home at the end of the setup
	// (tests); nil opens it.
	homeAfterSetup func() int
	homeStart      string // the page the home opened at after the setup (tests)
	// handoff carries the setup to the home of the same process (doc 06
	// §29.7); nil elsewhere.
	handoff *setupHandoff
	// accessWait is the wait for the access of the other side that the
	// setup hands to the home of the same process (doc 06 §35.2).
	accessWait *accessWait
	// apart: this process serves the setup or the home apart from the
	// terminal (--janela): the page offers "Fechar o EnvGuard" (doc 06 §30.6).
	apart bool
	// page is an App running a command for a page of the home (inFolder):
	// the notices meant for the terminal stay out of the page's answer.
	page bool
}

// readPlain reads the plaintext .env named name: from memory when it came from
// the home, otherwise from the project folder.
func (a *App) readPlain(name string) ([]byte, error) {
	if a.plainMem != nil {
		if data, ok := a.plainMem[name]; ok {
			return data, nil
		}
		return nil, os.ErrNotExist
	}
	return os.ReadFile(a.at(name))
}

// retired are the commands that leave the console (doc 06, decision 5): they
// still work for two versions, with a warning that points to the home page.
var retired = map[string]string{
	"config":     "Configuração",
	"recipients": "Cofre → Computadores com acesso",
	"recovery":   "Configuração → Recuperação",
	"vault":      "Cofre",
	"log":        "Auditoria",
	"encrypt":    "Segredos → Mais ações → Proteger uma pasta",
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ", ") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func (a *App) stdin() io.Reader {
	if a.Stdin != nil {
		return a.Stdin
	}
	return os.Stdin
}

func (a *App) stdout() io.Writer {
	if a.Stdout != nil {
		return a.Stdout
	}
	return os.Stdout
}

func (a *App) stderr() io.Writer {
	if a.Stderr != nil {
		return a.Stderr
	}
	return os.Stderr
}

func (a *App) devicePath() string {
	if a.DevicePath != "" {
		return a.DevicePath
	}
	p, _ := keystore.DefaultPath()
	return p
}

func (a *App) auditPath() string {
	if a.AuditPath != "" {
		return a.AuditPath
	}
	p, _ := audit.DefaultPath()
	return p
}

func (a *App) getwd() (string, error) {
	if a.Getwd != nil {
		return a.Getwd()
	}
	return os.Getwd()
}

// flagSet is a flag set whose errors parseFlags prints in Portuguese: the
// flag package's own messages (in English, with the internal options) never
// reach the person.
func (a *App) flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// parseFlags parses args into fs; on error it prints "erro: …" and the help
// of the command, in Portuguese.
func (a *App) parseFlags(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if err == nil {
		return nil
	}
	cmd, _, _ := strings.Cut(fs.Name(), " ")
	if !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(a.stderr(), "erro: %s\n", flagError(err, args))
	}
	if text, ok := commandHelp[cmd]; ok {
		fmt.Fprint(a.stderr(), "\n"+text)
	} else {
		fmt.Fprintln(a.stderr(), "Ajuda: envguard help")
	}
	return err
}

// flagError turns an error of the flag package into Portuguese, naming the
// option as it was typed (--xyz, not -xyz).
func flagError(err error, args []string) string {
	msg := err.Error()
	typed := func(name string) string {
		bare := strings.TrimLeft(name, "-")
		for _, a := range args {
			if a == "--" {
				break
			}
			k, _, _ := strings.Cut(a, "=")
			if strings.HasPrefix(k, "-") && strings.TrimLeft(k, "-") == bare {
				return k
			}
		}
		return "-" + bare
	}
	if name, ok := strings.CutPrefix(msg, "flag provided but not defined: "); ok {
		return "opção desconhecida: " + typed(name)
	}
	if name, ok := strings.CutPrefix(msg, "flag needs an argument: "); ok {
		return "a opção " + typed(name) + " precisa de um valor"
	}
	if s, ok := strings.CutPrefix(msg, "bad flag syntax: "); ok {
		return "opção inválida: " + s
	}
	// invalid value "x" for flag -n: …; invalid boolean value "x" for -yes: …
	if strings.HasPrefix(msg, "invalid ") {
		if i := strings.Index(msg, " for "); i > 0 {
			value := msg[:i]
			if q := strings.Index(value, `"`); q >= 0 {
				value = value[q:]
			} else {
				value = ""
			}
			rest := strings.TrimPrefix(msg[i+len(" for "):], "flag ")
			name, _, _ := strings.Cut(rest, ":")
			if value != "" {
				return "valor inválido para " + typed(name) + ": " + strings.Trim(value, `"`)
			}
			return "valor inválido para " + typed(name)
		}
	}
	return msg
}

// legacyHomeCall tells whether `home` came from what an older version left
// behind (doc 06 §39.1): a shortcut without a terminal (envguardw.exe home,
// or wslg … home --janela) or the handover after an update.
func legacyHomeCall(window bool, rest []string) bool {
	if window {
		return true
	}
	for _, a := range rest {
		switch a {
		case "--janela", "-janela", "--seguir-atualizacao", "-seguir-atualizacao":
			return true
		}
	}
	return false
}

// fromLauncher tells whether the Linux applications menu started this from the
// launcher of this installation: those made up to v0.5.0-rc.25 call `home`.
// The desktop sets launched (GIO_LAUNCHED_DESKTOP_FILE) for what it starts.
func fromLauncher(launched string) bool {
	return filepath.Base(launched) == instance.Command()+".desktop"
}

func (a *App) Main(args []string) int {
	if a.Window && !winmode.Allowed(args) {
		fmt.Fprintln(a.stderr(), "erro: "+winmode.TerminalOnly())
		return 2
	}
	if len(args) == 0 {
		return a.start()
	}
	if page, ok := retired[args[0]]; ok && !wantsHelp(args[1:]) {
		fmt.Fprintf(a.stderr(), "aviso: envguard %s sai do terminal numa próxima versão; use o EnvGuard (envguard) → %s.\n", args[0], page)
	}
	if args[0] == "setup" && len(args) > 1 && !wantsHelp(args[1:]) {
		fmt.Fprintln(a.stderr(), "aviso: as opções do envguard setup saem numa próxima versão; rode envguard e configure pela página.")
	}
	if _, known := commandHelp[args[0]]; known && wantsHelp(args[1:]) {
		a.printCommandHelp(a.stdout(), args[0])
		return 0
	}
	switch args[0] {
	case "run", "edit", "init", "ssh":
		if a.setupStillOpen() {
			return 1
		}
		a.settlePhoneSwap()
	}
	switch args[0] {
	case "help", "-h", "--help":
		if len(args) > 1 {
			if !a.printCommandHelp(a.stdout(), args[1]) {
				fmt.Fprintf(a.stderr(), "erro: comando desconhecido: %s\n", args[1])
				fmt.Fprintln(a.stderr(), "Ajuda: envguard help") // short (doc 06 §30.13)
				return 2
			}
			return 0
		}
		a.printUsage(a.stdout())
		return 0
	case "version", "--version", "-v":
		fmt.Fprintf(a.stdout(), "EnvGuard versão %s\n", Version)
		if DefaultClientID != "" {
			fmt.Fprintln(a.stdout(), "Login Google oficial: incluído")
		} else {
			fmt.Fprintln(a.stdout(), "Login Google oficial: não incluído (use o app autenticador ao configurar)")
		}
		return 0
	case "setup":
		return a.cmdSetup(args[1:])
	case "init":
		if len(args) == 1 {
			return a.initFromHome()
		}
		return a.cmdInit(args[1:])
	case "encrypt":
		return a.cmdEncrypt(args[1:])
	case "run":
		return a.cmdRun(args[1:])
	case "ssh":
		return a.cmdSSH(args[1:])
	case "check":
		return a.cmdCheck(args[1:])
	case "hook":
		return a.cmdHook(args[1:])
	case "log":
		return a.cmdLog(args[1:])
	case "app":
		return a.cmdHome(args[1:])
	case "--fechar":
		if len(args) > 1 {
			fmt.Fprintln(a.stderr(), "erro: argumentos inesperados")
			return 2
		}
		return a.closeOpenHome()
	case "home":
		// `envguard home` left with the home (doc 06 §39.1). What still
		// arrives as `home` is not a person: a shortcut made by an older
		// version (no terminal, or --janela) or the older version handing
		// over after an update (--seguir-atualizacao).
		if legacyHomeCall(a.Window, args[1:]) || fromLauncher(os.Getenv("GIO_LAUNCHED_DESKTOP_FILE")) {
			return a.cmdHome(args[1:])
		}
		fmt.Fprintln(a.stderr(), "erro: o comando envguard home não existe mais; use envguard app (ou só envguard)")
		return 2
	case "edit":
		return a.cmdEdit(args[1:])
	case "recipients":
		return a.cmdRecipients(args[1:])
	case "recovery":
		return a.cmdRecovery(args[1:])
	case "eventlog":
		return a.cmdEventlog(args[1:])
	case "vault":
		return a.cmdVault(args[1:])
	case "config":
		return a.cmdConfig(args[1:])
	case annexCommand: // internal (doc 06 §44)
		return a.cmdAnnex(args[1:])
	case "__info-publica": // internal (doc 06 §20.3): not in the help
		return a.cmdPublicInfo(args[1:])
	case "__dar-acesso":
		return a.cmdGrantRequest(args[1:])
	case "__home-em":
		return a.cmdHomeAt(args[1:])
	case "__abrir":
		return a.cmdOpenApproval(args[1:])
	case "__icone":
		return a.cmdIcon(args[1:])
	default:
		fmt.Fprintf(a.stderr(), "erro: comando desconhecido: %s\n", args[0])
		fmt.Fprintln(a.stderr(), "Ajuda: envguard help") // short (doc 06 §30.13)
		return 2
	}
}

// setupStillOpen: on a computer not yet configured whose setup page is open,
// run, edit and init show that page again and say so, instead of "ainda não
// foi configurado" (doc 06 §30.11). It reports whether it did.
func (a *App) setupStillOpen() bool {
	p := a.devicePath()
	if p == "" {
		return false
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		return false
	}
	port := a.homePort()
	if port <= 0 {
		return false
	}
	ok, err := homepage.OpenExisting(port, "", install.Current().ID)
	if err != nil {
		// The setup is ending: its home is about to open.
		fmt.Fprintln(a.stderr(), "EnvGuard: "+err.Error()+".")
		return true
	}
	if !ok {
		return false
	}
	fmt.Fprintln(a.stderr(), "EnvGuard: a configuração deste computador está aberta; abri a página de novo. Conclua lá e rode o comando outra vez.")
	return true
}

// loadDeviceQuiet loads the device without printing anything; nil if absent.
func (a *App) loadDeviceQuiet() *keystore.Device {
	path := a.devicePath()
	if path == "" {
		return nil
	}
	dev, err := keystore.Load(path)
	if err != nil {
		return nil
	}
	a.adoptVaultRecovery(dev)
	return dev
}

func (a *App) loadDevice() *keystore.Device {
	path := a.devicePath()
	if path == "" {
		fmt.Fprintln(a.stderr(), "erro: não foi possível achar a pasta de configuração deste computador")
		return nil
	}
	dev, err := keystore.Load(path)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(a.stderr(), "erro: este computador ainda não foi configurado. Comece com: envguard (num terminal fora do agente de IA)")
		} else {
			fmt.Fprintf(a.stderr(), "erro: não foi possível abrir a configuração deste computador (%v)\n", err)
		}
		return nil
	}
	a.adoptVaultRecovery(dev)
	return dev
}

func (a *App) cmdSetup(args []string) int {
	if len(args) == 0 {
		return a.setupWeb(false)
	}
	if len(args) == 1 && args[0] == "--janela" {
		return a.setupWeb(true) // apart from the terminal (doc 06 §29.7)
	}
	stderr := a.stderr()
	stdout := a.stdout()
	fs := a.flagSet("setup")
	clientFile := fs.String("client-file", "", "arquivo JSON do cliente OAuth")
	clientID := fs.String("client-id", "", "client_id OAuth")
	clientSecret := fs.String("client-secret", "", "client_secret OAuth")
	var emails stringList
	fs.Var(&emails, "email", "e-mail permitido (pode repetir)")
	issuer := fs.String("issuer", googleIssuer, "issuer OIDC")
	maxAuthAge := fs.Int("max-auth-age", 300, "idade máxima do login em segundos")
	allowMissing := fs.Bool("allow-missing-auth-time", false, "permitir auth_time ausente")
	if err := a.parseFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "erro: argumentos inesperados")
		return 2
	}

	cid, csecret := *clientID, *clientSecret
	if *clientFile != "" && (cid != "" || csecret != "") {
		fmt.Fprintln(stderr, "erro: use --client-file ou --client-id/--client-secret, não ambos")
		return 2
	}
	if *clientFile != "" {
		data, err := os.ReadFile(*clientFile)
		if err != nil {
			fmt.Fprintf(stderr, "erro ao ler --client-file: %v\n", err)
			return 1
		}
		cid, csecret, err = parseClientJSON(data)
		if err != nil {
			fmt.Fprintf(stderr, "erro ao interpretar --client-file: %v\n", err)
			return 1
		}
	} else if cid == "" && csecret == "" && *issuer == googleIssuer && DefaultClientID != "" && DefaultClientSecret != "" {
		cid, csecret = DefaultClientID, DefaultClientSecret
		fmt.Fprintln(stderr, "Usando o login Google oficial do EnvGuard (use --client-file para o seu próprio cliente OAuth).")
	} else if cid == "" || csecret == "" {
		if DefaultClientID == "" {
			fmt.Fprintln(stderr, "erro: este binário não traz o login oficial; informe --client-file ou --client-id e --client-secret")
		} else {
			fmt.Fprintln(stderr, "erro: informe --client-file ou --client-id e --client-secret")
		}
		return 2
	}
	if len(emails) == 0 {
		fmt.Fprintln(stderr, "erro: ao menos um --email é obrigatório")
		return 2
	}

	if *issuer == googleIssuer && !*allowMissing {
		// Spike S7: Google ignores max_age=0 and omits auth_time; without this every run is denied.
		*allowMissing = true
		fmt.Fprintln(stderr, "aviso: com o Google, quem aprova é o clique na página local; o login só confirma a conta.")
		fmt.Fprintln(stderr, "aviso: não deixe uma automação de navegador do agente usar o perfil logado no Google.")
	}
	cfg := keystore.Config{
		Issuer:               *issuer,
		ClientID:             cid,
		ClientSecret:         csecret,
		AllowedEmails:        append([]string(nil), emails...),
		MaxAuthAgeSec:        *maxAuthAge,
		AllowMissingAuthTime: *allowMissing,
	}
	dev, err := keystore.New(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao criar a configuração deste computador: %v\n", err)
		return 1
	}
	path := a.devicePath()
	if path == "" {
		fmt.Fprintln(stderr, "erro: não foi possível achar a pasta de configuração deste computador")
		return 1
	}
	err = keystore.Save(path, dev)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			fmt.Fprintf(stderr, "erro: este computador já está configurado (%s)\n", path)
			fmt.Fprintln(stderr, "Para o cofre, abra o EnvGuard (envguard) → Cofre.")
			return 1
		}
		fmt.Fprintf(stderr, "erro ao salvar a configuração deste computador: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Dispositivo configurado em %s\n", path)
	fmt.Fprintf(stdout, "Chave deste computador (pública, não é segredo): %s\n", dev.Recipient())
	fmt.Fprintln(stderr, "aviso: execute o setup fora do agente de IA")
	return 0
}

func (a *App) cmdInit(args []string) int {
	stderr := a.stderr()
	stdout := a.stdout()
	fs := a.flagSet("init")
	yes := fs.Bool("yes", false, "remove o arquivo em texto puro sem perguntar")
	noVault := fs.Bool("no-cofre", false, "grava o .env.enc no projeto (modelo antigo), não no cofre")
	nome := fs.String("nome", "", "nome do projeto no cofre, para projeto fora de um repositório git com endereço (padrão: nome da pasta)")
	tagFlag := fs.String("tag", "", "ambiente do arquivo (dev, prd...); padrão: sugerido pelo nome")
	var recipients stringList
	fs.Var(&recipients, "recipient", "recipient age adicional (pode repetir)")
	if err := a.parseFlags(fs, args); err != nil {
		return 2
	}
	if !a.page {
		// Proteger, on the home, runs init with --yes: the notice is for the
		// terminal only (B1 do manual).
		fmt.Fprintln(stderr, "aviso: as opções do envguard init saem numa próxima versão; rode envguard init e confirme no EnvGuard.")
	}
	tag, err := envfile.NormalizeTag(*tagFlag)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 2
	}
	arquivo := ".env"
	if fs.NArg() > 0 {
		arquivo = fs.Arg(0)
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(stderr, "erro: argumentos em excesso")
		return 2
	}

	dev := a.loadDevice()
	if dev == nil {
		return 1
	}

	target := arquivo + ".enc"
	if _, err := os.Stat(a.at(target)); err == nil {
		fmt.Fprintf(stderr, "erro: %s já existe no projeto; para juntar variáveis novas, use o EnvGuard: Segredos → Mais ações → Proteger uma pasta (para levá-lo ao cofre: Projetos → Mover para o cofre)\n", target)
		return 1
	}
	if err := a.filesOnly(a.cwd()); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	// Doc 05: by default the file goes to the vault, at the project's entry.
	var vt encTarget
	var newLink string
	if !*noVault {
		projectFile := filepath.Join(a.cwd(), target)
		if filepath.IsAbs(target) {
			projectFile = target
		}
		var ok bool
		vt, ok = a.vaultTarget(projectFile)
		if !ok {
			name := *nome
			if name == "" {
				name = filepath.Base(vt.ProjectDir)
			}
			entry := vault.LocalEntry(name)
			if entry == "" {
				fmt.Fprintln(stderr, "erro: nome inválido para o cofre; use --nome <nome>")
				return 2
			}
			if f := a.localEntryTaken(entry, vt.ProjectDir); f != "" {
				fmt.Fprintf(stderr, "erro: %s já tem a pasta %s; escolha outro nome com --nome\n", entry, f)
				return 1
			}
			rel := projects.RelPath(vt.ProjectDir, projectFile)
			vt.Path = (&vault.Repo{Dir: a.vaultDir()}).Path(entry, rel)
			vt.InVault, vt.VaultRel = true, entry+"/"+filepath.ToSlash(rel)
			newLink = entry
		}
		if _, err := os.Stat(vt.Path); err == nil {
			fmt.Fprintf(stderr, "erro: o cofre já tem %s; para mudar valores: envguard edit\n", a.fileLabel(vt, a.projectLabel(vt.ProjectDir)))
			return 1
		}
	}
	// Without .env, start from a template (.env.example etc.), after confirmation.
	// The template stays: it is usually versioned and holds no real values.
	source := arquivo
	fromTemplate := false
	if _, err := os.Stat(a.at(arquivo)); errors.Is(err, os.ErrNotExist) && fs.NArg() == 0 && a.plainMem == nil {
		tpl := a.findEnvTemplate()
		if tpl == "" {
			fmt.Fprintf(stderr, "erro: não há %s nesta pasta, nem um modelo (%s).\nCrie o %s com as variáveis, ou indique o arquivo: envguard init <arquivo>\n", arquivo, strings.Join(envTemplates, ", "), arquivo)
			return 1
		}
		if !*yes && !a.askYes(fmt.Sprintf("Não há %s. Criar %s a partir de %s (o %s continua como está)?", arquivo, target, tpl, tpl)) {
			fmt.Fprintln(stderr, "Nada foi criado.")
			return 1
		}
		source, fromTemplate = tpl, true
	}
	// Doc 06 §15.1: the tag is suggested by the name; a suggested tag that is
	// already used in the project is dropped, a chosen one is an error.
	if tag != "" {
		if other := a.tagOwner(a.cwd(), tag, filepath.Base(target)); other != "" {
			fmt.Fprintf(stderr, "erro: o ambiente %s já é de %s neste projeto; escolha outro\n", tag, other)
			return 1
		}
	} else if !flagSet(fs, "tag") {
		if t := envfile.SuggestTag(filepath.Base(arquivo)); t != "" {
			if other := a.tagOwner(a.cwd(), t, filepath.Base(target)); other == "" {
				tag = t
			} else {
				fmt.Fprintf(stderr, "aviso: o ambiente %s já é de %s; %s fica sem ambiente (troque no EnvGuard: Projetos → Abrir → ⋯ → Aplicação, ambiente e pasta)\n", t, other, filepath.Base(target))
			}
		}
	}
	data, err := a.readPlain(source)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s\n", readErr(source, err))
		return 1
	}
	plain, err := envfile.ParsePlain(data)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", source, err)
		return 1
	}

	base := []string{dev.Recipient()}
	if dev.Config.RecoveryRecipient != "" {
		base = append(base, dev.Config.RecoveryRecipient)
	} else {
		fmt.Fprintln(stderr, "aviso: sem chave de recuperação; se perder este computador, perde os segredos. Crie no EnvGuard: Configuração → Recuperação")
	}
	if !*noVault {
		base = a.doorsForNew(dev, base)
	}
	recipStrs := dedupeStrings(append(base, recipients...))
	ageRecips, err := a.recipientsOf(dev, recipStrs, recipients...)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	plain.Recipients = append([]string(nil), recipStrs...)
	plain.SetTag(tag)
	if err := plain.EncryptAll(ageRecips); err != nil {
		fmt.Fprintf(stderr, "erro ao cifrar variáveis: %v\n", err)
		return 1
	}
	written := target
	if vt.InVault {
		repo := a.vaultRepo(dev)
		if err := repo.Ensure(); err != nil {
			fmt.Fprintf(stderr, "erro: %v\n", err)
			return 1
		}
		if err := os.MkdirAll(filepath.Dir(vt.Path), 0o700); err != nil {
			fmt.Fprintf(stderr, "erro ao criar a pasta no cofre: %v\n", err)
			return 1
		}
		written = vt.Path
	}
	if !vt.InVault {
		written = a.at(target)
	}
	if err := writeFileAtomic(written, plain.MarshalEnc(), 0o644); err != nil {
		fmt.Fprintf(stderr, "erro ao gravar %s: %v\n", written, err)
		return 1
	}
	if vt.InVault {
		// Proteger um projeto já registra a pasta desta máquina (doc 06 §24.6).
		entry := newLink
		if entry == "" {
			entry, _ = a.projectEntry(vt.ProjectDir)
		}
		if entry != "" {
			if _, err := a.registerFolder(dev, entry, vt.ProjectDir, *nome); err != nil {
				fmt.Fprintf(stderr, "aviso: o arquivo foi protegido, mas a pasta não entrou no registro de projetos (%v)\n", err)
			}
		}
	}

	names := namesFromVars(plain.Vars())
	auditLog := audit.Open(a.auditPath())
	initFields := map[string]any{"file": absPath(written), "vars": names, "var_count": len(names), "recipients": len(recipStrs)}
	if tag != "" {
		initFields["tag"] = tag
	}
	if vt.InVault {
		initFields["vault"] = vt.VaultRel
		initFields["project"] = vt.ProjectDir
	}
	if fromTemplate {
		initFields["template"] = a.at(source)
	}
	if a.plainMem != nil {
		initFields["upload"] = true
	}
	if err := auditLog.Append("init", "", initFields); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}

	if fromTemplate {
		fmt.Fprintf(stderr, "Os valores vieram de %s; troque os de exemplo pelos reais com: envguard edit\n", source)
	} else if a.plainMem != nil {
		// sent from the home: there is no file here to remove
	} else if *yes {
		_ = os.Remove(a.at(arquivo))
	} else if a.askRemove(arquivo) {
		_ = os.Remove(a.at(arquivo))
	} else {
		fmt.Fprintf(stderr, "aviso: o arquivo %s ainda existe em texto puro no disco. Remova-o ou proteja-o.\n", arquivo)
	}

	cwd := a.cwd()
	var extra []string
	// Doc 06 §15.5: a source with another name (init dev.env) is ignored too.
	if name := filepath.ToSlash(arquivo); !fromTemplate && !filepath.IsAbs(arquivo) && !strings.HasPrefix(name, "../") &&
		name != ".env" && !strings.HasPrefix(path.Base(name), ".env.") {
		extra = append(extra, name)
	}
	ensureGitignore(cwd, extra...)
	if root := gitRoot(cwd); root != "" {
		a.installHookIfMissing(root)
		if a.plainMem == nil {
			a.warnGitHistory(root, a.at(arquivo))
		}
	}
	if vt.InVault {
		a.commitVault(dev, "init", vt.Path)
		fmt.Fprintf(stdout, "Feito: %s no cofre, com %s. Nada do EnvGuard vai para o repositório do projeto.\n", a.fileLabel(vt, ""), count(len(names), "variável", "variáveis"))
		if a.vaultRepo(dev).Remote == "" {
			fmt.Fprintln(stdout, "Atenção: o cofre ainda não tem cópia fora deste computador. Conecte um repositório privado no EnvGuard: Cofre.")
		}
		fmt.Fprintf(stdout, "Próximo passo: rode com %s (por exemplo, nos scripts do package.json).\n", a.runExample(cwd, filepath.Base(target), tag))
		return 0
	}
	fmt.Fprintf(stdout, "Feito: %s, com %s.\n", target, count(len(names), "variável", "variáveis"))
	fmt.Fprintf(stdout, "Próximo passo: rode com %s (por exemplo, nos scripts do package.json).\n", a.runExample(cwd, filepath.Base(target), tag))
	return 0
}

func (a *App) cmdEncrypt(args []string) int {
	stderr := a.stderr()
	stdout := a.stdout()
	fs := a.flagSet("encrypt")
	yes := fs.Bool("yes", false, "remove o arquivo em texto puro sem perguntar")
	dest := fs.String("f", "", "arquivo .env.enc de destino")
	if err := a.parseFlags(fs, args); err != nil {
		return 2
	}
	arquivo := ".env"
	if fs.NArg() > 0 {
		arquivo = fs.Arg(0)
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(stderr, "erro: argumentos em excesso")
		return 2
	}
	target := *dest
	if target == "" {
		target = arquivo + ".enc"
	}
	resolved, err := a.resolveEnc(target)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if resolved.Twin != "" {
		fmt.Fprintf(stderr, "aviso: %s\n", twinWarning(resolved))
	}
	target = resolved.Path

	dev := a.loadDevice()
	if dev == nil {
		return 1
	}

	encData, err := os.ReadFile(target)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s\n", readErr(target, err))
		return 1
	}
	enc, err := envfile.ParseEnc(encData)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", target, err)
		return 1
	}
	plainData, err := a.readPlain(arquivo)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s\n", readErr(arquivo, err))
		return 1
	}
	plain, err := envfile.ParsePlain(plainData)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", arquivo, err)
		return 1
	}
	if err := a.checkAccess(dev, target, enc); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	ageRecips, err := a.recipientsOf(dev, enc.Recipients)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s: %v\n", a.labelOf(target), err)
		return 1
	}
	added, replaced, err := enc.MergePlain(plain, ageRecips)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao mesclar variáveis: %v\n", err)
		return 1
	}
	if err := writeFileAtomic(target, enc.MarshalEnc(), 0o644); err != nil {
		fmt.Fprintf(stderr, "erro ao gravar %s: %v\n", target, err)
		return 1
	}

	auditLog := audit.Open(a.auditPath())
	encFields := map[string]any{"file": absPath(target), "added": added, "replaced": replaced}
	if resolved.InVault {
		encFields["vault"] = resolved.VaultRel
	}
	if a.plainMem != nil {
		encFields["upload"] = true
	}
	if err := auditLog.Append("encrypt", "", encFields); err != nil {
		fmt.Fprintf(stderr, "aviso: auditoria: %v\n", err)
	}
	if resolved.InVault {
		a.commitVault(dev, "encrypt", target)
	}

	if a.plainMem != nil {
		// sent from the home: there is no file here to remove
	} else if *yes {
		_ = os.Remove(a.at(arquivo))
	} else if a.askRemove(arquivo) {
		_ = os.Remove(a.at(arquivo))
	} else {
		fmt.Fprintf(stderr, "aviso: o arquivo %s ainda existe em texto puro no disco. Remova-o ou proteja-o.\n", arquivo)
	}
	if len(added) > 0 {
		fmt.Fprintf(stdout, "variáveis adicionadas: %s\n", strings.Join(added, ", "))
	}
	if len(replaced) > 0 {
		fmt.Fprintf(stdout, "variáveis substituídas: %s\n", strings.Join(replaced, ", "))
	}
	return 0
}

func (a *App) cmdRun(args []string) int {
	stderr := a.stderr()
	idx := -1
	for i, arg := range args {
		if arg == "--" {
			idx = i
			break
		}
	}
	if idx < 0 {
		// An option error (run -f without a value) says so first.
		fs := a.flagSet("run")
		fs.String("f", ".env.enc", "arquivo .env.enc")
		if err := a.parseFlags(fs, args); err != nil {
			return 2
		}
		fmt.Fprintln(stderr, "erro: falta o -- antes do comando; uso: envguard run [ambiente ou projeto] -- <comando> [argumentos...]")
		return 2
	}
	pre := args[:idx]
	argv := append([]string(nil), args[idx+1:]...)
	if len(argv) == 0 {
		fmt.Fprintln(stderr, "erro: nenhum comando após --")
		return 2
	}

	fs := a.flagSet("run")
	file := fs.String("f", ".env.enc", "arquivo .env.enc")
	if err := a.parseFlags(fs, pre); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(stderr, "erro: argumentos inesperados antes de --")
		return 2
	}
	tag := ""
	if fs.NArg() == 1 {
		if flagSet(fs, "f") {
			fmt.Fprintln(stderr, "erro: use o ambiente ou -f, não os dois")
			return 2
		}
		tag = fs.Arg(0)
	}

	// The command must exist before an approval is spent on it (a.Exec is
	// the tests' fake runner).
	if a.Exec == nil {
		if err := runner.Find(argv[0]); err != nil {
			fmt.Fprintf(stderr, "erro: %v; nada foi pedido\n", err)
			return 127
		}
	}

	dev := a.loadDevice()
	if dev == nil {
		return 1
	}
	target, byDefault, err := a.pickNamed(*file, tag, flagSet(fs, "f"), "run")
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	if target.Twin != "" {
		fmt.Fprintf(stderr, "aviso: %s\n", twinWarning(target))
	}
	*file = target.Path

	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %s\n", readErr(*file, err))
		return 1
	}
	encFile, err := envfile.ParseEnc(data)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", *file, err)
		return 1
	}
	if plainKeys := encFile.PlainKeys(); len(plainKeys) > 0 {
		fmt.Fprintf(stderr, "erro: %s contém valores sem cifra (%s); proteja de novo no EnvGuard: Segredos → Mais ações → Proteger uma pasta\n", *file, strings.Join(plainKeys, ", "))
		return 1
	}

	if err := a.checkAccess(dev, target.Path, encFile); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}

	req, err := a.newRequest("run", target, argv)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao preparar pedido: %v\n", err)
		return 1
	}
	a.markDefault(req, target, byDefault)
	envs, err := a.addInherited(req, target)
	if err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	var names []string
	for _, l := range encFile.Vars() {
		names = append(names, l.Key)
	}
	for _, e := range envs {
		for _, l := range e.File.Vars() {
			if !slices.Contains(names, l.Key) {
				names = append(names, l.Key)
			}
		}
	}
	if req.SystemVars = request.SystemVarNames(names); len(req.SystemVars) > 0 {
		fmt.Fprintf(stderr, "EnvGuard: %s troca %s do terminal; o comando vai usar o valor do arquivo.\n", filepath.Base(target.Path), strings.Join(req.SystemVars, ", "))
	}

	auditLog := audit.Open(a.auditPath())
	// Fail closed: nothing is released or executed without being recorded first (G4).
	if err := auditLog.Append("requested", req.ID, req.AuditFields()); err != nil {
		fmt.Fprintf(stderr, "erro: não foi possível gravar a auditoria (%v); operação cancelada\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	base := a.runReleaser(dev.Config)
	if len(req.InheritNew) > 0 {
		// The first use after the inheritance changed: never the click alone
		// of the window without reauthentication (doc 06 §54, R57).
		base = a.releaser(dev.Config)
	}
	releaser := withNotice(base, a.approvalNotice(dev.Config, req))

	grant, err := releaser.Release(ctx, req)
	if err != nil {
		switch {
		case errors.Is(err, release.ErrExpired):
			_ = auditLog.Append("expired", req.ID, nil)
			fmt.Fprintln(stderr, "erro: pedido expirou sem resposta")
			return 3
		case errors.Is(err, release.ErrDenied):
			reason := "negado"
			var de *release.DenyError
			if errors.As(err, &de) {
				reason = de.Reason
			}
			_ = auditLog.Append("denied", req.ID, map[string]any{"reason": reason})
			fmt.Fprintln(stderr, deniedLine(reason))
			return 3
		default:
			text := a.failText(err)
			_ = auditLog.Append("error", req.ID, map[string]any{"error": text})
			fmt.Fprintf(stderr, "erro: %s\n", text)
			return 1
		}
	}
	if err := auditLog.Append("approved", req.ID, grant.AuditFields()); err != nil {
		fmt.Fprintf(stderr, "erro: não foi possível gravar a auditoria (%v); operação cancelada\n", err)
		return 1
	}

	data2, err := os.ReadFile(*file)
	if err != nil {
		_ = auditLog.Append("error", req.ID, map[string]any{"error": err.Error()})
		fmt.Fprintf(stderr, "erro ao reler %s: %v\n", *file, err)
		return 1
	}
	sum := sha256.Sum256(data2)
	if hex.EncodeToString(sum[:]) != req.FileSHA256 {
		reason := "arquivo alterado após a aprovação"
		_ = auditLog.Append("denied", req.ID, map[string]any{"reason": reason})
		fmt.Fprintln(stderr, deniedLine(reason))
		return 3
	}

	encFile, err = envfile.ParseEnc(data2)
	if err != nil {
		_ = auditLog.Append("error", req.ID, map[string]any{"error": err.Error()})
		fmt.Fprintf(stderr, "erro ao interpretar %s: %v\n", *file, err)
		return 1
	}
	if plainKeys := encFile.PlainKeys(); len(plainKeys) > 0 {
		_ = auditLog.Append("denied", req.ID, map[string]any{"reason": "valores sem cifra", "keys": plainKeys})
		fmt.Fprintf(stderr, "erro: %s contém valores sem cifra (%s); proteja de novo no EnvGuard: Segredos → Mais ações → Proteger uma pasta\n", *file, strings.Join(plainKeys, ", "))
		return 1
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		_ = auditLog.Append("error", req.ID, map[string]any{"error": err.Error()})
		fmt.Fprintf(stderr, "erro ao carregar identidade: %v\n", err)
		return 1
	}
	kvs, err := openValues(encFile, id, a.accessName(target.Path, encFile))
	if err != nil {
		_ = auditLog.Append("error", req.ID, map[string]any{"error": err.Error()})
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}

	if why := notEnv(kvs); why != "" {
		_ = auditLog.Append("denied", req.ID, map[string]any{"reason": why})
		fmt.Fprintln(stderr, "erro: "+why)
		return 1
	}

	inh, err := openInherited(envs, id)
	if err != nil {
		var de *release.DenyError
		if errors.As(err, &de) {
			_ = auditLog.Append("denied", req.ID, map[string]any{"reason": de.Reason})
			fmt.Fprintln(stderr, deniedLine(de.Reason))
			return 3
		}
		_ = auditLog.Append("error", req.ID, map[string]any{"error": err.Error()})
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	kvs = append(kvs, inheritedOnly(kvs, inh)...)

	env := runner.MergeEnv(os.Environ(), kvs)
	if err := auditLog.Append("executed", req.ID, map[string]any{"argv": argv, "replaces_process": runner.ReplacesProcess}); err != nil {
		fmt.Fprintf(stderr, "erro: não foi possível gravar a auditoria (%v); operação cancelada\n", err)
		return 1
	}

	// The terminal tells the approval too, not only the denial (issue #31):
	// names and counts only, never a value.
	fmt.Fprintln(stderr, approvedLine(len(kvs), *file, argv))

	execFn := a.Exec
	if execFn == nil {
		execFn = runner.Run
	}
	code, err := execFn(argv, env)
	if err != nil {
		_ = auditLog.Append("error", req.ID, map[string]any{"error": err.Error()})
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 127
	}
	if !runner.ReplacesProcess {
		_ = auditLog.Append("exited", req.ID, map[string]any{"code": code})
	}
	return code
}

func (a *App) cmdCheck(args []string) int {
	stderr := a.stderr()
	stdout := a.stdout()
	cwd := a.cwd()

	var files []string
	if len(args) == 0 {
		a1, _ := filepath.Glob(".env.enc")
		a2, _ := filepath.Glob(".env.*.enc")
		files = append(a1, a2...)
	} else {
		for i, arg := range args {
			if arg == "--" {
				files = append(files, args[i+1:]...)
				break
			}
			if len(arg) > 1 && strings.HasPrefix(arg, "-") {
				fmt.Fprintf(stderr, "erro: opção desconhecida: %s\n\n%s", arg, commandHelp["check"])
				return 2
			}
			files = append(files, arg)
		}
	}

	var errs []string
	if out, err := runGit(cwd, "ls-files"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			base := filepath.Base(line)
			// Templates (.env.example etc.) hold variable names, not secrets, and
			// are usually versioned on purpose.
			if strings.HasPrefix(base, ".env") && !strings.HasSuffix(base, ".enc") && !isEnvTemplate(base) {
				errs = append(errs, "arquivo .env rastreado pelo git: "+line)
			}
		}
	}

	// Doc 05 §4: the project's files in the vault are checked too, and a file
	// both here and in the vault gets a warning.
	var vaultFiles []string
	if len(args) == 0 {
		if vt, ok := a.vaultTarget(filepath.Join(cwd, ".env.enc")); ok {
			dir := filepath.Dir(vt.Path)
			v1, _ := filepath.Glob(filepath.Join(dir, ".env.enc"))
			v2, _ := filepath.Glob(filepath.Join(dir, ".env.*.enc"))
			for _, v := range append(v1, v2...) {
				twin := false
				for _, f := range files {
					if filepath.Base(f) == filepath.Base(v) {
						twin = true
						fmt.Fprintf(stderr, "aviso: %s\n", twinWarning(encTarget{ProjectFile: f}))
					}
				}
				if !twin {
					vaultFiles = append(vaultFiles, v)
				}
			}
		}
	}
	for _, f := range vaultFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			errs = append(errs, readErr(f, err))
			continue
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			errs = append(errs, fmt.Sprintf("falha ao interpretar %s: %v", f, err))
			continue
		}
		if pk := enc.PlainKeys(); len(pk) > 0 {
			errs = append(errs, fmt.Sprintf("valores sem cifra em %s: %s", f, strings.Join(pk, ", ")))
		}
	}

	for _, f := range files {
		if ignored, _ := isGitIgnored(cwd, f); ignored {
			errs = append(errs, "arquivo ignorado pelo git: "+f)
		}
		data, err := os.ReadFile(f)
		if err != nil {
			errs = append(errs, readErr(f, err))
			continue
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			errs = append(errs, fmt.Sprintf("falha ao interpretar %s: %v", f, err))
			continue
		}
		if pk := enc.PlainKeys(); len(pk) > 0 {
			errs = append(errs, fmt.Sprintf("valores sem cifra em %s: %s", f, strings.Join(pk, ", ")))
		}
	}

	if _, err := os.Stat(".env"); err == nil {
		fmt.Fprintln(stderr, "aviso: arquivo .env em texto puro existe no diretório")
	}
	matches, _ := filepath.Glob(".env.*")
	for _, m := range matches {
		if !strings.HasSuffix(m, ".enc") && !isEnvTemplate(m) {
			fmt.Fprintf(stderr, "aviso: arquivo %s em texto puro existe no diretório\n", m)
		}
	}

	for _, e := range errs {
		fmt.Fprintf(stderr, "erro: %s\n", e)
	}
	if len(errs) > 0 {
		return 1
	}
	fmt.Fprintln(stdout, "OK")
	return 0
}

func (a *App) cmdHook(args []string) int {
	stderr := a.stderr()
	stdout := a.stdout()
	if len(args) < 1 || args[0] != "install" {
		fmt.Fprintln(stderr, "erro: uso: envguard hook install [--force]")
		return 2
	}
	fs := a.flagSet("hook install")
	force := fs.Bool("force", false, "substituir hook existente")
	if err := a.parseFlags(fs, args[1:]); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "erro: argumentos inesperados")
		return 2
	}

	cwd := a.cwd()
	root := gitRoot(cwd)
	if root == "" {
		fmt.Fprintln(stderr, "erro: não está em um repositório git")
		return 1
	}
	hooksDir, err := gitHooksDir(root)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao localizar hooks: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "erro ao criar diretório de hooks: %v\n", err)
		return 1
	}
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if existing, err := os.ReadFile(hookPath); err == nil {
		if !strings.Contains(string(existing), "# envguard-hook") && !*force {
			fmt.Fprintln(stderr, "erro: hook pre-commit já existe sem o marcador do EnvGuard; use --force")
			return 1
		}
	}

	content := hookScript
	if err := writeFileAtomic(hookPath, []byte(content), 0o755); err != nil {
		fmt.Fprintf(stderr, "erro ao instalar hook: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "hook instalado em %s\n", hookPath)
	return 0
}

func (a *App) cmdLog(args []string) int {
	stderr := a.stderr()
	stdout := a.stdout()
	fs := a.flagSet("log")
	verify := fs.Bool("verify", false, "verifica a integridade da auditoria")
	n := fs.Int("n", 20, "número de eventos")
	web := fs.Bool("web", false, "abre a auditoria numa página local do navegador")
	if err := a.parseFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "erro: argumentos inesperados")
		return 2
	}
	path := a.auditPath()
	if path == "" {
		fmt.Fprintln(stderr, "erro: não foi possível determinar o arquivo de auditoria")
		return 1
	}
	if *web {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		open := a.openPage
		srv := &logpage.Server{Path: path, OpenBrowser: open, Out: stderr, Summary: a.auditSummary}
		if err := srv.Run(ctx); err != nil {
			fmt.Fprintf(stderr, "erro: %v\n", err)
			return 1
		}
		return 0
	}
	if *verify {
		count, err := audit.Verify(path)
		if err != nil {
			fmt.Fprintf(stderr, "erro: auditoria inválida: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "auditoria íntegra: %d eventos\n", count)
		return 0
	}

	events, err := audit.ReadAll(path)
	if err != nil {
		fmt.Fprintf(stderr, "erro ao ler auditoria: %v\n", err)
		return 1
	}
	limit := *n
	if limit < 0 {
		limit = 0
	}
	if len(events) > limit {
		events = events[len(events)-limit:]
	}
	for _, ev := range events {
		fmt.Fprintln(stdout, formatAuditEvent(ev, a.auditSummary))
	}
	return 0
}

func (a *App) installHookIfMissing(root string) {
	hooksDir, err := gitHooksDir(root)
	if err != nil {
		return
	}
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if existing, err := os.ReadFile(hookPath); err == nil {
		switch {
		case !strings.Contains(string(existing), hookMarker):
			fmt.Fprintf(a.stderr(), "aviso: hook pre-commit já existe; use envguard hook install --force para substituir\n")
		case string(existing) != hookScript:
			_ = writeFileAtomic(hookPath, []byte(hookScript), 0o755) // older EnvGuard hook
		}
		return
	}
	if err := writeFileAtomic(hookPath, []byte(hookScript), 0o755); err != nil {
		fmt.Fprintf(a.stderr(), "aviso: não foi possível instalar o hook: %v\n", err)
	}
}

func (a *App) warnGitHistory(root, plainFile string) {
	absPlain, err := filepath.Abs(plainFile)
	if err != nil {
		absPlain = plainFile
	}
	rel, err := filepath.Rel(root, absPlain)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = plainFile
	}
	out, err := runGit(root, "log", "--all", "--format=%h", "--", filepath.ToSlash(rel))
	if err == nil && strings.TrimSpace(out) != "" {
		fmt.Fprintf(a.stderr(), "aviso: o histórico do Git já contém %s: rotacione esses segredos\n", plainFile)
	}
}

// envTemplates are the names init tries, in order, when there is no .env.
var envTemplates = envfile.Templates

func isEnvTemplate(name string) bool { return envfile.IsTemplate(name) }

// findEnvTemplate returns the first template that is a regular file here.
func (a *App) findEnvTemplate() string {
	for _, name := range envTemplates {
		if info, err := os.Lstat(a.at(name)); err == nil && info.Mode().IsRegular() {
			return name
		}
	}
	return ""
}

func (a *App) askRemove(path string) bool {
	return a.askYes(fmt.Sprintf("Remover %s?", path))
}

func (a *App) askYes(question string) bool {
	fmt.Fprintf(a.stderr(), "%s (s/N) ", question)
	line, err := bufio.NewReader(a.stdin()).ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "s" || line == "sim" || line == "y" || line == "yes"
}

// at resolves a path given on the command line against the working folder, so
// the home can run the same commands for a folder it was given.
func (a *App) at(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(a.cwd(), p)
}

func (a *App) cwd() string {
	d, _ := a.getwd()
	return d
}

type clientJSONAuth struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

func parseClientJSON(data []byte) (string, string, error) {
	var doc struct {
		Installed *clientJSONAuth `json:"installed"`
		Web       *clientJSONAuth `json:"web"`
		ClientID  string          `json:"client_id"`
		Secret    string          `json:"client_secret"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", "", err
	}
	pick := func(p *clientJSONAuth) (string, string, bool) {
		if p == nil || p.ClientID == "" || p.ClientSecret == "" {
			return "", "", false
		}
		return p.ClientID, p.ClientSecret, true
	}
	if id, sec, ok := pick(doc.Installed); ok {
		return id, sec, nil
	}
	if id, sec, ok := pick(doc.Web); ok {
		return id, sec, nil
	}
	if doc.ClientID != "" && doc.Secret != "" {
		return doc.ClientID, doc.Secret, nil
	}
	return "", "", errors.New("formato inválido")
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".envguard-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// absPath returns p as an absolute path, or p itself if that fails. The audit keeps
// absolute paths so envguard home can list the project later.
func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func namesFromVars(lines []envfile.Line) []string {
	var out []string
	for _, l := range lines {
		if l.IsVar {
			out = append(out, l.Key)
		}
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func ensureGitignore(dir string, extra ...string) {
	path := filepath.Join(dir, ".gitignore")
	content, _ := os.ReadFile(path)
	lines := strings.Split(string(content), "\n")
	present := map[string]bool{}
	for _, l := range lines {
		present[strings.TrimSpace(l)] = true
	}
	need := []string{".env", ".env.*", "!.env.enc", "!.env.*.enc"}
	for _, t := range envTemplates {
		need = append(need, "!"+t) // templates stay versionable
	}
	need = append(need, extra...)
	var missing []string
	for _, n := range need {
		if !present[n] {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if len(strings.TrimSpace(string(content))) > 0 {
		_, _ = f.WriteString("\n")
	}
	_, _ = f.WriteString("# EnvGuard\n")
	for _, n := range missing {
		_, _ = f.WriteString(n + "\n")
	}
}

func gitRoot(cwd string) string {
	out, err := runGit(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return out
}

func gitHooksDir(root string) (string, error) {
	out, err := runGit(root, "rev-parse", "--git-path", "hooks")
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(out) {
		return out, nil
	}
	return filepath.Join(root, out), nil
}

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	winmode.HideConsole(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func isGitIgnored(cwd, file string) (bool, error) {
	cmd := exec.Command("git", "-C", cwd, "check-ignore", "-q", "--", file)
	winmode.HideConsole(cmd)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// deniedLine is the terminal line of a denied request: "erro: pedido
// approvedLine is what run says once the request is approved, before the
// command starts (issue #31): "EnvGuard: aprovado. Rodando tsx watch
// src/server.ts com 12 variáveis de api.env.enc."
func approvedLine(n int, file string, argv []string) string {
	cmd := strings.Join(argv, " ")
	if len(cmd) > 80 {
		cmd = cmd[:77] + "..."
	}
	vars := "1 variável"
	if n != 1 {
		vars = fmt.Sprintf("%d variáveis", n)
	}
	return fmt.Sprintf("EnvGuard: aprovado. Rodando %s com %s de %s.", cmd, vars, filepath.Base(file))
}

// negado." when the person clicked Negar, with the reason otherwise.
func deniedLine(reason string) string {
	switch reason {
	case "", "negado", "negado pelo usuário":
		return "erro: pedido negado."
	}
	return "erro: pedido negado: " + strings.TrimSuffix(reason, ".") + "."
}

func formatAuditEvent(ev audit.Event, summary func(audit.Event) string) string {
	ts := ev.Time.Local().Format("02/01/2006 15:04:05")
	line := ts + "  " + eventLabel(ev.Type)
	if s := summary(ev); s != "" {
		line += ": " + oneLine(s)
	}
	return line
}

// eventLabel names an audit event type for people, as the Auditoria page does.
func eventLabel(t string) string {
	if t == "projects" {
		return "projetos"
	}
	return logpage.TypeLabel(t)
}

func shortField(ev audit.Event) string { return summaryOf(ev, vaultRelLabel) }

// auditSummary is shortField with the projects by their name now in the
// registry, as the tables show them (item 12 do reteste).
func (a *App) auditSummary(ev audit.Event) string {
	return summaryOf(ev, func(rel, name string) string {
		if l := a.vaultLabel(rel); l != rel {
			return l
		}
		return vaultRelLabel(rel, name)
	})
}

// summaryOf is the short summary of an event; label names a file of the
// vault by its path there and the project name the event recorded.
func summaryOf(ev audit.Event, label func(rel, name string) string) string {
	switch ev.Type {
	case "requested":
		// Only run carries the person's own command; the others are named by
		// what they do (achado A9 do manual).
		if op, _ := ev.Fields["op"].(string); op != "" && op != "run" {
			return opSummary(op, ev.Fields, label)
		}
		return argvLine(ev.Fields["argv"])
	case "executed":
		return argvLine(ev.Fields["argv"])
	case "rotation":
		how, _ := ev.Fields["result"].(string)
		return "roteiro " + how
	case "rotated":
		how, _ := ev.Fields["result"].(string)
		return joinAny(ev.Fields["vars"]) + " · " + how
	case "edited", "exported", "deleted", "init", "tag", "rename", "organize", "vault", "encrypt":
		if n, ok := ev.Fields["files"].([]any); ok {
			return count(len(n), "arquivo", "arquivos")
		}
		if n, ok := ev.Fields["files"].(float64); ok {
			return count(int(n), "arquivo", "arquivos")
		}
		if s, ok := ev.Fields["vault"].(string); ok && s != "" {
			name, _ := ev.Fields["project_name"].(string)
			return label(s, name) // never "local/…" (item 12 do reteste)
		}
		for _, k := range []string{"file", "entry", "where"} {
			if s, ok := ev.Fields[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	case "denied":
		return fmt.Sprint(ev.Fields["reason"])
	case "approved":
		switch ev.Fields["method"] {
		case keystore.MethodTOTP:
			return "app autenticador"
		case keystore.MethodPasskey:
			if n, _ := ev.Fields["passkey_name"].(string); n != "" {
				return "passkey " + n
			}
			return "passkey"
		case release.MethodConfirm:
			return "clique, sem novo código"
		case release.MethodRecovery:
			return "chave de recuperação"
		}
		return fmt.Sprint(ev.Fields["email"])
	case "config":
		if _, ok := ev.Fields["vault_remote"]; ok {
			return connectVaultLabel
		}
		if dir, ok := ev.Fields["default_folder"].(string); ok {
			from, _ := ev.Fields["from"].(string)
			to, _ := ev.Fields["to"].(string)
			if from == "" {
				from = "nenhum"
			}
			return fmt.Sprintf("ambiente padrão de %s: %s → %s", filepath.Base(dir), from, to)
		}
		if k, ok := ev.Fields["passkey_added"].(string); ok {
			return "passkey cadastrada: " + fmt.Sprint(ev.Fields["passkey_name"]) + " (" + k + ")"
		}
		if k, ok := ev.Fields["passkey_removed"].(string); ok {
			return "passkey removida: " + fmt.Sprint(ev.Fields["passkey_name"]) + " (" + k + ")"
		}
		if n, ok := ev.Fields["phone_swapped"].(string); ok {
			return "celular trocado: " + n + " no lugar de " + fmt.Sprint(ev.Fields["phones_removed"])
		}
		if _, ok := ev.Fields["passkey_preferred"].(string); ok {
			return "passkey padrão na aprovação: " + fmt.Sprint(ev.Fields["passkey_name"])
		}
		if v, ok := ev.Fields["default_method"].(string); ok {
			if v == keystore.DefaultCode {
				return "padrão na aprovação: código do app autenticador"
			}
			return "padrão na aprovação: login com o Google"
		}
		if v, ok := ev.Fields["reauth_window_sec"].(float64); ok {
			return windowSentence(int(v), "")
		}
		if v, ok := ev.Fields["app_window"].(bool); ok {
			if v {
				return "abrir em janela própria"
			}
			return "abrir no navegador padrão"
		}
		if ev.Fields["app_window_cleared"] == true {
			return "janela limpa"
		}
		if v, ok := ev.Fields["approval_notice"].(bool); ok {
			if v {
				return "avisos de aprovação ligados"
			}
			return "avisos de aprovação desligados"
		}
		if _, ok := ev.Fields["approval_notice_windows"]; ok {
			return "avisos do Windows registrados para o WSL"
		}
		return ""
	case "setup":
		if ev.Fields["method"] == keystore.MethodTOTP {
			return "app autenticador"
		}
		return joinAny(ev.Fields["emails"])
	case "projects":
		folder, _ := ev.Fields["folder"].(string)
		switch ev.Fields["action"] {
		case "migrate":
			return "projetos no formato novo"
		case "rename":
			return fmt.Sprintf("nome trocado: %v → %v", ev.Fields["from"], ev.Fields["to"])
		case "join":
			into, _ := ev.Fields["project_name"].(string)
			from, _ := ev.Fields["from_name"].(string)
			if into != "" && from != "" {
				return fmt.Sprintf("%s juntado a %s", from, into)
			}
			return "projetos juntados"
		case "add_folder":
			return "pasta incluída: " + folder
		case "remove_folder":
			return "pasta retirada: " + folder
		case "create":
			return fmt.Sprintf("projeto criado: %v", ev.Fields["project_name"])
		case "delete":
			return fmt.Sprintf("projeto vazio excluído: %v", ev.Fields["project_name"])
		case "confirm":
			return fmt.Sprintf("nome conferido: %v", ev.Fields["project_name"])
		case "attach_key":
			return fmt.Sprintf("chave SSH anexada a %v", ev.Fields["project_name"])
		case "detach_key":
			return fmt.Sprintf("chave SSH tirada de %v", ev.Fields["project_name"])
		case "key_projects":
			return fmt.Sprintf("projetos da chave SSH mudados: %v", ev.Fields["project_name"])
		case "attach_safe":
			return fmt.Sprintf("arquivo seguro anexado a %v", ev.Fields["project_name"])
		case "detach_safe":
			return fmt.Sprintf("arquivo seguro tirado de %v", ev.Fields["project_name"])
		case "detach_file":
			return fmt.Sprintf("arquivo tirado de %v: %v", ev.Fields["project_name"], ev.Fields["to"])
		}
		return ""
	case "ssh":
		return sshSummary(ev.Fields)
	case "safe":
		return safeSummary(ev.Fields)
	case "recovery_created":
		return "chave de recuperação nova"
	case "exited":
		return fmt.Sprint(ev.Fields["code"])
	case "error":
		return fmt.Sprint(ev.Fields["error"])
	default:
		return ""
	}
}

func joinAny(v any) string {
	switch t := v.(type) {
	case []string:
		return strings.Join(t, " ")
	case []any:
		parts := make([]string, 0, len(t))
		for _, x := range t {
			parts = append(parts, fmt.Sprint(x))
		}
		return strings.Join(parts, " ")
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// vaultRelLabel names a file of the vault by its path there (rel) as the
// tables do: "loja-api · .env.enc", "A organizar · dev.env.enc", never
// "local/loja-api/.env.enc" (item 12 do reteste). name is the project's name
// in the registry when the event has it.
func vaultRelLabel(rel, name string) string {
	parts := strings.Split(rel, "/")
	if parts[0] == projects.OrganizeDir && len(parts) > 1 {
		return "Arquivos sem projeto · " + strings.Join(parts[1:], "/")
	}
	n := 3
	if parts[0] == "local" {
		n = 2
	}
	if len(parts) <= n {
		return rel
	}
	if name == "" {
		name = parts[n-1]
	}
	return name + " · " + strings.Join(parts[n:], "/")
}

// connectVaultLabel names Conectar o repositório in the audit summary, the
// Último of the home and the log (reteste: not just "configuração").
const connectVaultLabel = "conectar o repositório do cofre"

// opSummary names a request by what it asks, for the audit summary.
func opSummary(op string, f map[string]any, label func(rel, name string) string) string {
	labels := map[string]string{
		"rotate": "trocar todas as chaves", "edit": "editar", "export": "baixar uma cópia", "export_all": "baixar uma cópia", "delete": "excluir",
		"config": "mudar a configuração", "recipients-add": "dar acesso a outro computador",
		"recipients-remove": "tirar o acesso de um computador", "recipients-recover": "abrir o cofre com a chave de recuperação",
		"recovery-new": "criar outra chave de recuperação", "recovery-close": "fechar a chave de recuperação anterior", "recipients-complete": "completar o acesso", "access-check": "conferir quem tem acesso", "vault-remove": "excluir um projeto do cofre",
		"update": "atualizar o EnvGuard", "uninstall": "desinstalar o EnvGuard",
		"passkey-add": "cadastrar uma passkey", "passkey-remove": "remover uma passkey",
		"phone-add": "parear um celular", "phone-remove": "remover um celular", "phone-lost": "trocar o celular perdido", "wsl": "usar também no WSL",
		"ssh": "conectar por SSH", "ssh-test": "testar a conexão", "ssh-read": "ler a identificação do servidor", "ssh-install": "instalar uma chave SSH", "ssh-remove-old": "tirar a chave antiga",
		"ssh-host": "aceitar a nova identificação", "ssh-delete": "excluir a chave SSH", "ssh-file-delete": "apagar o arquivo de uma chave SSH",
		"safe-download": "baixar um arquivo seguro", "safe-replace": "substituir um arquivo seguro", "safe-delete": "excluir um arquivo seguro",
	}
	s := labels[op]
	if s == "" {
		s = op
	}
	if strings.HasPrefix(op, "safe-") {
		if n, _ := f["safe_name"].(string); n != "" {
			return s + " · " + n
		}
	}
	if strings.HasPrefix(op, "ssh") {
		if n, _ := f["server"].(string); n != "" {
			return s + " · " + n
		}
		if n, _ := f["ssh_key"].(string); n != "" {
			return s + " · " + n
		}
		return s
	}
	if argv, ok := f["argv"].([]any); op == "config" && ok && len(argv) >= 2 && argv[0] == "vault" && argv[1] == "remote" {
		return connectVaultLabel
	}
	if n, ok := f["files"].([]any); ok && len(n) > 1 {
		return fmt.Sprintf("%s · %d arquivos", s, len(n))
	}
	if v, ok := f["vault"].(string); ok && v != "" {
		name, _ := f["project_name"].(string)
		return s + " · " + label(v, name)
	}
	if n, ok := f["files"].([]any); ok && len(n) == 1 {
		if m, ok := n[0].(map[string]any); ok {
			if l, _ := m["label"].(string); l != "" {
				return s + " · " + l // "exportar · loja-api · .env.enc"
			}
		}
	}
	if v, ok := f["file"].(string); ok && v != "" {
		if name, _ := f["project_name"].(string); name != "" {
			return s + " · " + name + " · " + filepath.Base(v)
		}
		return s + " · " + filepath.Base(v)
	}
	if n, ok := f["files"].([]any); ok && len(n) > 0 {
		return s + " · " + count(len(n), "arquivo", "arquivos")
	}
	return s
}
