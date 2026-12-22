package keystore

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"go/build"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/instance"
)

// fill gives every field of v a value different from its zero value, so a
// round trip shows any field that is not saved (a missing or "-" json tag,
// an unexported field, a field dropped by Load).
func fill(t *testing.T, v reflect.Value, seed string) {
	t.Helper()
	if v.Type() == reflect.TypeOf(time.Time{}) {
		v.Set(reflect.ValueOf(time.Date(2026, 12, 19, 10, 30, 0, 0, time.UTC)))
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString("canario-" + seed)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64, reflect.Int32:
		v.SetInt(int64(len(seed) + 7))
	case reflect.Slice:
		if v.Type() == reflect.TypeOf(json.RawMessage(nil)) {
			v.SetBytes([]byte(`{"endpoint":"https://push.example/` + seed + `"}`))
			return
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			v.SetBytes([]byte("bytes-" + seed))
			return
		}
		s := reflect.MakeSlice(v.Type(), 2, 2)
		for i := 0; i < 2; i++ {
			fill(t, s.Index(i), seed+string(rune('a'+i)))
		}
		v.Set(s)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if !f.IsExported() {
				t.Fatalf("%s.%s não é exportado: não iria para o arquivo", v.Type(), f.Name)
			}
			fill(t, v.Field(i), seed+"-"+f.Name)
		}
	default:
		t.Fatalf("tipo %s sem valor de teste: atualize fill", v.Type())
	}
}

// Every field of Config (and of Passkey inside it) survives Save and Load.
// A new field that is not saved, or that Load changes, fails here before it
// fails in a manual test.
func TestEveryConfigFieldRoundTrips(t *testing.T) {
	var cfg Config
	fill(t, reflect.ValueOf(&cfg).Elem(), "cfg")
	cfg.Method = MethodTOTP // a valid method; applyDefaults keeps it
	d, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "device")
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Config, cfg) {
		t.Fatalf("a configuração mudou ao salvar e abrir:\n got %+v\nwant %+v", got.Config, cfg)
	}
	if got.SignKey != d.SignKey || got.Identity != d.Identity || got.Version != 1 {
		t.Fatal("chave de assinatura, identidade ou versão mudaram ao salvar e abrir")
	}
}

// The json names are the file format: renaming one makes every existing
// device lose that setting. A file written by v0.5 keeps loading the same.
func TestLoadFileFromBeforeKeepsItsSettings(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":1,"identity":"` + id.String() + `","config":{` +
		`"issuer":"https://accounts.google.com","client_id":"canario-client","client_secret":"canario-segredo",` +
		`"allowed_emails":["ana@example.com"],"max_auth_age_sec":0,"allow_missing_auth_time":true,"timeout_sec":0,` +
		`"recovery_recipient":"age1canario","reauth_window_sec":900,"vault_remote":"git@example.com:ana/cofre.git",` +
		`"no_update_check":true,"default_browser":true,"no_approval_notice":true,"no_passkey_hint":true}}`
	path := filepath.Join(t.TempDir(), "device")
	wrapped, err := wrap([]byte(legacy)) // DPAPI on Windows, the plain marker elsewhere
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, wrapped, 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c := d.Config
	want := Config{
		Method: MethodOIDC, Issuer: "https://accounts.google.com", ClientID: "canario-client", ClientSecret: "canario-segredo",
		AllowedEmails: []string{"ana@example.com"}, MaxAuthAgeSec: 300, AllowMissingAuthTime: true, TimeoutSec: 120,
		RecoveryRecipient: "age1canario", ReauthWindowSec: 900, VaultRemote: "git@example.com:ana/cofre.git",
		NoUpdateCheck: true, DefaultBrowser: true, NoApprovalNotice: true, NoPasskeyHint: true,
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("arquivo antigo:\n got %+v\nwant %+v", c, want)
	}
	// Devices from before doc 06 §24 get the signing key once.
	if _, ok := d.SignPrivate(); ok {
		t.Fatal("arquivo antigo não tinha chave de assinatura")
	}
	if !d.EnsureSignKey() {
		t.Fatal("EnsureSignKey não criou a chave")
	}
	key := d.SignKey
	if d.EnsureSignKey() || d.SignKey != key {
		t.Fatal("EnsureSignKey trocou uma chave que já existia")
	}
	if err := Update(path, d); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil || again.SignKey != key {
		t.Fatalf("a chave de assinatura não foi salva: %v", err)
	}
}

func TestSignPrivateRejectsBadSeed(t *testing.T) {
	for _, k := range []string{"", "não é base64", base64.StdEncoding.EncodeToString([]byte("curta"))} {
		if _, ok := (&Device{SignKey: k}).SignPrivate(); ok {
			t.Errorf("semente %q aceita", k)
		}
	}
	d, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	priv, ok := d.SignPrivate()
	if !ok || len(priv) != 64 {
		t.Fatal("New sem chave de assinatura")
	}
}

// Changing the approval method (login to authenticator app and back) is an
// Update of the same file: the key stays, the method and its secret change.
func TestUpdateChangesMethodAndKeepsKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device")
	d, err := New(Config{Issuer: "https://accounts.google.com", ClientID: "canario"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Config.Method != MethodOIDC {
		t.Fatalf("método padrão = %q", d.Config.Method)
	}
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	d.Config.Method, d.Config.TOTPSecret = MethodTOTP, "JBSWY3DPEHPKCANARIO"
	if err := Update(path, d); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Config.Method != MethodTOTP || got.Config.TOTPSecret != "JBSWY3DPEHPKCANARIO" || got.Identity != d.Identity || got.Recipient() != d.Recipient() {
		t.Fatalf("depois da troca: %+v", got.Config)
	}
	got.Config.Method, got.Config.TOTPSecret = MethodOIDC, ""
	if err := Update(path, got); err != nil {
		t.Fatal(err)
	}
	back, err := Load(path)
	if err != nil || back.Config.Method != MethodOIDC || back.Config.TOTPSecret != "" {
		t.Fatalf("volta ao login: %+v %v", back, err)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Fatalf("Update deixou o arquivo com %v", info.Mode().Perm())
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("sobrou arquivo temporário: %v", entries)
	}
}

func TestUpdateRefusesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device")
	d, _ := New(Config{})
	if err := Update(path, d); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Update sem arquivo: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("Update criou o arquivo")
	}
}

// Save creates the folder, private to the user.
func TestSaveCreatesPrivateFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissões unix")
	}
	dir := filepath.Join(t.TempDir(), "novo", "envguard")
	d, _ := New(Config{})
	if err := Save(filepath.Join(dir, "device"), d); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("pasta: %v %v", info.Mode().Perm(), err)
	}
}

// plainMarker is the marker of wrap_other.go, repeated here so this file
// also builds for Windows.
const plainMarker = "EGPLAIN1"

func TestLoadBadFiles(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	good, _ := json.Marshal(Device{Version: 1, Identity: id.String()})
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"vazio", nil, "falha ao abrir o arquivo de configuração deste computador: formato desconhecido"},
		{"sem a marca", good, "formato desconhecido"},
		{"do Windows, aberto aqui", append([]byte("EGDPAPI1"), good...), "formato desconhecido"},
		{"truncado", append([]byte(plainMarker), good[:len(good)/2]...), "arquivo de configuração deste computador corrompido"},
		{"lixo", append([]byte(plainMarker), 0xff, 0x00, 0x13), "arquivo de configuração deste computador corrompido"},
		{"versão 2", append([]byte(plainMarker), `{"version":2,"identity":"`+id.String()+`"}`...), "versão do arquivo de configuração deste computador não suportada"},
		{"sem versão", append([]byte(plainMarker), `{"identity":"`+id.String()+`"}`...), "não suportada"},
		{"sem identidade", append([]byte(plainMarker), `{"version":1}`...), "identidade age inválida"},
		{"identidade quebrada", append([]byte(plainMarker), `{"version":1,"identity":"AGE-SECRET-KEY-1CANARIOQUEBRADO"}`...), "identidade age inválida"},
	}
	if runtime.GOOS == "windows" {
		t.Skip("no Windows o arquivo é embrulhado pelo DPAPI")
	}
	for _, c := range cases {
		path := filepath.Join(t.TempDir(), "device")
		if err := os.WriteFile(path, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: erro %v, quer %q", c.name, err, c.want)
			continue
		}
		// The message never carries the content of the file.
		if strings.Contains(err.Error(), "AGE-SECRET-KEY") || strings.Contains(err.Error(), "CANARIO") {
			t.Errorf("%s: o erro mostra o conteúdo do arquivo: %v", c.name, err)
		}
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "nao-existe"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load sem arquivo: %v", err)
	}
}

// Every bit for group or others is refused, not only read.
func TestLoadRejectsAnyOpenBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissões unix")
	}
	path := filepath.Join(t.TempDir(), "device")
	d, _ := New(Config{})
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []os.FileMode{0o601, 0o602, 0o610, 0o620, 0o640, 0o660, 0o700 | 0o004} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "chmod 600 "+path) {
			t.Errorf("modo %v aceito: %v", mode, err)
		}
	}
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Errorf("modo 0400 (só leitura do dono) recusado: %v", err)
	}
}

// On disk, outside Windows, the file is the magic plus the JSON (the
// protection is the permission); the identity is in it, so it must be 0600.
func TestWrapFormatOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("DPAPI no Windows")
	}
	path := filepath.Join(t.TempDir(), "device")
	d, _ := New(Config{ClientID: "canario"})
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("EGPLAIN1{")) {
		t.Fatalf("início do arquivo: %q", b[:min(len(b), 12)])
	}
	if w, _ := wrap([]byte("x")); string(w) != "EGPLAIN1x" {
		t.Fatalf("wrap = %q", w)
	}
	if u, err := unwrap([]byte("EGPLAIN1")); err != nil || len(u) != 0 {
		t.Fatalf("unwrap só da marca: %q %v", u, err)
	}
}

// The build tags put DPAPI only in the Windows build and the plain wrapper
// everywhere else: if a tag changes, one side would build without wrap or
// with both.
func TestWrapperBuildTags(t *testing.T) {
	for _, c := range []struct {
		goos           string
		windows, other bool
	}{
		{"windows", true, false},
		{"linux", false, true},
		{"darwin", false, true},
		{"freebsd", false, true},
	} {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH = c.goos, "amd64"
		for file, want := range map[string]bool{"wrap_windows.go": c.windows, "wrap_other.go": c.other} {
			got, err := ctx.MatchFile(".", file)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("%s em %s: %v, quer %v", file, c.goos, got, want)
			}
		}
	}
	src, err := os.ReadFile("wrap_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`windowsMagic = "EGDPAPI1"`, "CryptProtectData", "CryptUnprotectData", "CRYPTPROTECT_UI_FORBIDDEN", "LocalFree", `errors.New("formato desconhecido")`} {
		if !strings.Contains(string(src), want) {
			t.Errorf("wrap_windows.go sem %q", want)
		}
	}
}

func TestPreferredPasskey(t *testing.T) {
	a := Passkey{ID: []byte("a"), Name: "Computador"}
	b := Passkey{ID: []byte("b"), Name: "Celular"}
	if _, ok := (&Config{}).Preferred(); ok {
		t.Error("sem passkeys, há uma preferida")
	}
	if p, ok := (&Config{Passkeys: []Passkey{a, b}}).Preferred(); !ok || p.Name != "Computador" {
		t.Errorf("sem escolha: %+v", p)
	}
	if p, ok := (&Config{Passkeys: []Passkey{a, b}, PreferredPasskey: []byte("b")}).Preferred(); !ok || p.Name != "Celular" {
		t.Errorf("escolhida: %+v", p)
	}
	// The chosen one was removed: the first one takes its place.
	if p, ok := (&Config{Passkeys: []Passkey{a}, PreferredPasskey: []byte("b")}).Preferred(); !ok || p.Name != "Computador" {
		t.Errorf("escolhida removida: %+v", p)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("ENVGUARD_DEVICE", "/tmp/canario/device")
	if p, err := DefaultPath(); err != nil || p != "/tmp/canario/device" {
		t.Errorf("com ENVGUARD_DEVICE: %q %v", p, err)
	}
	if runtime.GOOS != "linux" {
		return
	}
	t.Setenv("ENVGUARD_DEVICE", "")
	t.Setenv("XDG_CONFIG_HOME", "/home/ana/.config")
	if p, err := DefaultPath(); err != nil || p != "/home/ana/.config/"+instance.Folder("envguard")+"/device" {
		t.Errorf("padrão: %q %v", p, err)
	}
	restore := instance.SetForTest(true)
	defer restore()
	if p, _ := DefaultPath(); p != "/home/ana/.config/envguard-rc/device" {
		t.Errorf("instalação de teste: %q", p)
	}
	restore()
	if p, _ := DefaultPath(); p != "/home/ana/.config/envguard/device" {
		t.Errorf("instalação principal: %q", p)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if _, err := DefaultPath(); err == nil {
		t.Error("sem HOME nem XDG_CONFIG_HOME, achou um caminho")
	}
}

func TestRecipientWithBadIdentity(t *testing.T) {
	if r := (&Device{Identity: "AGE-SECRET-KEY-1QUEBRADA"}).Recipient(); r != "" {
		t.Errorf("Recipient = %q", r)
	}
}

func TestNewAppliesDefaultsButKeepsChoices(t *testing.T) {
	d, err := New(Config{MaxAuthAgeSec: 60, TimeoutSec: 30, Method: MethodTOTP})
	if err != nil {
		t.Fatal(err)
	}
	if d.Version != 1 || d.Config.MaxAuthAgeSec != 60 || d.Config.TimeoutSec != 30 || d.Config.Method != MethodTOTP {
		t.Fatalf("New: %+v", d.Config)
	}
	d, _ = New(Config{MaxAuthAgeSec: -5, TimeoutSec: -1})
	if d.Config.MaxAuthAgeSec != 300 || d.Config.TimeoutSec != 120 || d.Config.Method != MethodOIDC {
		t.Fatalf("valores negativos: %+v", d.Config)
	}
	if !strings.HasPrefix(d.Identity, "AGE-SECRET-KEY-1") {
		t.Fatal("identidade sem formato age")
	}
}

// When the last step (the swap) fails, Save and Update return the error,
// leave no temporary file and keep the old file as it was.
func TestWriteRenameFailsLeavesNoTemp(t *testing.T) {
	boom := errors.New("falha simulada")
	orig := rename
	t.Cleanup(func() { rename = orig })
	rename = func(string, string) error { return boom }

	dir := t.TempDir()
	path := filepath.Join(dir, "device")
	d, _ := New(Config{})
	if err := Save(path, d); !errors.Is(err, boom) {
		t.Fatalf("Save: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("Save deixou arquivos: %v", entries)
	}

	rename = orig
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rename = func(string, string) error { return boom }
	if err := Update(path, d); !errors.Is(err, boom) {
		t.Fatalf("Update: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "device" {
		t.Fatalf("Update deixou arquivos: %v", entries)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("Update mudou o arquivo apesar da falha")
	}
}
