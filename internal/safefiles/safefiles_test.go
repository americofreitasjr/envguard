package safefiles

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

const (
	idA = "aaaa1111aaaa1111"
	idB = "bbbb2222bbbb2222"
)

func sealed(t *testing.T, id string, m Meta, data []byte, k *age.X25519Identity) []byte {
	t.Helper()
	out, err := Seal(id, m, data, []string{k.Recipient().String()}, []age.Recipient{k.Recipient()})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// T392 (doc 06 §62): any content comes back as it was, the visible part says
// only name, size and date, and the content of one file does not pass for
// another's, nor a variable's for a file's.
func TestT392SealAndOpen(t *testing.T) {
	k, _ := age.GenerateX25519Identity()
	raw := make([]byte, 0, 3000)
	for i := range 3000 {
		raw = append(raw, byte(i*7)) // zeros, line breaks, invalid UTF-8
	}
	raw = append(raw, "EGCAN-392\r\n\n#x="...)
	data := sealed(t, idA, Meta{Name: "cert ação.pfx", Size: int64(len(raw)), Sent: "2026-12-28"}, raw, k)
	if bytes.Contains(data, []byte("EGCAN")) || !envfile.IsEnc(data) {
		t.Fatal("valor à vista, ou não é um arquivo protegido")
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Open(enc, idA, k); err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("voltou diferente: %v", err)
	}
	if _, err := Open(enc, idB, k); err == nil {
		t.Error("o conteúdo de um arquivo passou por outro")
	}
	other, _ := age.GenerateX25519Identity()
	if _, err := Open(enc, idA, other); err == nil {
		t.Error("abriu com outra chave")
	}
	kvs, _ := enc.DecryptAll(k)
	if len(kvs) != 1 || !IsSecret(kvs[0].Value) {
		t.Error("o valor não diz que é um arquivo seguro")
	}
	// Changing who opens it keeps the name and the content.
	if err := enc.Reencrypt(k, []string{other.Recipient().String()}); err != nil {
		t.Fatal(err)
	}
	enc, _ = envfile.ParseEnc(enc.MarshalEnc())
	if got, err := Open(enc, idA, other); err != nil || !bytes.Equal(got, raw) || metaOf(enc).Name != "cert ação.pfx" {
		t.Errorf("recifrado: %v, %+v", err, metaOf(enc))
	}
	enc, _ = envfile.ParseEnc(data)
	enc.Lines[1].Value, _ = envfile.EncryptValue("EGCAN-variavel", []age.Recipient{k.Recipient()})
	if _, err := Open(enc, idA, k); err == nil {
		t.Error("uma variável foi baixada como arquivo")
	}
	if _, err := Seal(idA, Meta{Name: "x"}, make([]byte, MaxSize+1), nil, nil); err != ErrTooBig {
		t.Errorf("acima do limite: %v", err)
	}
}

// T393: the header is read without the content, and what is written there by
// hand never leaves its place on the page or in the download.
func TestT393HeadAndNames(t *testing.T) {
	k, _ := age.GenerateX25519Identity()
	v := t.TempDir()
	_ = os.MkdirAll(filepath.Join(v, Dir), 0o700)
	put := func(id string, data []byte) {
		if err := os.WriteFile(filepath.Join(v, filepath.FromSlash(EncFile(id))), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(idA, sealed(t, idA, Meta{Name: "b.bin", Size: 5 << 20, Sent: "2026-12-28"}, bytes.Repeat([]byte{0}, 5<<20), k))
	b := sealed(t, idB, Meta{Name: "A.txt", Size: 2, Sent: "2026-12-28"}, []byte("oi"), k)
	b = bytes.Replace(b, []byte(`"A.txt"`), []byte(`"../..\u202e/A\"\n.txt"`), 1)
	b = bytes.Replace(b, []byte(`2026-12-28`), []byte(`hoje<b>`), 1)
	put(idB, b)
	put("cccc3333cccc3333", []byte("nada"))
	_ = os.WriteFile(filepath.Join(v, Dir, "outro.env.enc"), b, 0o600)
	list := List(v)
	if len(list) != 2 || list[0].Name != "A.txt" || list[0].Sent != "" || list[1].Name != "b.bin" || list[1].Size != 5<<20 || len(list[1].Recipients) != 1 {
		t.Fatalf("%+v", list)
	}
	for in, want := range map[string]string{
		`C:\pasta\a.pfx`: "a.pfx", "a\u202eb.txt": "ab.txt", "..": "", " . ": "", "": "", "nota.": "nota", ".env": ".env",
		strings.Repeat("ã", 200) + ".pfx": strings.Repeat("ã", 58) + ".pfx",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for rel, want := range map[string]string{EncFile(idA): idA, "seguros/x/" + idA + ".env.enc": "", "local/" + idA + ".env.enc": "", "seguros/../ssh/a.env.enc": ""} {
		if got := IDOf(rel); got != want {
			t.Errorf("%s: %q", rel, got)
		}
	}
	out, err := Rename(b, "novo nome.txt")
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := envfile.ParseEnc(out)
	if got, err := Open(enc, idB, k); err != nil || string(got) != "oi" || metaOf(enc).Name != "novo nome.txt" || strings.Count(string(out), metaLine) != 1 {
		t.Errorf("renomear: %v %q", err, metaOf(enc).Name)
	}
	if _, err := Rename(b, "///"); err == nil {
		t.Error("aceitou um nome vazio")
	}
	if _, err := Load(v, "../ssh"); err == nil {
		t.Error("abriu fora da pasta")
	}
}
