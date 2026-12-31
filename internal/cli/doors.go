package cli

import (
	"cmp"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Quem tem acesso (doc 06 §58, R60). The list of keys in a protected file
// comes from the repository and is not signed: whoever writes there can add a
// key to it. So the list only says who may already open the file; who the file
// is encrypted to is decided here, by what the person approved, kept in the
// protected configuration of this computer.
//
// recipientsOf and reencryptTo are the only ways to encrypt a protected file:
// TestEveryEncryptionPassesTheDoors checks the source.

// strangeKeys is the refusal to encrypt to keys nobody approved.
type strangeKeys struct {
	keys    []string
	seen    bool // the person already checked once who has access
	windows bool // on the WSL, the Windows side decides
}

func (e *strangeKeys) Error() string {
	where := "No EnvGuard"
	if e.windows {
		where = "No EnvGuard do Windows"
	}
	if !e.seen {
		return "falta conferir quem tem acesso aos seus segredos; nada mudou. " + where + ", abra Cofre → Conferir quem tem acesso"
	}
	names := make([]string, len(e.keys))
	for i, k := range e.keys {
		names[i] = shortKey(k)
	}
	if len(names) == 1 {
		return "há uma chave que você não aprovou neste arquivo (" + names[0] + "); nada mudou. " + where + ", abra Cofre → Ver e resolver"
	}
	return "há chaves que você não aprovou neste arquivo (" + strings.Join(names, ", ") + "); nada mudou. " + where + ", abra Cofre → Ver e resolver"
}

// shortKey shows the beginning and the end: the end alone can be forged.
func shortKey(k string) string {
	if len(k) <= 16 {
		return k
	}
	return k[:10] + "…" + k[len(k)-6:]
}

func findDoor(dev *keystore.Device, key string) *keystore.Door {
	for i := range dev.Doors {
		if dev.Doors[i].Key == key {
			return &dev.Doors[i]
		}
	}
	return nil
}

// approvedKey says whether files may be encrypted to key.
func approvedKey(dev *keystore.Device, key string) bool {
	if key == "" {
		return false
	}
	if key == dev.Recipient() || key == dev.Replaced {
		return true
	}
	if d := findDoor(dev, key); d != nil {
		return !d.Closed
	}
	c := dev.Config
	if key == c.RecoveryRecipient && (key == c.RecoveryTrusted || key == c.RecoveryChecked || dev.Annex != nil) {
		return true
	}
	if dev.Annex != nil && key == dev.Annex.Recipient {
		return true
	}
	return slices.ContainsFunc(dev.WSL, func(e keystore.WSLAnnex) bool { return e.Recipient == key })
}

// strangersIn are the keys of list that nobody approved.
func strangersIn(dev *keystore.Device, list []string, granted ...string) []string {
	var out []string
	for _, k := range list {
		if !approvedKey(dev, k) && !slices.Contains(granted, k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// checkDoors refuses a list with a key nobody approved. granted are the keys
// that the approval of this very operation shows.
func (a *App) checkDoors(dev *keystore.Device, list []string, granted ...string) error {
	if len(strangersIn(dev, list, granted...)) == 0 {
		return nil
	}
	a.learnDoors(dev)
	if s := strangersIn(dev, list, granted...); len(s) > 0 {
		return &strangeKeys{keys: s, seen: dev.DoorsSeen, windows: dev.Annex != nil}
	}
	return nil
}

// recipientsOf are the keys to encrypt values to.
func (a *App) recipientsOf(dev *keystore.Device, list []string, granted ...string) ([]age.Recipient, error) {
	if err := a.checkDoors(dev, list, granted...); err != nil {
		return nil, err
	}
	return envfile.ParseRecipients(list)
}

// reencryptTo encrypts every value of enc again, to list.
func (a *App) reencryptTo(dev *keystore.Device, enc *envfile.File, id age.Identity, list []string, granted ...string) error {
	if err := a.checkDoors(dev, list, granted...); err != nil {
		return err
	}
	return enc.Reencrypt(id, list)
}

// ---------------------------------------------------------------- the list

// openDoor and closeDoor record a decision of the person in dev; the caller
// saves it.
func openDoor(dev *keystore.Device, key, signer string, at int64) {
	if key == "" || key == dev.Recipient() {
		return
	}
	d := findDoor(dev, key)
	if d == nil {
		dev.Doors = append(dev.Doors, keystore.Door{Key: key})
		d = &dev.Doors[len(dev.Doors)-1]
	}
	d.At, d.Closed = max(at, d.At+1), false
	if signer != "" {
		d.Signer = signer
	}
}

func closeDoor(dev *keystore.Device, key string, at int64) {
	d := findDoor(dev, key)
	if d == nil {
		dev.Doors = append(dev.Doors, keystore.Door{Key: key})
		d = &dev.Doors[len(dev.Doors)-1]
	}
	d.At, d.Closed = max(at, d.At+1), true
}

// signerSeen is the signing key that computer uses in the project registry.
// It is believed only when the person confirms the computer (§58.3).
func (a *App) signerSeen(key string) string {
	reg, _, err := a.loadRegistry()
	if err != nil {
		return ""
	}
	return reg.SignerOf(key)
}

// ---------------------------------------------------------------- signed notes

// doorEntry prefixes, in computadores.json, the signed note about a key: an
// older version keeps what it does not know there.
const doorEntry = "acesso:"

const (
	noteOpen   = "entra"
	noteClose  = "sai"
	noteChange = "troca" // From, the key of the signer, became Key
)

// doorNote says that the computer By opened or closed the door of Key.
type doorNote struct {
	Act  string `json:"ato"`
	Key  string `json:"chave"`
	From string `json:"de,omitempty"`
	At   int64  `json:"em"`
	By   string `json:"por"`
	Sig  []byte `json:"assinatura"`
}

func (n *doorNote) message() []byte {
	b, _ := json.Marshal([]any{"envguard-acesso-v1", n.Act, n.Key, n.From, n.At, n.By})
	return b
}

func signNote(dev *keystore.Device, n doorNote) (string, bool) {
	key, ok := dev.SignPrivate()
	if !ok {
		return "", false
	}
	if n.By == "" {
		n.By = dev.Recipient()
	}
	n.Sig = ed25519.Sign(key, n.message())
	b, err := json.Marshal(n)
	return string(b), err == nil
}

// putNote writes in names the decision dev has about key.
func putNote(dev *keystore.Device, names map[string]string, key string) {
	n := doorNote{Act: noteOpen, Key: key, At: time.Now().UnixMilli()}
	if d := findDoor(dev, key); d != nil {
		n.At = d.At
		if d.Closed {
			n.Act = noteClose
		}
	} else if !approvedKey(dev, key) {
		return
	}
	if s, ok := signNote(dev, n); ok {
		names[doorEntry+key] = s
	}
}

// saveDoors saves the decisions about keys in this computer and tells the
// others, signed.
func (a *App) saveDoors(dev *keystore.Device, keys ...string) error {
	dev.EnsureSignKey()
	if err := keystore.Update(a.devicePath(), dev); err != nil {
		return fmt.Errorf("não foi possível guardar quem tem acesso neste computador: %w", err)
	}
	if repo := a.vaultRepo(dev); repo.Exists() && len(keys) > 0 {
		a.updateNames(repo, func(names map[string]string) {
			for _, k := range keys {
				putNote(dev, names, k)
			}
			if slices.ContainsFunc(keys, func(k string) bool {
				d := findDoor(dev, k)
				return k != "" && k == dev.Config.RecoveryRecipient || d != nil && d.Recovery
			}) {
				putRecoveryNote(dev, names) // doc 06 §70
			}
		})
	}
	return nil
}

// learnDoors takes what the other computers signed: only from a computer the
// person approved here, whose signing key is known, and never older than the
// decision this computer already has. It saves what changed.
func (a *App) learnDoors(dev *keystore.Device) {
	if dev == nil || dev.Annex != nil || len(dev.Doors) == 0 {
		return // the WSL gets the list from Windows
	}
	var notes []doorNote
	// A date far ahead would win over every later decision.
	limit := time.Now().Add(24 * time.Hour).UnixMilli()
	names := loadComputerNames(a.vaultDir())
	for entry, text := range names {
		key, ok := strings.CutPrefix(entry, doorEntry)
		var n doorNote
		if !ok || json.Unmarshal([]byte(text), &n) != nil || n.Key != key || key == dev.Recipient() || n.At > limit {
			continue
		}
		if _, err := age.ParseX25519Recipient(key); err == nil {
			notes = append(notes, n)
		}
	}
	// In the order they were written: a computer signs before it leaves.
	slices.SortFunc(notes, func(x, y doorNote) int { return cmp.Or(cmp.Compare(x.At, y.At), strings.Compare(x.Key, y.Key)) })
	changed := false
	for _, n := range notes {
		by := findDoor(dev, n.By)
		if by == nil || by.Closed || by.Signer == "" || !noteOK(by.Signer, &n) {
			continue
		}
		if d := findDoor(dev, n.Key); d != nil && n.At <= d.At {
			continue
		}
		switch {
		case n.Act == noteOpen:
			openDoor(dev, n.Key, "", n.At)
		case n.Act == noteClose:
			closeDoor(dev, n.Key, n.At)
		case n.Act == noteChange && n.From == n.By:
			signer := by.Signer
			closeDoor(dev, n.From, n.At)
			openDoor(dev, n.Key, signer, n.At)
		default:
			continue
		}
		changed = true
	}
	if learnRecovery(dev, names, limit) || changed {
		_ = keystore.Update(a.devicePath(), dev)
	}
}

func noteOK(signer string, n *doorNote) bool {
	return signedBy(signer, n.message(), n.Sig)
}

// noteKeyChange tells the others that this computer's key changed (Perdi o
// celular, doc 06 §46): the same signing key vouches for the new one.
func noteKeyChange(names map[string]string, dev *keystore.Device, from string) {
	n := doorNote{Act: noteChange, Key: dev.Recipient(), From: from, At: time.Now().UnixMilli(), By: from}
	if s, ok := signNote(dev, n); ok {
		names[doorEntry+n.Key] = s
	}
}

// ---------------------------------------------------------------- the vault

// stranger is a key in the vault that nobody approved here.
type stranger struct {
	Key, Name string
	Files     []string // as the pages name them
	Recovery  bool     // it says it is the recovery key
}

// strangers are the keys of the vault files nobody approved, and the recovery
// key this computer took from the repository and nobody confirmed.
func (a *App) strangers(dev *keystore.Device) []stranger {
	if dev == nil {
		return nil
	}
	a.learnDoors(dev)
	repo := &vault.Repo{Dir: a.vaultDir()}
	names := loadComputerNames(repo.Dir)
	recovery := vaultRecovery(repo.Dir)
	reads := false
	var out []stranger
	index := map[string]int{}
	add := func(key string) int {
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key] = i
			out = append(out, stranger{Key: key, Name: cleanComputerName(names[key]), Recovery: key == recovery || key == dev.Config.RecoveryRecipient})
		}
		return i
	}
	if rec := dev.Config.RecoveryRecipient; rec != "" && !approvedKey(dev, rec) {
		add(rec)
	}
	for _, rel := range repo.Files() {
		p := filepath.Join(repo.Dir, filepath.FromSlash(rel))
		enc, err := encKeys(p)
		if err != nil || !slices.Contains(enc.Recipients, dev.Recipient()) {
			continue // this computer does not encrypt a file it does not open
		}
		reads = true
		for _, k := range strangersIn(dev, enc.Recipients) {
			i := add(k)
			out[i].Files = append(out[i].Files, a.labelOf(p))
		}
	}
	if reads && len(out) == 0 && !dev.DoorsSeen && dev.Annex == nil {
		// Nobody to check: a key that shows up from now on is a surprise.
		dev.DoorsSeen = true
		_ = keystore.Update(a.devicePath(), dev)
	}
	slices.SortStableFunc(out, func(x, y stranger) int { return strings.Compare(x.Name+x.Key, y.Name+y.Key) })
	return out
}

// ---------------------------------------------------------------- approvals

const recoveryKeyName = "chave de recuperação"

// strangersOf are the keys of files that nobody approved here.
func (a *App) strangersOf(dev *keystore.Device, files []string) []string {
	a.learnDoors(dev)
	var out []string
	for _, p := range files {
		enc, err := encKeys(p)
		if err != nil {
			continue
		}
		for _, k := range strangersIn(dev, enc.Recipients) {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// holders names keys for the approval, by the list of the vault.
func (a *App) holders(dev *keystore.Device, keys ...string) []request.Holder {
	names := loadComputerNames(a.vaultDir())
	var out []request.Holder
	for _, k := range keys {
		h := request.Holder{Name: cleanComputerName(names[k]), Key: k}
		switch k {
		case dev.Recipient():
			h.Name = a.machineName() + " (este computador)"
		case dev.Config.RecoveryRecipient:
			h.Name = recoveryKeyName
		default:
			if d := findDoor(dev, k); d != nil && d.Recovery {
				h.Name = recoveryKeyName + " anterior"
			}
		}
		out = append(out, h)
	}
	return out
}

// whoOpens are the approved keys that open one of files, without except.
func (a *App) whoOpens(dev *keystore.Device, files []string, except ...string) []request.Holder {
	var keys []string
	for _, p := range files {
		enc, _, err := readEnc(p)
		if err != nil {
			continue
		}
		for _, k := range enc.Recipients {
			if approvedKey(dev, k) && !slices.Contains(except, k) && !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	return a.holders(dev, keys...)
}

// approveAccess asks a full authentication, showing acc, and then runs fn.
func (a *App) approveAccess(dev *keystore.Device, op string, argv []string, acc *request.Access, fn func() error) int {
	req, err := a.pageReq(request.NewNoFile(op, argv))
	if err != nil {
		fmt.Fprintf(a.stderr(), "erro ao preparar pedido: %v\n", err)
		return 1
	}
	req.Access = acc
	return a.authorizeRequest(req, "access", func() (map[string]any, error) {
		return map[string]any{"op": op}, fn()
	})
}

// approveRecovery is the approval of a recovery key made by the terminal.
func (a *App) approveRecovery(dev *keystore.Device, create func() error) int {
	return a.approveAccess(dev, "recovery-new", []string{"recovery", "create"}, nil, func() error {
		old, was := dev.Config.RecoveryRecipient, *dev
		if err := create(); err != nil {
			return err
		}
		pub, file := dev.Config.RecoveryRecipient, dev.Config.RecoveryFile
		dev.Config = was.Config
		newRecovery(dev, pub, file) // the previous one goes on opening
		return a.saveDoors(dev, dev.Config.RecoveryRecipient, old)
	})
}

// confer is Conferir quem tem acesso and É meu, dar acesso (doc 06 §58.4): keys
// that already open the vault, and that the person says are theirs, are
// approved. No file changes.
func (a *App) confer(w *homepage.Window, keys []string) (string, error) {
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	if dev.Annex != nil {
		return "", errors.New("confira no EnvGuard do Windows: a resposta de lá vale aqui")
	}
	found := a.strangers(dev)
	for _, k := range keys {
		if !slices.ContainsFunc(found, func(s stranger) bool { return s.Key == k }) {
			return "", errors.New("essa chave não está entre as que esperam a sua conferência; nada mudou")
		}
	}
	acc := &request.Access{Stay: a.holders(dev, keys...)}
	msg, err := a.withHomeWindow(w, "", "a conferência não foi gravada", func(b *App) int {
		return b.approveAccess(dev, opConfer, []string{"cofre", "conferir"}, acc, func() error {
			now := time.Now().UnixMilli()
			for _, k := range keys {
				openDoor(dev, k, a.signerSeen(k), now)
			}
			dev.DoorsSeen = true
			return b.saveDoors(dev, keys...)
		})
	})
	if err != nil || strings.HasPrefix(msg, "Negado") {
		return msg, err
	}
	if left := a.strangers(dev); len(left) > 0 {
		return a.annexAfter("Conferido. "+plural(len(left), "chave ficou", "chaves ficaram")+" de fora: tire do cofre abaixo.", nil)
	}
	return a.annexAfter("Conferido. Só as chaves que você aprovou recebem os seus segredos.", nil)
}

const opConfer = "access-check"
