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

// oldWords are the names the actions of Projetos had before doc 06 §53: one
// thing has one name in every screen and message. "tag" is the environment;
// git tags and field names are not words for the user.
var oldWords = regexp.MustCompile(`\b([Aa]|uma|esta|essa|outra|sem|da|pela|mesma) tag\b|\[tag\]|<tag>|&lt;tag&gt;|Trocar tag|A organizar|Ligar a um projeto|Ligar todas|Exportar|[Ee]xportação|Usar como padrão|Remover do cofre|Adicionar arquivo…|Projetos → (Proteger|Enviar)`)

// T314 (doc 06 §53): the old words are in no screen nor message.
func TestT314OldWordsGone(t *testing.T) {
	var files []string
	for _, dir := range []string{".", "../homepage", "../release", "../logpage", "../export", "../editor", "../envfile", "../notify", "../setup", "../vault", "../registry"} {
		for _, ext := range []string{"*.go", "*.html", "*.js"} {
			m, _ := filepath.Glob(filepath.Join(dir, ext))
			files = append(files, m...)
		}
	}
	js, _ := filepath.Glob("../webui/js/*.js")
	files = append(files, js...)
	if len(files) < 60 {
		t.Fatalf("só %d arquivos conferidos", len(files))
	}
	comment := regexp.MustCompile(`^\s*//|\{\{/\*`)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if comment.MatchString(line) {
				continue
			}
			if strings.HasSuffix(name, ".go") {
				line, _, _ = strings.Cut(line, " // ")
			}
			// The approval method keeps its own "Usar como padrão".
			if strings.HasSuffix(name, ".html") && !strings.Contains(line, "/padrao") {
				line = strings.ReplaceAll(line, "Usar como padrão", "")
			}
			if m := oldWords.FindString(line); m != "" {
				t.Errorf("%s:%d: palavra antiga %q", name, i+1, m)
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

// T243 (doc 06 §40.3): "app do celular" is only the EnvGuard app of the
// phone. The authenticator app is always "app autenticador", never "o app do
// seu celular" (the author opened the EnvGuard app to read the code of the
// setup, in the test of the rc.16).
func TestT243AuthenticatorIsNotThePhoneApp(t *testing.T) {
	bad := regexp.MustCompile(`(?i)app do seu celular|app do celular`)
	for _, p := range []string{
		"../homepage/homepage.html", "../release/approve.html", "../release/phone_pair.html",
		"../setup/setup.html", "../phone/web/index.html", "../../docs/manual/README.md",
	} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(strings.ToLower(line), "autenticador") && bad.MatchString(line) && !strings.Contains(line, "Não é o app do EnvGuard") && !strings.Contains(line, "não é o app do EnvGuard") {
				t.Errorf("%s:%d: o app autenticador chamado de app do celular: %s", p, i+1, strings.TrimSpace(line))
			}
		}
	}
}
