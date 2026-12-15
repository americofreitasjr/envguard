package totp

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B, SHA-1 key "12345678901234567890"; the 6-digit code is the
// last six digits of the 8-digit reference value.
func TestRFC6238Vectors(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for _, v := range []struct {
		unix int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}, {20000000000, "353130"}} {
		got, err := Code(secret, time.Unix(v.unix, 0))
		if err != nil || got != v.want {
			t.Fatalf("T=%d: got %q want %q (%v)", v.unix, got, v.want, err)
		}
	}
}

func TestVerifyWindowAndReplay(t *testing.T) {
	secret, err := NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	prev, _ := Code(secret, now.Add(-Period*time.Second))
	cur, _ := Code(secret, now)
	old, _ := Code(secret, now.Add(-3*Period*time.Second))

	step, ok := Verify(secret, cur, now, 0)
	if !ok || step != Step(now) {
		t.Fatal("current code rejected")
	}
	if _, ok := Verify(secret, cur, now, step); ok {
		t.Fatal("replayed code accepted")
	}
	if _, ok := Verify(secret, prev, now, 0); !ok {
		t.Fatal("previous step (clock skew) rejected")
	}
	if _, ok := Verify(secret, old, now, 0); ok {
		t.Fatal("expired code accepted")
	}
	for _, bad := range []string{"", "12345", "1234567", "12a456"} {
		if _, ok := Verify(secret, bad, now, 0); ok {
			t.Fatalf("malformed code %q accepted", bad)
		}
	}
}

func TestURIAndGroup(t *testing.T) {
	u := URI("JBSWY3DPEHPK3PXP", "meu pc")
	if !strings.HasPrefix(u, "otpauth://totp/EnvGuard:meu%20pc?") || !strings.Contains(u, "secret=JBSWY3DPEHPK3PXP") || !strings.Contains(u, "issuer=EnvGuard") {
		t.Fatalf("bad URI %s", u)
	}
	if Group("ABCDEFGHIJ") != "ABCD EFGH IJ" {
		t.Fatal("bad grouping")
	}
}
