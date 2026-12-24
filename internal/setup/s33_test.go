package setup

import (
	"bytes"
	"github.com/americofreitasjr/envguard/internal/formkey"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/totp"
)

// T195 (doc 06 §33.6, R38): "Perdi meu computador" takes the recovery key
// pasted, with or without the comment lines; the page never shows what was
// pasted, not even in an error; the field has autocomplete=off and the page
// no-store; the key reaches the CLI only in Result.RecoverKey, in memory.
func TestLostComputerPastedKey(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	id, _ := age.GenerateX25519Identity()
	secret := id.String()
	file := "# EnvGuard — chave de RECUPERAÇÃO.\n# Guarde fora desta máquina (papel ou cofre) e apague este arquivo daqui.\n# public key: " + id.Recipient().String() + "\n" + secret + "\n"
	checked := 0
	srv := &Server{Now: func() time.Time { return now },
		TestVault:     func(string) error { return nil },
		PrepareVault:  func(string) (int, error) { return 3, nil },
		CheckRecovery: func(string) error { checked++; return nil },
	}
	res, err := run(t, srv, func(h *harness) {
		h.post("choose", url.Values{"method": {"totp"}})
		m := regexp.MustCompile(`<code>([A-Z2-7 ]+)</code>`).FindStringSubmatch(h.get())
		code, _ := totp.Code(strings.ReplaceAll(m[1], " ", ""), now)
		_, page := h.post("totp", url.Values{"code": {code}})
		if !strings.Contains(page, "A chave de recuperação: o caminho do arquivo ou a chave colada") ||
			!regexp.MustCompile(`<textarea name="recuperacao"[^>]* autocomplete="off"`).MatchString(page) ||
			!strings.Contains(page, `data-eg="limpar-campo"`) {
			t.Error("o campo não aceita a chave colada, ou sem autocomplete=off")
		}
		resp, err := h.client.Get(h.page)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Error("a página do setup sem no-store")
		}
		u := "git@github.com:voce/envguard-cofre.git"
		show := func(what string, p string) {
			t.Helper()
			if strings.Contains(p, secret) || strings.Contains(p, strings.ToLower(secret)) || strings.Contains(p, secret[20:40]) {
				t.Fatalf("%s: a página devolve a chave", what)
			}
		}
		// A broken key: an error that does not show it.
		broken := strings.Replace(file, secret, secret[:len(secret)-3]+"QQQ", 1)
		_, p := h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {u}, "recuperacao": {broken}})
		show("chave inválida", p)
		if !strings.Contains(p, "não é uma chave de recuperação do EnvGuard") || h.saved != nil || strings.Contains(p, secret[:len(secret)-3]) {
			t.Error("chave inválida aceita, ou ecoada")
		}
		// Two keys pasted.
		other, _ := age.GenerateX25519Identity()
		_, p = h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {u}, "recuperacao": {file + other.String()}})
		show("duas chaves", p)
		if !strings.Contains(p, "mais de uma chave") || strings.Contains(p, other.String()) {
			t.Error("duas chaves aceitas, ou ecoadas")
		}
		// An error of another field, after a good key: the key is not kept on the page.
		_, p = h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {""}, "recuperacao": {file}})
		show("erro de outro campo", p)
		// The browser joined the lines: still read.
		_, p = h.post("vault", url.Values{"cofre": {"perdi"}, "cofre_url": {u}, "recuperacao": {strings.ReplaceAll(file, "\n", "")}, "trocar": {"1"}})
		show("chave aceita", p)
		// The next steps are the ones of the recovery, as with a file
		// (achado 3 das telas da v0.5.0-rc.11).
		if !strings.Contains(p, "aprove no navegador a abertura do cofre com a chave de recuperação") {
			t.Error("último passo sem a abertura do cofre com a chave colada")
		}
		_, done := h.post("recovery", url.Values{"action": {"finish"}})
		show("concluído", done)
		if !strings.Contains(done, "a que você colou") || strings.Contains(done, "não criada") || strings.Contains(done, "Falta dar acesso") || strings.Contains(done, "Proteger um projeto") {
			t.Errorf("concluído com a chave colada fala do primeiro uso: %s", done)
		}
	})
	if err != nil || res == nil {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if res.RecoverWith != "" || !bytes.Equal(res.RecoverKey, []byte(secret)) || !res.Rotate || checked != 0 {
		t.Fatalf("a chave colada não chegou só em memória: com=%q key=%v rotate=%v checked=%d", res.RecoverWith, len(res.RecoverKey), res.Rotate, checked)
	}
}

// T195: the key is read from the body as bytes; the field never reaches
// r.PostForm or r.Form; with or without the comment lines.
func TestReadFormKeeping(t *testing.T) {
	id, _ := age.GenerateX25519Identity()
	body := url.Values{"csrf": {"abc"}, "cofre": {"perdi"}, "recuperacao": {"# public key: x\n" + id.String() + "\n"}}.Encode()
	r, _ := http.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sec, err := formkey.Read(r, "recuperacao")
	if err != nil {
		t.Fatal(err)
	}
	if r.PostFormValue("csrf") != "abc" || r.PostFormValue("cofre") != "perdi" || r.PostForm.Has("recuperacao") || r.Form.Has("recuperacao") {
		t.Fatalf("formulário: %v", r.PostForm)
	}
	key, err := ParseRecoveryKey(sec)
	if err != nil || string(key) != id.String() {
		t.Fatalf("chave: %v", err)
	}
	for _, bad := range []string{"AGE-SECRET-KEY-1", "AGE-SECRET-KEY-PQ-1ABC", "/media/pendrive/recuperacao-envguard.txt"} {
		if _, err := ParseRecoveryKey([]byte(bad)); err == nil {
			t.Errorf("aceitou %q", bad)
		}
	}
	if LooksLikeKey([]byte("/media/pendrive/recuperacao-envguard.txt")) || !LooksLikeKey([]byte(strings.ToLower(id.String()))) {
		t.Error("caminho e chave confundidos")
	}
}
