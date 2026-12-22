package release

import (
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/keystore"
)

func methodsPage(cfg keystore.Config, want string, code, login bool) approveData {
	d := approveData{
		Passkeys:     []passkeyButton{{Label: "Aprovar com Windows Hello", Kind: keystore.PasskeyComputer, Options: "{}"}, {Label: "Aprovar com a chave física", Kind: keystore.PasskeyKey, Options: "{}"}},
		PasskeyCode:  code,
		PasskeyLogin: login,
		Want:         want,
		PathID:       "x",
	}
	chooseMethod(&d, cfg)
	return d
}

// T231 (doc 06 §39.4): the page shows only the default method, with "Usar
// outro método"; the default comes from Configuração → Como aprovar.
func TestT231OnlyDefaultMethod(t *testing.T) {
	d := methodsPage(keystore.Config{}, "", true, false)
	if d.List || d.Main.Kind != keystore.PasskeyComputer || len(d.Methods) != 3 {
		t.Fatalf("padrão automático: %+v", d)
	}
	d = methodsPage(keystore.Config{DefaultMethod: keystore.DefaultCode}, "", true, false)
	if d.List || !d.Main.IsCode() || d.Methods[0].Key != methodCode {
		t.Fatalf("padrão código: %+v", d.Main)
	}
	page := render(t, d)
	if !strings.Contains(page, `name="code"`) || !strings.Contains(page, "Usar outro método") || strings.Contains(page, `type="button" data-passkey=`) {
		t.Fatalf("página com o código como padrão:\n%s", page)
	}
	d = methodsPage(keystore.Config{DefaultMethod: keystore.DefaultLogin}, "", false, true)
	if !d.Main.IsLogin() || !strings.Contains(render(t, d), "Entrar com o Google") {
		t.Fatalf("padrão Google: %+v", d.Main)
	}
}

// T232: "Usar outro método" lists the methods configured; picking one makes
// it the method of this request only.
func TestT232OtherMethodList(t *testing.T) {
	d := methodsPage(keystore.Config{}, methodList, true, false)
	page := render(t, d)
	if !d.List || !strings.Contains(page, "Aprovar de outro jeito") || strings.Count(page, `class="method"`) != 3 || !strings.Contains(page, "?metodo=codigo") || !strings.Contains(page, "‹ Voltar") {
		t.Fatalf("lista:\n%s", page)
	}
	d = methodsPage(keystore.Config{}, methodCode, true, false)
	if d.List || !d.Main.IsCode() {
		t.Fatalf("escolher o código: %+v", d.Main)
	}
	if d := methodsPage(keystore.Config{}, "pk-nada", true, false); d.Main.Kind != keystore.PasskeyComputer {
		t.Fatalf("método desconhecido no endereço: %+v", d.Main)
	}
	if d := methodsPage(keystore.Config{}, "", false, false); strings.Contains(render(t, d), "Usar outro método") == false {
		t.Fatal("duas passkeys também levam a Usar outro método")
	}
}

// T233: a default that no longer works here opens the page on the list,
// saying why.
func TestT233DefaultUnavailableOpensList(t *testing.T) {
	d := methodsPage(keystore.Config{DefaultMethod: keystore.DefaultCode}, "", false, true)
	page := render(t, d)
	if !d.List || d.ListWhy == "" || !strings.Contains(page, "não está configurado neste computador") || strings.Contains(page, "‹ Voltar") {
		t.Fatalf("padrão indisponível:\n%s", page)
	}
}

// T233: the page opens the list by itself when the browser does not offer
// the passkey of this computer (?metodo=lista&motivo=passkey).
func TestT233NoComputerPasskeyInBrowser(t *testing.T) {
	d := methodsPage(keystore.Config{}, methodListNoPasskey, true, false)
	if !d.List || !strings.Contains(d.ListWhy, "não oferece a passkey") {
		t.Fatalf("%+v", d)
	}
	if page := render(t, methodsPage(keystore.Config{}, "", true, false)); !strings.Contains(page, `data-outro href="/a/x?metodo=lista"`) || !strings.Contains(page, `data-tipo="computador"`) {
		t.Fatal("a página não tem o que o script usa para abrir a lista")
	}
}
