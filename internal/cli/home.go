package cli

import (
	"context"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/phone"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
	"github.com/americofreitasjr/envguard/internal/winmode"
)

// cmdHome serves the local home page (doc 04 §4.2). The page never decrypts:
// editing and exporting start their own request, whose approval page comes in
// the home's window (doc 06 §27.3, homelend.go).
// On a computer not yet configured it opens the setup instead, like
// `envguard` alone: the Start menu shortcut runs `home`.
func (a *App) cmdHome(args []string) int {
	if len(args) == 0 {
		return a.start()
	}
	return a.runHome(args, "")
}

// start is `envguard` without arguments: the setup on a computer not yet
// configured, otherwise the home (doc 06, decision 5).
func (a *App) start() int {
	if p := a.devicePath(); p != "" {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return a.setupWeb(false)
		}
	}
	return a.runHome(nil, "")
}

// initFromHome is `envguard init` without options: the home opens "Proteger
// um projeto" for the current folder (doc 06 §13.1); nothing is done here.
func (a *App) initFromHome() int {
	if a.loadDeviceQuiet() == nil {
		fmt.Fprintln(a.stderr(), "erro: este computador ainda não foi configurado. Comece com: envguard (num terminal fora do agente de IA)")
		return 1
	}
	// Any error of the plan (already protected, invalid folder, unreadable
	// .env) is said in the terminal at once, without opening the home for it
	// (doc 06 §30.13).
	if a.cwd() != "" {
		if _, err := a.planProtect(a.cwd()); err != nil {
			var tagged taggedProtected
			switch {
			case errors.As(err, &tagged):
				fmt.Fprintln(a.stderr(), "erro: "+tagged.terminal())
			case errors.Is(err, errAlreadyProtected):
				fmt.Fprintln(a.stderr(), "erro: este projeto já está protegido. Para mudar valores: envguard edit, ou Editar no EnvGuard (envguard).")
			default:
				fmt.Fprintln(a.stderr(), "erro: "+strings.TrimSuffix(err.Error(), ".")+".")
			}
			return 1
		}
	}
	return a.runHome(nil, homepage.ProtectStart(a.cwd()))
}

func (a *App) runHome(args []string, startPath string) int {
	stderr := a.stderr()
	fs := a.flagSet("app")
	var scan stringList
	fs.Var(&scan, "scan", "pasta para procurar arquivos .env.enc (pode repetir)")
	detached := fs.Bool("janela", false, "EnvGuard já separado do terminal (uso interno)")
	start := fs.String("inicio", "", "tela em que o EnvGuard separado abre (uso interno)")
	closeIt := fs.Bool("fechar", false, "fecha o EnvGuard aberto")
	followUp := fs.Bool("seguir-atualizacao", false, "versão nova depois de atualizar (uso interno)")
	if err := a.parseFlags(fs, args); err != nil {
		return 2
	}
	if *detached && *start != "" {
		startPath = *start
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "erro: argumentos inesperados")
		return 2
	}
	if *closeIt {
		return a.closeOpenHome()
	}
	if *followUp {
		// The new version after an update (doc 06 §29.2): the token comes
		// from the old process by the standard input, never by an argument.
		in, out, after := followIO()
		tok, port, err := readFollowToken(in)
		if !*detached || err != nil {
			fmt.Fprintln(stderr, "erro: --seguir-atualizacao é de uso interno da atualização; abra o EnvGuard normalmente")
			return 2
		}
		if port > 0 && a.HomePort == 0 {
			// The port the old home held and the window goes to.
			a.HomePort = port
		}
		a.follow = &followChild{token: tok, out: out, after: after}
	}
	for _, d := range scan {
		if info, err := os.Stat(d); err != nil || !info.IsDir() {
			fmt.Fprintf(stderr, "erro: %s não é uma pasta\n", d)
			return 2
		}
	}
	// Doc 06 §27.7: on WSL, Linux and macOS, with the application window,
	// the home runs apart and the terminal comes back.
	if !*detached && a.givesTerminalBack() {
		return a.startDetachedHome(scan, startPath)
	}
	if !*detached && a.reopenedOpenHome(startPath) {
		return 0
	}
	if *detached {
		a.apart = true
	}
	if *detached && !a.Window {
		// Apart from the terminal, what would go there goes to home.log.
		out := winmode.Open(a.auditPath())
		a.Stdout, a.Stderr = out, out
		code := a.serveHome(scan, startPath, true)
		out.Finish(code)
		return code
	}
	return a.serveHome(scan, startPath, false)
}

// reopenedOpenHome asks the home already open on this computer to show
// startPath again, and says where it opened: in its window or in the
// browser (achados 12 e 115 da bateria de QA).
func (a *App) reopenedOpenHome(startPath string) bool {
	port := a.homePort()
	if port <= 0 {
		return false
	}
	ok, err := homepage.OpenExisting(port, startPath, install.Current().ID)
	if err != nil {
		// The setup is ending in another process: neither a second setup
		// nor a second home (doc 06 §29.7).
		fmt.Fprintln(a.stderr(), "EnvGuard: "+err.Error()+".")
		return true
	}
	if !ok {
		return false
	}
	where := "no navegador"
	if a.tracksWindow() {
		where = "na janela do EnvGuard"
	}
	fmt.Fprintf(a.stderr(), "EnvGuard: o EnvGuard já estava aberto; abri de novo %s.\n", where)
	return true
}

// serveHome serves the home until it closes: Ctrl+C, the time limit, the
// window closing (doc 06 §27.7), `envguard --fechar`, an update or
// Desinstalar. detached is the home apart from the terminal (home --janela),
// started because the window is there: its page says so from the start.
func (a *App) serveHome(scan stringList, startPath string, detached bool) int {
	stderr := a.stderr()
	path := a.auditPath()
	if path == "" {
		fmt.Fprintln(stderr, "erro: não foi possível determinar o arquivo de auditoria")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	open := a.openAppPage
	a.send = newGitQueue(a)
	a.settlePhoneSwap()
	defer func() {
		// Closing the home waits for the round in progress and runs a final
		// one for what is pending (doc 06 §25.2 and §25.8).
		a.send.close(2 * vault.GitTimeout)
		a.send = nil
	}()
	// The approval's details ask git about the project: by the git queue.
	// A job of the queue that makes a request runs it in place.
	q := a.send
	defer request.SetAround(func(run func()) {
		if q.inJob.Load() {
			run()
			return
		}
		<-q.job(run)
	})()
	hv := &homeVault{a: a}
	if a.annexOf() != nil {
		go func() { _ = a.annexSync() }() // what the WSL did not get yet
	}
	hv.startSync()
	a.ghReady() // asked once, by the git queue, before the modal of connecting opens (doc 06 §32.5)
	hu := newHomeUpdate(a)
	go hu.watch(ctx.Done())
	if a.OpenBrowser == nil && a.HomePort >= 0 { // not in tests
		go a.healShortcut()
	}
	un := newHomeUninstall(a)
	aw := &homeAppWindow{a: a, stop: ctx.Done()}
	inst := install.Current()
	// The home closes with its window (doc 06 §27.7) or from the terminal
	// (envguard --fechar, §27.8).
	served := make(chan struct{})
	defer close(served)
	windowGone := make(chan struct{})
	closedWhy := make(chan string, 2) // printed after the page closes
	tracked := a.tracksWindow()
	assumeWindow := detached && tracked
	srvc := make(chan *homepage.Server, 1) // the page, for the watch below
	if tracked {
		watch := newWindowWatch()
		watch.assumed = assumeWindow
		var page *homepage.Server
		watch.expire = func(t time.Time, inWindow bool) {
			if page == nil {
				page = <-srvc
			}
			page.SetInWindow(inWindow)
			page.SetExpires(t)
		}
		go func() {
			switch watch.run(served) {
			case watchClosed:
				closedWhy <- "EnvGuard: a janela do EnvGuard fechou; o EnvGuard encerrou."
				close(windowGone)
			case watchTimeout:
				close(windowGone)
			}
		}()
	}
	closeAsked := make(chan struct{})
	var askOnce sync.Once
	var ctlMu sync.Mutex
	cctx, cancelControl := context.WithCancel(ctx)
	defer func() {
		ctlMu.Lock()
		cancelControl()
		ctlMu.Unlock()
	}()
	// The control port of --fechar opens only in the home that serves (not
	// in a second `envguard` that only reopened it); a failure is logged.
	startControl := func() {
		port := instance.ControlPort(a.homePort())
		if port <= 0 {
			return
		}
		ctlMu.Lock()
		c := cctx
		ctlMu.Unlock()
		if err := instance.ServeClose(c, port, inst.ID, a.controlFile(port), func() { askOnce.Do(func() { close(closeAsked) }) }, a.wslWindowExtras()...); err != nil {
			fmt.Fprintf(stderr, "EnvGuard: aviso: fechar pelo terminal (envguard --fechar) não vai funcionar neste EnvGuard: %v\n", err)
		}
	}
	// After an update, the new version takes the control port (handOver);
	// if it does not start, this home serves it again.
	stopControl := func() {
		ctlMu.Lock()
		cancelControl()
		ctlMu.Unlock()
		waitPortFree(instance.ControlPort(a.homePort()), 2*time.Second)
	}
	restartControl := func() {
		ctlMu.Lock()
		cctx, cancelControl = context.WithCancel(ctx)
		ctlMu.Unlock()
		startControl()
	}
	closeHome := make(chan struct{})
	go func() {
		select {
		case <-hu.done:
		case <-un.stopped:
		case <-windowGone:
		case <-closeAsked:
			closedWhy <- "EnvGuard: o EnvGuard encerrou a pedido do terminal (envguard --fechar)."
		case <-served:
			return
		}
		close(closeHome)
	}()
	// One name for this computer on the side bar, in the titles and in
	// PASTAS: the one given in the setup, else the system's (achado 47 da
	// bateria de QA).
	name := a.machineName()
	if a.OpenBrowser == nil && a.HomePort >= 0 { // not in tests: the title is global
		instance.SetWhere(name)
	}
	// The page actions that write from what git says ask the git queue for
	// an answer it does not have yet, never guess it (doc 06 §25.8).
	sure := a.sure()
	srv := &homepage.Server{
		Notice:           a.send.takeAlert,
		Git:              a.send.book,
		Vault:            hv.view,
		VaultSync:        hv.sync,
		VaultTest:        hv.test,
		VaultConnect:     hv.connect,
		VaultCreate:      hv.create,
		VaultCheckKey:    hv.checkKey,
		VaultGrant:       hv.grant,
		VaultRevoke:      hv.revoke,
		VaultConfer:      a.confer,
		VaultRemove:      hv.removeEntry,
		VaultEmpty:       hv.empty,
		RemoveEmpty:      sure.homeVault().removeEmpty,
		SSH:              a.sshActions(),
		Safe:             a.safeActions(),
		VaultLink:        sure.homeVault().link,
		VaultMove:        hv.moveInGit,
		LinkCandidates:   hv.linkCandidates,
		ForgetSearch:     forgetSearch,
		GhReady:          a.ghReady,
		GhCreate:         a.ghCreateFromHome,
		ProtectPlan:      a.protectPlan,
		SetWindow:        a.setWindowFromHome,
		PasskeyAdd:       a.addPasskeyFromHome,
		PasskeyRemove:    a.removePasskeyFromHome,
		PhoneAdd:         a.addPhoneFromHome,
		PhoneRemove:      a.removePhoneFromHome,
		PhoneLost:        a.lostPhoneFromHome,
		PasskeyPreferred: a.setPreferredPasskey,
		DefaultMethod:    func(m string) (string, error) { return a.annexAfter(a.setDefaultMethod(m)) },
		PasskeyHintOff:   a.hidePasskeyHint,
		WSL:              a.wslView,
		WSLUse:           a.annexWSLFromHome,
		WSLRetry:         a.retryWSL,
		WSLHintOff:       a.hideWSLHint,
		Update:           hu.view,
		UpdateCheck:      hu.check,
		UpdateInstall:    hu.install,
		UpdateAuto:       hu.setCheckOnOpen,
		AppWindow:        aw.view,
		AppWindowSet:     aw.set,
		AppWindowClear:   aw.clear,
		Notices:          a.noticesView,
		NoticesSet:       a.setNotices,
		NoticesTest:      a.testNotice,
		NoticesRegister:  a.registerWSLNotices,
		Uninstall:        un.view,
		UninstallRun:     un.run,
		RemoveHook:       un.removeHook,
		Uninstalled:      un.finished,
		UninstallLeft:    un.leftovers,
		Stop:             closeHome,
		Started:          startControl,
		Timeout:          homeTimeout(),
		StartPath:        startPath,
		SinglePort:       a.homePort(),
		Install:          inst.ID,
		InstallName:      name,
		InstallSide:      inst.Side,
		TitleSide:        a.HomePort >= 0 && inst.OtherSide(), // tests (HomePort -1) never look at /mnt/c
		NewRecovery:      a.newRecoveryFromHome,
		IncludeRecovery:  a.completeDoors,
		CloseOldRecovery: a.closeOldRecovery,
		Protect:          a.protectInGit,
		RecoveryFolder:   a.recoveryFolderFromHome,
		RecoveryDelete:   a.recoveryDeleteFromHome,
		RecoveryPrevious: a.recoveryPreviousDeleteFromHome,
		RecoveryPlaces:   a.recoveryPlaces,
		RecoveryMove:     a.recoveryMoveFromHome,
		RecoveryCheck:    a.recoveryCheckFromHome,
		UploadStore:      sure.uploadStore,
		Downloads:        a.homeDownloads(),
		OriginalRemoved:  a.originalRemoved,
		Organize:         a.organizeList,
		OrganizeLink:     sure.organizeLink,
		OrganizeTag:      sure.organizeTag,
		SetTag:           sure.setTag,
		SetPlace:         sure.setPlace,
		RenameFile:       sure.renameFile,
		FolderDefault:    a.homeDefault,
		SetDefault:       sure.setDefault,
		Delete:           a.deleteFiles,
		DeleteInfo:       a.deleteInfo,
		VaultMap:         a.vaultMap,
		Registry:         a.homeRegistry,
		RenameProject:    sure.renameProject,
		NewProject:       sure.newProject,
		CreateFile:       a.createFile,
		ConfirmProject:   sure.confirmProject,
		ProjectKeys:      sure.projectKeys,
		ProjectDefault:   sure.projectDefault,
		DetachFile:       sure.detachFile,
		JoinProject:      sure.joinProjects,
		InheritView:      a.inheritView,
		SetInherit:       sure.setInherit,
		Inherited:        a.inheritedNames,
		Heirs:            a.heirs,
		EntryHeirs:       a.entryHeirs,
		AddFolder:        sure.addProjectFolder,
		RemoveFolder:     sure.removeProjectFolder,
		Migrate:          sure.migrate,
		Resign:           a.resignRegistry,
		AuditPath:        path,
		Status:           a.homeStatus,
		Scan:             scan,
		OpenBrowser:      open,
		Out:              stderr,
		Summary:          a.auditSummary,
		Export: func(w *homepage.Window, files []string) (string, error) {
			return a.exportFromHome(ctx, w, files)
		},
		Rotation: a.rotationView,
		Rotate: func(w *homepage.Window, files []string) (string, error) {
			return a.rotateFromHome(ctx, w, files)
		},
		RotateDrop:   a.dropRotation,
		Edit:         a.editFromHome,
		FoundFolders: a.foundFolders,
		LinkAll:      sure.linkAll,
	}
	srv.NoTerminal = a.apart || a.Window
	if w := a.accessWait; w != nil {
		// After the setup of "Usar o mesmo cofre do Windows": the git queue
		// syncs until the access arrives (doc 06 §35.2).
		a.accessWait = nil
		q := a.send
		go w.run(served, a.vaultReadable, func() {
			q.syncNow("", 2*vault.GitTimeout)
			a.regInvalidate()
		})
		srv.AccessWait = w.view
	}
	if h := a.handoff; h != nil {
		// After the setup, in the same process and window (doc 06 §29.7).
		srv.Fixed, srv.Ready, srv.First, srv.NoOpen = h.fixed, h.homeReady, h.first, true
	}
	if f := a.follow; f != nil {
		// The new version after an update: the old home's window comes to
		// it (doc 06 §29.2); it says "pronto" once it serves.
		srv.NoOpen = true
		srv.FollowToken = f.token
		srv.FollowNotice = "Atualizado para v" + strings.TrimPrefix(Version, "v") + "."
		srv.Ready = func(string, string) { f.ready() }
	}
	hv.srv = srv
	hu.hand = &homeHand{srv: srv, scan: scan, stopControl: stopControl, startControl: restartControl}
	a.send.mu.Lock()
	a.send.later = srv.Later
	a.send.mu.Unlock()
	if assumeWindow {
		// The window is opening: the page starts saying so; the watch puts
		// it back if the window never shows (windowWatch.assumed).
		srv.SetInWindow(true)
		srv.SetExpires(time.Now().Add(trackedHomeTimeout))
	}
	srvc <- srv
	if err := srv.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "erro: %v\n", err)
		return 1
	}
	ctlMu.Lock()
	cancelControl()
	ctlMu.Unlock()
	instance.WaitClosed(2 * time.Second)
	select {
	case why := <-closedWhy:
		fmt.Fprintln(stderr, why)
	default:
	}
	// After Desinstalar from the window, its browser folder goes now that
	// the home (and so the window) is closing (item 13 do reteste).
	un.finishProfile(15 * time.Second)
	select {
	case <-hu.done:
		// The new version took the window (doc 06 §29.2): this process ends
		// here, never waiting for it.
		hu.mu.Lock()
		v, handed := hu.installed, hu.handed
		hu.mu.Unlock()
		if handed {
			fmt.Fprintf(stderr, "EnvGuard: esta versão encerrou; a versão %s continua na mesma janela, separada deste terminal. Para fechar pelo terminal: %s --fechar\n", v, instance.Command())
		} else {
			fmt.Fprintf(stderr, "EnvGuard: atualizado para %s. Abra o EnvGuard de novo: %s\n", v, instance.Command())
		}
	default:
	}
	return 0
}

// controlFile is the key of the control port of --fechar, next to the audit
// (doc 06 §27.8): only this account reads it.
func (a *App) controlFile(port int) string {
	return instance.ControlFile(filepath.Dir(a.auditPath()), port)
}

func (a *App) homePort() int {
	switch {
	case a.HomePort < 0:
		return 0
	case a.HomePort > 0:
		return a.HomePort
	}
	// ENVGUARD_HOME_PORT moves the home of an isolated environment (tests,
	// spikes) away from the real one, like ENVGUARD_DEVICE.
	if p, err := strconv.Atoi(os.Getenv("ENVGUARD_HOME_PORT")); err == nil && p > 0 && p < 65536 {
		return p
	}
	// One port per installation (doc 06 §20.5): Windows 47613, WSL 47614;
	// the reserve one when the system does not let the home use it.
	return pickedHomePort()
}

// pickedHomePort is the fixed port of this installation, looked at once per
// process (instance.PickPort).
var pickedHomePort = sync.OnceValue(func() int {
	i := install.Current()
	return instance.PickPort(i.HomePort(), i.AltHomePort())
})

// homeStatus reads the device on every page load; it exposes no secret.
func (a *App) homeStatus() homepage.Status {
	st := homepage.Status{DevicePath: a.devicePath()}
	if st.DevicePath == "" {
		return st
	}
	dev, err := keystore.Load(st.DevicePath)
	if err != nil {
		if !os.IsNotExist(err) {
			st.Error = err.Error()
		}
		return st
	}
	a.adoptVaultRecovery(dev)
	cfg := dev.Config
	st.Configured = true
	st.TOTP = cfg.Method == keystore.MethodTOTP
	st.PhoneOnly = cfg.Method == keystore.MethodPhone
	st.Method = "login Google"
	switch {
	case st.TOTP:
		st.Method = "app autenticador"
	case st.PhoneOnly:
		st.Method = "celular"
	default:
		st.Emails = cfg.AllowedEmails
	}
	st.Window = formatWindow(cfg.ReauthWindowSec)
	st.WindowSec = cfg.ReauthWindowSec
	st.Windows = runtime.GOOS == "windows"
	st.Passkeys = passkeyViews(cfg)
	st.Phones = phoneViews(cfg)
	st.PhoneLost = phonesOnly(dev)
	st.PhoneRelay, st.HasRelay = phone.ShortRelay(cfg.PhoneRelay), cfg.PhoneRelay != ""
	st.DefaultMethod = cfg.DefaultMethod
	st.PasskeyHint = len(cfg.Passkeys) == 0 && !cfg.NoPasskeyHint
	st.PasskeyComputer = release.ComputerPasskeyName()
	st.RecoveryRecipient = cfg.RecoveryRecipient
	st.RecoveryUnknown = cfg.RecoveryRecipient != "" && !approvedKey(dev, cfg.RecoveryRecipient)
	st.RecoveryOnWindows = dev.Annex != nil
	st.DeviceRecipient = dev.Recipient()
	st.VaultRemote = cfg.VaultRemote
	st.VaultExists = a.vaultRepo(dev).Exists()
	if st.RecoveryRecipient != "" {
		// Only the current key, by the public key derived from the secret
		// key in the file (doc 06 §30.9).
		st.RecoveryFile = currentRecoveryFileOf(dev)
		if st.RecoveryFile != "" {
			st.RecoveryIn = keyPlaces(dev).KindOf(st.RecoveryFile)
		}
		if day, err := time.Parse(time.DateOnly, cfg.RecoveryCheckedAt); err == nil && cfg.RecoveryChecked == st.RecoveryRecipient {
			st.RecoveryChecked = day.Format("02/01/2006")
		}
		// The previous keys of this installation still here (doc 06 §33.5).
		st.PreviousRecovery = a.previousRecoveryFiles(cfg)
		st.OldRecoveryOpens = len(oldRecoveries(dev)) > 0 && dev.Annex == nil
	}
	return st
}

// editFromHome is Editar on the home: the approval and the editor come in the
// home's window (doc 06 §27.3). The edit prints its errors, as in the
// terminal; the home also shows the result, so a click never ends in
// silence. key is the variable the editor opens at, when the click was on a
// name in "▸ nomes" (§27.4).
func (a *App) editFromHome(w *homepage.Window, file, key string) (string, error) {
	return a.withHomeWindow(w, "", "a edição não foi concluída", func(b *App) int {
		return b.editWith(file, originHome, false, key)
	})
}

// exportFromHome is Exportar on the home: the approval and the export page
// come in the home's window (doc 06 §27.3); the result goes to the home.
func (a *App) exportFromHome(ctx context.Context, w *homepage.Window, files []string) (string, error) {
	stderr := a.stderr()
	l := &homeLend{win: w}
	b := *a
	b.lend = l
	// Cancelar essa operação, on the home, ends the export too.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopCancel := context.AfterFunc(w.Context(), cancel)
	defer stopCancel()
	// One file goes as the export of one file, without a zip (doc 06
	// §33.1-2): the approval names it.
	op := opExportAll
	if len(files) == 1 {
		op = opExport
	}
	msg, err := b.exportFiles(ctx, op, files, originHome)
	if r := l.deniedText(); r != "" {
		fmt.Fprintln(stderr, "EnvGuard: cópia dos segredos negada.")
		return r, nil
	}
	if err != nil {
		fmt.Fprintf(stderr, "cópia dos segredos: %v\n", err)
		return "", err
	}
	fmt.Fprintf(stderr, "EnvGuard: %s\n", msg)
	return sentence(msg), nil
}

// lastError is the last "erro: …" line of out, without the prefix.
func lastError(out, fallback string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "erro") {
			if m := strings.TrimSpace(strings.TrimPrefix(l, "erro:")); m != "" {
				return m
			}
		}
	}
	return fallback
}

// wslWindowExtras: the Windows app shows the pages of the EnvGuard of the WSL
// in windows of its own (doc 06 §39.3), asked by its control port.
func (a *App) wslWindowExtras() []instance.Extra {
	if runtime.GOOS != "windows" || a.OpenBrowser != nil || a.HomePort < 0 {
		return nil
	}
	file, err := appwindow.WSLKeyFile()
	if err != nil {
		return nil
	}
	return []instance.Extra{instance.WSLWindow(file, func(install, page string) error {
		return appwindow.Open(page, appwindow.Options{Title: appwindow.WSLTitle(install), Warn: a.stderr()})
	})}
}
