package keystore

import (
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
