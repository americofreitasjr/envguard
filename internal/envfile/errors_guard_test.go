package envfile

import (
	"encoding/base64"
	"strings"
	"testing"

	"filippo.io/age"
)

const canary = "ENVGUARD_CANARY_errmsg_7q"

// Every error from reading a file names the line or the variable, never the
// value: single and double quotes left open, a line without "=", a bad
// name, and broken headers.
func TestParseErrorsNeverCarryTheValue(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	head := HeaderMagic + "\n" + HeaderRecipients + " " + id.Recipient().String() + "\n"
	bad := []string{
		"A='" + canary + "\n",
		"A=ok\nB='" + canary + "\nC=x\n",
		"A=\"" + canary + "\n",
		"A=\"" + canary + "\nlinha dois\nlinha três\n",
		"A=\"" + canary + "\\\"\n",
		canary + "\n",
		"export " + canary + "\n",
		"A B=" + canary + "\n",
		"1A=" + canary + "\n",
		"=" + canary + "\n",
	}
	for _, body := range bad {
		if _, err := ParsePlain([]byte(body)); err == nil {
			t.Errorf("ParsePlain(%q) aceitou", body)
		} else if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), "errmsg_7q") {
			t.Errorf("ParsePlain: erro com o valor: %v", err)
		}
		if _, err := ParseEnc([]byte(head + body)); err == nil {
			t.Errorf("ParseEnc(%q) aceitou", body)
		} else if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), "errmsg_7q") {
			t.Errorf("ParseEnc: erro com o valor: %v", err)
		}
	}
	for _, data := range []string{
		"A=" + canary + "\n",
		HeaderMagic + "\nA=" + canary + "\n",
		HeaderMagic + "\n" + HeaderRecipients + "\nA=" + canary + "\n",
		"# envguard:v2\n" + HeaderRecipients + " " + id.Recipient().String() + "\nA=" + canary + "\n",
	} {
		if _, err := ParseEnc([]byte(data)); err == nil {
			t.Errorf("ParseEnc(%q) aceitou", data)
		} else if strings.Contains(err.Error(), canary) {
			t.Errorf("ParseEnc: erro com o valor: %v", err)
		}
	}
}

// A corrupted encrypted value is reported by variable name, never with its
// content: text that is not base64, base64 that is not age, an age header
// that carries the canary, a value from another key, and a cut value.
func TestDecryptErrorsNeverCarryTheValue(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	other, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	good, err := EncryptValue(canary, []age.Recipient{id.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := EncryptValue(canary, []age.Recipient{other.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	b64 := func(s string) string { return base64.RawStdEncoding.EncodeToString([]byte(s)) }
	values := map[string]string{
		"não é base64":     Prefix + canary + "!!",
		"base64 sem age":   Prefix + b64(canary),
		"cabeçalho falso":  Prefix + b64("age-encryption.org/v1\n-> "+canary+"\n--- x\n"),
		"intro falsa":      Prefix + b64(canary+"\n-> X25519 abc\n"),
		"outra chave":      foreign,
		"cortado":          good[:len(good)/2],
		"cauda trocada":    good[:len(good)-4] + "AAAA",
		"sem prefixo novo": Prefix + "",
	}
	head := HeaderMagic + "\n" + HeaderRecipients + " " + id.Recipient().String() + "\n"
	for name, v := range values {
		f, err := ParseEnc([]byte(head + "SEGREDO=" + v + "\n"))
		if err != nil {
			if strings.Contains(err.Error(), canary) {
				t.Errorf("%s: ParseEnc com o valor: %v", name, err)
			}
			continue
		}
		_, err = f.DecryptAll(id)
		if err == nil {
			t.Errorf("%s: decifrou", name)
			continue
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "SEGREDO: ") || strings.Contains(msg, canary) || strings.Contains(msg, "errmsg_7q") {
			t.Errorf("%s: erro %q", name, msg)
		}
		if _, err := DecryptValue(v, id); err == nil || strings.Contains(err.Error(), canary) {
			t.Errorf("%s: DecryptValue %v", name, err)
		}
		if err := f.Reencrypt(id, []string{other.Recipient().String()}); err == nil || strings.Contains(err.Error(), canary) {
			t.Errorf("%s: Reencrypt %v", name, err)
		}
	}
}

// Prova da segunda leva: DecryptValue chamada direto com um valor que não
// está cifrado não repete o valor no erro.
func TestDecryptValueErrorWithoutValue(t *testing.T) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	const canary = "EGCAN-decrypt-direto-7f3a"
	_, err = DecryptValue(canary, id)
	if err == nil {
		t.Fatal("valor sem cifra aceito")
	}
	if strings.Contains(err.Error(), canary) {
		t.Fatalf("o erro repete o valor: %v", err)
	}
}
