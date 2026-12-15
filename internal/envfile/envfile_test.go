package envfile

import (
	"bytes"
	"strings"
	"testing"

	"filippo.io/age"
)

func testIdentities(t *testing.T) ([]*age.X25519Identity, []age.Recipient) {
	t.Helper()
	id1, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	id2, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return []*age.X25519Identity{id1, id2}, []age.Recipient{id1.Recipient(), id2.Recipient()}
}

// T27: values survive a full round trip and never appear in the encrypted output.
func TestRoundTripEncryptDecrypt(t *testing.T) {
	ids, recips := testIdentities(t)
	plainData := []byte(
		"ENVGUARD_CANARY_ONE=canary-alpha-7f3a9c\n" +
			"# comment\n" +
			"ENVGUARD_CANARY_TWO=\"canary-line1\ncanary-line2\"\n" +
			"ENVGUARD_CANARY_QUOTE='canary#not-comment'\n" +
			"ESCAPED=\"canary \\\"q\\\" tab\\tend\"\n" +
			"export EXPORTED=canary-exported-value\n" +
			"EMPTY=\n" +
			"UNICODE=canary-acentuação🔥\n" +
			"PLAIN_SPACE=canary hello world # inline comment\n")

	plain, err := ParsePlain(plainData)
	if err != nil {
		t.Fatal(err)
	}
	original := map[string]string{}
	for _, l := range plain.Vars() {
		original[l.Key] = l.Value
	}
	if original["PLAIN_SPACE"] != "canary hello world" {
		t.Fatalf("inline comment not stripped: %q", original["PLAIN_SPACE"])
	}
	if original["ESCAPED"] != "canary \"q\" tab\tend" {
		t.Fatalf("escapes not decoded: %q", original["ESCAPED"])
	}

	if err := plain.EncryptAll(recips); err != nil {
		t.Fatal(err)
	}
	plain.Recipients = []string{ids[0].Recipient().String(), ids[1].Recipient().String()}
	encBytes := plain.MarshalEnc()
	for k, v := range original {
		if v != "" && bytes.Contains(encBytes, []byte(v)) {
			t.Fatalf("encrypted output contains the plaintext value of %s", k)
		}
	}

	enc, err := ParseEnc(encBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(enc.Recipients) != 2 {
		t.Fatalf("recipients = %d, want 2", len(enc.Recipients))
	}
	if !bytes.Equal(enc.MarshalEnc(), encBytes) {
		t.Fatal("parse/marshal of .env.enc is not stable")
	}
	for _, id := range ids {
		kvs, err := enc.DecryptAll(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(kvs) != len(original) {
			t.Fatalf("got %d vars, want %d", len(kvs), len(original))
		}
		for _, kv := range kvs {
			if original[kv.Key] != kv.Value {
				t.Fatalf("value mismatch for %s", kv.Key)
			}
		}
	}
}

func TestPlainKeysDetectsUnencryptedLine(t *testing.T) {
	f := &File{Recipients: []string{"age1dummy"}}
	f.Lines = append(f.Lines, Line{IsVar: true, Key: "SECRET", Value: Prefix + "x", Encrypted: true})
	if keys := f.PlainKeys(); len(keys) != 0 {
		t.Fatalf("PlainKeys initially = %v", keys)
	}
	f.Lines = append(f.Lines, Line{IsVar: true, Key: "PLAIN_LEAK", Value: "leaked"})
	keys := f.PlainKeys()
	if len(keys) != 1 || keys[0] != "PLAIN_LEAK" {
		t.Fatalf("PlainKeys = %v, want [PLAIN_LEAK]", keys)
	}

	parsed, err := ParseEnc(append(f.MarshalEnc(), []byte("NEW_ONE=plain-text\n")...))
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.PlainKeys(); len(got) != 2 {
		t.Fatalf("PlainKeys after parse = %v", got)
	}
}

func TestMergePlainAddReplace(t *testing.T) {
	ids, recips := testIdentities(t)
	encVal, err := EncryptValue("old", recips)
	if err != nil {
		t.Fatal(err)
	}
	f := &File{
		Recipients: []string{ids[0].Recipient().String()},
		Lines:      []Line{{IsVar: true, Key: "K1", Value: encVal, Encrypted: true, Export: true}},
	}
	plain, err := ParsePlain([]byte("K1=new\nK2=second\n"))
	if err != nil {
		t.Fatal(err)
	}
	added, replaced, err := f.MergePlain(plain, recips)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0] != "K2" || len(replaced) != 1 || replaced[0] != "K1" {
		t.Fatalf("added=%v replaced=%v", added, replaced)
	}
	kvs, err := f.DecryptAll(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range kvs {
		got[kv.Key] = kv.Value
	}
	if got["K1"] != "new" || got["K2"] != "second" {
		t.Fatalf("after merge got %v", got)
	}
	if !f.Vars()[0].Export {
		t.Fatal("replacement did not preserve export flag")
	}
}

func TestReencryptNewIdentityWorksOldFails(t *testing.T) {
	idOld, _ := age.GenerateX25519Identity()
	idNew, _ := age.GenerateX25519Identity()
	encVal, err := EncryptValue("secret", []age.Recipient{idOld.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	f := &File{
		Recipients: []string{idOld.Recipient().String()},
		Lines:      []Line{{IsVar: true, Key: "TOKEN", Value: encVal, Encrypted: true}},
	}
	if err := f.Reencrypt(idOld, []string{idNew.Recipient().String()}); err != nil {
		t.Fatal(err)
	}
	if _, err := DecryptValue(f.Vars()[0].Value, idOld); err == nil {
		t.Fatal("old identity should fail after reencrypt")
	}
	plain, err := DecryptValue(f.Vars()[0].Value, idNew)
	if err != nil || plain != "secret" {
		t.Fatalf("plain=%q err=%v", plain, err)
	}
	if f.Recipients[0] != idNew.Recipient().String() {
		t.Fatal("recipients not updated")
	}
}

func TestParseEncRejectsMissingHeader(t *testing.T) {
	if _, err := ParseEnc([]byte("KEY=value\n")); err == nil {
		t.Fatal("expected error for missing header")
	}
}

func TestInvalidKeyErrorDoesNotContainValue(t *testing.T) {
	_, err := ParsePlain([]byte("GOOD=x\nBAD KEY=canary-secret-value\n"))
	if err == nil {
		t.Fatal("expected error for invalid key")
	}
	if strings.Contains(err.Error(), "canary-secret-value") {
		t.Fatalf("error leaks value: %v", err)
	}
}
