package cli

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// jargon são termos internos que não devem chegar ao usuário (doc 06 §4):
// códigos da spec e vocabulário substituído pelo glossário.
var jargon = regexp.MustCompile(`\b[XSGRT][0-9]+\b|spike|recifr|dispositivo|heurística|(?i:(?:^|[^/\w.-])home(?:[^/\w.-]|$))`)

// jargonAllowed are literals that name what left on purpose: the command
// `home` still accepted from old shortcuts, and the message that says it is
// gone (doc 06 §39.1).
var jargonAllowed = map[string]bool{
	"home": true,
	"erro: o comando envguard home não existe mais; use envguard app (ou só envguard)": true,
}

// TestNoJargonInUserText confere as mensagens da CLI (literais de string em
// código que não é de teste) e as páginas que o usuário vê.
func TestNoJargonInUserText(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if m := jargon.FindString(s); m != "" && !jargonAllowed[s] {
				t.Errorf("%s: mensagem com %q: %q", fset.Position(lit.Pos()), m, s)
			}
			return true
		})
	}
	pages := []string{
		"../homepage/homepage.html",
		"../release/approve.html",
		"../setup/setup.html",
		"../editor/editor.html",
		"../export/export.html",
		"../logpage/logpage.html",
	}
	for _, p := range pages {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if m := jargon.FindString(line); m != "" {
				t.Errorf("%s:%d: texto com %q", p, i+1, m)
			}
		}
	}
}

func TestReadErr(t *testing.T) {
	missing := readErr(".env.enc", fs.ErrNotExist)
	if !strings.Contains(missing, "não existe") || !strings.Contains(missing, "no EnvGuard: envguard") {
		t.Errorf("arquivo cifrado ausente: %q", missing)
	}
	if got := readErr(".env", fs.ErrNotExist); strings.Contains(got, "na home") {
		t.Errorf(".env ausente não deveria apontar o cofre: %q", got)
	}
	if got := readErr("x", fs.ErrPermission); !strings.Contains(got, "sem permissão") {
		t.Errorf("permissão: %q", got)
	}
	if got := readErr("x", errors.New("boom")); !strings.Contains(got, "não foi possível ler x") {
		t.Errorf("outro erro: %q", got)
	}
}
