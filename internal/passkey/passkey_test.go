package passkey

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
)

const origin = "http://localhost:47000"

var uid = []byte("usuario-de-teste")

func register(t *testing.T, a *passkeytest.Authenticator, kind string, existing []keystore.Passkey) keystore.Passkey {
	t.Helper()
	reg, err := NewRegistration(origin, uid, existing, kind, "Teste")
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.Finish(a.Create(reg.Options(), origin), time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatalf("cadastro: %v", err)
	}
	return p
}

func challenge(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func TestRegisterAndApprove(t *testing.T) {
	a := passkeytest.New()
	p := register(t, a, keystore.PasskeyComputer, nil)
	if !bytes.Equal(p.ID, a.ID) || p.Kind != keystore.PasskeyComputer || p.Name != "Teste" || len(p.PublicKey) == 0 {
		t.Fatalf("passkey: %+v", p)
	}
	l, err := NewLogin(origin, uid, []keystore.Passkey{p}, challenge("pedido 1"))
	if err != nil {
		t.Fatal(err)
	}
	opts, err := l.Options(keystore.PasskeyComputer)
	if err != nil {
		t.Fatal(err)
	}
	var o map[string]any
	if err := json.Unmarshal([]byte(opts), &o); err != nil || o["userVerification"] != "required" || o["rpId"] != RPID {
		t.Fatalf("opções: %s", opts)
	}
	got, err := l.Verify(a.Get(opts, origin))
	if err != nil || !bytes.Equal(got.ID, p.ID) {
		t.Fatalf("aprovação: %v", err)
	}
}

// T92 (no nível da WebAuthn): outro pedido, outra porta, sem verificação do
// usuário, credencial não cadastrada.
func TestRejected(t *testing.T) {
	a := passkeytest.New()
	p := register(t, a, keystore.PasskeyComputer, nil)
	l, err := NewLogin(origin, uid, []keystore.Passkey{p}, challenge("pedido 2"))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"outro pedido": a.Sign(challenge("pedido 1"), RPID, origin),
		"outra porta":  a.Sign(challenge("pedido 2"), RPID, "http://localhost:47001"),
		"127.0.0.1":    a.Sign(challenge("pedido 2"), RPID, "http://127.0.0.1:47000"),
		"outro RP":     a.Sign(challenge("pedido 2"), "example.com", origin),
		"lixo":         []byte(`{"id":"x"}`),
	}
	noUV := *a
	noUV.NoUV = true
	cases["sem verificação"] = noUV.Sign(challenge("pedido 2"), RPID, origin)
	other := passkeytest.New()
	other.UserHandle = a.UserHandle
	cases["não cadastrada"] = other.Sign(challenge("pedido 2"), RPID, origin)
	forged := a.Sign(challenge("pedido 2"), RPID, origin)
	cases["assinatura trocada"] = bytes.Replace(forged, []byte(`"signature":"`), []byte(`"signature":"AA`), 1)
	for name, answer := range cases {
		if _, err := l.Verify(answer); !errors.Is(err, ErrRejected) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// T93 (opções): cada tipo pede só as suas credenciais.
func TestOptionsByKind(t *testing.T) {
	pc, phone := passkeytest.New(), passkeytest.New()
	p1 := register(t, pc, keystore.PasskeyComputer, nil)
	p2 := register(t, phone, keystore.PasskeyPhone, []keystore.Passkey{p1})
	l, err := NewLogin(origin, uid, []keystore.Passkey{p1, p2}, challenge("x"))
	if err != nil {
		t.Fatal(err)
	}
	oc, _ := l.Options(keystore.PasskeyComputer)
	op, _ := l.Options(keystore.PasskeyPhone)
	if !pc.Allowed(oc) || phone.Allowed(oc) || !phone.Allowed(op) || pc.Allowed(op) {
		t.Fatalf("filtro por tipo:\n%s\n%s", oc, op)
	}
	if _, err := l.Options(keystore.PasskeyKey); err == nil {
		t.Error("tipo sem passkey deveria dar erro")
	}
	if _, err := l.Verify(phone.Get(op, origin)); err != nil {
		t.Errorf("celular: %v", err)
	}
}

func TestRegistrationRejected(t *testing.T) {
	a := passkeytest.New()
	reg, err := NewRegistration(origin, uid, nil, keystore.PasskeyKey, "Chave")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reg.Options(), `"userVerification":"required"`) || !strings.Contains(reg.Options(), `"cross-platform"`) {
		t.Errorf("opções do cadastro: %s", reg.Options())
	}
	if _, err := reg.Finish(a.Create(reg.Options(), "http://localhost:1"), time.Now()); !errors.Is(err, ErrRejected) {
		t.Errorf("outra origem: %v", err)
	}
	a.NoUV = true
	if _, err := reg.Finish(a.Create(reg.Options(), origin), time.Now()); !errors.Is(err, ErrRejected) {
		t.Errorf("sem verificação: %v", err)
	}
	if _, err := NewRegistration(origin, uid, nil, "outro", "x"); err == nil {
		t.Error("tipo inválido aceito")
	}
	if _, err := NewRegistration("http://127.0.0.1:1", uid, nil, keystore.PasskeyKey, "x"); err == nil {
		t.Error("origem 127.0.0.1 aceita")
	}
}

// Achado do autor no teste da rc.10: depois do PIN do Windows Hello, o
// navegador mostrava o QR do celular. Cada botão leva a dica do tipo e só os
// transportes dele, seja o que for que o navegador informou no cadastro; a
// assinatura continua conferida.
func TestOptionsHintsAndTransports(t *testing.T) {
	pc, phone, key := passkeytest.New(), passkeytest.New(), passkeytest.New()
	p1 := register(t, pc, keystore.PasskeyComputer, nil)
	p1.Transports = []string{"hybrid", "internal"}
	p2 := register(t, phone, keystore.PasskeyPhone, []keystore.Passkey{p1})
	p2.Transports = nil
	p3 := register(t, key, keystore.PasskeyKey, []keystore.Passkey{p1, p2})
	p3.Transports = []string{"usb", "internal"}
	l, err := NewLogin(origin, uid, []keystore.Passkey{p1, p2, p3}, challenge("dicas"))
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string][]string{
		keystore.PasskeyComputer: {`"hints":["client-device"]`, `"transports":["internal"]`},
		keystore.PasskeyPhone:    {`"hints":["hybrid"]`, `"transports":["hybrid"]`},
		keystore.PasskeyKey:      {`"hints":["security-key"]`, `"transports":["usb"]`},
	} {
		o, err := l.Options(kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(o, w) {
				t.Errorf("%s sem %s: %s", kind, w, o)
			}
		}
	}
	oc, _ := l.Options(keystore.PasskeyComputer)
	if _, err := l.Verify(pc.Get(oc, origin)); err != nil {
		t.Errorf("computador: %v", err)
	}
}
