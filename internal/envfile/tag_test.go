package envfile

import (
	"strings"
	"testing"
)

// T69: tag suggested by the name, normalized, invalid tags refused.
func TestTagSuggestAndNormalize(t *testing.T) {
	for name, want := range map[string]string{
		"dev.env": "dev", ".env.production": "prd", "api-staging.env": "hml", ".env.test": "test",
		"homologacao.env": "hml", "local.env": "local", ".env": "", "api.env": "", "devops.env": "",
	} {
		if got := SuggestTag(name); got != want {
			t.Errorf("SuggestTag(%q) = %q, want %q", name, got, want)
		}
	}
	if got, err := NormalizeTag(" Cliente_X-2 "); err != nil || got != "cliente_x-2" {
		t.Fatalf("NormalizeTag = %q, %v", got, err)
	}
	for _, bad := range []string{"a b", "produção", "dev.1", strings.Repeat("a", 33), "dev/x"} {
		if _, err := NormalizeTag(bad); err == nil {
			t.Errorf("NormalizeTag(%q) aceitou", bad)
		}
	}
}

// The tag line survives a round trip and older readers see a comment.
func TestTagLine(t *testing.T) {
	data := []byte(HeaderMagic + "\n" + HeaderRecipients + " age1x\n# comentário\nA=" + Prefix + "abc\n")
	f, err := ParseEnc(data)
	if err != nil {
		t.Fatal(err)
	}
	if f.Tag() != "" {
		t.Fatal("tag inesperada")
	}
	f.SetTag("dev")
	out := f.MarshalEnc()
	if !strings.Contains(string(out), "age1x\n# envguard:tag dev\n# comentário\n") {
		t.Fatalf("linha da tag fora do lugar:\n%s", out)
	}
	g, err := ParseEnc(out)
	if err != nil || g.Tag() != "dev" || len(g.Vars()) != 1 {
		t.Fatalf("releitura: tag %q, %v", g.Tag(), err)
	}
	g.SetTag("prd")
	g.SetTag("hml")
	if strings.Count(string(g.MarshalEnc()), HeaderTag) != 1 || g.Tag() != "hml" {
		t.Fatal("troca de tag duplicou a linha")
	}
	g.SetTag("")
	if strings.Contains(string(g.MarshalEnc()), HeaderTag) {
		t.Fatal("tag não removida")
	}
	if !IsEnc(out) || IsEnc([]byte("A=1\n")) || !IsEnc([]byte("\n\n"+HeaderMagic+"\n")) {
		t.Fatal("IsEnc")
	}
}
