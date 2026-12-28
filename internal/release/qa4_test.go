package release

import (
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/request"
)

// Achados 0 e 4 da quarta rodada de QA: "a cada pedido", como a CLI escreve,
// não fica depois de "SEM NOVO … POR".
func TestQA4ReauthEveryRequestFromCLI(t *testing.T) {
	req := &request.Request{Op: "config", Argv: []string{"config", "reauth", "a cada pedido"}}
	page := render(t, pageData(req, "x", "y"))
	if strings.Contains(page, " POR</div>") || !strings.Contains(page, "NOVO LOGIN</div>") || !strings.Contains(page, "A cada pedido") {
		t.Fatalf("intervalo a cada pedido: %s", page)
	}
}

// Achado 6 da quarta rodada: a aprovação nomeia os métodos que mostra, com
// as mesmas palavras da home ("código ou passkey").
func TestQA4AuthWords(t *testing.T) {
	cases := []struct {
		d    approveData
		want string
	}{
		{approveData{}, "login"},
		{approveData{TOTP: true}, "código"},
		{approveData{Passkeys: []passkeyButton{{}}, PasskeyCode: true}, "código ou passkey"},
		{approveData{Passkeys: []passkeyButton{{}}, PasskeyLogin: true}, "login ou passkey"},
	}
	for _, c := range cases {
		if got := authWords(&c.d); got != c.want {
			t.Errorf("authWords(%+v) = %q, quero %q", c.d, got, c.want)
		}
	}
	req := &request.Request{Op: "config", Argv: []string{"config", "reauth", "5 minutos"}}
	d := pageData(req, "x", "y")
	d.TOTP = true
	setAuthWords(&d, req)
	if d.ChangeKey != "SEM NOVO CÓDIGO POR" || d.ChangeValue != "5 minutos" || d.Subject != "Mudar o tempo sem novo código" {
		t.Errorf("intervalo com app autenticador: %q %q %q", d.ChangeKey, d.ChangeValue, d.Subject)
	}
}

// Achado 11 da quarta rodada: o argumento com nova linha aparece como na
// CLI (envguard log): $'x\ny'.
func TestQA4CommandLikeCLI(t *testing.T) {
	for in, want := range map[string]string{"x\ny": `$'x\ny'`, "a b": `'a b'`, "it's\n": `$'it\'s\n'`, "\x1b": `$'\x1B'`} {
		if got := cmdline([]string{in}); got != want {
			t.Errorf("cmdline(%q) = %q, quero %q", in, got, want)
		}
	}
}

// Achado 5 da quarta rodada: sem quem pediu, a página diz isso, em vez de
// só o aviso; e um pedido sem arquivo nem projeto não mostra Diretório e Git.
func TestQA4WhoAskedAndDetails(t *testing.T) {
	req := &request.Request{Op: "config", Argv: []string{"config", "reauth", "5 minutos"}, Cwd: "/home/ana"}
	page := render(t, pageData(req, "x", "y"))
	if strings.Contains(page, "pode ser imitado") || !strings.Contains(page, "o sistema não informou") {
		t.Error("Quem pediu vazio só com o aviso")
	}
	if strings.Contains(page, "<dt>Diretório</dt>") || strings.Contains(page, "<dt>Git</dt>") {
		t.Error("Diretório e Git num pedido sem projeto")
	}
	d := pageData(req, "x", "y")
	d.Back = testHome
	if page := render(t, d); !strings.Contains(page, "o EnvGuard, nesta janela") {
		t.Error("pedido da home sem dizer quem pediu")
	}
	req = &request.Request{Op: "edit", File: "/src/api/.env.enc", Cwd: "/src/api", Origin: []string{"bash"}, GitHead: "abc123"}
	page = render(t, pageData(req, "x", "y"))
	if !strings.Contains(page, "<dt>Diretório</dt>") || !strings.Contains(page, "<dt>Git</dt>") || !strings.Contains(page, "pode ser imitado") {
		t.Error("edição sem Diretório, Git ou o aviso de quem pediu")
	}
}

// B3 do manual (parte da página): um arquivo de A organizar aparece como
// "A organizar · arquivo", não pelo nome da pasta no cofre.
func TestQA4FileLabelOrganize(t *testing.T) {
	if got := fileLabel("/home/ana/.local/share/envguard/cofre/a-organizar/dev-2.env.enc"); got != "Arquivos sem projeto · dev-2.env.enc" {
		t.Errorf("fileLabel = %q", got)
	}
}

// Verificação da 4ª rodada: a lista da aprovação usa o nome que a CLI manda
// (nome atual do projeto), e não a pasta antiga do cofre.
func TestRefLabelUsesCLILabel(t *testing.T) {
	f := request.FileRef{Path: "/cofre/painel-web/.env.enc", Label: "site-institucional · .env.enc"}
	if got := refLabel(f); got != "site-institucional · .env.enc" {
		t.Errorf("refLabel = %q", got)
	}
	f.Label = ""
	if got := refLabel(f); got != "painel-web · .env.enc" {
		t.Errorf("refLabel sem Label = %q", got)
	}
}
