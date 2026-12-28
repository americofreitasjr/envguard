package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/homepage"
	"github.com/americofreitasjr/envguard/internal/keyplace"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

type keptWorld struct {
	app                      *App
	home, drive, cloud, down string
	out                      func() string
}

// keepWorld is a computer with a pendrive and a OneDrive, all in temporary
// folders. on tells whether the pendrive is plugged.
func keepWorld(t *testing.T) (*keptWorld, *bool) {
	t.Helper()
	home, on := t.TempDir(), true
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	w := &keptWorld{home: home, drive: t.TempDir(), cloud: filepath.Join(home, "OneDrive"), down: filepath.Join(home, "Downloads")}
	for _, d := range []string{w.down, filepath.Join(w.cloud, "Documentos")} {
		_ = os.MkdirAll(d, 0o700)
	}
	old := keySystem
	t.Cleanup(func() { keySystem = old })
	keySystem = func() keyplace.System {
		return keyplace.System{Home: home, Env: func(string) string { return "" }, Drives: func() []keyplace.Place {
			if !on {
				return nil
			}
			return []keyplace.Place{{Name: "Pendrive", Path: w.drive}}
		}}
	}
	app, stdout, stderr := newTestApp(t, t.TempDir())
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	approveAll(app)
	w.app, w.out = app, func() string { return stdout.String() + stderr.String() }
	return w, &on
}

// T328, T330 (doc 06 §56): a chave criada no pendrive é lida de volta e conta
// como conferida; ligado, o Início pede para tirar; tirado, está guardada.
func TestT330OnPendrive(t *testing.T) {
	w, on := keepWorld(t)
	msg, err := w.app.newRecoveryKey(w.drive)
	if err != nil || !strings.Contains(msg, "tire o pendrive") {
		t.Fatalf("%q %v", msg, err)
	}
	st := w.app.homeStatus()
	if filepath.Dir(st.RecoveryFile) != w.drive || st.RecoveryIn != keyplace.Removable || st.RecoveryChecked == "" {
		t.Fatalf("ligado: %+v", st)
	}
	*on = false
	if err := os.Rename(w.drive, w.drive+"-fora"); err != nil {
		t.Fatal(err)
	}
	if st = w.app.homeStatus(); st.RecoveryFile != "" || st.RecoveryChecked == "" {
		t.Fatalf("tirado: %q %q", st.RecoveryFile, st.RecoveryChecked)
	}
}

// T330 (doc 06 §56): o arquivo que saiu de Downloads não prova nada: sem
// conferir, nunca "guardada"; em Documentos do OneDrive, é achado.
func TestT330MovedIsNotKept(t *testing.T) {
	w, _ := keepWorld(t)
	if _, err := w.app.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	f := w.app.homeStatus().RecoveryFile
	if filepath.Dir(f) != w.down {
		t.Fatalf("arquivo: %q", f)
	}
	moved := filepath.Join(w.cloud, "Documentos", "recuperacao-envguard-minha.txt")
	if err := os.Rename(f, moved); err != nil {
		t.Fatal(err)
	}
	if st := w.app.homeStatus(); st.RecoveryFile != moved || st.RecoveryIn != keyplace.Cloud {
		t.Fatalf("no OneDrive: %q %q", st.RecoveryFile, st.RecoveryIn)
	}
	_ = os.Remove(moved)
	if st := w.app.homeStatus(); st.RecoveryFile != "" || st.RecoveryChecked != "" {
		t.Fatalf("sumiu sem conferir: %q %q", st.RecoveryFile, st.RecoveryChecked)
	}
}

// T329 (doc 06 §56): conferir diz a certa, a anterior, a de outra instalação
// e a inválida; nada da chave vai para a saída, a auditoria ou a configuração.
func TestT329Check(t *testing.T) {
	w, _ := keepWorld(t)
	if _, err := w.app.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(w.app.homeStatus().RecoveryFile)
	if _, err := w.app.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, w.app)
	now, _ := os.ReadFile(dev.Config.RecoveryFile)
	otherFile := filepath.Join(t.TempDir(), "recuperacao-envguard-rc.txt")
	if _, err := writeRecoveryFile(otherFile); err != nil {
		t.Fatal(err)
	}
	other, _ := os.ReadFile(otherFile)

	if err := w.app.recoveryCheckFromHome(other); !errors.Is(err, homepage.ErrOtherRecovery) {
		t.Fatalf("outra: %v", err)
	}
	if err := w.app.recoveryCheckFromHome(first); !errors.Is(err, homepage.ErrPreviousRecovery) {
		t.Fatalf("anterior: %v", err)
	}
	for _, bad := range []string{"", "oi", dev.Identity} {
		if w.app.recoveryCheckFromHome([]byte(bad)) == nil {
			t.Fatalf("aceitou %q", bad)
		}
	}
	if w.app.homeStatus().RecoveryChecked != "" {
		t.Fatal("conferiu com a chave errada")
	}
	if err := w.app.recoveryCheckFromHome(now); err != nil {
		t.Fatal(err)
	}
	if w.app.homeStatus().RecoveryChecked == "" {
		t.Fatal("a chave certa não foi conferida")
	}
	secret := strings.TrimSpace(string(now[strings.Index(string(now), "AGE-SECRET-KEY-"):]))
	log, _ := os.ReadFile(w.app.auditPath())
	cfg, _ := json.Marshal(mustDevice(t, w.app).Config)
	if strings.Contains(w.out()+string(log)+string(cfg), secret) {
		t.Fatal("a chave conferida foi guardada ou mostrada")
	}
	// A new key asks again.
	if _, err := w.app.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	if w.app.homeStatus().RecoveryChecked != "" {
		t.Fatal("a chave nova já veio conferida")
	}
}

// T331 (doc 06 §56): Mudar de lugar copia, confere e só então apaga; a mesma
// pasta e uma que não grava deixam tudo como estava; apagar daqui pede
// conferir de novo; só a chave desta instalação é apagada.
func TestT331MoveAndDelete(t *testing.T) {
	w, _ := keepWorld(t)
	if _, err := w.app.newRecoveryKey(w.cloud); err != nil {
		t.Fatal(err)
	}
	from := w.app.homeStatus().RecoveryFile
	other := filepath.Join(w.cloud, "recuperacao-envguard-rc.txt")
	if _, err := writeRecoveryFile(other); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{w.cloud, filepath.Join(w.home, "nao-existe")} {
		if _, err := w.app.recoveryMoveFromHome(dir); err == nil || !fileExists(from) {
			t.Fatalf("mudou para %s (%v)", dir, err)
		}
	}
	msg, err := w.app.recoveryMoveFromHome(w.drive)
	if err != nil || fileExists(from) || !strings.Contains(msg, "tire o pendrive") {
		t.Fatalf("mudar: %q %v", msg, err)
	}
	st := w.app.homeStatus()
	if filepath.Dir(st.RecoveryFile) != w.drive || st.RecoveryChecked == "" {
		t.Fatalf("depois de mudar: %q %q", st.RecoveryFile, st.RecoveryChecked)
	}
	// A folder outside the searched ones, chosen by the person.
	far := filepath.Join(t.TempDir(), "guardadas")
	_ = os.Mkdir(far, 0o700)
	if _, err := w.app.recoveryMoveFromHome(far); err != nil {
		t.Fatal(err)
	}
	kept := w.app.homeStatus().RecoveryFile
	if filepath.Dir(kept) != far {
		t.Fatalf("pasta escolhida: %q", kept)
	}
	if _, err := w.app.recoveryDeleteFromHome(); err != nil || fileExists(kept) {
		t.Fatalf("apagar: %v", err)
	}
	if w.app.homeStatus().RecoveryChecked != "" {
		t.Fatal("apagar deveria pedir para conferir a cópia")
	}
	if !fileExists(other) {
		t.Fatal("apagou a chave de outra instalação")
	}
}

// T332 (doc 06 §56): no WSL ligado pelo Windows, o Início não fala da chave e
// o código recusa criar, conferir e mudar.
func TestT332Annex(t *testing.T) {
	w, _ := keepWorld(t)
	if _, err := w.app.newRecoveryKey(""); err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, w.app)
	key, _ := os.ReadFile(dev.Config.RecoveryFile)
	_ = os.Remove(dev.Config.RecoveryFile)
	dev.Annex = &keystore.Annex{Key: "k", Serial: 1}
	if err := keystore.Update(w.app.devicePath(), dev); err != nil {
		t.Fatal(err)
	}
	if st := w.app.homeStatus(); !st.RecoveryOnWindows || st.RecoveryFile != "" {
		t.Fatalf("%+v", st)
	}
	if _, err := w.app.newRecoveryKey(""); !errors.Is(err, errOnWindows) {
		t.Errorf("criar: %v", err)
	}
	if err := w.app.recoveryCheckFromHome(key); !errors.Is(err, errOnWindows) {
		t.Errorf("conferir: %v", err)
	}
	if _, err := w.app.recoveryMoveFromHome(w.drive); !errors.Is(err, errOnWindows) {
		t.Errorf("mudar: %v", err)
	}
	if code := w.app.Main([]string{"recovery", "create", "--force", "--out", filepath.Join(w.home, "x.txt")}); code == 0 {
		t.Error("recovery create passou")
	}
	if got := mustDevice(t, w.app).Config.RecoveryRecipient; got != dev.Config.RecoveryRecipient {
		t.Error("a chave mudou")
	}
	if m, _ := filepath.Glob(filepath.Join(w.home, "*", "recuperacao-*")); len(m) != 0 {
		t.Errorf("gravou %v", m)
	}
}

// T334 (doc 06 §56): quem já usa. A configuração e o arquivo de uma versão
// anterior continuam valendo: a chave é a mesma, o arquivo com o nome antigo é
// achado, conferido e apagado, e nada pede aprovação ou troca a chave.
func TestT334FromOlderVersion(t *testing.T) {
	w, _ := keepWorld(t)
	old := filepath.Join(w.down, "recuperacao-envguard.txt")
	dev := mustDevice(t, w.app)
	pub, err := w.app.writeRecovery(dev, old)
	if err != nil {
		t.Fatal(err)
	}
	dev = mustDevice(t, w.app)
	if dev.Config.RecoveryChecked != "" {
		t.Fatal("a configuração antiga não tem conferência")
	}
	st := w.app.homeStatus()
	if st.RecoveryRecipient != pub || st.RecoveryFile != old {
		t.Fatalf("%+v", st)
	}
	key, _ := os.ReadFile(old)
	if _, err := w.app.recoveryDeleteFromHome(); err != nil {
		t.Fatal(err)
	}
	if err := w.app.recoveryCheckFromHome(key); err != nil {
		t.Fatal(err)
	}
	if st = w.app.homeStatus(); st.RecoveryRecipient != pub || st.RecoveryChecked == "" || st.RecoveryFile != "" {
		t.Fatalf("%+v", st)
	}
	if _, err := w.app.setupRecoveryCopyForTest(w.drive); err == nil {
		t.Fatal("copiou uma chave que não está aqui")
	}
}

// O setup guarda uma segunda cópia da mesma chave; a que ficou no computador
// continua sendo avisada.
func TestSetupSecondCopy(t *testing.T) {
	w, _ := keepWorld(t)
	dev := mustDevice(t, w.app)
	first, removable, err := w.app.setupRecovery(dev, w.down)
	if err != nil || removable {
		t.Fatal(first, removable, err)
	}
	pub := dev.Config.RecoveryRecipient
	second, removable, err := w.app.setupRecovery(dev, w.drive)
	if err != nil || !removable || !recoveryKeyOf(second, pub) {
		t.Fatal(second, removable, err)
	}
	if st := w.app.homeStatus(); st.RecoveryFile != first || st.RecoveryRecipient != pub {
		t.Fatalf("%+v", st)
	}
	if mustDevice(t, w.app).Config.RecoveryTrusted != pub {
		t.Fatal("a chave do setup deveria valer para parear")
	}
}

func (a *App) setupRecoveryCopyForTest(dir string) (string, error) {
	p, _, err := a.setupRecovery(a.loadDeviceQuiet(), dir)
	return p, err
}
