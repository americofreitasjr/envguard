// Package keystore holds the single per-device file: the age identity plus the
// minimal OIDC configuration, wrapped together (DPAPI on Windows, 0600 elsewhere).
package keystore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"filippo.io/age"
)

// Approval methods.
const (
	MethodOIDC = "oidc"
	MethodTOTP = "totp"
)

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
}

// MaxReauthWindowSec caps the reauthentication window at 12 hours.
const MaxReauthWindowSec = 12 * 60 * 60

type Device struct {
	Version  int    `json:"version"`
	Identity string `json:"identity"`
	Config   Config `json:"config"`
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
	return filepath.Join(dir, "envguard", name), nil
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
	return &Device{Version: 1, Identity: id.String(), Config: cfg}, nil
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
	return os.Rename(tmpName, path)
}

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
	data, err := os.ReadFile(path)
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
