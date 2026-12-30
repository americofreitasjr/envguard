package release

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/webui"
)

//go:embed approve.html
var approveHTML string

var approveTmpl = template.Must(template.New("approve").Funcs(webui.Funcs()).Funcs(template.FuncMap{
	"visible":   visible,
	"cmdline":   cmdline,
	"fileLabel": fileLabel,
	"refLabel":  refLabel,
}).Parse(approveHTML))

type approveData struct {
	// Resent: the phone's notice was just sent again (doc 06 §40.3).
	Resent         bool
	PathID         string
	Csrf           string
	Op             string
	ProjectRoot    string
	GitRemote      string
	File           string
	Argv           []string
	Cwd            string
	HostUser       string
	Origin         []string
	GitHead        string
	GitDirty       bool
	DirtyFiles     []string
	EncUncommitted bool
	ChangedVars    []string
	// SSH shows the server, the key and the command (doc 06 §41.5).
	SSH *request.SSH
	// Who opens the files after the approval (doc 06 §58).
	KeysIn, KeysOut, KeysStay []keyRow
	// SystemVars: the file replaces these variables of the system (doc 06 §37).
	SystemVars []string
	// Inherits are the files of other projects opened too, and what changed
	// in the inheritance since the last use (doc 06 §54, R57).
	Inherits                []request.FileRef
	InheritNew, InheritLost string
	// InheritChanged are the origins changed outside EnvGuard.
	InheritChanged  string
	PlainEnvPresent bool
	// Vault is the file's path in the vault (doc 05); Twin, the vault copy when
	// the project also has the file.
	Vault string
	Twin  string
	// Tag is the tag of the file used (doc 06 §15.4); FileName its base name.
	Tag      string
	FileName string
	// Default shows the "padrão" badge; DefaultWas, the alert that the
	// folder's default changed since its last use (doc 06 §22.4, R32).
	Default    bool
	DefaultWas string
	// Project is the project's name in the registry (doc 06 §24.4).
	Project     string
	RequestHash string
	Files       []request.FileRef
	// TOTP shows a code field instead of the login button.
	TOTP bool
	// Passkeys are the passkey buttons, the main one first (doc 06 §21.3);
	// PasskeyCode adds "Usar o código do app" and PasskeyLogin "Entrar com o
	// Google".
	Passkeys     []passkeyButton
	PasskeyCode  bool
	PasskeyLogin bool
	// Recovery adds the recovery key to the methods (doc 06 §45).
	Recovery bool
	// Lost offers Perdi o celular under the phone, LostView is its
	// explanation (doc 06 §46.1); NewPhone and OldPhones name them on the page
	// that asks for the recovery key, with RecoveryNote.
	Lost, LostView      bool
	NewPhone, OldPhones string
	RecoveryNote        string
	// Phones names the paired phones (doc 06 §39.5), for the phone method;
	// PhoneStatus is where the page asks whether the phone answered.
	Phones      string
	PhoneStatus string
	// Methods are the ways to approve on this page, the default first (doc
	// 06 §39.4); Main is the one shown alone, List the "Usar outro método"
	// screen, ListWhy why it opened on the list. Want is the method asked
	// in the address (?metodo=…).
	Methods      []approvalMethod
	Main         approvalMethod
	List         bool
	ListWhy      string
	Want         string
	Error        string
	AttemptsLeft int
	// Confirm shows only the Autorizar button: inside the reauthentication
	// window, until WindowUntil (HH:MM).
	Confirm     bool
	WindowUntil string
	// ConfirmWords names the methods of this computer on the Confirm page
	// ("código", "login ou passkey"): see MethodWords.
	ConfirmWords string
	// Subject says what is asked, in plain words (doc 06 §13.2-16). KeyHead and
	// KeyEnd split the key that gains or loses access, so its end stands out
	// (doc 06 §13.2-1: the person compares it with the other computer).
	Subject         string
	KeyHead, KeyEnd string
	// Actions lists what one request does when it does more than one thing:
	// the uninstall that also takes this computer's access (doc 06 §34.1).
	Actions []string
	// Side is the computer that asks, by the name the home shows
	// ("Notebook da Ana", else "DEV-2024 · WSL (Ubuntu)"), shown before the
	// folder (doc 06 §20.4). Display only: not part of the request hash.
	Side string
	// RunFolder is where a run's command runs, when it is a subfolder of
	// the project: the "Pasta" line shows it, and the project's folder next.
	RunFolder string
	// WindowNotice says the page opened in the default browser (doc 06 §18.1).
	WindowNotice string
	// OpName names the operation in Portuguese, for the title and the details.
	OpName string
	// ChangeKey and ChangeValue show what a configuration change sets (the
	// repository's address, the time without a new code), taken from the
	// request itself, so that the person sees what is being approved.
	ChangeKey, ChangeValue string
	// Back is the home's address when the page went to the home's window (doc
	// 06 §27.3): the deny button reads "Negar e voltar" (§29.5). Set by the
	// process that serves the page, never by the page.
	Back string
	// Nothing says what did not happen if the request is denied or expires
	// (doc 06 §29.4), for the script's expired text.
	Nothing string
	// RequestLine is the "PEDIDO" line when the request came from the home.
	RequestLine string
	// ExpiresSec is how long the request still waits; the page says it
	// expired when the time is up (it cannot learn it from a closed server).
	ExpiresSec int
}

func pageData(req *request.Request, pathID, csrf string) approveData {
	d := approveData{
		WindowNotice:    windowNotice(),
		PathID:          pathID,
		Csrf:            csrf,
		Op:              req.Op,
		ProjectRoot:     req.ProjectRoot,
		GitRemote:       req.GitRemote,
		File:            req.File,
		Argv:            append([]string(nil), req.Argv...),
		Cwd:             req.Cwd,
		HostUser:        hostUser(req),
		Origin:          append([]string(nil), req.Origin...),
		GitHead:         req.GitHead,
		GitDirty:        req.GitDirty,
		DirtyFiles:      append([]string(nil), req.DirtyFiles...),
		EncUncommitted:  req.EncUncommitted,
		ChangedVars:     append([]string(nil), req.ChangedVars...),
		SystemVars:      append([]string(nil), req.SystemVars...),
		Inherits:        append([]request.FileRef(nil), req.Inherits...),
		InheritNew:      listText(req.InheritNew),
		InheritLost:     listText(req.InheritLost),
		InheritChanged:  listText(changedInherits(req)),
		PlainEnvPresent: req.PlainEnvPresent,
		Vault:           req.Vault,
		Twin:            req.Twin,
		Tag:             req.Tag,
		Default:         req.Default,
		DefaultWas:      req.DefaultWas,
		Project:         req.Project,
		RequestHash:     req.Hash(),
		Files:           append([]request.FileRef(nil), req.Files...),
		Subject:         subject(req),
		Side:            Machine(),
		RunFolder:       runFolder(req),
		OpName:          opName(req.Op),
		Nothing:         NothingText(req.Op),
	}
	if d.Project == "" && req.Vault != "" {
		d.Project = projectName(req)
	}
	if req.SSH != nil {
		// The page shows the server and the key by name, not their files.
		d.SSH, d.Files, d.File = req.SSH, nil, ""
	}
	setAuthWords(&d, req)
	if req.File != "" && len(req.Files) == 0 && req.SSH == nil {
		d.FileName = filepath.Base(req.File)
	}
	if strings.HasPrefix(req.Op, "recipients-") && len(req.Argv) >= 3 && len(req.Argv[2]) > 8 {
		k := req.Argv[2]
		d.KeyHead, d.KeyEnd = k[:len(k)-4], k[len(k)-4:]
	}
	if x := req.Access; x != nil {
		d.KeyHead, d.KeyEnd = "", "" // the lists show every key whole
		d.KeysIn, d.KeysOut, d.KeysStay = keyRows(x.Add), keyRows(x.Leave), keyRows(x.Stay)
	}
	if req.Op == "phone-lost" && len(req.Argv) > 5 {
		d.NewPhone, d.OldPhones = req.Argv[3], req.Argv[5]
	}
	if req.Op == "wsl" && len(req.Argv) > 2 {
		d.Actions = []string{
			"Instalar esta versão do EnvGuard no " + req.Argv[2] + " e levar a configuração: como aprovar, os celulares e o endereço do cofre.",
			"Dar ao " + req.Argv[2] + ", com uma chave criada lá, acesso a todos os arquivos do cofre.",
		}
	}
	if k := UninstallRevokeKey(req); len(k) > 8 {
		d.KeyHead, d.KeyEnd = k[:len(k)-4], k[len(k)-4:]
		remove := "Remover o programa deste computador; a chave, o cofre e a auditoria continuam aqui."
		if req.Argv[1] == "tudo" {
			remove = "Remover o EnvGuard deste computador: o programa, a chave, o cofre local e a auditoria."
		}
		revoke := "Tirar o acesso deste computador ao cofre: os arquivos abaixo são cifrados de novo sem a chave dele, e a mudança vai ao repositório do cofre antes de qualquer remoção."
		if len(req.Files) == 0 {
			revoke = "Tirar o acesso deste computador ao cofre: nenhum arquivo abre mais com a chave dele, e o nome dele sai da lista de computadores do repositório do cofre antes de qualquer remoção."
		}
		d.Actions = []string{remove, revoke}
	}
	d.RequestLine = requestLine(&d)
	return d
}

// changedInherits names the origins that differ from the vault's last commit.
func changedInherits(req *request.Request) []string {
	var out []string
	for _, f := range req.Inherits {
		if f.Changed {
			out = append(out, inheritLabel(f))
		}
	}
	return out
}

// inheritLabel names an origin: "comuns · dev".
func inheritLabel(f request.FileRef) string {
	if f.Tag == "" {
		return visible(f.Label) + " · sem ambiente"
	}
	return visible(f.Label) + " · " + visible(f.Tag)
}

// listText writes "a", "a e b" or "a, b e c".
func listText(s []string) string {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = visible(v)
	}
	if len(out) < 2 {
		return strings.Join(out, "")
	}
	return strings.Join(out[:len(out)-1], ", ") + " e " + out[len(out)-1]
}

// projectName is the project's name: the registry's, or the folder that holds
// the file in the vault or the project's folder.
func projectName(req *request.Request) string {
	name := ""
	switch {
	case req.Vault != "":
		name = req.Vault
		if i := strings.LastIndex(name, "/"); i > 0 {
			name = name[:i]
		}
	case req.ProjectRoot != "":
		name = req.ProjectRoot
	}
	if i := strings.LastIndexAny(name, `/\`); i >= 0 && i < len(name)-1 {
		name = name[i+1:]
	}
	if req.Project != "" {
		name = req.Project
	}
	return name
}

// safeName is the name of the secure file of the request (doc 06 §62).
func safeName(req *request.Request) string {
	if len(req.Files) == 1 {
		return refLabel(req.Files[0])
	}
	return ""
}

// subject is the line under "Foi você que pediu isto?".
func subject(req *request.Request) string {
	if s := req.SSH; s != nil {
		if t := sshSubject(req.Op, s); t != "" {
			return t
		}
	}
	name := projectName(req)
	switch {
	case req.Op == "export" && req.File != "":
		// One file: the approval names it (doc 06 §33.1), "loja-api · .env.prd".
		name += " · " + strings.TrimSuffix(filepath.Base(req.File), ".enc")
	case req.Tag != "" && (req.Op == "run" || req.Op == "edit"):
		name += " · " + req.Tag
	}
	switch req.Op {
	case "run":
		return "Usar os segredos de " + name
	case "edit":
		return "Abrir no editor os segredos de " + name
	case "export":
		return "Baixar uma cópia dos segredos de " + name
	case "export_all":
		if len(req.Files) == 1 {
			return "Baixar uma cópia dos segredos de 1 arquivo"
		}
		return fmt.Sprintf("Baixar uma cópia dos segredos de %d arquivos", len(req.Files))
	case "rotate":
		if len(req.Files) == 1 {
			return "Trocar as chaves de 1 arquivo"
		}
		return fmt.Sprintf("Trocar as chaves de %d arquivos", len(req.Files))
	case "delete":
		if len(req.Files) == 1 {
			return "Excluir 1 arquivo"
		}
		return fmt.Sprintf("Excluir %d arquivos", len(req.Files))
	case "safe-download":
		return "Baixar o arquivo seguro " + safeName(req)
	case "safe-replace":
		return "Substituir o arquivo seguro " + safeName(req)
	case "safe-delete":
		return "Excluir o arquivo seguro " + safeName(req)
	case "config":
		switch configKind(req) {
		case "remote":
			return "Conectar o cofre a um repositório"
		}
		// reauth: setAuthWords writes it with the words of the page.
		return "Mudar a configuração deste computador"
	case "projects":
		return "Gravar de novo as pastas deste computador no registro de projetos"
	case "recipients-add":
		return "Dar acesso ao cofre para outro computador"
	case "recipients-remove":
		if len(req.Argv) > 3 && req.Argv[3] == "este-computador" {
			return "Tirar o acesso deste computador ao cofre"
		}
		return "Tirar o acesso de um computador"
	case "access-check":
		return "Confirmar quem pode abrir os seus segredos"
	case "recovery-new":
		if len(req.Argv) > 1 && req.Argv[1] == "create" {
			return "Criar uma chave de recuperação"
		}
		return "Criar outra chave de recuperação"
	case "recovery-close":
		return "Fechar a chave de recuperação anterior"
	case "recipients-complete":
		return "Completar o acesso ao cofre das chaves que você já aprovou"
	case "recipients-recover":
		return "Abrir o cofre neste computador com a chave de recuperação"
	case "vault-remove":
		return "Remover um projeto do cofre"
	case "passkey-add":
		return "Cadastrar uma passkey neste computador"
	case "passkey-remove":
		return "Remover uma passkey deste computador"
	case "phone-add":
		if len(req.Argv) > 3 {
			return "Aprovar o celular " + visible(req.Argv[3]) + ", que acabou de ler o QR"
		}
		return "Parear um celular para aprovar os pedidos deste computador"
	case "phone-lost":
		return "Trocar o celular que aprova os pedidos deste computador"
	case "phone-remove":
		return "Remover um celular que aprova os pedidos deste computador"
	case "wsl":
		if len(req.Argv) > 2 {
			return "Usar o EnvGuard também no WSL (" + req.Argv[2] + ")"
		}
		return "Usar o EnvGuard também no WSL"
	case "uninstall":
		if UninstallRevokeKey(req) != "" {
			return "Desinstalar o EnvGuard deste computador e tirar o acesso dele ao cofre"
		}
		if len(req.Argv) > 1 && req.Argv[1] == "tudo" {
			return "Desinstalar o EnvGuard deste computador (remover tudo)"
		}
		return "Desinstalar o EnvGuard deste computador (só o programa)"
	}
	return "Aprovar: " + opName(req.Op)
}

// waitOutcome waits for the page's decision, then for the continuation, if any.
func waitOutcome(ctx context.Context, ch <-chan releaseOutcome, timeout time.Duration) (*Grant, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case outcome := <-ch:
		if outcome.err != nil || outcome.done == nil {
			return outcome.grant, outcome.err
		}
		// The continuation owns its own timeout and must always deliver a result.
		select {
		case err := <-outcome.done:
			return outcome.grant, err
		case <-ctx.Done():
			return outcome.grant, ctx.Err()
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, ErrExpired
	}
}

type releaseOutcome struct {
	done  <-chan error
	grant *Grant
	err   error
}

type OIDC struct {
	Config      keystore.Config
	OpenBrowser func(url string) error
	Out         io.Writer
	HTTPClient  *http.Client
	Now         func() time.Time
	// Continue, when set, keeps the local server alive after a valid grant so the
	// operation can continue in the same browser tab (used by `envguard edit`).
	Continue Continuation
	// Notify, when set, shows the approval notice (doc 06 §19) next to the
	// opening of the page; its context ends with the request.
	Notify func(ctx context.Context, approvalURL string)
	// ContinueOnLocalhost sends the browser to the continuation on localhost
	// instead of 127.0.0.1: registering a passkey needs it (doc 06 §21.2).
	ContinueOnLocalhost bool
	// Back gives the home's address when the page at approvalURL went to the
	// home's own window (doc 06 §27.3); nil or "" keeps the window of its own.
	Back func(approvalURL string) string
}

// Mount registers a handler under the operation's private prefix; security
// headers are applied automatically.
type Mount func(pattern string, h http.HandlerFunc)

// Continuation runs only after a valid grant. It mounts its handlers, returns the
// path to redirect the browser to, and a channel that delivers the final result.
type Continuation func(ctx context.Context, g *Grant, mount Mount, base string) (path string, done <-chan error, err error)

func (o *OIDC) Release(ctx context.Context, req *request.Request) (*Grant, error) {
	client := o.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	out := o.Out
	if out == nil {
		out = os.Stderr
	}
	nowFunc := o.Now
	if nowFunc == nil {
		nowFunc = time.Now
	}
	maxAuthAge := o.Config.MaxAuthAgeSec
	if maxAuthAge <= 0 {
		maxAuthAge = 300
	}
	timeoutSec := o.Config.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 120
	}

	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), o.Config.Issuer)
	if err != nil {
		return nil, fmt.Errorf("descoberta do provedor OIDC: %w", err)
	}

	pathID, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	state, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	verifier := oauth2.GenerateVerifier()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	redirect := fmt.Sprintf("http://127.0.0.1:%d/cb/%s", port, pathID)

	authEndpointOrigin := ""
	if u, err := url.Parse(provider.Endpoint().AuthURL); err == nil {
		authEndpointOrigin = (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
	}
	headersCSP := buildCSP(authEndpointOrigin)

	oauthCfg := oauth2.Config{
		ClientID:     o.Config.ClientID,
		ClientSecret: o.Config.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirect,
		Scopes:       []string{oidc.ScopeOpenID, "email"},
	}

	pathBase := "/a/" + pathID
	cbPath := "/cb/" + pathID
	approvalURL := fmt.Sprintf("http://127.0.0.1:%d/a/%s", port, pathID)

	mux := http.NewServeMux()
	setHeaders := func(w http.ResponseWriter) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", headersCSP)
	}

	var decisionMade atomic.Bool
	var callbackDone atomic.Bool
	var outcomeSent atomic.Bool
	outcomeCh := make(chan releaseOutcome, 1)
	sendOutcome := func(outcome releaseOutcome) {
		if outcomeSent.CompareAndSwap(false, true) {
			outcomeCh <- outcome
		}
	}

	back := func() string { return backTo(o.Back, approvalURL) }
	deadline := time.Now().Add(time.Duration(timeoutSec) * time.Second)
	deny := func(w http.ResponseWriter, reason string) {
		de := &DenyError{Reason: reason}
		sendOutcome(releaseOutcome{err: de})
		writeResultPageBack(w, http.StatusOK, "Pedido negado", denyText(de, req.Op), back())
	}

	mux.HandleFunc(pathBase+notifyStatusSuffix, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		writeStatus(w, r, !decisionMade.Load(), nil, "")
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		writeNotFound(w)
	})

	mux.HandleFunc(pathBase, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		appwindow.NoteWindow(w, r)
		if decisionMade.Load() {
			writeAnswered(w, r, back())
			return
		}
		data := pageData(req, pathID, csrf)
		setAuthWords(&data, req)
		data.Back = back()
		data.ExpiresSec = secondsLeft(deadline)
		_ = approveTmpl.Execute(w, data)
	})

	mux.HandleFunc(pathBase+"/approve", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !constantTimeEqual(r.PostFormValue("csrf"), csrf) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !decisionMade.CompareAndSwap(false, true) {
			writeAnswered(w, r, back())
			return
		}
		opts := []oauth2.AuthCodeOption{
			oidc.Nonce(req.Hash()),
			oauth2.S256ChallengeOption(verifier),
			oauth2.SetAuthURLParam("max_age", "0"),
		}
		if len(o.Config.AllowedEmails) > 0 {
			opts = append(opts, oauth2.SetAuthURLParam("login_hint", o.Config.AllowedEmails[0]))
		}
		loc := oauthCfg.AuthCodeURL(state, opts...)
		// The window of the EnvGuard opens only its own pages (doc 06
		// §39.2): the Google login goes to the browser; the approval ends
		// there, and this window closes with the server.
		if appwindow.InWindow(r) && openOutside(loc) == nil {
			writeDecision(w, r, http.StatusOK, decision{Result: "login", Title: "Entrar com o Google", Message: "O login abriu no seu navegador. Termine lá; esta janela fecha sozinha.", Back: back()})
			return
		}
		http.Redirect(w, r, loc, http.StatusSeeOther)
	})

	mux.HandleFunc(pathBase+"/deny", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !constantTimeEqual(r.PostFormValue("csrf"), csrf) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !decisionMade.CompareAndSwap(false, true) {
			writeAnswered(w, r, back())
			return
		}
		de := &DenyError{Reason: ReasonUser}
		sendOutcome(releaseOutcome{err: de})
		writeDecision(w, r, http.StatusOK, decision{Result: "negado", Title: deniedTitle(r), Message: denyText(de, req.Op), Back: back()})
	})

	mux.HandleFunc(cbPath, func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !callbackDone.CompareAndSwap(false, true) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		q := r.URL.Query()
		if !constantTimeEqual(q.Get("state"), state) {
			deny(w, "state inválido")
			return
		}
		if e := q.Get("error"); e != "" {
			deny(w, "provedor retornou erro: "+e)
			return
		}

		oauthCtx := context.WithValue(ctx, oauth2.HTTPClient, client)
		token, err := oauthCfg.Exchange(oauthCtx, q.Get("code"), oauth2.VerifierOption(verifier))
		if err != nil {
			deny(w, "troca de código falhou")
			return
		}
		rawID, ok := token.Extra("id_token").(string)
		if !ok || rawID == "" {
			deny(w, "token de identidade ausente")
			return
		}

		oidcVerifier := provider.Verifier(&oidc.Config{ClientID: o.Config.ClientID, Now: nowFunc})
		idToken, err := oidcVerifier.Verify(ctx, rawID)
		if err != nil {
			deny(w, "token de identidade inválido")
			return
		}

		var claims struct {
			Email         string   `json:"email"`
			EmailVerified *bool    `json:"email_verified"`
			AuthTime      *float64 `json:"auth_time"`
			Nonce         string   `json:"nonce"`
		}
		if err := idToken.Claims(&claims); err != nil {
			deny(w, "token de identidade inválido")
			return
		}

		if claims.Nonce != req.Hash() {
			deny(w, "nonce não confere")
			return
		}
		if claims.EmailVerified == nil || !*claims.EmailVerified {
			deny(w, "e-mail não verificado")
			return
		}
		if len(o.Config.AllowedEmails) == 0 {
			deny(w, "nenhum e-mail permitido configurado")
			return
		}
		allowed := false
		for _, ae := range o.Config.AllowedEmails {
			if strings.EqualFold(ae, claims.Email) {
				allowed = true
				break
			}
		}
		if !allowed {
			deny(w, "e-mail não permitido")
			return
		}

		var authTime time.Time
		if claims.AuthTime == nil {
			if !o.Config.AllowMissingAuthTime {
				deny(w, "auth_time ausente")
				return
			}
		} else {
			authTime = time.Unix(int64(*claims.AuthTime), 0)
			if nowFunc().Sub(authTime) > time.Duration(maxAuthAge)*time.Second {
				deny(w, "autenticação antiga")
				return
			}
		}

		grant := &Grant{
			Method:   "oidc",
			Issuer:   o.Config.Issuer,
			Subject:  idToken.Subject,
			Email:    claims.Email,
			AuthTime: authTime,
			Nonce:    claims.Nonce,
		}
		if o.Continue != nil {
			base := "/e/" + pathID
			mount := func(pattern string, h http.HandlerFunc) {
				mux.HandleFunc(base+pattern, func(w http.ResponseWriter, r *http.Request) {
					setHeaders(w)
					h(w, r)
				})
			}
			path, done, err := o.Continue(ctx, grant, mount, base)
			if err != nil {
				sendOutcome(releaseOutcome{err: err})
				writeResultPageBack(w, http.StatusInternalServerError, "Erro", "Erro ao continuar a operação: "+err.Error(), back())
				return
			}
			sendOutcome(releaseOutcome{grant: grant, done: done})
			if o.ContinueOnLocalhost {
				path = fmt.Sprintf("http://localhost:%d%s", port, path)
			}
			http.Redirect(w, r, path, http.StatusSeeOther)
			return
		}
		sendOutcome(releaseOutcome{grant: grant})
		writeResultPageBack(w, http.StatusOK, "Autorizado", oidcDoneMsg, back())
	})

	server := &http.Server{Handler: instance.Mark(mux)}
	go func() { _ = server.Serve(l) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(shutdownCtx)
		cancel()
	}()

	fmt.Fprintf(out, "EnvGuard: aprove ou negue no navegador: %s\n", approvalURL)
	stopNotice := startNotice(ctx, o.Notify, approvalURL)
	defer stopNotice()
	openBrowser := o.OpenBrowser
	if openBrowser == nil {
		openBrowser = DefaultOpenBrowser
	}
	if err := openBrowser(approvalURL); err != nil {
		fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
	}

	return waitOutcome(ctx, outcomeCh, time.Duration(timeoutSec)*time.Second)
}

func randomHex(chars int) (string, error) {
	b := make([]byte, chars/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 {
			fmt.Fprintf(&b, `\x%02X`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func buildCSP(origin string) string {
	csp := "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src " + approveScriptHash + "; connect-src 'self'; "
	if origin != "" {
		csp += "form-action 'self' " + origin + "; "
	} else {
		csp += "form-action 'self'; "
	}
	csp += "frame-ancestors 'none'; base-uri 'none'"
	return csp
}

func writeResultPage(w http.ResponseWriter, status int, title, message string) {
	writeResultPageBack(w, status, title, message, "")
}

// writeResultPageBack is the result page; with back (doc 06 §27.3), the page
// that went to the home's window goes back to the home by itself (meta
// refresh, which works without script and is not a form submission, so the
// form-action of the CSP does not apply) and has the link for the same.
func writeResultPageBack(w http.ResponseWriter, status int, title, message, back string) {
	head, tail := "", ""
	if back != "" {
		message = strings.TrimSpace(strings.Replace(message, "Pode fechar esta janela.", "", 1))
		b := template.HTMLEscapeString(back)
		head = `<meta http-equiv="refresh" content="1;url=` + b + `">`
		tail = `<p class="back">Voltando ao EnvGuard… <a href="` + b + `">Voltar ao EnvGuard</a></p>`
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, `<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">`+head+`<title>EnvGuard · `+
		template.HTMLEscapeString(title)+`</title>`+appwindow.HeadTags+`<style>body{margin:0;font:14px/1.5 system-ui,-apple-system,"Segoe UI",Inter,sans-serif;color:#101828;background:#F2F4F7}`+
		`.card{max-width:520px;margin:72px auto;padding:32px;text-align:center;background:#fff;border:1px solid #EAECF0;border-radius:16px;box-shadow:0 8px 24px -4px rgba(16,24,40,.08)}`+
		`h1{font-size:18px;font-weight:600;margin:0 0 6px}p{margin:0;color:#667085}.back{margin-top:14px}.back a{color:#0F766E}</style></head><body><div class="card"><h1>`+
		template.HTMLEscapeString(title)+"</h1><p>"+template.HTMLEscapeString(message)+"</p>"+tail+"</div></body></html>")
}

// windowNotice is the notice of a page that opened in the default browser
// because the EnvGuard window was not available.
func windowNotice() string {
	if appwindow.FellBack() {
		return appwindow.FallbackNotice
	}
	return ""
}

// UninstallRevokeMark, after the mode in the Argv of an uninstall, says the
// request also takes this computer's key out of the vault; the key follows
// (doc 06 §34.1).
const UninstallRevokeMark = "tirar-acesso"

// UninstallRevokeKey is the key an uninstall request takes out of the vault,
// or "" when it only uninstalls.
func UninstallRevokeKey(req *request.Request) string {
	if req.Op != "uninstall" || len(req.Argv) < 4 || req.Argv[2] != UninstallRevokeMark {
		return ""
	}
	return req.Argv[3]
}

// sshSubject says what an SSH request does (doc 06 §41.5).
func sshSubject(op string, s *request.SSH) string {
	many := ""
	switch n := len(s.Targets); {
	case n == 1:
		many = s.Targets[0].Server
	case n > 1:
		many = fmt.Sprintf("%d servidores", n)
	}
	switch op {
	case "ssh":
		if s.Tunnel {
			return "Abrir túnel por " + s.Server + " como " + s.User
		}
		return "Conectar em " + s.Server + " como " + s.User
	case "ssh-read":
		if many != "" {
			return "Ler a identificação de " + many
		}
		return "Ler a identificação de " + s.Server + ", passando por " + strings.Join(s.ViaNames(), " e ")
	case "ssh-test":
		return "Testar a conexão com " + s.Server + " como " + s.User
	case "ssh-install":
		return "Instalar e testar a chave " + s.Key + " em " + many
	case "ssh-remove-old":
		if drops := sshDrops(s); len(drops) == 1 {
			return "Tirar a chave " + drops[0] + " de " + many
		}
		return "Tirar chaves de " + many
	case "ssh-file-delete":
		if s.Keep {
			return "Guardar a chave " + s.Key + " no cofre e apagar o arquivo " + s.KeyFile
		}
		return "Apagar o arquivo " + s.KeyFile + " da chave " + s.Key
	case "ssh-host":
		return "Aceitar a nova identificação de " + s.Server
	case "ssh-delete":
		return "Excluir a chave SSH " + s.Key
	}
	return ""
}

// sshDrops are the names of the keys that leave some server.
func sshDrops(s *request.SSH) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range s.Targets {
		for _, d := range t.Drops {
			if !seen[d.FP] {
				seen[d.FP] = true
				out = append(out, d.Name)
			}
		}
	}
	return out
}

// keyRow is a key on the page: the name, and the key in three parts, so the
// person compares the beginning and the end. The end alone can be forged.
type keyRow struct{ Name, Head, Mid, End string }

func keyRows(list []request.Holder) []keyRow {
	var out []keyRow
	for _, h := range list {
		r := keyRow{Name: h.Name, Mid: h.Key}
		if len(h.Key) > 24 {
			r.Head, r.Mid, r.End = h.Key[:11], h.Key[11:len(h.Key)-6], h.Key[len(h.Key)-6:]
		}
		if r.Name == "" {
			r.Name = "sem nome"
		}
		out = append(out, r)
	}
	return out
}

// holderNames names keys for the phone: name, beginning and end.
func holderNames(list []request.Holder) string {
	var out []string
	for _, r := range keyRows(list) {
		out = append(out, visible(r.Name)+" ("+r.Head+"…"+r.End+")")
	}
	return listText(out)
}
