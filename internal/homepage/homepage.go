// Package homepage serves envguard home: a local, read-only page with the device
// state, the index of projects, the audit log, recovery and configuration.
// 127.0.0.1, random path, Host checked, no scripts. It never decrypts: editing and
// exporting start a request of their own, approved in a new window like any other.
package homepage

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/appwindow"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/keyplace"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/editor"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/gitinfo"
	"github.com/americofreitasjr/envguard/internal/logpage"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/webui"
)

//go:embed homepage.html
var pageHTML string

//go:embed ssh.html
var sshHTML string

//go:embed safe.html
var safeHTML string

var pageTmpl = template.Must(template.New("home").Funcs(template.FuncMap{
	"halfText": halfText,
	"listAnd":  ListAnd,
	"join":     strings.Join,
	"egScript": webui.Script,
	"egStyle":  webui.Style,
	// cmd is this installation's command (envguard or envguard-rc, §23).
	"cmd":    instance.Command,
	"sshRow": sshRow,
	"varRow": varRow, "projLinks": projLinks,
}).Parse(pageHTML + logpage.Fragments + sshHTML + safeHTML + rotateHTML + conferHTML))

// Status is the device state shown on the page. It never carries secrets.
type Status struct {
	Configured bool
	Error      string // why the device could not be loaded, if it exists
	Method     string // "app autenticador" or "login Google"
	TOTP       bool
	// PhoneOnly: the phone is the method (doc 06 §40.3); the Início suggests
	// a passkey of this computer as the reserve.
	PhoneOnly bool
	// DefaultMethod is the method alone on the approval page when it is not
	// a passkey (doc 06 §39.4): "codigo", "google" or "".
	DefaultMethod     string
	Emails            []string
	Window            string // e.g. "a cada solicitação", "15 min"
	DeviceRecipient   string
	OldRecoveryOpens  bool // the previous recovery key still opens the vault (doc 06 §58.8)
	RecoveryUnknown   bool // nobody confirmed RecoveryRecipient (doc 06 §58)
	RecoveryRecipient string
	DevicePath        string
	RecoveryFile      string // the recovery key file within reach of this computer, if found
	// RecoveryIn is the kind of place RecoveryFile is in; RecoveryChecked,
	// the day the copy was last checked, or ""; RecoveryOnWindows, the WSL
	// that leaves the key to the Windows (doc 06 §56).
	RecoveryIn        keyplace.Kind
	RecoveryChecked   string
	RecoveryOnWindows bool
	// PreviousRecovery are the files of previous recovery keys of this
	// installation still in Downloads or in the personal folder (doc 06
	// §33.5).
	PreviousRecovery []string
	WindowSec        int
	Windows          bool // running on Windows: the Event Log row applies
	// VaultExists: the vault's folder is here; VaultRemote: the address of
	// its repository, "" without one (doc 06 §32.4).
	VaultExists bool
	VaultRemote string
	// Passkeys are the passkeys of this computer (doc 06 §21); PasskeyHint
	// shows the Início suggestion, once; PasskeyComputer names how this
	// computer confirms ("Windows Hello", "Touch ID").
	Passkeys        []PasskeyView
	PasskeyHint     bool
	PasskeyComputer string
	// Phones are the phones that approve by notice (doc 06 §39.5), with the
	// relay they answer through (its subdomain on workers.dev, or the
	// address; "" with HasRelay is the common one, doc 06 §49.1).
	Phones     []PhoneView
	PhoneRelay string
	HasRelay   bool
	// PhoneLost: the phones are the only way to approve, so losing them has a
	// way out of its own (doc 06 §46.1).
	PhoneLost bool
}

// PhoneNames joins the names of the phones, for the modal of Perdi o celular.
func (s Status) PhoneNames() string {
	var n []string
	for _, p := range s.Phones {
		n = append(n, p.Name)
	}
	return strings.Join(n, ", ")
}

// PhoneView is one paired phone in Configuração.
type PhoneView struct {
	ID, Name, Created string
	Default           bool
}

// MethodIsDefault: the code or the Google login is the default of the
// approval page (doc 06 §39.4), in place of a passkey or the phone.
func (s Status) MethodIsDefault() bool {
	return s.DefaultMethod == "codigo" || s.DefaultMethod == "google"
}

// HasOthers: a passkey or a phone, so there is a default to choose.
func (s Status) HasOthers() bool { return len(s.Passkeys) > 0 || len(s.Phones) > 0 }

// PasskeyView is one passkey in Configuração: never its key, only the ID
// (public) that the forms send back.
type PasskeyView struct {
	ID, Kind, KindLabel, Name, Created string
	Preferred                          bool
}

// UpdateView is the "Versão" card of Configuração.
type UpdateView struct {
	Current     string
	Latest      string // newer version found, if any
	Checking    bool
	Checked     bool
	Error       string
	CanInstall  bool   // this binary verifies signed releases
	Command     string // installer one-liner for Latest
	Which       string // Windows, WSL, Linux or macOS
	CheckOnOpen bool
}

// AppWindowView is the "Janela" card of Configuração (doc 06 §18.4).
type AppWindowView struct {
	App        bool   // open in the EnvGuard window (default) or in the default browser
	Configured bool   // the choice is saved in this computer's configuration
	Browser    string // Edge, Chrome or Chromium; empty when none was found
	Profile    string // folder of the window's browser profile
	Notice     string // the last page went to the default browser
	Clearing   bool   // waiting for the windows to close to clear the profile
}

// NoticesView is the "Avisos" section of Configuração (doc 06 §19.4).
type NoticesView struct {
	On          bool   // approval notices on (the default)
	Where       string // Windows, WSL or Linux; empty when Unsupported
	Unsupported string // why this computer shows no notice
	Registered  bool   // the EnvGuard shortcut exists (Windows, WSL) or Linux
	// CanRegisterWSL shows "Ligar avisos do Windows": WSL without the Windows
	// installation. FromWSL: that registration was already made.
	CanRegisterWSL bool
	FromWSL        bool
	// OldWSL: the older WSL, without wslg.exe; the shortcut opens the home
	// with a terminal window (doc 06 §30.12).
	OldWSL bool
}

// UninstallView is the Desinstalar page (doc 06 §11).
type UninstallView struct {
	Which     string
	Program   []string // removed by both options
	Data      []string // also removed by "Remover tudo"
	HasRemote bool
	Projects  []Cleanup
	// OtherSide is the other installation of this computer that still opens
	// the vault after this one leaves ("Windows", seen from the WSL; doc 06
	// §34.4), or "".
	OtherSide string
	// LastDoor: no other key known to work opens the vault (doc 06 §58.8).
	LastDoor bool
}

// Hooks counts the projects with the EnvGuard hook: with two or more, the
// page offers Remover todos os hooks (doc 06 §34.3).
func (v UninstallView) Hooks() int {
	n := 0
	for _, c := range v.Projects {
		if c.Hook {
			n++
		}
	}
	return n
}

// Cleanup is a project that still calls envguard.
type Cleanup struct {
	Dir     string
	Hook    bool // EnvGuard pre-commit hook installed
	Scripts bool // package.json mentions "envguard run"
}

// WindowChoice is one option of "sem novo código por" (see authWords).
type WindowChoice struct {
	Sec   int
	Label string
}

// WindowChoices are the intervals offered on the Configuração page.
var WindowChoices = []WindowChoice{
	{0, "A cada pedido (mais seguro)"}, {5 * 60, "5 minutos"}, {15 * 60, "15 minutos"}, {30 * 60, "30 minutos"},
	{60 * 60, "1 hora"}, {4 * 60 * 60, "4 horas"}, {8 * 60 * 60, "8 horas"},
}

// VaultView is the vault page (doc 05 §6): names and states, never values.
type VaultView struct {
	Dir, Remote          string
	Exists               bool
	LastCommit, LastTime string
	Pending, Behind      int
	Dirty                []string
	Rows                 []VaultRow
	SyncNote             string // result of the sync made when the home opened
	Device               string // this device's public key
	NoAccess             int    // vault files this device cannot read
	Readable             int    // vault files this device can read
	LostAt               string // the day another computer took the access of this one, when proved
	// OldRecovery: the previous recovery key still opens files; RecoveryHere,
	// the new one was made or checked in this computer (doc 06 §70).
	OldRecovery, RecoveryHere bool
	Computers                 []Computer
	// Strangers get nothing encrypted until the person decides; Checked, the
	// person already said once who has access; OnWindows, it is decided there.
	Strangers          []Stranger
	Half               []HalfDoor // approved, and missing in some files
	Checked, OnWindows bool
	Error              string
	// Sending: the git queue is sending the vault (from the fetch to the
	// push, or a commit waits); Checking: commits not sent, and the last
	// round was a moment ago, so the next one tells (doc 06 §32.2).
	Sending, Checking bool
}

// Computer is a key that opens vault files, with the name kept in the vault.
type Computer struct {
	Key, Short, Name string
	Files, Total     int // vault files it opens, of all
	This             bool
	Unknown          bool // nobody approved it here (doc 06 §58)
	SaysRecovery     bool // the vault says, unsigned, that it is the recovery key
}

// MaybeRecovery says whether the person must look twice before taking the
// access of c: a key without a name may be a recovery key
// from a version that did not say so (doc 06 §70).
func (c Computer) MaybeRecovery() bool {
	return !c.This && c.Name == ""
}

func noAccessText(v VaultView) string {
	if v.LostAt != "" {
		return "O acesso dele foi tirado em " + v.LostAt + ". Se foi engano, dê acesso de novo em outro computador."
	}
	return "Dê acesso a ele a partir do computador que já lê o cofre."
}

// Stranger is a key in the vault that the person did not approve here.
type Stranger struct {
	Key, Short, Name string
	Files            []string
	Recovery         bool
}

// HalfDoor is an approved key that does not open Missing files of the vault.
type HalfDoor struct {
	Name, Short string
	Missing     int
}

// VaultRow is one folder of the vault, or a project file still outside it.
type VaultRow struct {
	Entry  string   // folder in the vault (entry and subfolder)
	Name   string   // project name in the registry (doc 06 §24)
	Files  []string // file names
	Folder string   // project folder on this machine, if known
	State  string
	Class  string // ok, warn, bad, neutral
	Search bool   // folder not found here: offer to look for it
	Link   string // entry local/<name> to link to a folder
	Move   string // project file that can be moved into the vault
	Place  string // set by the home: the entry, when it is not local/<name>
	// Folders: set by the home when the project has more than one folder on
	// this computer; all of them show, not only Folder.
	Folders []string
}

// ProtectPlan is what "Proteger um projeto" will do in a folder.
type ProtectPlan struct {
	Dir   string
	Steps []string
	Hint  string
	// Replaced are the variables of the .env of the folder that the
	// protected file already has: Proteger puts the folder's value in
	// their place, so the page asks before (achado do teste da rc.14).
	Replaced []string
}

// VaultConflict is a file whose variables changed here and on the remote.
type VaultConflict struct{ File, What string }

// LinkCandidate is a folder offered to link an entry without remote.
type LinkCandidate struct{ Path, Note string }

type Server struct {
	// SSH are the SSH keys (doc 06 §41); nil hides the tab.
	SSH *SSHActions
	// Safe is Segredos → Arquivos seguros (doc 06 §62).
	Safe      *SafeActions
	AuditPath string
	// Git answers what the index asks git; the home passes the answers of
	// its git queue, so that no page runs git (doc 06 §25.8, revisão de
	// 20/12/2026). Nil asks git now.
	Git         gitinfo.Source
	Status      func() Status
	Scan        []string // folders from --scan, walked on every index build
	OpenBrowser func(url string) error
	Out         io.Writer
	Timeout     time.Duration // default 30 minutes
	Summary     func(ev audit.Event) string
	// Export and Edit run in the background; their approval goes to the
	// home's window (doc 06 §27.3, see window.go). They return when the
	// operation ends, with the result for the home ("Negado." when the
	// approval was denied). Edit opens the editor at key, when set (a name in
	// "▸ nomes", §27.4). Nil hides the action.
	Export func(w *Window, files []string) (string, error)
	Edit   func(w *Window, file, key string) (string, error)
	// Rotation, Rotate and RotateDrop are Trocar todas as chaves (doc 06
	// §57): without files, Rotate continues the list already open.
	Rotation   func() RotationView
	Rotate     func(w *Window, files []string) (string, error)
	RotateDrop func() (string, error)
	// RecoveryFolder opens the folder of the recovery key still on this
	// computer; RecoveryDelete removes it (doc 06 §30.9). The CLI finds the
	// file and checks it is the current recovery key; the form never names
	// a path.
	RecoveryFolder func() error
	RecoveryDelete func() (string, error)
	// RecoveryPrevious is "Apagar a chave anterior" (doc 06 §33.5): the CLI
	// finds and checks the files again; the page sends no path.
	RecoveryPrevious func() (string, error)
	// RecoveryPlaces are the places offered for the key; RecoveryMove takes
	// the key found here to dir; RecoveryCheck compares the key given with
	// the current one and never keeps it (doc 06 §56).
	RecoveryPlaces func() []keyplace.Place
	RecoveryMove   func(dir string) (string, error)
	RecoveryCheck  func(text []byte) error
	// ProtectPlan and Protect are "Proteger um projeto" (doc 06 §13.1): the plan
	// changes nothing; Protect encrypts, like init, without approval.
	ProtectPlan func(dir string) (ProtectPlan, error)
	Protect     func(dir string) (string, error)
	// UploadStore encrypts a sent file into "A organizar" (doc 06 §15.2);
	// Organize lists that folder; OrganizeLink moves one of its files to a
	// project; OrganizeTag and SetTag change a tag (§15.3).
	UploadStore func(name string, data []byte) (rel, tag string, err error)
	// Downloads are the folders where the original of a sent file is looked
	// for (doc 06 §31.5): ~/Downloads and, in the WSL, the Downloads of the
	// current Windows user only. Nil: ~/Downloads.
	Downloads func() []string
	// OriginalRemoved records in the audit that the original at path was
	// deleted (event original_removed, only the path).
	OriginalRemoved func(path string) error
	Organize        func() []OrganizeFile
	OrganizeLink    func(rel, project, dir, name string, at FilePlace, merge bool) (string, error)
	// Notice is an alert left by the background sending of the vault (doc 06
	// §25.2), shown once on the next page.
	Notice      func() string
	OrganizeTag func(rel, tag string) (string, error)
	SetTag      func(file, tag string) (string, error)
	// SetPlace changes the application, the environment and the folder here
	// of a file of a project (doc 06 §61).
	SetPlace func(file string, at FilePlace) (string, error)
	// RenameFile renames a protected file of the vault (doc 06 §36.1).
	RenameFile func(file, name string) (string, error)
	// FolderDefault and SetDefault: the default file of a folder (doc 06 §22).
	FolderDefault func(dir string) FolderDefault
	SetDefault    func(dir, file string) (string, error)
	// Delete asks for approval, in the home's window (doc 06 §29.2), and
	// deletes files (doc 06 §16); DeleteInfo says where a file is and warns
	// when it will not come back.
	Delete     func(w *Window, files []string) (string, error)
	DeleteInfo func(file string) (where, warn string)
	// Configuração: each one asks for the code or the login in the home's
	// window (doc 06 §29.2) and returns the result for the page.
	SetWindow func(w *Window, sec int) (string, error)
	// Passkeys (doc 06 §21): PasskeyAdd and PasskeyRemove ask for the code or
	// the login in the home's window; PasskeyPreferred and PasskeyHintOff
	// change the page only, without approval.
	PasskeyAdd    func(w *Window, kind, name string) (string, error)
	PasskeyRemove func(w *Window, id string) (string, error)
	// PhoneAdd pairs a phone through the relay (doc 06 §39.5), approved by
	// the method configured in the home's window; PhoneRemove removes one.
	PhoneAdd    func(w *Window, relay string) (string, error)
	PhoneRemove func(w *Window, id string) (string, error)
	// PhoneLost is Perdi o celular (doc 06 §46.1), with the recovery key.
	PhoneLost        func(w *Window) (string, error)
	PasskeyPreferred func(id string) (string, error)
	// DefaultMethod makes the code or the Google login the default of the
	// approval page (doc 06 §39.4); without approval, like PasskeyPreferred.
	DefaultMethod  func(method string) (string, error)
	PasskeyHintOff func() error
	// WSL as an annex of Windows (doc 06 §44): WSLUse asks one approval in
	// the home's window; WSLRetry sends what is pending, already approved.
	WSL         func() WSLView
	WSLUse      func(w *Window, distro string) (string, error)
	WSLRetry    func() (string, error)
	WSLHintOff  func() error
	Update      func() UpdateView
	UpdateCheck func()
	// UpdateInstall asks for no approval: only a newer version signed by the
	// project gets in (doc 06 §50). Once the new version is serving, it calls
	// Follow before returning: the window goes there.
	UpdateInstall func() (string, error)
	UpdateAuto    func(on bool) error
	// AppWindow* are the Janela section (doc 06 §18.4): no approval, because
	// they do not change who can release the secrets.
	AppWindow      func() AppWindowView
	AppWindowSet   func(app bool) error
	AppWindowClear func() (string, error)
	Uninstall      func(roots []string) UninstallView
	UninstallRun   func(w *Window, all, revoke, lose bool) error // nil and not Uninstalled: denied
	RemoveHook     func(dir string) error
	UninstallLeft  func() []string // what could not be removed; the window then stays
	Uninstalled    func() string   // non-empty once uninstalled: every page shows it
	// Registry is the project registry of the vault (doc 06 §24); the others
	// change it: no approval (they reveal no value), except Resign, which
	// asks for the code or the login in the home's window.
	Registry      func() RegView
	RenameProject func(id, name string) (string, error)
	// NewProject registers a project by its name (doc 06 §59); the folder of
	// this computer is optional. It gives the project's id.
	NewProject func(name, dir string) (string, error)
	// CreateFile opens the editor of a new file (doc 06 §60), in a project or
	// without one. from is a file of the same project whose names come
	// first, without values. saved is called after the file is in the vault.
	CreateFile func(project string, at FilePlace, from string, saved func(NewFile)) (*editor.Session, error)
	// ConfirmProject signs again the name and the default the person checked;
	// ProjectKeys attaches SSH keys, or takes one out (drop);
	// ProjectDefault marks the default of a project without a folder here;
	// DetachFile sends a file back to the ones without a project.
	ConfirmProject func(id string) (string, error)
	ProjectKeys    func(id string, add []string, drop string) (string, error)
	ProjectDefault func(id, file string) (string, error)
	DetachFile     func(file string) (string, error)
	JoinProject    func(into, from string) (string, error)
	// Herdar variáveis de… (doc 06 §54): InheritView is the modal of a
	// project; SetInherit saves it (origin → environments checked), without
	// approval; Inherited gives what a file inherits, by name, or why it
	// does not work; Heirs and EntryHeirs name who inherits from a file and
	// from a project, for the warning before deleting.
	InheritView  func(id string) InheritView
	SetInherit   func(id string, choice map[string][]string) (string, error)
	Inherited    func(file string) (vars []InheritedVar, problem string)
	Heirs        func(file string) []string
	EntryHeirs   func(entry string) []string
	AddFolder    func(id, dir string) (string, error)
	RemoveFolder func(dir string) (string, error)
	Migrate      func(defaults map[string]string) (string, error)
	Resign       func(w *Window) (string, error)
	// VaultMap gives the vault folder and its entries (entry -> project folder
	// here, "" if unknown), so that vault files show under their project.
	VaultMap func(scan []string) (string, map[string][]string)
	// StartPath is opened instead of Início, e.g. ProtectStart(dir).
	StartPath string
	// SinglePort, when > 0, keeps one home per installation (see single.go).
	SinglePort int
	// Fixed, when set, is the fixed port already held by this process (the
	// setup's, doc 06 §29.7): the home answers on it, without listening again,
	// and SinglePort is not used. The caller closes it.
	Fixed *instance.Fixed
	// Ready, when set, learns the home's address once it is served, and the
	// one-time path of First ("" without it): the setup's page goes there in
	// the same window (§29.7). The address never leaves the process.
	Ready func(url, first string)
	// NoOpen: the window is already there (the setup's, which Ready leads
	// to the home); the home does not open another one.
	NoOpen bool
	// FollowToken, when set, makes this home the new version after an update
	// (doc 06 §29.2, follow.go): the old home's window comes once to
	// GET /seguir/<FollowToken> on the fixed port and goes on to Configuração
	// with FollowNotice. Nobody following within followWait, the home opens
	// its window by itself. The token comes from the old process, never from
	// a page.
	FollowToken  string
	FollowNotice string
	// First, when set, is an action that a one-time address of the home
	// starts as a click (doc 06 §29.7, "Perdi meu computador"): the window
	// goes to its approval and back to First.Page with the result.
	// Reloading shows the page without starting it again.
	First *FirstAction
	// Install identifies this installation in "open the page again"
	// ("windows", "wsl:Ubuntu"; doc 06 §20.5).
	Install string
	// InstallName is shown under the brand ("DEV-2024 · WSL (Ubuntu)"), and
	// InstallSide is added to the window title when TitleSide is set (the
	// computer has the two installations; doc 06 §20.4).
	InstallName string
	InstallSide string
	TitleSide   bool
	// Stop closes the home (after an update, so that the new version reopens it).
	Stop <-chan struct{}
	// NoTerminal: the home has no terminal (apart from it, or envguardw.exe):
	// out of the application window, the side bar offers "Fechar o EnvGuard"
	// (doc 06 §30.6).
	NoTerminal bool
	// Started is called once the page is served by this process (not when
	// another home of the installation was already open and only reopened).
	Started func()
	// ActionWait is how long closing by Stop or by the time limit waits for
	// the action in progress (dar acesso, recifrar, …); 0 => 3 minutes.
	ActionWait      time.Duration
	NewRecovery     func(w *Window, dir string) (string, error)
	IncludeRecovery func(w *Window) (string, error) // Completar o acesso (doc 06 §58.8)
	// CloseOldRecovery is Fechar a chave anterior.
	CloseOldRecovery func(w *Window) (string, error)
	// Vault feeds the Cofre page; nil hides it. The other Vault* run the page's
	// actions: sync (prefer resolves conflicts to one side), test and connect a
	// remote (the connection asks for a full authentication, in the home's
	// window like Edit), link a folder and move a project file into the vault.
	// index is the index of the page when it was already built for scan, so
	// it is not built twice; nil: Vault builds it.
	Vault         func(scan []string, index []projects.Project) VaultView
	VaultSync     func(prefer string) (string, []VaultConflict, error)
	VaultTest     func(url string) error
	VaultConnect  func(w *Window, url string) (string, error)
	VaultCreate   func() (string, error)                            // empty vault, no remote
	VaultCheckKey func(pub string) error                            // validates a public key before VaultGrant
	VaultGrant    func(w *Window, pub, name string) (string, error) // recipients add --cofre, with approval
	VaultRevoke   func(w *Window, pub string) (string, error)       // recipients remove --cofre, with approval
	VaultConfer   func(w *Window, keys []string) (string, error)    // keys the person recognizes, with approval
	VaultRemove   func(w *Window, entry string) (string, error)     // a project out of the vault, with approval
	// VaultEmpty reports whether entry has no file in the vault; RemoveEmpty
	// takes such a project out of the list, without approval: no secret goes
	// away (doc 06 §67).
	VaultEmpty     func(entry string) bool
	RemoveEmpty    func(entry string) (string, error)
	VaultLink      func(entry, folder string) error
	VaultMove      func(file string) (string, error)
	LinkCandidates func(entry string, scan []string) []LinkCandidate
	// GhReady reports whether gh (GitHub's program) is installed and logged
	// in; GhCreate creates a private repository with it and returns its
	// address, writing nothing (doc 06 §32.5).
	GhReady  func() bool
	GhCreate func(name string) (string, error)
	// ForgetSearch drops what the search of a folder found from the cache,
	// when its ✕ is clicked (doc 06 §32.3).
	ForgetSearch func(dir string)
	// Avisos (doc 06 §19.4): on/off without approval, a test notice and, only
	// in WSL without the Windows installation, the Windows registration.
	Notices         func() NoticesView
	NoticesSet      func(on bool) error
	NoticesTest     func() error
	NoticesRegister func() error
	// AccessWait is the wait for the access of the other side after the
	// setup (doc 06 §35.2); nil when there is none.
	AccessWait func() AccessWaitView
	// FoundFolders are the git folders found in scan, each with the vault
	// entry of its remote read here ("" without one); LinkAll links each
	// project to its folder in one write of the registry (doc 06 §35.3).
	// Nil hides Ligar todas.
	FoundFolders func(scan []string) map[string]string
	LinkAll      func(pairs []LinkPair) (string, error)

	csrf string
	// readyShown: the access arrived and a page already said so (§35.2).
	readyShown bool
	// firstPath is the one-time address of First; firstUsed, whether it
	// was used (doc 06 §29.7).
	firstPath string
	firstUsed atomic.Bool
	// follow is the handing over to the new version after an update
	// (follow.go): the fixed port given away, the address the old home's
	// window goes to, and the token of the new home, used once.
	follow   followState
	started  time.Time // when Run began: "Ela fica aberta por até …"
	expires  time.Time
	extend   chan struct{} // SetExpires moved expires
	window   bool          // shown in the application window it follows
	quit     chan struct{} // closed by "Fechar o EnvGuard"
	quitOnce sync.Once
	snap     pageReads // what the page being drawn already read
	mu       sync.Mutex
	busy     bool
	actions  sync.WaitGroup // the action started by start, while it runs
	// cur is the operation that holds the home (window.go); opSeq numbers them.
	cur   *openOp
	opSeq uint64
	// flashes are the notices of a POST answered with a redirect (303), kept
	// in memory for a short time: reloading the page does not repeat the POST.
	flashes map[string]flash
	// sendAlert is the last alert of the background sending of the vault,
	// kept for the Cofre page while something is still waiting to be sent.
	sendAlert string
	// backURL is the home's /volta (doc 06 §27.3); handed is the last action
	// that held the home's window, and result its result, shown once.
	backURL string
	handed  *handedAction
	sshNext *sshReopen // the modal the next page of Chaves SSH opens
	// sshDraft is what was chosen in Levar aos servidores, without passwords.
	sshDraft *SSHCarry
	result   *actionResult
	safeGot  string // the secure file just downloaded, told once
	endOnce  sync.Once
	// versionLater is the version of Agora não (doc 06 §51), in memory only.
	versionLater string
	ended        *endedView // how the last operation with steps ended (doc 06 §47)
	// conflicts of the last sync, shown once on the Cofre page.
	conflicts []VaultConflict
	// syncFail is the error of the last Sincronizar, until one works.
	syncFail string
	searched []string // folders of Procurar in this home (memory only)
	// files sent from the browser, waiting for Proteger (upload.go)
	uploads map[string]*pendingUpload
	drafts  []*draft // Criar arquivo, oldest first
}

// homePages are the pages of the home (GET).
var homePages = []string{"", "/projetos", rotatePage, "/ssh", safePage, "/cofre", conferPage, "/auditoria", "/configuracao", "/desinstalar"}

// uninstallForm is what was typed in "Remover tudo", kept after an error.
type uninstallForm struct {
	Read, Revoke bool
	Confirm      string
}

type nav struct {
	Key, Label, URL string
}

type row struct {
	projects.Project
	Warn     []string
	Last     string
	EditCmd  string
	Selected bool
	// Base is the file name; Default marks the folder's default (badge
	// "padrão") and CanDefault offers "Usar como padrão" (doc 06 §22).
	Base       string
	Default    bool
	CanDefault bool
	// Choose is the vault entry whose folder can be chosen (projects without
	// remote) for a file without a folder here.
	Choose string
	// Inherited are the variables of other projects the environment also
	// receives; InheritProblem, why it does not (doc 06 §54).
	Inherited      []InheritedVar
	InheritProblem string
	// App is the application of the file; Own, that Dir is a folder of its
	// own (doc 06 §61). Head starts the files of an application.
	App  string
	Own  bool
	Head string
}

// checkItem is one line of the Início checklist.
type checkItem struct {
	Complete    bool // Completar o acesso
	Done        bool
	Bad         bool // pending and serious (red)
	Title, Text string
	Link, Label string
	// Recovery: Abrir a pasta and Já guardei: apagar daqui (doc 06 §30.9).
	Recovery bool
	// Check: Conferir a chave (doc 06 §56).
	Check bool
}

type pageData struct {
	// Tab is "arquivos" on the Arquivos tab of Segredos (doc 06 §59); Lines,
	// its files; NewProj, the Novo projeto modal; ProjKeys and FreeKeys, the
	// SSH keys of the project shown and the ones that can be attached.
	Tab   string
	Lines []fileLine
	// VarLines are the files with a project of Segredos → Variáveis; Keys, the
	// SSH keys listed; Loose, how many have no project; Menu, Mais ações (doc
	// 06 §66).
	VarLines           []varLine
	Keys               []SSHKey
	Loose              int
	Menu               []menuLink
	NewProj            *newProjView
	CanNewProj         bool
	ProjKeys, ProjSafe int
	FreeKeys           []SSHKey
	CanKeys, CanDetach bool
	// CanRotate, Rotation and RotateList are Trocar todas as chaves.
	CanRotate  bool
	Rotation   *RotationView
	RotateList []rotateItem
	// SSH is Segredos → Chaves SSH (doc 06 §41); SSHOpen, its open modal.
	SSH     *SSHView
	SSHOpen *sshReopen
	HasSSH  bool
	// HasSafe and the others are Segredos → Arquivos seguros (doc 06 §62):
	// ProjSafe and FreeSafe, the ones of the project shown and the others;
	// SafeGot, the name of the file just downloaded.
	HasSafe   bool
	SafeFiles []SafeFile
	SafeOpen  *safeModal
	SafeSent  *safeSent
	SafeGot   string
	FreeSafe  []SafeFile
	Audit     any // logpage data for the Auditoria page
	Page      string
	Title     string
	Base      string
	Nav       []nav
	Expires   string
	InWindow  bool // the home closes with the application window
	// NoTerminal: out of the window, the side bar has "Fechar o EnvGuard".
	NoTerminal bool
	// RecoveryActions: Abrir a pasta and Já guardei: apagar daqui (§30.9).
	RecoveryActions bool
	// CanCheck and CanMoveKey: Conferir a chave and Mudar de lugar (doc 06 §56);
	// CheckError is why the key given is not the one; Places, where to keep it.
	CanCheck, CanMoveKey bool
	CheckError           string
	Places               []keyplace.Place
	// CanPrevious: "Apagar a chave anterior" (doc 06 §33.5).
	CanPrevious bool
	Status      Status
	// GrantKey and GrantName prefill "Dar acesso a outro computador" (doc 06
	// §20.3).
	GrantKey, GrantName string
	// Install is this installation's name, under the brand; TitleSide is the
	// side added to the window title when the computer has two (doc 06 §20.4).
	Install   string
	TitleSide string

	// Início
	Projects    int
	Files       int
	WithWarning int
	PlainEnv    int
	// Forgotten are the projects with a plain .env left in a folder of
	// this computer (doc 06 §31.7).
	Forgotten []forgotten
	// VisibleGroups is how many cards the Projetos page shows.
	VisibleGroups int
	VerifyOK      bool
	VerifyMsg     string
	LastEvent     string

	// Projetos
	Protect    string // folder chosen in the Proteger modal
	Plan       *ProtectPlan
	PlanError  string
	PlanNew    string // where to start from nothing, when the folder has no .env
	CanCreate  bool
	NewFile    *newFileView
	PlanNote   string // what the search for a folder found
	CanProtect bool
	CanUpload  bool
	UploadOpen bool // reopen "Enviar arquivos" after an error
	// UploadTo is the project of "Adicionar arquivo…" (doc 06 §31.2): the
	// upload comes to Conferir with it chosen.
	UploadTo   *RegProject
	Upload     *uploadView    // screens 2 and 3 of the upload
	Organize   []OrganizeFile // "A organizar" (doc 06 §15.3)
	Link       *linkView      // "Ligar a um projeto" modal
	TagEdit    *tagView       // "Trocar tag" modal
	Place      *placeView     // Aplicação, ambiente e pasta (doc 06 §61)
	CanPlace   bool
	Apps       []string // the applications suggested
	CanTag     bool
	RenameEdit *renameView // "Renomear" modal of a file (doc 06 §36.1)
	CanRename  bool
	CanDelete  bool
	DeleteList []deleteItem // "Excluir…" (doc 06 §16): nothing checked
	DeleteOne  *deleteItem  // "Excluir…" of one row
	// ExportList is the Exportar modal; ExportOpen, when a row's or a
	// card's Exportar… marked only some files (doc 06 §33.1).
	ExportList []exportItem
	ExportOpen bool
	DeleteOpen bool // reopen the list after an error
	// DeleteChecked counts the files checked when the list reopens: the
	// "excluir N" hint starts from it (B8 do manual).
	DeleteChecked int
	Rows          []row
	// AllGroups are the projects without the search; Proj is the one whose
	// page this is (ProjKey, ?projeto=), nil in the list (doc 06 §53).
	AllGroups []group
	Proj      *group
	ProjKey   string
	// View, Tabs, AppGroups, Long (many files), Folds (applications that start
	// closed), FoundText and ListQuery are the page of a project in tabs
	// (doc 06 §65).
	View                 projView
	Tabs                 []partTab
	AppGroups            []appGroup
	Long, Folds          bool
	FoundText, ListQuery string
	// WarnProjects counts the projects with something to solve ("Com aviso").
	WarnProjects int
	// PageURL, Qs and ListURL: see setPageURL.
	PageURL, Qs, ListURL string
	// Found are the folders with a plain .env found by "Não lembra onde
	// está?", in Proteger um projeto; FoundIn, the folder searched.
	Found       []plainFound
	FoundIn     string
	Groups      []group     // Rows by project, or by folder of this computer (doc 06 §22.1, §24.6)
	Reg         RegView     // the registry of the vault (doc 06 §24)
	Picker      *pickerView // "Adicionar pasta…", "Procurar a pasta" (doc 06 §24.7)
	Rename      *RegProject // "Renomear" modal
	Join        *RegProject // "Juntar com outro projeto…" modal
	JoinOthers  []RegProject
	Herdar      *InheritView // "Herdar variáveis de…" modal
	CanInherit  bool
	CanDefault  bool
	Query       string
	Filter      string
	Folder      string
	Scanned     []string
	Notes       []string
	Total       int
	Shown       int  // distinct files listed: a vault file under two clones counts once
	Missing     int  // files from the audit that no longer exist
	ShowMissing bool // ?ausentes=1 lists them; hidden by default

	// Início: what is left to do, pending first
	Checklist []checkItem
	Pending   int

	// Configuração
	MissingRecovery int

	Windows []WindowChoice
	Update  *UpdateView
	// NewVersion is on every page (doc 06 §51).
	NewVersion *newVersion
	AppWindow  *AppWindowView
	Notices    *NoticesView
	Uninstall  *UninstallView
	// Protected is the box after Proteger (doc 06 §30.7), on Projetos.
	Protected *ProtectedBox
	Done      string
	CanConfig bool
	// CanComplete: Completar o acesso (doc 06 §58.8).
	CanComplete bool
	WSL         WSLView
	// CanPasskey shows the Passkeys row and its modals (doc 06 §21.2).
	CanPasskey bool
	// CanPhone shows the Celular row and its modals (doc 06 §39.5);
	// CommonRelay: this version has the relay of the project; RelayGuide is
	// the documentation of who uses their own (doc 06 §49).
	CanPhone    bool
	CommonRelay bool
	RelayGuide  string

	// seconds until the closing warning and the end of the home (CSS, no script)
	WarnIn, EndIn int

	// Cofre
	Vault      VaultView
	Conflicts  []VaultConflict
	LinkEntry  string
	Candidates []LinkCandidate

	// Open is the operation still open (approval, editor, export), shown on
	// every page with "Voltar à operação aberta" and "Cancelar essa operação";
	// Here is this page, where the cancel goes back to.
	Open *opView
	// Left and CloseIn are of the page that ends Desinstalar.
	Left    []string
	CloseIn int
	// Ended is the card of an operation with steps that ended.
	Ended *endedView
	Here  string
	// Reopen names the modal reopened after an error, with what was typed
	// (RemoteURL, GrantKey and GrantName, LinkOther, UninstallForm).
	Reopen    string
	RemoteURL string
	LinkName  string // project name of LinkEntry
	// CanRepo offers Conectar or Trocar in the Cofre (doc 06 §71).
	CanRepo bool
	// KeyAt is where the Cofre shows the key of this computer, once: "estado"
	// (the box that says there is no access), "linha" (its row in Computadores
	// com acesso) or "solta" (no vault yet, or no row) (doc 06 §71).
	KeyAt string
	// Gh: gh is installed and logged in, the modal offers to create the
	// repository; GhName is the name typed (doc 06 §32.5).
	Gh     bool
	GhName string
	// Changed: files of the vault changed outside EnvGuard, by their
	// project (Cofre).
	Changed []string
	// Searched are the folders of "Procurar projetos em…" kept in this home,
	// each with an ✕ (doc 06 §32.3).
	Searched []string
	// From the Cofre (doc 06 §32.1): Mover para o cofre, Remover do cofre.
	CanMove, CanRemoveVault bool
	RemoveVault             *removeView
	LinkOther               string
	UninstallForm           *uninstallForm
	// WindowLabel is the interval of Configuração with the modal's words;
	// AuthWords and AuthAsk name the methods of this computer ("código ou
	// passkey", "o código do app ou a passkey"), as the approval does.
	WindowLabel        string
	AuthWords, AuthAsk string
	// MethodAsk is the approval without the passkey ("o código do app"):
	// registering or removing a passkey asks the method already set up.
	MethodAsk string
	// SendAlert is the last alert of the sending of the vault, while there are
	// changes still to send.
	SendAlert string
	// SyncFail is the error of the last Sincronizar that failed, until one
	// works: the repository is not "conectado" (achado 93).
	SyncFail string

	// Segundo computador (doc 06 §35): Wait is the wait for the access on
	// the Cofre; Unlinked counts the projects without a folder here; Suggest
	// is the folder Procurar suggests; LigarOpen opens Ligar todas, with the
	// Proposals found in LigarIn (LigarChecked of them checked) and
	// LigarError, the error of the last Ligar.
	Wait         *AccessWaitView
	Unlinked     int
	Suggest      string
	LigarOpen    bool
	LigarIn      []string
	Proposals    []LinkProposal
	LigarChecked int
	LigarError   string

	Csrf         string
	CanExport    bool
	CanEdit      bool
	CanUninstall bool
	Notice       string
	Error        string
	OpenFor      string // "30 minutos", "12 horas": how long the home stays open
	Organizing   int    // files in "A organizar", counted on Início (achado 48)
}

// Run serves the page until ctx ends or the timeout passes.
func (s *Server) Run(ctx context.Context) error {
	out := s.Out
	if out == nil {
		out = os.Stderr
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Minute
	}
	if !safeStart(s.StartPath) {
		return fmt.Errorf("caminho inicial inválido")
	}
	var single net.Listener
	if s.SinglePort > 0 && s.Fixed == nil {
		var err error
		if single, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.SinglePort)); err != nil {
			single = nil
			if s.FollowToken != "" {
				// The new version after an update needs the fixed port: the
				// old home goes on (follow.go).
				return fmt.Errorf("a porta do EnvGuard está ocupada: %w", err)
			}
			switch ok, err := openExisting(s.SinglePort, s.StartPath, s.Install); {
			case err != nil:
				fmt.Fprintln(out, "EnvGuard: "+err.Error()+".")
				return nil
			case ok:
				fmt.Fprintln(out, "EnvGuard: o EnvGuard já estava aberto; trouxe a janela para a frente.")
				return nil
			}
		}
	}
	token, err := randomHex(32)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	host := l.Addr().String()
	base := "/h/" + token
	if s.csrf, err = randomHex(64); err != nil {
		return err
	}
	url := "http://" + host + base
	s.backURL = url + "/volta"
	s.mu.Lock()
	s.started = time.Now()
	if s.expires.IsZero() { // SetExpires may come first
		s.expires = s.started.Add(timeout)
	}
	if s.extend == nil {
		s.extend = make(chan struct{}, 1)
	}
	s.mu.Unlock()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		webui.WriteNotFound(w, notFoundText)
	})
	for _, p := range homePages {
		page := p
		mux.HandleFunc(base+page, func(w http.ResponseWriter, r *http.Request) {
			setHeaders(w)
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if r.Host != host { // DNS rebinding
				w.WriteHeader(http.StatusForbidden)
				return
			}
			appwindow.NoteWindow(w, r)
			ready := ""
			if page == "/cofre" {
				// The access of the other side arrived (doc 06 §35.2).
				to, notice := s.accessArrived(base)
				if to != "" {
					http.Redirect(w, r, to, http.StatusSeeOther)
					return
				}
				ready = notice
			}
			d := s.build(r, base, page, time.Time{})
			if ready != "" && d.Notice == "" {
				d.Notice = ready
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = pageTmpl.Execute(w, d)
		})
	}
	s.sshRoutes(mux, host, base)
	s.safeRoutes(mux, host, base)
	s.newVersionRoutes(mux, host, base)
	mux.HandleFunc(base+"/projetos/ligar-todas", s.action(host, base, "/projetos", s.linkAll))

	mux.HandleFunc(base+"/cofre/sincronizar", s.action(host, base, "/cofre", func(r *http.Request) (string, error) {
		if s.VaultSync == nil {
			return "", errNotFound
		}
		prefer := r.PostFormValue("manter")
		if prefer != "" && prefer != "ours" && prefer != "theirs" {
			return "", fmt.Errorf("escolha inválida")
		}
		msg, conflicts, err := s.VaultSync(prefer)
		if err == ErrLater {
			return "", err
		}
		s.syncState(conflicts, err)
		return msg, err
	}))
	// Conectar or Trocar repositório, only from the Cofre (doc 06 §32.4,
	// §71): the refusals come before the approval.
	mux.HandleFunc(base+"/cofre/remote", s.actionW(host, base, "/cofre", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.VaultTest == nil || s.VaultConnect == nil {
			return "", errNotFound
		}
		u := strings.TrimSpace(r.PostFormValue("url"))
		if u == "" {
			return "", fmt.Errorf("informe o endereço do repositório")
		}
		if err := s.VaultTest(u); err != nil {
			return "", errors.New(sentenceOf(err.Error())) // a sentence: "Esse é o repositório…" (doc 06 §32.4)
		}
		return s.lend(r.Context(), w, base, "/cofre", connectNotice(s.status()), opKind{what: "conectar o repositório do cofre"}, func(win *Window) (string, error) { return s.VaultConnect(win, u) })
	}))
	// Criar repositório privado no GitHub (doc 06 §32.5): gh creates it and
	// the address fills the field of the modal; connecting is the next step,
	// with the approval as always (R37).
	mux.HandleFunc(base+"/cofre/criar-repositorio", s.actionW(host, base, "/cofre", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.GhCreate == nil || s.GhReady == nil || !s.GhReady() {
			return "", errNotFound
		}
		addr, err := s.GhCreate(strings.TrimSpace(r.PostFormValue("nome")))
		if err != nil {
			return "", err
		}
		d := s.build(r, base, "/cofre", time.Time{})
		d.Reopen, d.RemoteURL = "conectar", addr
		d.Notice = "Repositório privado criado no GitHub. Confira o endereço abaixo e clique em Testar e conectar."
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pageTmpl.Execute(w, d)
		return "", errAnswered
	}))
	mux.HandleFunc(base+"/cofre/acesso", s.actionW(host, base, "/cofre", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.VaultCheckKey == nil || s.VaultGrant == nil {
			return "", errNotFound
		}
		pub := strings.TrimSpace(r.PostFormValue("chave"))
		if pub == "" {
			return "", fmt.Errorf("cole a chave pública do outro computador (age1…)")
		}
		if st := s.status(); st.RecoveryRecipient != "" && pub == st.RecoveryRecipient {
			return "", fmt.Errorf("essa é a chave de recuperação: ela já abre todos os arquivos do cofre e não entra na lista de computadores")
		}
		if err := s.VaultCheckKey(pub); err != nil {
			return "", err
		}
		if c := s.computer(pub); c != nil && c.Total > 0 && c.Files == c.Total && !c.Unknown {
			who := "esse computador"
			if c.Name != "" {
				who = c.Name
			}
			return "", fmt.Errorf("%s já tem acesso a todos os arquivos do cofre", who)
		}
		name := strings.TrimSpace(r.PostFormValue("nome"))
		return s.lend(r.Context(), w, base, "/cofre", "A aprovação abriu numa nova janela: confira o final da chave antes de autorizar. Depois, no outro computador, clique em Sincronizar.", opKind{what: "dar acesso a outro computador"}, func(win *Window) (string, error) { return s.VaultGrant(win, pub, name) })
	}))
	mux.HandleFunc(base+"/cofre/tirar", s.actionW(host, base, "/cofre", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.VaultRevoke == nil {
			return "", errNotFound
		}
		pub := strings.TrimSpace(r.PostFormValue("chave"))
		if !strings.HasPrefix(pub, "age1") {
			return "", fmt.Errorf("chave inválida")
		}
		st := s.status()
		if st.DeviceRecipient == pub {
			return "", fmt.Errorf("este computador não pode tirar o próprio acesso por aqui; use Desinstalar em Configuração")
		}
		if st.RecoveryRecipient != "" && pub == st.RecoveryRecipient && !st.RecoveryUnknown {
			return "", fmt.Errorf("essa é a chave de recuperação, não um computador. Para trocá-la, use Criar outra em Configuração → Recuperação")
		}
		if s.Vault != nil && s.computer(pub) == nil && !st.RecoveryUnknown {
			return "", fmt.Errorf("essa chave não tem acesso ao cofre")
		}
		return s.lend(r.Context(), w, base, "/cofre", "A aprovação abriu numa nova janela. Depois de aprovar, os arquivos do cofre são cifrados de novo sem essa chave. Troque também as senhas e chaves na origem: o computador ainda tem as versões antigas.", opKind{what: "tirar o acesso de um computador"}, func(win *Window) (string, error) { return s.VaultRevoke(win, pub) })
	}))
	s.conferRoutes(mux, host, base)
	mux.HandleFunc(base+"/cofre/remover", s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.VaultRemove == nil {
			return "", errNotFound
		}
		entry := strings.TrimSpace(r.PostFormValue("entrada"))
		if !validEntry(entry) {
			return "", fmt.Errorf("entrada inválida")
		}
		if s.entryEmpty(entry) {
			return s.RemoveEmpty(entry)
		}
		name := s.entryName(entry)
		return s.lend(r.Context(), w, base, projectsPage(r), "A aprovação abriu numa nova janela. Depois de aprovar, os arquivos de "+name+" saem do cofre (o histórico do repositório continua com as versões cifradas).", opKind{what: "remover " + name + " do cofre"}, func(win *Window) (string, error) {
			msg, err := s.VaultRemove(win, entry)
			// The name is read before: the project may leave the registry.
			return strings.ReplaceAll(msg, entry, name), err
		})
	}))
	mux.HandleFunc(base+"/cofre/criar", s.action(host, base, "/cofre", func(r *http.Request) (string, error) {
		if s.VaultCreate == nil {
			return "", errNotFound
		}
		return s.VaultCreate()
	}))
	mux.HandleFunc(base+"/cofre/ligar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			setHeaders(w)
			if r.Host != host {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			d := s.build(r, base, "/projetos", time.Time{})
			if d.LinkEntry == "" {
				d.Error = "escolha o projeto na lista"
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = pageTmpl.Execute(w, d)
			return
		}
		s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
			if s.VaultLink == nil {
				return "", errNotFound
			}
			entry := r.PostFormValue("entrada")
			// A path typed in "Ou informe o caminho" wins over the suggested
			// folder, which comes checked (achado 80).
			folder := expandHome(strings.TrimSpace(r.PostFormValue("outra")))
			if folder == "" {
				folder = strings.TrimSpace(r.PostFormValue("pasta"))
			}
			if folder == "" {
				return "", fmt.Errorf("escolha uma pasta ou informe o caminho")
			}
			name := s.entryName(entry)
			// The same folder again changes nothing and records nothing
			// (achado novo 32).
			if mine := s.entryFolders(entry); containsPath(mine, folder) {
				return fmt.Sprintf("%s já ficava na pasta %s.", name, filepath.Clean(expandHome(folder))), nil
			}
			if err := s.VaultLink(entry, folder); err != nil {
				return "", err
			}
			if mine := s.entryFolders(entry); len(mine) > 1 {
				return fmt.Sprintf("%s agora fica também na pasta %s. Neste computador, o projeto tem %d pastas.", name, folder, len(mine)), nil
			}
			return fmt.Sprintf("%s agora fica na pasta %s.", name, folder), nil
		})(w, r)
	})
	mux.HandleFunc(base+"/projetos/esquecer", s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		// Esquecer uma pasta procurada (doc 06 §32.3): no approval; out of
		// the list and of the cache of the search, nothing on disk.
		dir := strings.TrimSpace(r.PostFormValue("pasta"))
		if dir == "" || !s.forget(dir) {
			return "", fmt.Errorf("essa pasta não está entre as procuradas")
		}
		if s.ForgetSearch != nil {
			s.ForgetSearch(dir)
		}
		return dir + " saiu das pastas procuradas.", nil
	}))
	mux.HandleFunc(base+"/cofre/mover", s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if s.VaultMove == nil {
			return "", errNotFound
		}
		files, err := validFiles([]string{r.PostFormValue("arquivo")})
		if err != nil {
			return "", err
		}
		return s.VaultMove(files[0])
	}))
	s.rotateRoutes(mux, host, base)
	mux.HandleFunc(base+"/exportar", s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.Export == nil {
			return "", errNotFound
		}
		files, err := validFiles(r.PostForm["f"])
		if err != nil {
			return "", err
		}
		return s.lend(r.Context(), w, base, projectsPage(r), "A aprovação para baixar a cópia abriu numa nova janela. O formato (cifrado com senha ou texto puro) é escolhido depois de aprovar.", opKind{what: "baixar uma cópia", cont: true, kind: "exportar"}, func(win *Window) (string, error) { return s.Export(win, files) })
	}))
	mux.HandleFunc(base+"/config/recuperacao/pasta", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.RecoveryFolder == nil {
			return "", errNotFound
		}
		if err := s.RecoveryFolder(); err != nil {
			return "", err
		}
		return "Pasta da chave de recuperação aberta.", nil
	}))
	mux.HandleFunc(base+"/config/recuperacao/apagar", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.RecoveryDelete == nil {
			return "", errNotFound
		}
		if r.PostFormValue("confirmo") != "1" {
			return "", fmt.Errorf("confirme que copiou a chave para fora deste computador")
		}
		return s.RecoveryDelete()
	}))
	mux.HandleFunc(base+"/config/recuperacao/mudar", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.RecoveryMove == nil {
			return "", errNotFound
		}
		dir, err := s.recoveryDir(w, r, base, "mudar-chave")
		if err != nil {
			return "", err
		}
		return s.RecoveryMove(dir)
	}))
	mux.HandleFunc(base+"/config/recuperacao/conferir", s.checkRecovery(host, base))
	mux.HandleFunc(base+"/config/recuperacao/apagar-anterior", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.RecoveryPrevious == nil {
			return "", errNotFound
		}
		return s.RecoveryPrevious()
	}))
	mux.HandleFunc(base+"/proteger", s.action(host, base, "/projetos", func(r *http.Request) (string, error) {
		if s.Protect == nil {
			return "", errNotFound
		}
		if s.ProtectPlan != nil && r.PostFormValue("substituir") != "1" {
			if plan, err := s.ProtectPlan(r.PostFormValue("pasta")); err == nil && len(plan.Replaced) > 0 {
				return "", fmt.Errorf("o .env desta pasta troca o valor de %s no cofre; marque a troca para continuar, ou apague o .env antigo desta pasta", strings.Join(plan.Replaced, ", "))
			}
		}
		return s.Protect(r.PostFormValue("pasta"))
	}))
	mux.HandleFunc(base+"/enviar", s.receive(host, base))
	mux.HandleFunc(base+"/enviar/destino", s.actionW(host, base, "/projetos", func(_ http.ResponseWriter, r *http.Request) (string, error) { return s.destinations(r) }))
	mux.HandleFunc(base+"/enviar/apagar", s.action(host, base, "/projetos", s.removeOriginal))
	mux.HandleFunc(base+"/organizar/ligar", s.organizeLink(host, base))
	mux.HandleFunc(base+"/tag", s.setTag(host, base))
	mux.HandleFunc(base+"/lugar", s.setPlace(host, base))
	mux.HandleFunc(base+"/renomear", s.renameFile(host, base))
	mux.HandleFunc(base+"/padrao", s.setDefault(host, base))
	mux.HandleFunc(base+"/projeto/renomear", s.renameProject(host, base))
	s.attachRoutes(mux, host, base)
	s.createRoutes(mux, host, base)
	mux.HandleFunc(base+"/projeto/juntar", s.joinProject(host, base))
	mux.HandleFunc(base+"/projeto/herdar", s.setInherit(host, base))
	mux.HandleFunc(base+"/projeto/pasta", s.addFolder(host, base))
	mux.HandleFunc(base+"/projeto/remover-pasta", s.removeFolder(host, base))
	mux.HandleFunc(base+"/projetos/migrar", s.migrate(host, base))
	mux.HandleFunc(base+"/projetos/regravar", s.resign(host, base))
	mux.HandleFunc(base+"/excluir", s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		return s.deleteAction(w, r, base)
	}))
	mux.HandleFunc(base+"/config/intervalo", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.SetWindow == nil {
			return "", errNotFound
		}
		sec, err := strconv.Atoi(r.PostFormValue("segundos"))
		ok := false
		for _, c := range WindowChoices {
			ok = ok || (err == nil && c.Sec == sec)
		}
		if !ok {
			return "", fmt.Errorf("escolha um intervalo da lista")
		}
		return s.lend(r.Context(), w, base, "/configuracao", "A aprovação abriu numa nova janela (pede "+authAsk(s.status())+").", opKind{what: "trocar o intervalo sem novo " + authWords(s.status())}, func(win *Window) (string, error) {
			// "Negado." (or the error) as it came; otherwise the result is
			// read from the configuration, never from the action's words.
			if msg, err := s.SetWindow(win, sec); err != nil || strings.HasPrefix(msg, "Negado") {
				return msg, err
			}
			return windowResult(sec, s.status())
		})
	}))
	mux.HandleFunc(base+"/config/passkey/cadastrar", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.PasskeyAdd == nil {
			return "", errNotFound
		}
		kind := r.PostFormValue("tipo")
		if kind != "computador" && kind != "celular" && kind != "chave" {
			return "", fmt.Errorf("escolha o tipo da passkey")
		}
		name := r.PostFormValue("nome")
		return s.lend(r.Context(), w, base, "/configuracao", "A aprovação abriu numa nova janela: primeiro "+authAsk(Status{TOTP: s.status().TOTP})+", depois a passkey.", opKind{what: "cadastrar uma passkey"}, func(win *Window) (string, error) {
			return s.PasskeyAdd(win, kind, name)
		})
	}))
	mux.HandleFunc(base+"/config/passkey/remover", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.PasskeyRemove == nil {
			return "", errNotFound
		}
		id := r.PostFormValue("id")
		return s.lend(r.Context(), w, base, "/configuracao", "A aprovação abriu numa nova janela (pede "+authAsk(s.status())+").", opKind{what: "remover uma passkey"}, func(win *Window) (string, error) {
			return s.PasskeyRemove(win, id)
		})
	}))
	mux.HandleFunc(base+"/config/celular/parear", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.PhoneAdd == nil {
			return "", errNotFound
		}
		relay := strings.TrimSpace(r.PostFormValue("retransmissor"))
		if relay == "" && phone.CommonRelay == "" {
			return "", fmt.Errorf("informe o retransmissor")
		}
		return s.lend(r.Context(), w, base, "/configuracao", "O QR para o celular abriu numa nova janela.", opKind{what: "parear um celular"}, func(win *Window) (string, error) {
			return s.PhoneAdd(win, relay)
		})
	}))
	mux.HandleFunc(base+"/config/celular/perdi", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.PhoneLost == nil {
			return "", errNotFound
		}
		return s.lend(r.Context(), w, base, "/configuracao", "O QR para o celular abriu numa nova janela.", opKind{what: "trocar o celular"}, func(win *Window) (string, error) {
			return s.PhoneLost(win)
		})
	}))
	mux.HandleFunc(base+"/config/celular/remover", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.PhoneRemove == nil {
			return "", errNotFound
		}
		id := r.PostFormValue("id")
		return s.lend(r.Context(), w, base, "/configuracao", "A aprovação abriu numa nova janela (pede "+authAsk(s.status())+").", opKind{what: "remover um celular"}, func(win *Window) (string, error) {
			return s.PhoneRemove(win, id)
		})
	}))
	mux.HandleFunc(base+"/config/passkey/preferida", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.PasskeyPreferred == nil {
			return "", errNotFound
		}
		return s.PasskeyPreferred(r.PostFormValue("id"))
	}))
	mux.HandleFunc(base+"/config/metodo-padrao", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.DefaultMethod == nil {
			return "", errNotFound
		}
		return s.DefaultMethod(r.PostFormValue("metodo"))
	}))
	mux.HandleFunc(base+"/wsl/usar", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.WSLUse == nil {
			return "", errNotFound
		}
		distro := r.PostFormValue("distro")
		return s.lend(r.Context(), w, base, "/configuracao", "A aprovação abriu numa nova janela (pede "+authAsk(s.status())+").", opKind{what: "usar o EnvGuard no WSL", flow: wslFlow(distro, s.status())}, func(win *Window) (string, error) {
			return s.WSLUse(win, distro)
		})
	}))
	mux.HandleFunc(base+"/wsl/tentar", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.WSLRetry == nil {
			return "", errNotFound
		}
		return s.WSLRetry()
	}))
	mux.HandleFunc(base+"/wsl/agora-nao", s.action(host, base, "", func(r *http.Request) (string, error) {
		if s.WSLHintOff == nil {
			return "", errNotFound
		}
		return "", s.WSLHintOff()
	}))
	mux.HandleFunc(base+"/passkey/agora-nao", s.action(host, base, "", func(r *http.Request) (string, error) {
		if s.PasskeyHintOff == nil {
			return "", errNotFound
		}
		return "", s.PasskeyHintOff()
	}))
	mux.HandleFunc(base+"/config/recuperacao", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.NewRecovery == nil {
			return "", errNotFound
		}
		dir, err := s.recoveryDir(w, r, base, "chave")
		if err != nil {
			return "", err
		}
		return s.lend(r.Context(), w, base, "/configuracao", "Criando a chave nova. A aprovação abriu numa nova janela; depois, o resultado aparece aqui.", opKind{what: "criar a chave de recuperação"}, func(win *Window) (string, error) {
			msg, err := s.NewRecovery(win, dir)
			if err != nil {
				fmt.Fprintf(s.out(), "EnvGuard: %v\n", err)
			}
			return msg, err
		})
	}))
	mux.HandleFunc(base+"/config/incluir-recuperacao", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.IncludeRecovery == nil {
			return "", errNotFound
		}
		return s.lend(r.Context(), w, base, "/configuracao", "A aprovação abriu numa nova janela. Depois, todas as chaves que você aprovou abrem o cofre inteiro.", opKind{what: "completar o acesso ao cofre"}, s.IncludeRecovery)
	}))
	mux.HandleFunc(base+"/config/recuperacao/fechar-anterior", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.CloseOldRecovery == nil {
			return "", errNotFound
		}
		return s.lend(r.Context(), w, base, "/configuracao", "A aprovação abriu numa nova janela. Depois, só a chave nova abre o cofre.", opKind{what: "fechar a chave de recuperação anterior"}, s.CloseOldRecovery)
	}))
	mux.HandleFunc(base+"/atualizacao/verificar", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.UpdateCheck == nil {
			return "", errNotFound
		}
		go s.UpdateCheck()
		return "Verificando. Recarregue a página em alguns segundos.", nil
	}))
	// Atualizar asks for no approval (doc 06 §50); the new version then opens
	// in this same window and this home closes (doc 06 §29.2, follow.go).
	mux.HandleFunc(base+"/atualizacao/instalar", s.actionW(host, base, "/configuracao", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.UpdateInstall == nil || s.Update == nil {
			return "", errNotFound
		}
		if u := s.Update(); !u.CanInstall || u.Latest == "" {
			return "", errNotFound
		}
		return s.lend(r.Context(), w, base, "/configuracao", "A atualização continua. A versão nova abre nesta janela.", opKind{what: "atualizar o EnvGuard", wait: updateWait, free: true}, func(*Window) (string, error) { return s.UpdateInstall() })
	}))
	mux.HandleFunc(base+"/atualizacao/ao-abrir", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.UpdateAuto == nil {
			return "", errNotFound
		}
		on := r.PostFormValue("ligar") == "1"
		if err := s.UpdateAuto(on); err != nil {
			return "", err
		}
		if on {
			return "O EnvGuard vai procurar versão nova ao abrir e a cada 6 horas.", nil
		}
		return "O EnvGuard não vai mais procurar versão nova sozinho.", nil
	}))
	mux.HandleFunc(base+"/janela/abrir-em", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.AppWindowSet == nil {
			return "", errNotFound
		}
		app := r.PostFormValue("modo") != "navegador"
		if err := s.AppWindowSet(app); err != nil {
			return "", err
		}
		if app {
			return "As páginas do EnvGuard vão abrir numa janela própria.", nil
		}
		return "As páginas do EnvGuard vão abrir no navegador padrão, numa aba.", nil
	}))
	mux.HandleFunc(base+"/janela/limpar", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.AppWindowClear == nil {
			return "", errNotFound
		}
		return s.AppWindowClear()
	}))
	mux.HandleFunc(base+"/avisos/ligar", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.NoticesSet == nil {
			return "", errNotFound
		}
		on := r.PostFormValue("ligar") == "1"
		if err := s.NoticesSet(on); err != nil {
			return "", err
		}
		if on {
			return "Avisos de aprovação ligados.", nil
		}
		return "Avisos de aprovação desligados. Os pedidos continuam abrindo a janela de aprovação.", nil
	}))
	mux.HandleFunc(base+"/avisos/testar", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.NoticesTest == nil {
			return "", errNotFound
		}
		if err := s.NoticesTest(); err != nil {
			return "", err
		}
		return "Aviso enviado. Se ele não apareceu, confira se o modo Não perturbar está ligado.", nil
	}))
	mux.HandleFunc(base+"/avisos/windows", s.action(host, base, "/configuracao", func(r *http.Request) (string, error) {
		if s.NoticesRegister == nil || s.Notices == nil || !s.Notices().CanRegisterWSL {
			return "", errNotFound
		}
		if err := s.NoticesRegister(); err != nil {
			return "", err
		}
		return "Avisos do Windows ligados. O EnvGuard também ganhou um atalho no menu Iniciar.", nil
	}))
	mux.HandleFunc(base+"/desinstalar/hook", s.action(host, base, "/desinstalar", func(r *http.Request) (string, error) {
		if s.RemoveHook == nil || s.Uninstall == nil {
			return "", errNotFound
		}
		dir := r.PostFormValue("pasta")
		known := false
		for _, c := range s.Uninstall(s.roots(s.status())).Projects {
			known = known || (c.Dir == dir && c.Hook)
		}
		if !known {
			return "", fmt.Errorf("pasta fora da lista")
		}
		if err := s.RemoveHook(dir); err != nil {
			return "", fmt.Errorf("não foi possível remover o hook de %s: %v", dir, err)
		}
		return "Hook removido de " + dir + ".", nil
	}))
	// Remover todos os hooks (doc 06 §34.3): no approval, as each line's
	// Remover hook; a failure does not stop the others.
	mux.HandleFunc(base+"/desinstalar/hooks", s.action(host, base, "/desinstalar", func(r *http.Request) (string, error) {
		if s.RemoveHook == nil || s.Uninstall == nil {
			return "", errNotFound
		}
		return RemoveAllHooks(s.Uninstall(s.roots(s.status())).Projects, s.RemoveHook)
	}))
	mux.HandleFunc(base+"/desinstalar/remover", s.actionW(host, base, "/desinstalar", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.UninstallRun == nil {
			return "", errNotFound
		}
		all := r.PostFormValue("modo") == "tudo"
		if all && (r.PostFormValue("li") != "1" || strings.TrimSpace(strings.ToLower(r.PostFormValue("confirma"))) != "remover") {
			return "", fmt.Errorf("para remover tudo, marque que leu a lista e digite remover")
		}
		// "Tirar também o acesso" in both options (doc 06 §34.4).
		revoke := r.PostFormValue("tirar") == "1"
		// Losing the secrets on purpose: only said in Remover tudo.
		lose := all && r.PostFormValue("perder") == "1"
		return s.lend(r.Context(), w, base, "/desinstalar", "A aprovação abriu numa nova janela. Depois, esta página mostra o resultado.", opKind{what: "desinstalar o EnvGuard"}, func(win *Window) (string, error) {
			if err := s.UninstallRun(win, all, revoke, lose); errors.Is(err, ErrUninstallDenied) {
				return "Negado. Nada foi removido; o EnvGuard continua instalado.", nil // doc 06 §29.4
			} else if err != nil {
				return "", err
			}
			if s.Uninstalled != nil && s.Uninstalled() != "" {
				return "", nil // every page shows the end
			}
			return "", errUninstallNotDone
		})
	}))
	mux.HandleFunc(base+"/editar", s.actionW(host, base, "/projetos", func(w http.ResponseWriter, r *http.Request) (string, error) {
		if s.Edit == nil {
			return "", errNotFound
		}
		files, err := validFiles([]string{r.PostFormValue("editar")})
		if err != nil {
			return "", err
		}
		if strings.ContainsAny(files[0], "\r\n") {
			return "", fmt.Errorf("arquivo inválido: %s", files[0])
		}
		// A name clicked in "▸ nomes" (doc 06 §27.4): only a valid variable
		// name goes on; anything else is ignored and the editor opens at the top.
		key := r.PostFormValue("chave")
		if !envfile.ValidKey(key) {
			key = ""
		}
		file := files[0]
		// The search and the filter of the page stay (doc 06 §31.3): the
		// way back is kept by the server with the operation, always
		// /projetos, with only these two values (§27.3).
		back := "/projetos"
		if enc := editBack(r); enc != "" {
			back += "?" + enc
			r.URL.RawQuery = enc // the result before the approval, too
		}
		return s.lend(r.Context(), w, base, back, "A aprovação da edição abriu numa nova janela.", opKind{what: "editar " + s.fileLabel(file), cont: true, kind: "editar"}, func(win *Window) (string, error) { return s.Edit(win, file, key) })
	}))
	mux.HandleFunc(base+"/volta", s.back(host, base))
	first := ""
	if s.First != nil {
		tok, err := randomHex(32)
		if err != nil {
			return err
		}
		first = "/comecar/" + tok
		s.firstPath = first
		mux.HandleFunc(base+first, s.firstAction(host, base))
	}
	s.quit = make(chan struct{})
	mux.HandleFunc(base+"/encerrar", s.quitHome(host, base))
	mux.HandleFunc(base+"/operacao/entendi", func(w http.ResponseWriter, r *http.Request) {
		page := r.PostFormValue("pagina")
		if !containsString(homePages, page) {
			page = ""
		}
		s.action(host, base, page, func(*http.Request) (string, error) {
			s.mu.Lock()
			s.ended = nil
			s.mu.Unlock()
			return "", nil
		})(w, r)
	})
	mux.HandleFunc(base+"/operacao/cancelar", func(w http.ResponseWriter, r *http.Request) {
		// Back to the page where the notice was clicked (a known page only).
		page := r.PostFormValue("pagina")
		if !containsString(homePages, page) {
			page = ""
		}
		s.action(host, base, page, func(r *http.Request) (string, error) { return s.cancelOp(r.Context()) })(w, r)
	})

	server := &http.Server{Handler: instance.Mark(s.followOr(host, base, mux)), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(l) }()
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(c)
		cancel()
		_ = l.Close() // Serve may not have started yet; then Shutdown leaves l open
		s.dropAll()   // files sent from the browser leave memory with the home
	}()

	fmt.Fprintln(out, startLines(url, s.inWindow(), time.Until(s.expiresAt()), isTerminal(out)))
	rctx, rcancel := context.WithCancel(ctx)
	defer rcancel()
	s.follow.mu.Lock()
	s.follow.ctx, s.follow.home = rctx, url
	s.follow.mu.Unlock()
	if single != nil {
		s.follow.mu.Lock()
		s.follow.port = s.SinglePort
		s.follow.mu.Unlock()
		s.holdSingle(rctx, single, url)
	}
	if s.Fixed != nil {
		// The same listener the setup held: the port was never free.
		s.Fixed.Handle(s.singleHandler(s.Fixed.Addr(), url))
		_, p, _ := net.SplitHostPort(s.Fixed.Addr())
		port, _ := strconv.Atoi(p)
		s.follow.mu.Lock()
		s.follow.port, s.follow.stop = port, s.Fixed.Close
		s.follow.mu.Unlock()
	}
	if s.FollowToken != "" {
		go s.followTimeout(rctx, url, followWait)
	}
	if s.Started != nil {
		s.Started()
	}
	if s.Ready != nil {
		s.Ready(url, first)
	}
	if s.OpenBrowser != nil && !s.NoOpen {
		if err := s.OpenBrowser(url + s.StartPath); err != nil {
			fmt.Fprintf(out, "Aviso: não foi possível abrir o navegador: %v\n", err)
		}
	}
wait:
	for {
		s.mu.Lock()
		left, extend := time.Until(s.expires), s.extend
		s.mu.Unlock()
		t := time.NewTimer(left)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil // Ctrl+C: closes at once, as before
		case <-t.C:
			break wait
		case <-s.Stop:
			t.Stop()
			break wait
		case <-s.quit:
			t.Stop()
			fmt.Fprintln(out, "EnvGuard: o EnvGuard foi fechado pelo botão Fechar o EnvGuard.")
			break wait
		case <-extend:
			t.Stop()
		}
	}
	// The window closed, --fechar, the time limit: an action already
	// approved (recifrar, gravar, commit) ends before the home does (doc 06
	// §27.12); the page stays served meanwhile.
	s.waitActions(ctx, out)
	return nil
}

// quitHome is "Fechar o EnvGuard" (doc 06 §30.6): a POST with the token, without
// approval, only in a home with no terminal. The page says the home ended;
// the home then waits for the approved action in progress and for the vault
// sending, as when its window closes.
func (s *Server) quitHome(host, base string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		got := r.PostFormValue("csrf")
		if len(got) != len(s.csrf) || subtle.ConstantTimeCompare([]byte(got), []byte(s.csrf)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// Fechar o EnvGuard is on the side bar always (achado do autor no teste
		// da rc.10), in the window and with a terminal too.
		d := s.build(r, base, "/configuracao", time.Time{})
		d.Page, d.Title, d.Nav = "encerrada", "EnvGuard fechado", nil
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pageTmpl.Execute(w, d)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		s.quitOnce.Do(func() { close(s.quit) })
	}
}

// SetExpires moves the time the home closes by itself, shown on the page
// ("encerra às …"): the home in the application window gets longer once
// the window shows, and the time of today again if it fell back to the
// default browser (doc 06 §27.7).
func (s *Server) SetExpires(t time.Time) {
	s.mu.Lock()
	s.expires = t
	if s.extend == nil {
		s.extend = make(chan struct{}, 1)
	}
	ch := s.extend
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
	default:
	}
}

// SetInWindow says whether the page is in the application window that the
// home follows: the side bar then says that closing the window closes the
// home, instead of the terminal (doc 06 §27.7).
func (s *Server) SetInWindow(on bool) {
	s.mu.Lock()
	s.window = on
	s.mu.Unlock()
}

func (s *Server) expiresAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expires
}

// waitActions waits for the action in progress, up to ActionWait or ctx.
func (s *Server) waitActions(ctx context.Context, out io.Writer) {
	s.mu.Lock()
	busy := s.busy
	s.mu.Unlock()
	if !busy {
		return
	}
	limit := s.ActionWait
	if limit <= 0 {
		limit = 3 * time.Minute
	}
	fmt.Fprintln(out, "EnvGuard: esperando a operação em andamento terminar antes de encerrar o EnvGuard.")
	done := make(chan struct{})
	go func() { s.actions.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(limit):
		fmt.Fprintln(out, "EnvGuard: a operação em andamento não terminou a tempo; o EnvGuard encerrou assim mesmo.")
	}
}

var errNotFound = fmt.Errorf("ação indisponível")

// reloads says whether the page d reloads by itself (data-eg="acompanhar"
// in the template).
func reloads(d *pageData) bool {
	if d.Open != nil && d.Open.Watch {
		return true
	}
	if d.Page != "cofre" {
		return false
	}
	return (d.Wait != nil && d.Wait.Waiting) || d.Vault.Sending || d.Vault.Checking
}

// uninstallClose is how long the page that ends Desinstalar stays.
var uninstallClose = 10 * time.Second

// wslFlow is what the home shows while the WSL is being set up (doc 06 §47).
func wslFlow(distro string, st Status) *opFlow {
	approved := "Aprovado"
	if st.PhoneOnly {
		approved = "Aprovado no celular"
	}
	return &opFlow{
		Title: "Usando o EnvGuard no " + distro,
		Hint:  "Pode levar um minuto. Esta página avisa quando terminar.",
		Steps: []string{approved, "Instalando no " + distro, "Levando a configuração", "Dando acesso e enviando ao repositório"},
		Done: endedView{Title: "Pronto: o EnvGuard já funciona no " + distro, Text: "Abra um terminal novo do " + distro + " e use como aqui:",
			Cmd: instance.Command() + " run -- npm run dev"},
		FailTitle: "O " + distro + " ainda não está pronto",
		FailText:  "Seus segredos continuam como estavam. Tente de novo: o que já foi feito não se perde.",
		Action:    "/wsl/usar", Field: "distro", Value: distro,
	}
}

// inHome says where to go in the words of the home: the messages of the
// terminal say "no EnvGuard: Cofre", but on a page of the home it is only "em
// Cofre" (achado 5 das telas da v0.5.0-rc.11).
func inHome(msg string) string {
	msg = strings.ReplaceAll(msg, " no EnvGuard: ", " em ")
	return strings.ReplaceAll(msg, " EnvGuard → ", " ")
}

// ErrLater is returned by an action of the home that went to the git queue
// and did not end in time (doc 06 §25.8): the page says that the operation
// continues, and its result shows once on a next page (Later, SyncDone).
var ErrLater = fmt.Errorf("a operação continua")

// laterText is the notice of an action answered with ErrLater.
const laterText = "A operação continua. O resultado aparece aqui quando ela terminar; recarregue a página em alguns segundos."

// Later shows the result of an action that ended after the page answered
// (ErrLater) once, on the next page of the home.
func (s *Server) Later(msg string, err error) {
	if msg == "" && err == nil {
		return
	}
	s.mu.Lock()
	s.result = &actionResult{msg: msg, err: err}
	s.mu.Unlock()
}

// SyncDone is Later for Sincronizar: the conflicts and the failure stay on
// the Cofre page as when the page waits for the result.
func (s *Server) SyncDone(msg string, conflicts []VaultConflict, err error) {
	s.syncState(conflicts, err)
	s.Later(msg, err)
}

func (s *Server) syncState(conflicts []VaultConflict, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conflicts = conflicts
	// A sync that failed (not a conflict) leaves the repository "sem
	// resposta" until one works (achado 93).
	switch {
	case err == nil:
		s.syncFail = ""
	case len(conflicts) == 0:
		s.syncFail = sentence(err.Error())
	}
}

// notFoundText is the 404 of the home (achado novo 9).
const notFoundText = "Este endereço não é de uma página do EnvGuard aberto. Abra o EnvGuard de novo."

// errBusy is shown when another action is still open; the notice at the top
// of the page says which, until when, and offers to go back or cancel it.
var errBusy = fmt.Errorf("Ainda há outra operação aberta. Volte a ela ou cancele-a no aviso acima.")

// RemoveAllHooks removes the EnvGuard hook of every project listed with one:
// "3 hooks removidos." and, for those that failed, "Não foi possível:
// <pasta>: <motivo>" (doc 06 §34.3).
func RemoveAllHooks(list []Cleanup, remove func(dir string) error) (string, error) {
	n := 0
	var failed []string
	for _, c := range list {
		if !c.Hook {
			continue
		}
		if err := remove(c.Dir); err != nil {
			failed = append(failed, c.Dir+": "+err.Error())
			continue
		}
		n++
	}
	msg := "1 hook removido."
	if n != 1 {
		msg = fmt.Sprintf("%d hooks removidos.", n)
	}
	if len(failed) > 0 {
		msg += " Não foi possível: " + strings.Join(failed, "; ") + "."
		if n == 0 {
			return "", fmt.Errorf("nenhum hook foi removido. Não foi possível: %s", strings.Join(failed, "; "))
		}
	}
	return msg, nil
}

// errUninstallNotDone: Desinstalar ended without removing anything (the
// approval was denied or expired, or the access could not be taken out).
// ErrUninstallDenied is UninstallRun's answer when the approval was denied
// or expired: the home says "Negado." (doc 06 §29.4).
var ErrUninstallDenied = errors.New("a desinstalação não foi aprovada; nada foi removido")

var errUninstallNotDone = fmt.Errorf("nada foi removido e o EnvGuard continua instalado. Se a aprovação foi negada ou expirou, peça de novo")

// authWords names the ways this computer authenticates, as the approval page
// names them (achado 6 da quarta rodada de QA): "código", "login",
// "código ou passkey", "login ou passkey".
func authWords(st Status) string {
	w := "login"
	if st.TOTP {
		w = "código"
	} else if st.PhoneOnly {
		w = "celular"
	}
	if len(st.Passkeys) > 0 {
		w += " ou passkey"
	}
	return w
}

// connectNotice is the note while the approval to connect the vault's
// repository is open: it names what this computer asks (reteste: never
// "login ou código" fixed).
func connectNotice(st Status) string {
	return "O endereço responde. A aprovação para conectar o repositório abriu numa nova janela (pede " + authAsk(st) + ", como toda mudança de configuração)."
}

// authAsk is what the approval asks, with the article: "o código do app",
// "o login ou a passkey".
func authAsk(st Status) string {
	w := "o login"
	if st.TOTP {
		w = "o código do app"
	} else if st.PhoneOnly {
		w = "o celular"
	}
	if len(st.Passkeys) > 0 {
		w += " ou a passkey"
	}
	return w
}

// windowResult says whether "Sem novo código por" changed to sec, read back
// from the configuration (SetWindow answers nothing).
func windowResult(sec int, st Status) (string, error) {
	label := ""
	for _, c := range WindowChoices {
		if c.Sec == st.WindowSec {
			label = c.Label
		}
	}
	if st.WindowSec != sec {
		if label == "" {
			return "", fmt.Errorf("o intervalo não mudou")
		}
		return "", fmt.Errorf("o intervalo não mudou; continua %s", strings.ToLower(label))
	}
	if sec == 0 {
		return "Pronto: cada pedido volta a pedir " + authAsk(st) + ".", nil
	}
	return "Pronto: sem novo " + authWords(st) + " por " + label + ".", nil
}

// flash is a notice waiting for the GET that follows a POST.
type flash struct {
	msg string
	at  time.Time
}

// flashTTL is how long a notice waits for its page.
const flashTTL = 2 * time.Minute

// putFlash keeps msg for the next page and returns its key.
func (s *Server) putFlash(msg string) string {
	k, err := randomHex(16)
	if err != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flashes == nil {
		s.flashes = map[string]flash{}
	}
	now := time.Now()
	for key, f := range s.flashes {
		if now.Sub(f.at) > flashTTL {
			delete(s.flashes, key)
		}
	}
	s.flashes[k] = flash{msg: msg, at: now}
	return k
}

// takeFlash returns the notice kept under k, once.
func (s *Server) takeFlash(k string) string {
	if k == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.flashes[k]
	if !ok {
		return ""
	}
	delete(s.flashes, k)
	if time.Since(f.at) > flashTTL {
		return ""
	}
	return f.msg
}

// redirectAfter answers a POST that worked with a redirect to the page (303):
// reloading it does not send the form again. The notice goes in memory, under
// a key in the address; the query of the form's address (envio=…) is kept.
func (s *Server) redirectAfter(w http.ResponseWriter, r *http.Request, base, page, msg string) {
	q := r.URL.Query()
	q.Del("aviso")
	if msg != "" {
		if k := s.putFlash(msg); k != "" {
			q.Set("aviso", k)
		}
	}
	target := base + page
	if enc := q.Encode(); enc != "" {
		target += "?" + enc
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// action handles a POST from the index: Host, anti-CSRF, then fn. The answer is the
// index again, with a notice or an error.
func (s *Server) action(host, base, page string, fn func(r *http.Request) (string, error)) http.HandlerFunc {
	return s.actionW(host, base, page, func(_ http.ResponseWriter, r *http.Request) (string, error) { return fn(r) })
}

// errAnswered: the action already answered (the page that goes to the
// approval, doc 06 §27.3).
var errAnswered = fmt.Errorf("respondido")

// actionW is action for a fn that may answer by itself (errAnswered).
func (s *Server) actionW(host, base, page string, fn func(w http.ResponseWriter, r *http.Request) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Host != host {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		got := r.PostFormValue("csrf")
		if len(got) != len(s.csrf) || subtle.ConstantTimeCompare([]byte(got), []byte(s.csrf)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		s.snap.forget()
		msg, err := fn(w, r)
		s.snap.forget()
		if err == errAnswered {
			return
		}
		if err == ErrLater {
			msg, err = laterText, nil
		}
		if err == errNotFound {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err == nil {
			s.redirectAfter(w, r, base, page, msg)
			return
		}
		d := s.build(r, base, page, time.Time{})
		status := http.StatusBadRequest
		d.Error = err.Error()
		s.refill(&d, r)
		s.sshRefill(&d, r)
		s.safeRefill(&d, r)
		// A failed "Ligar" or "Trocar tag" reopens its modal with what was typed.
		if err != nil && strings.HasSuffix(r.URL.Path, "/organizar/ligar") {
			s.fillOrganize(&d, r, err)
		}
		d.reopenNew(r, err)
		d.reopenCreate(r, err)
		d.reopenPlace(r, err)
		if err != nil && strings.HasSuffix(r.URL.Path, "/excluir") {
			s.fillDelete(&d, r, err)
		}
		if strings.HasSuffix(r.URL.Path, "/projetos/ligar-todas") {
			s.fillLigar(&d, r, "", true)
			d.LigarError, d.Error = d.Error, ""
		}
		if err != nil && r.URL.Path == base+"/renomear" {
			f := r.PostFormValue("arquivo")
			d.RenameEdit = &renameView{File: f, Name: filepath.Base(f), Typed: r.PostFormValue("nome")}
			for _, rw := range d.Rows {
				if rw.File == f {
					d.RenameEdit.Name = rw.Rel
				}
			}
		}
		if err != nil && strings.HasSuffix(r.URL.Path, "/tag") {
			f := r.PostFormValue("arquivo")
			d.TagEdit = &tagView{File: f, Name: filepath.Base(f), Tag: r.PostFormValue("tag"), Suggest: envfile.SuggestTag(filepath.Base(f))}
			for _, rw := range d.Rows {
				if rw.File == f {
					d.TagEdit.Name = rw.Rel
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_ = pageTmpl.Execute(w, d)
	}
}

// validFiles accepts only absolute paths of existing regular .env.enc files.
func validFiles(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, f := range in {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if !filepath.IsAbs(f) || !strings.HasSuffix(f, ".enc") || !projects.HasHeader(f) {
			return nil, fmt.Errorf("arquivo inválido: %s", f)
		}
		f = filepath.Clean(f)
		info, err := os.Lstat(f)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("arquivo não encontrado ou não é um arquivo comum: %s", f)
		}
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("marque pelo menos um arquivo")
	}
	if len(out) > 200 {
		return nil, fmt.Errorf("no máximo 200 arquivos por vez")
	}
	return out, nil
}

func (s *Server) out() io.Writer {
	if s.Out == nil {
		return os.Stderr
	}
	return s.Out
}

func (s *Server) status() Status {
	if s.Status == nil {
		return Status{}
	}
	return s.Status()
}

func (s *Server) buildIndex(st Status, extra string) ([]projects.Project, []string, []string) {
	scan := append([]string(nil), s.Scan...)
	s.mu.Lock()
	for _, d := range s.searched {
		if !containsString(scan, d) {
			scan = append(scan, d)
		}
	}
	s.mu.Unlock()
	if extra != "" && !containsString(scan, extra) {
		scan = append(scan, extra)
	}
	opt := projects.Options{
		AuditPath:         s.AuditPath,
		Scan:              scan,
		DeviceRecipient:   st.DeviceRecipient,
		RecoveryRecipient: st.RecoveryRecipient,
		Git:               s.Git,
	}
	if s.VaultMap != nil {
		opt.VaultDir, opt.VaultEntries = s.VaultMap(scan)
	}
	list, notes := projects.Build(opt)
	return list, notes, scan
}

// roots are the project folders of the index, for the uninstall cleanup list.
func (s *Server) roots(st Status) []string {
	list, _, _ := s.index(st, "")
	return rootsOf(list)
}

func rootsOf(list []projects.Project) []string {
	var out []string
	for _, p := range list {
		out = append(out, p.Root)
	}
	return out
}

// uninstallChecks is what to confirm before removing everything (doc 06 §11).
func uninstallChecks(base string, st Status, v *VaultView) []checkItem {
	rec := checkItem{Title: "Chave de recuperação conferida, fora deste computador", Done: st.RecoveryChecked != "" && st.RecoveryFile == "",
		Text: "Sem ela e sem outro computador, os segredos do cofre não abrem mais.", Link: base + "/configuracao#recuperacao", Label: "Ver"}
	if st.RecoveryRecipient == "" {
		rec.Text, rec.Label, rec.Bad = "Ainda não foi criada.", "Criar", true
	}
	items := []checkItem{rec}
	if st.RecoveryOnWindows {
		items = nil // the key is the Windows's, and stays (doc 06 §56)
	}
	if v != nil && v.Exists {
		c := checkItem{Title: "Cofre com cópia em dia no repositório privado", Done: v.Remote != "" && v.Pending == 0 && len(v.Dirty) == 0,
			Text: "Remover tudo apaga o cofre deste computador.", Link: base + "/projetos#exportar", Label: "Baixar uma cópia antes"}
		if v.Remote == "" {
			c.Text = "O cofre não tem cópia fora deste computador. Exporte antes ou conecte um repositório."
		}
		items = append(items, c)
		others := 0
		for _, k := range v.Computers {
			if !k.This {
				others++
			}
		}
		text := "Nenhum outro computador abre o cofre."
		switch {
		case others == 1:
			text = "1 outro computador abre o cofre."
		case others > 1:
			text = fmt.Sprintf("%d outros computadores abrem o cofre.", others)
		}
		items = append(items, checkItem{Title: "Outro computador com acesso", Done: others > 0, Text: text})
	}
	return items
}

func (s *Server) build(r *http.Request, base, page string, expires time.Time) pageData {
	defer s.snap.begin()()
	st := s.status()
	d := pageData{
		Base:            base,
		Status:          st,
		Expires:         s.expiresAt().Format("15:04"),
		InWindow:        s.inWindow(),
		NoTerminal:      s.NoTerminal,
		RecoveryActions: s.RecoveryFolder != nil && s.RecoveryDelete != nil,
		CanPrevious:     s.RecoveryPrevious != nil,
		CanCheck:        s.RecoveryCheck != nil && st.RecoveryRecipient != "" && !st.RecoveryOnWindows,
		CanComplete:     s.IncludeRecovery != nil && st.Configured,
		CanMoveKey:      s.RecoveryMove != nil && st.RecoveryFile != "" && !st.RecoveryOnWindows,
		Install:         s.InstallName,
		Csrf:            s.csrf,
		CanExport:       s.Export != nil && st.Configured,
		CanUninstall:    s.UninstallRun != nil && st.Configured,
		CanEdit:         s.Edit != nil && st.Configured,
		CanRotate:       s.Rotate != nil && s.Rotation != nil && st.Configured,
		HasSSH:          s.SSH != nil && st.Configured,
		HasSafe:         s.Safe != nil && st.Configured,
		Nav: []nav{
			{"inicio", "Início", base},
			{"projetos", "Projetos", base + "/projetos"},
			{"segredos", "Segredos", base + "/projetos?aba=arquivos"},
			{"cofre", "Cofre", base + "/cofre"},
			{"auditoria", "Auditoria", base + "/auditoria"},
			{"configuracao", "Configuração", base + "/configuracao"},
		},
	}
	if s.Notice != nil {
		if n := s.Notice(); n != "" {
			d.Error = n
			s.mu.Lock()
			s.sendAlert = n
			s.mu.Unlock()
		}
	}
	if containsString(homePages, page) {
		d.Here = page
	} else if strings.HasPrefix(page, "/cofre") {
		d.Here = "/cofre"
	}
	if r != nil {
		if m := s.takeFlash(r.URL.Query().Get("aviso")); m != "" {
			d.Notice = m
		}
		d.Open = s.openView(r.Context())
	}
	s.mu.Lock()
	d.Ended = s.ended
	d.SafeGot, s.safeGot = s.safeGot, ""
	taken := s.result
	if res := s.result; res != nil {
		s.result = nil
		if res.err != nil {
			d.Error = "A última operação não foi concluída: " + sentenceOf(res.err.Error())
			if res.what != "" {
				d.Error = "A última operação (" + res.what + ") não foi concluída. " + sentenceOf(res.err.Error())
			}
		} else if res.msg != "" {
			d.Notice = res.msg
		}
	}
	s.mu.Unlock()
	d.NewVersion = s.newVersion()
	d.Notice, d.Error = inHome(d.Notice), inHome(d.Error)
	if box, ok := parseProtected(d.Notice); ok {
		d.Notice = box.Text()
		if page == "/projetos" {
			d.Protected, d.Notice = &box, ""
		}
	}
	if s.TitleSide {
		d.TitleSide = s.InstallSide
	}
	s.mu.Lock()
	if !s.started.IsZero() && s.expires.After(s.started) {
		d.OpenFor = logpage.DurationLabel(s.expires.Sub(s.started))
	}
	s.mu.Unlock()
	left := int(time.Until(s.expiresAt()).Seconds())
	d.EndIn = max(left, 0)
	d.WarnIn = max(left-120, 0)
	if s.Uninstalled != nil {
		if msg := s.Uninstalled(); msg != "" {
			d.Page, d.Title, d.Done, d.Nav = "fim", "Desinstalado", msg, nil
			if s.UninstallLeft != nil {
				d.Left = s.UninstallLeft()
			}
			if d.CloseIn = int(uninstallClose / time.Second); len(d.Left) == 0 && s.quit != nil {
				// Shown: EnvGuard closes, and its window with it (doc 06 §48.1).
				s.endOnce.Do(func() {
					time.AfterFunc(uninstallClose, func() { s.quitOnce.Do(func() { close(s.quit) }) })
				})
			}
			return d
		}
	}
	d.AuthWords, d.AuthAsk, d.MethodAsk = authWords(st), authAsk(st), authAsk(Status{TOTP: st.TOTP, PhoneOnly: st.PhoneOnly})
	switch page {
	case "":
		d.Page, d.Title = "inicio", "Início"
		d.CanPasskey = st.Configured && st.PasskeyHint && s.PasskeyAdd != nil
		if s.WSL != nil && st.Configured {
			d.WSL = s.WSL()
		}
		list, notes, _ := s.index(st, "")
		d.Notes = scanNotes(notes)
		s.summarize(&d, list)
		if count, err := audit.Verify(s.AuditPath); err != nil {
			if os.IsNotExist(err) {
				d.VerifyOK, d.VerifyMsg = true, "Sem eventos ainda"
			} else {
				d.VerifyMsg = "Cadeia quebrada: " + err.Error()
			}
		} else {
			d.VerifyOK = true
			d.VerifyMsg = "Cadeia íntegra: " + logpage.Plural(count, "evento", "eventos")
		}
		if events, err := audit.ReadAll(s.AuditPath); err == nil && len(events) > 0 {
			ev := events[len(events)-1]
			d.LastEvent = ev.Time.Local().Format("02/01 15:04") + " · " + logpage.TypeLabel(ev.Type)
			if s.Summary != nil {
				if sum := s.Summary(ev); sum != "" {
					d.LastEvent += " · " + s.vaultPlace(sum)
				}
			}
		}
		var vault *VaultView
		if s.Vault != nil && st.Configured {
			v := s.Vault(append([]string(nil), s.Scan...), list)
			vault = &v
		}
		if s.canOrganize(st) {
			d.Organizing = len(s.organized())
		}
		s.mu.Lock()
		d.SyncFail = s.syncFail
		s.mu.Unlock()
		d.Checklist = checklist(base, st, vault, &d)
		s.mu.Lock()
		conflicts := len(s.conflicts)
		s.mu.Unlock()
		if conflicts > 0 {
			d.Checklist = append([]checkItem{{Bad: true, Title: "A sincronização do cofre parou",
				Text: "A mesma variável mudou aqui e no outro computador. Escolha quais valores ficam.", Link: base + "/cofre", Label: "Resolver"}}, d.Checklist...)
		}
		for _, it := range d.Checklist {
			if !it.Done {
				d.Pending++
			}
		}
	case conferPage:
		d.Page, d.Title = "conferir", "Quem tem acesso ao cofre"
		if s.Vault != nil {
			d.Vault = s.Vault(nil, nil)
		}
	case rotatePage:
		s.fillRotate(&d, st)
	case safePage:
		s.fillSafe(&d, r)
	case sshPage:
		d.Page, d.Title = "ssh", "Chaves SSH"
		if s.SSH != nil && st.Configured {
			v := s.sshKeys()
			d.SSH, d.Reg = &v, s.regView()
			d.keyProjects(d.Reg.Projects)
			d.fillTab(r)
			if r != nil {
				s.sshModal(&d, r)
			}
			d.showKeys()
			files, missing := s.countFiles(st)
			s.fillSecrets(&d, files, missing)
		}
	case "/projetos":
		d.Page, d.Title = "projetos", "Projetos"
		q := r.URL.Query()
		d.Query = strings.TrimSpace(q.Get("q"))
		d.Filter = q.Get("filtro")
		if q.Get("novo") == "" { // there it is the folder of Novo projeto
			d.Folder = strings.TrimSpace(q.Get("pasta"))
		}
		// Procurar projetos em… (achado 27; doc 06 §32.1): ~ is the home
		// folder, and a folder that does not exist, or one as wide as a whole
		// disk, is said in words. A folder searched stays in the search while
		// the home is open (memory only, the last few), with an ✕ that
		// forgets it (§32.3).
		extra := ""
		if d.Folder != "" {
			if dir, err := searchFolder(d.Folder); err != nil {
				if d.Error == "" {
					d.Error = "Procurei em " + d.Folder + ": " + err.Error() + "."
				}
			} else {
				extra = dir
				if r.Method == http.MethodGet && q.Get("entrada") == "" {
					s.remember(dir)
				}
			}
		}
		list, notes, scanned := s.index(st, extra)
		d.Notes, d.Scanned, d.Total = scanNotes(notes), scanned, len(list)
		s.mu.Lock()
		d.Searched = append([]string(nil), s.searched...)
		s.mu.Unlock()
		s.summarize(&d, list)
		d.ShowMissing = q.Get("ausentes") == "1"
		d.Reg = s.regView()
		var all []row
		total := map[string]bool{}
		for _, p := range list {
			if p.Missing {
				d.Missing++
				if !d.ShowMissing {
					continue
				}
			}
			total[p.File] = true
			all = append(all, toRow(p))
		}
		d.Total = len(total)
		d.AllGroups = s.buildGroups(all)
		s.fillInherited(d.AllGroups)
		d.CanInherit = s.canInherit(st)
		for _, g := range d.AllGroups {
			if g.State().Warn {
				d.WarnProjects++
			}
		}
		d.Groups = filterGroups(d.AllGroups, d.Query, d.Filter)
		d.fillProject(projectKey(q))
		if d.Proj == nil && q.Get("aba") == "arquivos" {
			d.Tab, d.Title = "arquivos", "Variáveis"
		}
		d.View = readProjView(q)
		d.setPageURL()
		d.Picker = s.buildPicker(q)
		if p := s.regProject(q.Get("renomear")); p != nil {
			d.Rename = p
		}
		if p := s.regProject(q.Get("juntar")); p != nil {
			d.setJoin(p, d.Reg.Projects)
		}
		if id := q.Get("herdar"); id != "" {
			d.Herdar = s.inheritModal(id, nil)
		}
		shown := map[string]bool{}
		for _, g := range d.Groups {
			d.Rows = append(d.Rows, g.Rows...)
			for _, rw := range g.Rows {
				shown[rw.File] = true
			}
		}
		d.Shown = len(shown)
		d.CanDefault = s.SetDefault != nil && st.Configured
		d.CanProtect = s.ProtectPlan != nil && s.Protect != nil && st.Configured
		d.CanUpload = s.canUpload(st)
		if d.CanUpload {
			d.Upload = s.uploadPage(q.Get("envio"))
			d.UploadTo = s.regProject(q.Get("enviar_para"))
		}
		s.fillOrganize(&d, r, nil)
		s.fillAttach(&d, r)
		d.fillParts()
		if d.Tab != "" {
			s.fillSecrets(&d, d.Total, d.Missing)
		}
		s.fillDelete(&d, r, nil)
		s.fillExport(&d, r)
		// "Não lembra onde está?" (doc 06 §53): the search answers inside
		// Proteger um projeto, with the folders that have a plain .env.
		if d.Folder != "" && q.Get("entrada") == "" && q.Get("ligar") == "" && r.Method == http.MethodGet && d.CanProtect {
			d.FoundIn = d.Folder
			if extra != "" {
				d.Found = s.searchPlain(extra)
				d.PlanNote = searchNote(d.Folder, d.Found, d.AllGroups, extra)
			} else {
				d.PlanError, d.Error = d.Error, ""
			}
		} else if extra != "" && q.Get("entrada") == "" && d.Notice == "" && d.Error == "" && r.Method == http.MethodGet {
			d.Notice = searchResult(d.Folder, extra, d.AllGroups)
		}
		// Ligar todas (doc 06 §35.3): after Procurar, or opened by the wait
		// for the access, when projects have no folder here.
		if r.Method == http.MethodGet {
			s.fillLigar(&d, r, extra, false)
		} else if s.FoundFolders != nil && s.LinkAll != nil {
			d.Unlinked, d.Suggest = len(unlinked(d.Reg)), suggestSearch(d.Reg)
		}
		// From the Cofre (doc 06 §32.1): Mover para o cofre on a file kept in
		// its project's folder, Remover do cofre on a project, and Escolher a
		// pasta of a project without a git address.
		d.CanMove = s.VaultMove != nil && st.Configured && st.VaultExists
		d.CanRemoveVault = s.VaultRemove != nil && st.Configured && st.VaultExists
		if e := strings.TrimSpace(q.Get("remover")); e != "" && d.CanRemoveVault && validEntry(e) {
			d.RemoveVault = &removeView{Entry: e, Name: s.entryName(e), Empty: s.entryEmpty(e)}
			if s.EntryHeirs != nil {
				d.RemoveVault.Heirs = s.EntryHeirs(e)
			}
		}
		s.fillLink(&d, r)
		d.CanTag = s.SetTag != nil && st.Configured
		if f := q.Get("tag"); f != "" && d.CanTag {
			for _, rw := range d.Rows {
				if rw.File == f {
					d.TagEdit = &tagView{File: rw.File, Name: rw.Rel, Tag: rw.Tag, Suggest: envfile.SuggestTag(filepath.Base(rw.File))}
				}
			}
		}
		d.fillPlace(s, r)
		d.CanRename = s.RenameFile != nil && st.Configured
		if f := q.Get("renomear-arquivo"); f != "" && d.CanRename {
			for _, rw := range d.Rows {
				if rw.File == f && rw.Entry != "" {
					d.RenameEdit = &renameView{File: rw.File, Name: rw.Rel, Typed: strings.TrimSuffix(filepath.Base(rw.File), ".enc")}
				}
			}
		}
		if d.Protect = strings.TrimSpace(q.Get("proteger")); d.Protect != "" && d.CanProtect && r.Method == http.MethodGet {
			plan, err := s.ProtectPlan(d.Protect)
			if err != nil {
				d.PlanError = err.Error()
				if errors.Is(err, ErrNoEnv) && d.CanCreate && d.CanNewProj {
					d.PlanNew = d.startHere(d.Protect)
				}
			} else {
				d.Plan = &plan
			}
		}
	case "/cofre":
		// Only the vault's state, Sincronizar and the computers (doc 06
		// §32.1): the projects, the search and choosing a folder are on
		// Projetos.
		d.Page, d.Title = "cofre", "Cofre"
		d.Gh = st.Configured && s.GhReady != nil && s.GhCreate != nil && s.GhReady()
		q := r.URL.Query()
		if s.Vault != nil {
			d.Vault = s.Vault(nil, nil)
		}
		if s.AccessWait != nil {
			if v := s.AccessWait(); v.Waiting || v.Expired {
				d.Wait = &v
			}
		}
		// A conflict stays on the page until it is resolved (achado 85): a
		// sync without conflict clears it, and so does a vault with nothing
		// to bring.
		// A file of the vault changed outside EnvGuard, by its project
		// (the table that said it left the Cofre, doc 06 §32.1).
		for _, f := range d.Vault.Dirty {
			d.Changed = append(d.Changed, s.vaultPlace(f))
		}
		s.mu.Lock()
		if d.Vault.Exists && d.Vault.Behind == 0 && d.Vault.Error == "" {
			s.conflicts = nil
		}
		conflicts := s.conflicts
		if d.Vault.Pending == 0 {
			s.sendAlert = ""
		}
		d.SendAlert = s.sendAlert
		d.SyncFail = s.syncFail
		s.mu.Unlock()
		// The files of a conflict by their project, "Pagamentos · .env.enc",
		// as in the table (achado novo 34).
		for _, c := range conflicts {
			d.Conflicts = append(d.Conflicts, VaultConflict{File: s.vaultPlace(c.File), What: c.What})
		}
		// "Usar o mesmo cofre" do outro lado deste computador (doc 06 §20.3):
		// the modal opens with the other side's public key and name filled in.
		// Only a well-formed public key is shown; granting still needs the
		// click and the approval, as always.
		if k := strings.TrimSpace(q.Get("chave")); grantKeyRE.MatchString(k) {
			d.GrantKey, d.GrantName = k, GrantName(q.Get("nome"))
		}
		d.CanRepo = st.Configured && d.Vault.Exists && s.VaultTest != nil && s.VaultConnect != nil
		d.KeyAt = d.keyAt()
	case "/auditoria":
		d.Page, d.Title = "auditoria", "Auditoria"
		// The summary names a place in the vault by its project ("ligar
		// pasta · Loja API", not "local/loja-api"; achado novo 35).
		summary := func(ev audit.Event) string {
			if s.Summary == nil {
				return ""
			}
			return s.auditSummary(ev, s.Summary(ev))
		}
		d.Audit = (&logpage.Server{Path: s.AuditPath, Summary: summary}).Data(r, base+"/auditoria")
	case "/desinstalar":
		if s.Uninstall == nil {
			break
		}
		d.Page, d.Title = "desinstalar", "Desinstalar"
		list, _, _ := s.index(st, "")
		u := s.Uninstall(rootsOf(list))
		d.Uninstall = &u
		var vault *VaultView
		if s.Vault != nil && st.Configured {
			v := s.Vault(append([]string(nil), s.Scan...), list)
			vault = &v
		}
		d.Checklist = uninstallChecks(base, st, vault)
		if s.Safe != nil && len(s.safeList()) > 0 {
			for i := range d.Checklist {
				if c := &d.Checklist[i]; c.Label == "Baixar uma cópia antes" && !c.Done {
					c.Text += " Os arquivos seguros não vão na cópia: baixe um por um, na aba deles."
				}
			}
		}
	case "/configuracao":
		d.Page, d.Title = "configuracao", "Configuração"
		d.Windows = WindowChoices
		d.WindowLabel = st.Window
		for _, c := range WindowChoices {
			if c.Sec == st.WindowSec {
				d.WindowLabel = c.Label
			}
		}
		d.CanConfig = st.Configured && s.SetWindow != nil
		if s.RecoveryPlaces != nil && st.Configured && !st.RecoveryOnWindows {
			d.Places = s.RecoveryPlaces()
		}
		if f := r.URL.Query().Get("escolher"); f == "chave" || f == "mudar-chave" {
			d.PageURL = base + "/configuracao"
			d.Picker = s.buildPicker(r.URL.Query())
		}
		d.CanPasskey = st.Configured && s.PasskeyAdd != nil
		d.CanPhone = st.Configured && s.PhoneAdd != nil
		d.CommonRelay, d.RelayGuide = phone.CommonRelay != "", phone.RelayGuideURL
		if s.WSL != nil && st.Configured {
			d.WSL = s.WSL()
		}
		if s.Update != nil {
			u := s.Update()
			u.Error = updateError(u.Error)
			d.Update = &u
		}
		if s.AppWindow != nil {
			w := s.AppWindow()
			d.AppWindow = &w
		}
		if s.Notices != nil {
			n := s.Notices()
			d.Notices = &n
		}
		if st.RecoveryRecipient != "" {
			list, _, _ := s.index(st, "")
			for _, p := range list {
				if !p.Missing && p.Problem == "" && !p.Recovery {
					d.MissingRecovery++
				}
			}
		}
	}
	// A page that reloads by itself (Enviando…, Conferindo o envio…, the
	// wait for the access) would lose the result shown once: it stays for
	// the next page, until one that does not reload shows it (achado 3 das
	// telas da v0.5.0-rc.11: "Seus segredos voltaram…" sumia com o envio
	// que a recuperação começa).
	if d.SafeGot != "" && reloads(&d) {
		s.mu.Lock()
		s.safeGot, d.SafeGot = d.SafeGot, ""
		s.mu.Unlock()
	}
	if taken != nil && reloads(&d) {
		s.mu.Lock()
		if s.result == nil {
			s.result = taken
		}
		s.mu.Unlock()
	}
	if s.Vault == nil {
		nav := d.Nav[:0]
		for _, n := range d.Nav {
			if n.Key != "cofre" {
				nav = append(nav, n)
			}
		}
		d.Nav = nav
	}
	return d
}

// halfText says which keys miss how many files.
func halfText(half []HalfDoor) string {
	var out []string
	for _, h := range half {
		name := h.Name
		if name == "" {
			name = h.Short
		}
		out = append(out, name+" não abre "+plural(h.Missing, "arquivo", "arquivos"))
	}
	s := strings.Join(out, "; ")
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:] + "."
}

// checklist is the Início list: what keeps the secrets safe on this computer.
// Pending items come first; an item only appears when it applies.
func checklist(base string, st Status, v *VaultView, d *pageData) []checkItem {
	var pend, done []checkItem
	add := func(it checkItem) {
		if it.Done {
			done = append(done, it)
		} else {
			pend = append(pend, it)
		}
	}
	if !st.Configured {
		text := "Rode " + instance.Command() + " num terminal fora do agente de IA. A configuração abre no navegador."
		if st.Error != "" {
			text = "Não foi possível ler a configuração: " + st.Error
		}
		return []checkItem{{Bad: true, Title: "Configure este computador", Text: text}}
	}
	add(checkItem{Done: true, Title: "Computador configurado", Text: "Aprovação por " + st.Method + "."})
	if v != nil && len(v.Strangers) > 0 {
		if v.Checked {
			it := checkItem{Bad: true, Title: "Uma chave que você não aprovou apareceu no cofre", Text: "Nada é cifrado para ela até você decidir.",
				Link: base + conferPage, Label: "Ver e resolver"}
			if n := len(v.Strangers); n > 1 {
				it.Title, it.Text = fmt.Sprintf("%d chaves que você não aprovou apareceram no cofre", n), "Nada é cifrado para elas até você decidir."
			}
			add(it)
		} else {
			add(checkItem{Title: "Confira quem tem acesso ao cofre", Text: "Uma vez só: diga quais chaves são suas. Até lá, editar e proteger ficam parados.",
				Link: base + conferPage, Label: "Conferir"})
		}
	}
	if v != nil && len(v.Half) > 0 && len(v.Strangers) == 0 {
		add(checkItem{Title: "Nem todos os seus acessos abrem o cofre inteiro", Text: halfText(v.Half), Complete: true})
	}
	if st.OldRecoveryOpens && st.RecoveryChecked != "" && st.RecoveryFile == "" {
		add(checkItem{Title: "Feche a chave de recuperação anterior", Text: "Você já conferiu a nova. A anterior ainda abre o cofre.",
			Link: base + "/configuracao#recuperacao", Label: "Ver"})
	}
	switch {
	case st.RecoveryUnknown: // in the list above
	case st.RecoveryRecipient == "" && st.RecoveryOnWindows:
	case st.RecoveryRecipient == "":
		add(checkItem{Title: "Crie a chave de recuperação", Text: "Sem ela, perder este computador é perder os segredos.",
			Link: base + "/configuracao#nova-recuperacao", Label: "Criar"})
	case st.RecoveryFile != "" && st.RecoveryIn == keyplace.Removable:
		add(checkItem{Title: "Tire o pendrive da chave de recuperação", Text: "A chave está em " + st.RecoveryFile + ". Enquanto o pendrive estiver ligado, um programa daqui pode ler."})
	case st.RecoveryFile != "":
		add(checkItem{Title: "A chave de recuperação está ao alcance deste computador",
			Text:     "Ela está em " + st.RecoveryFile + ", e um programa daqui pode ler. Leve para um pendrive, um gerenciador de senhas ou uma pasta trancada.",
			Recovery: true})
	case st.RecoveryOnWindows:
		// The key is the same of the Windows, which looks after it.
	case st.RecoveryChecked != "" || !d.CanCheck:
		it := checkItem{Done: true, Title: "Chave de recuperação guardada", Check: d.CanCheck}
		if st.RecoveryChecked != "" {
			it.Text = "Conferida em " + st.RecoveryChecked + ". O EnvGuard não a encontrou neste computador."
		}
		add(it)
	default:
		add(checkItem{Title: "Confira a chave de recuperação", Check: true,
			Text: "Mostre a cópia que você guardou, e o EnvGuard diz se é a que abre os seus segredos."})
	}
	if v != nil {
		switch {
		case !v.Exists:
			add(checkItem{Title: "Crie o cofre", Text: "É onde ficam as cópias cifradas dos seus .env.", Link: base + "/cofre", Label: "Abrir o cofre"})
		case v.Remote == "":
			add(checkItem{Title: "Conecte um repositório privado ao cofre", Text: "Ele guarda a cópia cifrada fora deste computador e leva os segredos ao outro computador.",
				Link: base + "/cofre#conectar", Label: "Conectar"})
		case d.SyncFail != "":
			add(checkItem{Bad: true, Title: "O repositório do cofre não respondeu", Text: "Na última sincronização: " + d.SyncFail,
				Link: base + "/cofre", Label: "Ver o cofre"})
		default:
			add(checkItem{Done: true, Title: "Cofre com cópia no repositório privado"})
		}
		if v.NoAccess > 0 {
			title := "Este computador ainda não lê %s do cofre"
			if v.LostAt != "" {
				title = "Este computador não abre mais %s do cofre"
			}
			add(checkItem{Bad: true, Title: fmt.Sprintf(title, plural(v.NoAccess, "arquivo", "arquivos")),
				Text: noAccessText(*v), Link: base + "/cofre", Label: "Como resolver"})
		}
	}
	for _, f := range d.Forgotten {
		add(f.item(base))
	}
	if d.PlainEnv > 0 {
		add(checkItem{Bad: true, Title: fmt.Sprintf("%d .env em texto puro", d.PlainEnv), Text: "Um agente de IA consegue ler esses arquivos.",
			Link: base + "/projetos?filtro=aviso", Label: "Proteger"})
	}
	if d.Organizing > 0 {
		add(checkItem{Title: plural(d.Organizing, "arquivo", "arquivos") + " sem projeto",
			Text: "Já estão cifrados no cofre, mas o envguard run só usa um arquivo que tem projeto.",
			Link: base + "/projetos?aba=arquivos&filtro=" + loose, Label: "Anexar a um projeto"})
	}
	if d.VerifyOK {
		add(checkItem{Done: true, Title: "Auditoria íntegra", Text: d.VerifyMsg + "."})
	} else {
		add(checkItem{Bad: true, Title: "A auditoria foi alterada", Text: d.VerifyMsg, Link: base + "/auditoria", Label: "Ver"})
	}
	return append(pend, done...)
}

func (s *Server) summarize(d *pageData, list []projects.Project) {
	reg := s.regView().Projects
	d.Forgotten = s.forgottenEnvs()
	covered := map[string]bool{}
	for _, f := range d.Forgotten {
		for _, n := range f.Names {
			covered[f.ID+"\n"+n] = true
		}
	}
	d.WithWarning += extraWarnings(d.Forgotten, list, reg)
	files := map[string]bool{}
	for _, p := range list {
		if files[p.File] {
			continue // a vault file shown under two clones counts once
		}
		files[p.File] = true
		if !p.Missing {
			d.Files++
		}
		if len(p.Warnings()) > 0 && !p.Missing {
			d.WithWarning++
		}
		if p.PlainEnv && !p.Missing {
			// A file of a project of the registry is said by the line of
			// that project (doc 06 §31.7).
			if id := projectOf(reg, toRow(p)); id == "" || !covered[id+"\n"+strings.TrimSuffix(baseName(p.Rel), ".enc")] {
				d.PlainEnv++
			}
		}
	}
	d.Projects = s.countProjects(list)
}

// countProjects counts the projects as the Projetos page shows them (achados
// novos 4 e 33): each project of the registry, with its folders, once; each
// folder outside the registry; and, among the files without a folder here,
// each project by its name. Never the folders of a project one by one.
func (s *Server) countProjects(list []projects.Project) int {
	var rows []row
	for _, p := range list {
		if !p.Missing {
			rows = append(rows, toRow(p))
		}
	}
	n := 0
	for _, g := range s.buildGroups(rows) {
		if !g.NoFolder {
			n++
			continue
		}
		names := map[string]bool{}
		for _, rw := range g.Rows {
			names[rw.Name] = true
		}
		n += len(names)
	}
	return n
}

func toRow(p projects.Project) row {
	rw := row{Project: p, Warn: p.Warnings(), Base: filepath.Base(p.Rel)}
	if p.Dir == "" {
		rw.Choose = organizeEntry(p.Entry)
	}
	if !p.LastTime.IsZero() {
		rw.Last = p.LastTime.Local().Format("02/01 15:04")
		if p.LastOp != "" {
			rw.Last += " · " + lastOpLabel(p.LastOp)
		}
	}
	if !p.Missing && p.Problem == "" {
		rw.EditCmd = "cd " + shellQuote(p.Root) + " && envguard edit " + shellQuote(filepath.ToSlash(p.Rel))
	}
	return rw
}

// listQuery is the query of the Projetos page with its search and its
// filter only, "" without them. The search is cut at 200 characters.
func listQuery(q, filter string) string {
	v := url.Values{}
	if q = strings.TrimSpace(q); q != "" {
		if len(q) > 200 {
			q = q[:200]
			for len(q) > 0 && !utf8.ValidString(q) { // never half a letter
				q = q[:len(q)-1]
			}
		}
		v.Set("q", q)
	}
	if filter == "aviso" || filter == loose {
		v.Set("filtro", filter)
	}
	return v.Encode()
}

func matches(p projects.Project, q string) bool {
	q = strings.ToLower(q)
	for _, s := range []string{p.Name, p.Rel, p.Root, p.Remote} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	for _, v := range p.Vars {
		if strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}

// shellQuote quotes a path for a POSIX shell only when needed.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r == '/' || r == '.' || r == '_' || r == '-' || r == ':' || r == '\\' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func randomHex(chars int) (string, error) {
	b := make([]byte, chars/2)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// lastOpLabel names the last operation on a file for the Último uso column.
func lastOpLabel(op string) string {
	switch op {
	case "run":
		return "run"
	case "edit": // audits before doc 06 §31.6
		return "editor"
	case "edit-open":
		return "aberto"
	case "edited":
		return "editado"
	case "rotated":
		return "chave trocada"
	case "export", "export_all":
		return "cópia baixada"
	case "delete":
		return "excluído"
	case "recipients-add", "recipients-remove", "recipients-recover", "recipients-complete", "recovery-new", "recovery-close":
		return "acesso"
	}
	return logpage.TypeLabel(op)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// setHeaders sets the headers of the local pages, with the CSP that allows
// only the script of internal/webui (doc 06 §25.3).
func setHeaders(w http.ResponseWriter) {
	logpage.SetHeaders(w)
	w.Header().Set("Content-Security-Policy", pageCSP)
}

func (s *Server) inWindow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.window
}

// keyAt picks the one place of the Cofre with the key of this computer (doc
// 06 §71): the box about the missing access comes first, and a conflict
// takes its place.
func (d *pageData) keyAt() string {
	switch {
	case d.Status.DeviceRecipient == "":
		return ""
	case len(d.Conflicts) == 0 && d.Vault.Exists && (d.Wait != nil && d.Wait.Waiting || d.Vault.NoAccess > 0):
		return "estado"
	case d.Vault.Exists && slices.ContainsFunc(d.Vault.Computers, func(c Computer) bool { return c.This }):
		return "linha"
	}
	return "solta"
}

// refill puts back what was typed in a form that failed, and reopens its
// modal (achado 84), like Ligar and Trocar tag.
func (s *Server) refill(d *pageData, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, "/cofre/remote"):
		d.RemoteURL, d.Reopen = strings.TrimSpace(r.PostFormValue("url")), "conectar"
	case strings.HasSuffix(r.URL.Path, "/criar-repositorio"):
		d.GhName, d.Reopen = strings.TrimSpace(r.PostFormValue("nome")), "conectar"
	case strings.HasSuffix(r.URL.Path, "/cofre/acesso"):
		d.GrantKey, d.GrantName, d.Reopen = strings.TrimSpace(r.PostFormValue("chave")), GrantName(r.PostFormValue("nome")), "dar-acesso"
	case strings.HasSuffix(r.URL.Path, "/cofre/ligar"):
		d.LinkOther = strings.TrimSpace(r.PostFormValue("outra"))
	case strings.HasSuffix(r.URL.Path, "/desinstalar/remover") && r.PostFormValue("modo") == "tudo":
		d.UninstallForm = &uninstallForm{Read: r.PostFormValue("li") == "1", Revoke: r.PostFormValue("tirar") == "1", Confirm: r.PostFormValue("confirma")}
	}
}

// entryFolders are the folders of this computer of the project whose vault
// entry is entry, in the registry.
func (s *Server) entryFolders(entry string) []string {
	var out []string
	for _, p := range s.regView().Projects {
		if p.Entry == "" || p.Entry != entry {
			continue
		}
		for _, f := range p.Folders {
			if f.Mine {
				out = append(out, f.Path)
			}
		}
	}
	return out
}

// containsPath says whether list has the folder p (with ~ and cleaned).
func containsPath(list []string, p string) bool {
	p = expandHome(strings.TrimSpace(p))
	for _, x := range list {
		if samePathLoose(x, p) {
			return true
		}
	}
	return false
}

// sentence ends a message with a period, when it has none.
func sentence(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" || strings.HasSuffix(msg, ".") || strings.HasSuffix(msg, "!") || strings.HasSuffix(msg, "?") || strings.HasSuffix(msg, "…") {
		return msg
	}
	return msg + "."
}

// fileLabel names a file by its project, "painel-web · .env.enc" (achado
// novo 25): every project has a .env.enc. Without a project, the file name.
func (s *Server) fileLabel(file string) string {
	base := filepath.Base(file)
	list, _, _ := s.index(s.status(), "")
	for _, p := range list {
		if p.File != file {
			continue
		}
		name := p.Name
		if id := projectOf(s.regView().Projects, toRow(p)); id != "" {
			if rp := s.regProject(id); rp != nil && rp.Name != "" {
				name = rp.Name
			}
		}
		if name != "" {
			return name + " · " + base
		}
		break
	}
	return base
}

// computer is the computer of the vault with the public key pub, or nil.
func (s *Server) computer(pub string) *Computer {
	if s.Vault == nil {
		return nil
	}
	v := s.Vault(append([]string(nil), s.Scan...), nil)
	for i := range v.Computers {
		if v.Computers[i].Key == pub {
			return &v.Computers[i]
		}
	}
	return nil
}

// entryName is the name of the project of a vault entry (doc 06 §24), for the
// page; without one, the last part of the entry ("loja-api"), never the
// entry itself ("local/loja-api").
func (s *Server) entryName(entry string) string {
	for _, p := range s.regView().Projects {
		if p.Name != "" && (p.Entry == entry || strings.HasPrefix(entry, p.Entry+"/")) {
			return p.Name
		}
	}
	if i := strings.LastIndex(strings.TrimSuffix(entry, "/"), "/"); i >= 0 {
		return entry[i+1:]
	}
	return entry
}

// auditSummary is the Resumo of an event on the Auditoria page: each part
// that is a place in the vault named by its project ("editar · loja-api ·
// .env.enc", not "editar · local/loja-api/.env.enc"), and a join names the
// project that received the files (achado 12 da quarta rodada de QA).
func (s *Server) auditSummary(ev audit.Event, text string) string {
	if ev.Type == "projects" && ev.Fields["action"] == "join" {
		id, _ := ev.Fields["project_id"].(string)
		for _, p := range s.regView().Projects {
			if p.ID == id && id != "" {
				text = "projetos juntados em " + p.Name
				if from, _ := ev.Fields["from_name"].(string); from != "" {
					text = from + " juntado a " + p.Name // as the terminal's envguard log
				}
			}
		}
		if n, ok := ev.Fields["moved"].(float64); ok && n > 0 {
			text += " · " + plural(int(n), "arquivo movido", "arquivos movidos")
		}
		return text
	}
	parts := strings.Split(text, " · ")
	for i, part := range parts {
		parts[i] = s.vaultPlace(part)
	}
	return strings.Join(parts, " · ")
}

// vaultPlace names a place in the vault by its project (achado 44):
// "local/pagamentos/.env.enc" is "pagamentos · .env.enc", and an entry of the
// registry is its project's name. Other text passes as it is.
func (s *Server) vaultPlace(text string) string {
	for _, p := range s.regView().Projects {
		if p.Entry == "" || p.Name == "" {
			continue
		}
		if text == p.Entry {
			return p.Name
		}
		if rest, ok := strings.CutPrefix(text, p.Entry+"/"); ok {
			return p.Name + " · " + rest
		}
	}
	rest, ok := strings.CutPrefix(text, "local/")
	if !ok || rest == "" || strings.Contains(text, " ") {
		return text
	}
	if name, file, ok := strings.Cut(rest, "/"); ok && name != "" && file != "" {
		return name + " · " + file
	}
	return strings.TrimSuffix(rest, "/")
}

// maxSearched is how many Procurar folders the home keeps searching.
const maxSearched = 5

// remember keeps dir among the folders searched in this home (memory only;
// doc 06 §32.3), the last maxSearched.
func (s *Server) remember(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if containsString(s.searched, dir) {
		return
	}
	s.searched = append(s.searched, dir)
	if len(s.searched) > maxSearched {
		s.searched = s.searched[len(s.searched)-maxSearched:]
	}
}

// SearchFolders are the folders the index of this home searches: the ones
// given when it opened and the ones of "Procurar projetos em…" (doc 06
// §32.3). The connect modal refuses the address of their projects (§32.4).
func (s *Server) SearchFolders() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]string(nil), s.Scan...)
	for _, d := range s.searched {
		if !containsString(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// forget takes dir out of the folders searched; false if it was not there.
func (s *Server) forget(dir string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.searched {
		if d == dir {
			s.searched = append(s.searched[:i:i], s.searched[i+1:]...)
			return true
		}
	}
	return false
}

// removeView is the "Remover do cofre" modal of Projetos (doc 06 §32.1).
type removeView struct {
	Entry, Name string
	Heirs       []string // projects that inherit from this one
	Empty       bool     // no file in the vault: only leaves the list
}

func (s *Server) entryEmpty(entry string) bool {
	return s.RemoveEmpty != nil && s.VaultEmpty != nil && s.VaultEmpty(entry)
}

// validEntry accepts a place in the vault as the forms send it back.
func validEntry(e string) bool {
	return e != "" && !strings.Contains(e, "..") && !strings.HasPrefix(e, "/") && !strings.Contains(e, "\\") && !strings.ContainsAny(e, "\r\n")
}

// fillLink fills the "Escolher a pasta" modal of a project without a git
// address, now on Projetos (doc 06 §32.1).
func (s *Server) fillLink(d *pageData, r *http.Request) {
	d.LinkEntry = r.URL.Query().Get("entrada")
	if r.Method == http.MethodPost {
		// Only a failed "Escolher a pasta" reopens its modal.
		d.LinkEntry = ""
		if strings.HasSuffix(r.URL.Path, "/cofre/ligar") {
			d.LinkEntry = r.PostFormValue("entrada")
		}
	}
	// The choice of folder exists only for projects without remote.
	if !strings.HasPrefix(d.LinkEntry, "local/") || !validEntry(d.LinkEntry) {
		d.LinkEntry = ""
		return
	}
	if s.LinkCandidates != nil {
		s.mu.Lock()
		scan := append(append([]string(nil), s.Scan...), s.searched...)
		s.mu.Unlock()
		d.Candidates = s.LinkCandidates(d.LinkEntry, scan)
	}
	d.LinkName = s.entryName(d.LinkEntry)
}

// wholeDisk matches the folders too wide for Procurar: the root, a drive
// ("C:\") and the drives of Windows seen from the WSL (/mnt, /mnt/c).
func wholeDisk(dir string) bool {
	clean := filepath.Clean(dir)
	if filepath.Dir(clean) == clean {
		return true
	}
	slash := filepath.ToSlash(clean)
	if slash == "/mnt" || (strings.HasPrefix(slash, "/mnt/") && len(slash) == len("/mnt/c")) {
		return true
	}
	return false
}

// searchFolder checks a Procurar folder: it exists, it is a folder and it is
// not a whole disk (walking it would take minutes; achado 75).
func searchFolder(p string) (string, error) {
	dir := expandHome(p)
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("informe o caminho completo da pasta, por exemplo ~/projetos")
	}
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("a pasta não existe")
	}
	if !info.IsDir() {
		return "", fmt.Errorf("não é uma pasta")
	}
	if wholeDisk(dir) {
		return "", fmt.Errorf("é o disco inteiro; procure numa pasta mais específica, como ~/projetos")
	}
	return dir, nil
}

// searchResult says what Procurar found in dir: the projects with a folder
// there.
func searchResult(typed, dir string, groups []group) string {
	n := 0
	for _, g := range groups {
		in := g.Dir != "" && (samePathLoose(g.Dir, dir) || strings.HasPrefix(filepath.Clean(g.Dir), filepath.Clean(dir)+string(filepath.Separator)))
		if g.Project != nil {
			for _, f := range g.Project.Folders {
				if f.Mine && (samePathLoose(f.Path, dir) || strings.HasPrefix(filepath.Clean(f.Path), filepath.Clean(dir)+string(filepath.Separator))) {
					in = true
				}
			}
		}
		if in {
			n++
		}
	}
	switch n {
	case 0:
		return "Procurei em " + typed + ": nenhum projeto tem pasta lá."
	case 1:
		return "Procurei em " + typed + ": 1 projeto tem pasta lá."
	}
	return fmt.Sprintf("Procurei em %s: %d projetos têm pasta lá.", typed, n)
}

// updateError is the error of "Verificar atualização" for people (achado
// 100): without the address and the Go details.
func updateError(msg string) string {
	if msg == "" {
		return ""
	}
	low := strings.ToLower(msg)
	for _, net := range []string{"dial tcp", "no such host", "network is unreachable", "connection refused", "i/o timeout", "client.timeout", "tls handshake", "connection reset", "eof"} {
		if strings.Contains(low, net) {
			return "Não foi possível consultar o GitHub (sem conexão). Tente de novo mais tarde."
		}
	}
	for _, cut := range []string{`: Get "`, `: get "`, "http://", "https://"} {
		if i := strings.Index(msg, cut); i > 0 {
			msg = strings.TrimRight(strings.TrimSpace(msg[:i]), ":")
		}
	}
	return "Não foi possível verificar: " + strings.TrimSuffix(msg, ".") + "."
}
