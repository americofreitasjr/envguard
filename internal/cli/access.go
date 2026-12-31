package cli

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/safefiles"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Doc 06 §70: which key is the recovery key, told by the computer that made
// it, and what to say when this computer does not open a file.

// ---------------------------------------------------------------- the recovery key

// recoveryNoteEntry holds, in computadores.json, the signed note about the
// recovery key. It is an entry of its own: a version before v0.7.0-rc.10 keeps
// it and goes on reading the notes of doors.go.
const recoveryNoteEntry = "recuperacao-assinada"

// recoveryNote says that Key is the recovery key since At, and Old the
// previous ones that still open the vault.
type recoveryNote struct {
	Key string   `json:"chave"`
	Old []string `json:"anteriores,omitempty"`
	At  int64    `json:"em"`
	By  string   `json:"por"`
	Sig []byte   `json:"assinatura"`
}

func (n *recoveryNote) message() []byte {
	b, _ := json.Marshal([]any{"envguard-recuperacao-v1", n.Key, append([]string{}, n.Old...), n.At, n.By})
	return b
}

// recoveryKnownHere says whether the recovery key was made, or its copy
// checked, in this computer: not only taken from the vault or from a note.
func recoveryKnownHere(dev *keystore.Device) bool {
	c := dev.Config
	return c.RecoveryRecipient != "" && (c.RecoveryRecipient == c.RecoveryTrusted || c.RecoveryRecipient == c.RecoveryChecked)
}

// putRecoveryNote writes in names what dev knows about its recovery key. A
// computer that only heard of it says nothing: it may be behind.
func putRecoveryNote(dev *keystore.Device, names map[string]string) {
	rec := dev.Config.RecoveryRecipient
	key, ok := dev.SignPrivate()
	if !recoveryKnownHere(dev) || !ok || !approvedKey(dev, rec) {
		return
	}
	n := recoveryNote{Key: rec, Old: oldRecoveries(dev), At: time.Now().UnixMilli(), By: dev.Recipient()}
	for _, d := range dev.Doors {
		if d.Recovery {
			n.At = max(n.At, d.At+1) // newer than the decisions it speaks of
		}
	}
	n.Sig = ed25519.Sign(key, n.message())
	if b, err := json.Marshal(n); err == nil {
		names[recoveryNoteEntry] = string(b)
	}
}

// isRecoveryDoor says whether key is a recovery key this computer knows: the
// approved one, or a previous one that still opens.
func isRecoveryDoor(dev *keystore.Device, key string) bool {
	return key != "" && (key == dev.Config.RecoveryRecipient && approvedKey(dev, key) || slices.Contains(oldRecoveries(dev), key))
}

// learnRecovery takes the note of another computer about the recovery key, by
// the rules of learnDoors. It approves nothing: a key nobody approved here
// stays as it is, and so does the key of a computer. It says whether dev
// changed; the caller saves it.
func learnRecovery(dev *keystore.Device, names map[string]string, limit int64) bool {
	var n recoveryNote
	if json.Unmarshal([]byte(names[recoveryNoteEntry]), &n) != nil || n.At > limit {
		return false
	}
	by := findDoor(dev, n.By)
	if by == nil || by.Closed || by.Recovery || !signedBy(by.Signer, n.message(), n.Sig) {
		return false
	}
	changed := false
	mark := func(key string) bool {
		d := findDoor(dev, key)
		if d == nil || d.Closed || d.Signer != "" || key == dev.Recipient() ||
			slices.ContainsFunc(dev.WSL, func(e keystore.WSLAnnex) bool { return e.Recipient == key }) {
			return false
		}
		changed = changed || !d.Recovery
		d.Recovery = true
		return true
	}
	c := &dev.Config
	// A key made or confirmed here after the note is newer than it.
	cur := findDoor(dev, c.RecoveryRecipient)
	if cur != nil && n.Key != cur.Key && n.At <= cur.At {
		return false
	}
	if n.Key != c.RecoveryRecipient && slices.Contains(oldRecoveries(dev), n.Key) {
		return false // the other computer has not seen the new one yet
	}
	for _, k := range n.Old {
		if k != n.Key {
			mark(k)
		}
	}
	if !mark(n.Key) || c.RecoveryRecipient == n.Key {
		return changed
	}
	if old := c.RecoveryRecipient; old != "" && approvedKey(dev, old) {
		if findDoor(dev, old) == nil { // approved in the setup, before the doors
			openDoor(dev, old, "", n.At)
		}
		findDoor(dev, old).Recovery = true
	}
	// Not RecoveryTrusted: pairing another phone with it (doc 06 §45) still
	// waits for the person to check the key here.
	c.RecoveryRecipient, c.RecoveryFile = n.Key, ""
	return true
}

func signedBy(signer string, msg, sig []byte) bool {
	key, err := base64.StdEncoding.DecodeString(signer)
	return err == nil && len(key) == ed25519.PublicKeySize && ed25519.Verify(key, msg, sig)
}

// ---------------------------------------------------------------- no access

// accessLost is when another computer took the access of this one, by a
// signed note of a computer the person approved here.
func (a *App) accessLost(dev *keystore.Device) (time.Time, bool) {
	if dev == nil || dev.Annex != nil {
		return time.Time{}, false
	}
	self := dev.Recipient()
	var n doorNote
	if json.Unmarshal([]byte(loadComputerNames(a.vaultDir())[doorEntry+self]), &n) != nil || n.Key != self || n.Act != noteClose ||
		n.At > time.Now().Add(24*time.Hour).UnixMilli() {
		return time.Time{}, false
	}
	by := findDoor(dev, n.By)
	if by == nil || by.Closed || !noteOK(by.Signer, &n) {
		return time.Time{}, false
	}
	return time.UnixMilli(n.At), true
}

// accessName is how the messages name a protected file: project · ambiente.
func (a *App) accessName(p string, enc *envfile.File) string {
	rel, ok := (&vault.Repo{Dir: a.vaultDir()}).Contains(p)
	if !ok {
		return p
	}
	_, key := a.sshKeyOfFile(p)
	_, loose := a.organizeName(p)
	if _, ok := a.vaultFileOf(p); !ok || key != nil || loose || safefiles.IDOf(rel) != "" {
		return a.labelOf(p)
	}
	return envName(a.rotationPlace(p, enc.Tag()))
}

// checkAccess refuses, before any approval, a file that this computer does
// not open, with the way out.
func (a *App) checkAccess(dev *keystore.Device, p string, enc *envfile.File) error {
	if slices.Contains(enc.Recipients, dev.Recipient()) {
		return nil
	}
	return a.noAccess(dev, a.accessName(p, enc))
}

func (a *App) noAccess(dev *keystore.Device, name string) error {
	if dev.Annex != nil {
		return errors.New("este WSL não tem acesso a " + name + ". No EnvGuard do Windows, em Configuração → WSL, clique em Dar acesso; depois, sincronize aqui")
	}
	if at, ok := a.accessLost(dev); ok {
		return errors.New("este computador não abre mais " + name + ": o acesso dele foi tirado em " + at.Format("02/01/2006") + ". Se foi engano, use Cofre → Dar acesso a outro computador, em um que ainda abra")
	}
	return errors.New("este computador não tem acesso a " + name + ". Em um que tenha, use Cofre → Dar acesso a outro computador; depois, sincronize aqui")
}

// openValues decrypts what the approval released. The list said this computer
// opens it: a failure means that the file is not what EnvGuard wrote. The
// error never carries the text of the library.
func openValues(enc *envfile.File, id age.Identity, name string) ([]envfile.KV, error) {
	kvs, err := enc.DecryptAll(id)
	if err != nil {
		return nil, errors.New(name + " não abre com a chave deste computador. O arquivo pode ter sido alterado fora do EnvGuard")
	}
	return kvs, nil
}
