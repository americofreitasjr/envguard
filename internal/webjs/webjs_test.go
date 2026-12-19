package webjs

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strings"
	"testing"
)

// T113: one script, allowed by its hash; each file registers a behavior and
// none uses what doc 06 §25.3 forbids.
func TestScriptRules(t *testing.T) {
	sum := sha256.Sum256([]byte(string(Script())))
	if Source() != "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'" {
		t.Fatal("o hash não é o do script")
	}
	if !strings.Contains(CSP(), "script-src "+Source()+";") || strings.Contains(CSP(), "unsafe-inline';") && strings.Contains(CSP(), "script-src 'unsafe") {
		t.Fatalf("CSP: %s", CSP())
	}
	forbidden := regexp.MustCompile(`\beval\s*\(|new\s+Function|innerHTML|outerHTML|insertAdjacentHTML|document\.write|setAttribute\(\s*["']on|\.on[a-z]+\s*=|https?://|import\s*\(|fetch\s*\(`)
	files := Files()
	if len(files) < 2 {
		t.Fatal("faltam arquivos")
	}
	for name, src := range files {
		if m := forbidden.FindString(src); m != "" {
			t.Errorf("%s usa %q", name, m)
		}
		if !strings.HasSuffix(name, "00-nucleo.js") && !strings.Contains(src, `EG.comportamento("`) {
			t.Errorf("%s não registra um comportamento", name)
		}
	}
	if !strings.HasPrefix(string(Script()), "// Núcleo") {
		t.Error("o núcleo precisa vir primeiro")
	}
}
