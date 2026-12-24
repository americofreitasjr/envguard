package keystore

import (
	"filippo.io/age"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device")
	cfg := Config{Issuer: "https://accounts.google.com", ClientID: "test-client", AllowedEmails: []string{"user@example.com"}}
	d, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
		}
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Identity != d.Identity {
		t.Fatal("identity mismatch")
	}
	if loaded.Config.Issuer != cfg.Issuer || loaded.Config.MaxAuthAgeSec != 300 || loaded.Config.TimeoutSec != 120 {
		t.Fatalf("config mismatch: %+v", loaded.Config)
	}
	if !strings.HasPrefix(loaded.Recipient(), "age1") {
		t.Fatalf("recipient = %q", loaded.Recipient())
	}
}

func TestSaveRefusesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device")
	d, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, d); !os.IsExist(err) {
		t.Fatalf("second Save error = %v, want os.ErrExist", err)
	}
}

func TestLoadRejectsGroupOtherBits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission check only")
	}
	path := filepath.Join(t.TempDir(), "device")
	d, _ := New(Config{})
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("err = %v, want permission error", err)
	}
}

// Renew changes only the age key; UserID is the pairing's, or the computer's
// for a phone paired before (doc 06 §46).
func TestRenewAndPhoneUser(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	d := &Device{Identity: id.String(), Config: Config{Method: MethodPhone, VaultRemote: "git@exemplo:cofre"}}
	n, err := d.Renew()
	if err != nil {
		t.Fatal(err)
	}
	if n.Recipient() == d.Recipient() || n.Recipient() == "" || d.Recipient() != id.Recipient().String() {
		t.Fatalf("chaves: %s %s", d.Recipient(), n.Recipient())
	}
	if n.Config.VaultRemote != d.Config.VaultRemote || n.Config.Method != d.Config.Method {
		t.Fatalf("a configuração mudou: %+v", n.Config)
	}
	if got := string(Phone{}.UserID([]byte("computador"))); got != "computador" {
		t.Error(got)
	}
	if got := string(Phone{User: []byte("proprio")}.UserID([]byte("computador"))); got != "proprio" {
		t.Error(got)
	}
}
