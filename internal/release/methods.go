package release

import (
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// Keys of the approval methods in the address (?metodo=…, doc 06 §39.4).
const (
	methodList = "lista"
	// methodListNoPasskey is the list opened by the page itself, when the
	// browser does not offer the passkey of this computer.
	methodListNoPasskey = "lista-sem-passkey"
	methodCode          = keystore.DefaultCode
	methodLogin         = keystore.DefaultLogin
	methodPhone         = keystore.DefaultPhone
	methodRecovery      = "chave-recuperacao"
)

// approvalMethod is one way to approve on the page: a kind of passkey, the
// authenticator app code or the Google login.
type approvalMethod struct {
	Key     string // "pk-<kind>", methodCode, methodLogin
	Label   string // the button: "Aprovar com Windows Hello"
	Name    string // the list: "Windows Hello"
	Hint    string // one line under the name in the list
	Passkey string // the publicKey options of a passkey (JSON)
	Kind    string // the passkey kind
}

func (m approvalMethod) IsPasskey() bool { return m.Passkey != "" }
func (m approvalMethod) IsCode() bool    { return m.Key == methodCode }
func (m approvalMethod) IsLogin() bool   { return m.Key == methodLogin }
func (m approvalMethod) IsPhone() bool   { return m.Key == methodPhone }

// IsRecovery: the recovery key, only to pair a new phone (doc 06 §45).
func (m approvalMethod) IsRecovery() bool { return m.Key == methodRecovery }

// methodHint and methodName say each kind of passkey in the list.
func passkeyMethod(b passkeyButton) approvalMethod {
	m := approvalMethod{Key: "pk-" + b.Kind, Label: b.Label, Passkey: b.Options, Kind: b.Kind}
	switch b.Kind {
	case keystore.PasskeyPhone:
		m.Name, m.Hint = "Celular", "O navegador mostra um QR; confirme no celular com o rosto ou a digital."
	case keystore.PasskeyKey:
		m.Name, m.Hint = "Chave física", "Encoste a chave de segurança no computador."
	default:
		m.Name = ComputerPasskeyName()
		if m.Name == "a passkey deste computador" {
			m.Name = "Passkey deste computador"
		}
		m.Hint = "Digital, rosto ou PIN deste computador."
	}
	return m
}

// chooseMethod fills Methods, Main and List of a page with passkeys (doc 06
// §39.4): one button with the default method, and the others behind "Usar
// outro método". The default is the one chosen in Configuração → Como
// aprovar; without a choice, or with one that no longer works here, the
// order is passkey, code, Google. A default that no longer works opens the
// page on the list, saying why.
func chooseMethod(d *approveData, cfg keystore.Config) {
	var all []approvalMethod
	for _, b := range d.Passkeys {
		all = append(all, passkeyMethod(b))
	}
	if d.Phones != "" {
		all = append(all, approvalMethod{Key: methodPhone, Label: "Aprovar no celular", Name: "Celular", Hint: "O aviso chega no app do EnvGuard no celular; confirme com o rosto ou a digital."})
	}
	if d.PasskeyCode {
		all = append(all, approvalMethod{Key: methodCode, Label: "Digitar o código do app autenticador", Name: "Código do app autenticador", Hint: "Digite o código de 6 dígitos do app no celular."})
	}
	if d.PasskeyLogin {
		all = append(all, approvalMethod{Key: methodLogin, Label: "Entrar com o Google", Name: "Login com o Google", Hint: "Entre com a conta Google deste computador."})
	}
	if d.Recovery {
		all = append(all, approvalMethod{Key: methodRecovery, Label: "Usar a chave de recuperação", Name: "Chave de recuperação", Hint: "Para quando você não tem mais o celular antigo. Cole a chave que você guardou."})
	}
	if len(all) == 0 {
		return
	}
	main := 0
	switch cfg.DefaultMethod {
	case "":
	case methodCode, methodLogin, methodPhone:
		if i := indexOf(all, cfg.DefaultMethod); i >= 0 {
			main = i
		} else {
			d.List = true
			d.ListWhy = "O método padrão não está configurado neste computador. Escolha outro jeito de aprovar."
		}
	}
	switch {
	case d.Want == methodList:
		d.List = true
	case d.Want == methodListNoPasskey:
		d.List = true
		d.ListWhy = "Este navegador não oferece a passkey deste computador. Escolha outro jeito de aprovar."
	case d.Want != "":
		if i := indexOf(all, d.Want); i >= 0 {
			main, d.List, d.ListWhy = i, false, ""
		}
	}
	d.Main = all[main]
	d.Methods = append([]approvalMethod{all[main]}, append(append([]approvalMethod{}, all[:main]...), all[main+1:]...)...)
}

func indexOf(all []approvalMethod, key string) int {
	for i, m := range all {
		if m.Key == key {
			return i
		}
	}
	return -1
}
