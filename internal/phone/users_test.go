package phone

import (
	"bytes"
	"testing"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
)

// T281 (doc 06 §46.2): each pairing has its own user handle, so the phone
// does not erase the key of the pairing before; a phone paired when the
// handle was the computer's still approves, and one handle does not pass for
// another.
func TestT281UserPerPairing(t *testing.T) {
	r := newFakeRelay(t)
	computer := []byte("usuario-do-computador")
	a, b := passkeytest.New(), passkeytest.New()
	one, err, _ := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	two, err, _ := pair(t, r, b, Origin)
	if err != nil {
		t.Fatal(err)
	}
	if len(one.User) == 0 || bytes.Equal(one.User, two.User) || bytes.Equal(one.User, computer) {
		t.Fatalf("usuários: %x %x", one.User, two.User)
	}
	legacy := passkeytest.New()
	old := one
	old.Name, old.User, old.Passkey.ID = "antigo", nil, legacy.ID
	old.Passkey.PublicKey = publicOf(t, r, legacy)
	legacy.UserHandle = computer
	phones, ch := []keystore.Phone{one, two, old}, []byte("0123456789abcdef0123456789abcdef")
	for want, s := range map[string]*passkeytest.Authenticator{string(one.Passkey.ID): a, string(two.Passkey.ID): b, string(old.Passkey.ID): legacy} {
		if p, err := Verify(s.Sign(ch, RPID, Origin), computer, phones, ch); err != nil || string(p.Passkey.ID) != want {
			t.Errorf("%s: %v", p.Name, err)
		}
	}
	a.UserHandle = two.User
	if _, err := Verify(a.Sign(ch, RPID, Origin), computer, phones, ch); err == nil {
		t.Error("o usuário de outro pareamento passou")
	}
}

// publicOf is the public key of a, as the registration records it.
func publicOf(t *testing.T, r *fakeRelay, a *passkeytest.Authenticator) []byte {
	t.Helper()
	p, err, _ := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	return p.Passkey.PublicKey
}
