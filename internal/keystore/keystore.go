// Package keystore holds the single per-device file: the age identity plus the
// minimal OIDC configuration, wrapped together (DPAPI on Windows, 0600 elsewhere).
package keystore

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"filippo.io/age"
)

// Approval methods.
const (
	MethodOIDC = "oidc"
	MethodTOTP = "totp"
	// MethodPasskey is not a configured Method: it marks a release approved
	// with one of Config.Passkeys (doc 06 §21), next to the method above.
	MethodPasskey = "passkey"
	// MethodPhone: the phone alone approves, chosen in the setup (doc 06
	// §40.3); no code and no login on this computer.
	MethodPhone = "celular"
)

// Passkey kinds (doc 06 §21.1).
const (
	PasskeyComputer = "computador" // Windows Hello, Touch ID
	PasskeyPhone    = "celular"    // the phone, by the QR on the page
	PasskeyKey      = "chave"      // a security key (YubiKey or similar)
	// PasskeyPhoneApp is the passkey of the EnvGuard app on the phone (doc
	// 06 §39.5), on the site of the phone page, not on localhost.
	PasskeyPhoneApp = "app-celular"
)

// Phone is a phone paired to approve by notice (doc 06 §39.5): its passkey
// (on the site of the phone page) and the subscription its notices go to.
// Only public data: the subscription is an address of the push service and
// the keys that encrypt the notice to that phone.
type Phone struct {
	Name         string          `json:"name"`
	Passkey      Passkey         `json:"passkey"`
	Subscription json.RawMessage `json:"subscription"`
	// VAPIDPublic and VAPIDPrivate sign the notices to this phone. The
	// phone makes them (one subscription serves every computer it pairs
	// with) and hands them over at the pairing; they only send notices and
	// approve nothing.
	VAPIDPublic  string    `json:"vapid_public"`
	VAPIDPrivate string    `json:"vapid_private"`
	Created      time.Time `json:"created"`
	// User is the user handle of this phone's passkey, random for each
	// pairing: with a handle of the computer, a second passkey made the
	// phone erase the first (doc 06 §46.2). Empty for phones paired before,
	// which have Config.PasskeyUser.
	User []byte `json:"user,omitempty"`
	// Key encrypts what goes to this phone through the relay (doc 06 §49.2).
	// It approves nothing. Empty for phones paired before.
	Key []byte `json:"key,omitempty"`
}

// UserID is the user handle of the passkey of p, given the computer's.
func (p Phone) UserID(computer []byte) []byte {
	if len(p.User) > 0 {
		return p.User
	}
	return computer
}

// Passkey is a registered WebAuthn credential (doc 06 §21.6). Only public
// data: the credential ID and public key, never a signature or a session.
type Passkey struct {
	ID        []byte    `json:"id"`
	PublicKey []byte    `json:"public_key"` // COSE key, as the authenticator sent it
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Created   time.Time `json:"created"`
	// Transports, BackupEligible and BackupState come from the registration;
	// the verification checks that the backup flag does not change.
	Transports     []string `json:"transports,omitempty"`
	BackupEligible bool     `json:"backup_eligible,omitempty"`
	BackupState    bool     `json:"backup_state,omitempty"`
	AAGUID         []byte   `json:"aaguid,omitempty"`
}

type Config struct {
	// Method is how each release is approved: MethodOIDC (login) or MethodTOTP
	// (authenticator app code). Empty means MethodOIDC (devices made before v0.2).
	Method string `json:"method,omitempty"`
	// TOTPSecret is the authenticator app secret (base32), only for MethodTOTP.
	TOTPSecret    string   `json:"totp_secret,omitempty"`
	Issuer        string   `json:"issuer"`
	ClientID      string   `json:"client_id"`
	ClientSecret  string   `json:"client_secret"` // desktop-app client secret, not truly secret
	AllowedEmails []string `json:"allowed_emails"`
	MaxAuthAgeSec int      `json:"max_auth_age_sec"`
	// AllowMissingAuthTime accepts ID tokens without auth_time (see spike S7).
	AllowMissingAuthTime bool `json:"allow_missing_auth_time"`
	TimeoutSec           int  `json:"timeout_sec"`
	// RecoveryRecipient is the public key of the offline recovery identity, added by init.
	RecoveryRecipient string `json:"recovery_recipient,omitempty"`
	// RecoveryTrusted is RecoveryRecipient when it was made in the setup or
	// changed with an approval (doc 06 §45, R52). Only then may the recovery
	// key pair a new phone: "recovery create --force", and the key taken from
	// the vault, change RecoveryRecipient without an approval.
	RecoveryTrusted string `json:"recovery_trusted,omitempty"`
	// RecoveryFile is where this computer wrote the current recovery key
	// (doc 06 §33.5): a path, not a secret. The home checks it by the public
	// key derived from the secret key inside, never by its name.
	RecoveryFile string `json:"recovery_file,omitempty"`
	// RecoveryChecked is RecoveryRecipient when the person showed the copy
	// kept, or when it was written to a pendrive and read back, at
	// RecoveryCheckedAt (doc 06 §56). A version before v0.6.0-rc.3 drops both
	// when it saves: the copy is then only asked for again.
	RecoveryChecked   string `json:"recovery_checked,omitempty"`
	RecoveryCheckedAt string `json:"recovery_checked_at,omitempty"` // 2026-12-28
	// ReauthWindowSec is how long after a full authentication (login or code)
	// run and edit are approved with the click alone. 0 (default) authenticates
	// every request. Capped at MaxReauthWindowSec.
	ReauthWindowSec int `json:"reauth_window_sec,omitempty"`
	// VaultRemote is the URL of the vault's private git remote (doc 05 §5). It is
	// kept here, not only in the vault's .git/config, and passed to git
	// explicitly, so changing .git/config does not redirect pushes (R23).
	VaultRemote string `json:"vault_remote,omitempty"`
	// NoUpdateCheck turns off the update check when the home opens (doc 06 §10).
	NoUpdateCheck bool `json:"no_update_check,omitempty"`
	// DefaultBrowser opens the pages in the default browser instead of the
	// EnvGuard application window (doc 06 §18.4).
	DefaultBrowser bool `json:"default_browser,omitempty"`
	// NoApprovalNotice turns off the approval notices (doc 06 §19.4).
	NoApprovalNotice bool `json:"no_approval_notice,omitempty"`
	// Passkeys approve releases next to Method (doc 06 §21); Method stays the
	// way to register and remove them, and the alternative on the page.
	// PreferredPasskey is the ID of the one on the main button.
	Passkeys         []Passkey `json:"passkeys,omitempty"`
	PreferredPasskey []byte    `json:"preferred_passkey,omitempty"`
	// DefaultMethod is the method alone on the approval page (doc 06
	// §39.4): "" for a passkey (PreferredPasskey, or the first), DefaultCode
	// for the authenticator app code, DefaultLogin for the Google login.
	DefaultMethod string `json:"default_method,omitempty"`
	// PasskeyUser is the WebAuthn user handle of this computer (random, not a
	// secret), made at the first registration.
	PasskeyUser []byte `json:"passkey_user,omitempty"`
	// NoPasskeyHint hides the "approve faster" suggestion of Início.
	NoPasskeyHint bool `json:"no_passkey_hint,omitempty"`
	// NoWSLHint hides "Usar também no WSL?" of Início (doc 06 §44).
	NoWSLHint bool `json:"no_wsl_hint,omitempty"`
	// Phones approve by notice (doc 06 §39.5). PhoneRelay is the relay
	// (https), the way back from the phone.
	Phones     []Phone `json:"phones,omitempty"`
	PhoneRelay string  `json:"phone_relay,omitempty"`
}

// Preferred is the passkey of the main button: the chosen one, or the first.
func (c *Config) Preferred() (Passkey, bool) {
	for _, p := range c.Passkeys {
		if string(p.ID) == string(c.PreferredPasskey) {
			return p, true
		}
	}
	if len(c.Passkeys) > 0 {
		return c.Passkeys[0], true
	}
	return Passkey{}, false
}

// The values of Config.DefaultMethod besides "" (a passkey).
const (
	DefaultCode  = "codigo"
	DefaultLogin = "google"
	DefaultPhone = "celular"
)

// MaxReauthWindowSec caps the reauthentication window at 12 hours.
const MaxReauthWindowSec = 12 * 60 * 60

type Device struct {
	Version  int    `json:"version"`
	Identity string `json:"identity"`
	Config   Config `json:"config"`
	// SignKey is the Ed25519 seed (base64) this machine signs its section of
	// the project registry with (doc 06 §24.3). Created when first needed.
	SignKey string `json:"sign_key,omitempty"`
	// Annex, in the WSL, is the Windows side whose configuration it follows;
	// WSL, on Windows, are the distributions that follow this one (doc 06 §44).
	Annex *Annex     `json:"annex,omitempty"`
	WSL   []WSLAnnex `json:"wsl,omitempty"`
	// Replacing and Replaced mark the change of this computer's key in
	// progress (doc 06 §46.1): the public key coming in, or the one that
	// went out. What an interruption leaves is settled at the next start.
	Replacing string `json:"replacing,omitempty"`
	Replaced  string `json:"replaced,omitempty"`
	// Doors are the other keys the person approved to open the vault, and
	// those they closed (doc 06 §58, R60). Nothing is encrypted to a key that
	// is not here. DoorsSeen: the person already checked who has access.
	Doors     []Door `json:"acessos,omitempty"`
	DoorsSeen bool   `json:"acessos_conferidos,omitempty"`
}

// Door is a key of another computer, or a recovery key.
type Door struct {
	Key string `json:"chave"`
	// Signer is the public signing key (base64) of that computer, when known:
	// what it signs about other doors is believed.
	Signer string `json:"assina,omitempty"`
	At     int64  `json:"em"` // Unix milliseconds of the last change
	Closed bool   `json:"fechada,omitempty"`
	// Recovery is a recovery key: the current one, or a previous one that
	// opens the vault until the person closes it (doc 06 §58.9).
	Recovery bool `json:"recuperacao,omitempty"`
}

// Renew is a copy of d with a new age key.
func (d *Device) Renew() (*Device, error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return nil, err
	}
	n := *d
	n.Identity = id.String()
	return &n, nil
}

// Annex is the public signing key (base64) of the Windows side and the number
// of its last message: an older one does not count again.
type Annex struct {
	Key    string `json:"key"`
	Serial int64  `json:"serial"`
	// Recipient opens on the Windows side what is created here.
	Recipient string `json:"recipient,omitempty"`
}

// WSLAnnex is a distribution of the WSL that uses this computer's
// configuration: its public key and what it has now.
type WSLAnnex struct {
	Distro    string `json:"distro"`
	Recipient string `json:"recipient"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Applied   string `json:"applied"` // hash of the configuration sent
}

func DefaultPath() (string, error) {
	if p := os.Getenv("ENVGUARD_DEVICE"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	name := "device"
	if runtime.GOOS == "windows" {
		name = "device.bin"
	}
	return filepath.Join(dir, instance.Folder("envguard"), name), nil
}

func (c *Config) applyDefaults() {
	if c.Method == "" {
		c.Method = MethodOIDC
	}
	if c.MaxAuthAgeSec <= 0 {
		c.MaxAuthAgeSec = 300
	}
	if c.TimeoutSec <= 0 {
		c.TimeoutSec = 120
	}
}

func New(cfg Config) (*Device, error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return nil, err
	}
	cfg.applyDefaults()
	d := &Device{Version: 1, Identity: id.String(), Config: cfg}
	d.EnsureSignKey()
	return d, nil
}

// EnsureSignKey creates the signing key when the device has none (devices
// from before doc 06 §24) and reports whether it did: the caller saves.
func (d *Device) EnsureSignKey() bool {
	if _, ok := d.SignPrivate(); ok {
		return false
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		panic(err)
	}
	d.SignKey = base64.StdEncoding.EncodeToString(seed)
	return true
}

// SignPrivate is the Ed25519 key of this machine, if it has one.
func (d *Device) SignPrivate() (ed25519.PrivateKey, bool) {
	seed, err := base64.StdEncoding.DecodeString(d.SignKey)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, false
	}
	return ed25519.NewKeyFromSeed(seed), true
}

// Save writes the device file atomically. It refuses to overwrite an existing file.
func Save(path string, d *Device) error {
	if _, err := os.Stat(path); err == nil {
		return os.ErrExist
	} else if !os.IsNotExist(err) {
		return err
	}
	return write(path, d)
}

// Update atomically replaces an existing device file.
func Update(path string, d *Device) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return write(path, d)
}

func write(path string, d *Device) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	wrapped, err := wrap(data)
	if err != nil {
		return fmt.Errorf("falha ao proteger o arquivo de configuração deste computador: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".envguard-device-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(wrapped); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return patient(func() error { return rename(tmpName, path) })
}

// patient runs f again for a moment while another EnvGuard has the file: on
// Windows, reading it during the swap, or swapping it during a read, fails
// (doc 06 §64). It tries for up to 2 seconds at short intervals: with waits
// that keep doubling there were only 7 tries, and all could fall in a read.
func patient(f func() error) error {
	err := f()
	wait := 5 * time.Millisecond
	for end := time.Now().Add(2 * time.Second); err != nil && busy(err) && time.Now().Before(end); {
		time.Sleep(wait)
		wait = min(2*wait, 25*time.Millisecond)
		err = f()
	}
	return err
}

// rename is os.Rename; tests replace it to see a failed swap leaves no
// temporary file behind.
var rename = os.Rename

// readFile is os.ReadFile, and busy says the file is in use for a moment;
// tests replace them.
var (
	readFile = os.ReadFile
	busy     = inUse
)

func Load(path string) (*Device, error) {
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("o arquivo %s tem permissões abertas; execute: chmod 600 %s", path, path)
		}
	}
	var data []byte
	err := patient(func() (err error) { data, err = readFile(path); return err })
	if err != nil {
		return nil, err
	}
	unwrapped, err := unwrap(data)
	if err != nil {
		return nil, fmt.Errorf("falha ao abrir o arquivo de configuração deste computador: %w", err)
	}
	var d Device
	if err := json.Unmarshal(unwrapped, &d); err != nil {
		return nil, errors.New("arquivo de configuração deste computador corrompido")
	}
	if d.Version != 1 {
		return nil, errors.New("versão do arquivo de configuração deste computador não suportada")
	}
	if _, err := age.ParseX25519Identity(d.Identity); err != nil {
		return nil, errors.New("identidade age inválida no arquivo de configuração deste computador")
	}
	d.Config.applyDefaults()
	return &d, nil
}

func (d *Device) AgeIdentity() (*age.X25519Identity, error) {
	return age.ParseX25519Identity(d.Identity)
}

func (d *Device) Recipient() string {
	id, err := d.AgeIdentity()
	if err != nil {
		return ""
	}
	return id.Recipient().String()
}
