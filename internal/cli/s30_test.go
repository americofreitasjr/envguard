package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T175 (doc 06 §30.13): comando desconhecido diz só a frase e onde achar a
// ajuda, com código 2, sem imprimir a ajuda inteira.
func TestT175UnknownCommandIsShort(t *testing.T) {
	for _, args := range [][]string{{"nao-existe"}, {"help", "nao-existe"}} {
		a, out, errb := helpApp()
		if code := a.Main(args); code != 2 {
			t.Fatalf("%v: código %d, esperado 2", args, code)
		}
		got := errb.String()
		if !strings.Contains(got, "erro: comando desconhecido: nao-existe") || !strings.Contains(got, "Ajuda: envguard help") {
			t.Fatalf("%v: %q", args, got)
		}
		if strings.Count(strings.TrimSpace(got), "\n") != 1 || out.Len() != 0 {
			t.Fatalf("%v: imprimiu mais que duas linhas: %q / %q", args, got, out.String())
		}
	}
}

// T175 (doc 06 §30.13): init com qualquer erro do plano diz a frase no
// terminal, sai com 1 e não abre a home; um projeto só com arquivos de tag
// conta como protegido e o exemplo usa a tag real.
func TestT175InitPlanErrorsStayInTerminal(t *testing.T) {
	app, tmp := vaultProject(t, "git@github.com:voce/loja-api.git", "SECRET=EGCAN-t175-aa11\n")
	if err := os.Rename(filepath.Join(tmp, ".env"), filepath.Join(tmp, "prd.env")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, app, 0, "init", "--yes", "prd.env")
	app.OpenBrowser = func(u string) error { t.Errorf("abriu a home: %s", u); return nil }
	app.homeAfterSetup = func() int { t.Error("abriu a home"); return 0 }
	app.Getwd = func() (string, error) { return tmp, nil }
	out := outOf(app)
	out.Reset()
	mustRun(t, app, 1, "init")
	if s := out.String(); !strings.Contains(s, "erro: este projeto já está protegido (prd). Para usar: envguard run prd -- <comando>") {
		t.Fatalf("só tag: %q", s)
	}
	// The home's modal says the same, as a sentence.
	if _, err := app.protectPlan(tmp); err == nil || !strings.HasPrefix(err.Error(), "Este projeto já está protegido (prd)") {
		t.Fatalf("plano: %v", err)
	}

	// A .env that is not a .env: the sentence, code 1, no home.
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, ".env"), []byte("isto não é um env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.Getwd = func() (string, error) { return bad, nil }
	out.Reset()
	mustRun(t, app, 1, "init")
	if s := out.String(); !strings.Contains(s, "erro: o .env desta pasta não pôde ser lido como .env") {
		t.Fatalf(".env ilegível: %q", s)
	}
	// Nothing to protect: the sentence, code 1, no home.
	empty := t.TempDir()
	app.Getwd = func() (string, error) { return empty, nil }
	out.Reset()
	mustRun(t, app, 1, "init")
	if s := out.String(); !strings.Contains(s, "erro: não há .env nem .env.example nesta pasta") {
		t.Fatalf("pasta vazia: %q", s)
	}
}

// T170 (doc 06 §30.8): run fora de um projeto diz onde está o problema: na
// pasta pessoal, a da pasta pessoal; com .env sem proteção, a de proteger (sem
// ler o .env); só com o modelo, cita o modelo; o resto, a mensagem de hoje.
func TestT170RunOutsideProject(t *testing.T) {
	tmp := t.TempDir()
	app, out, _ := newTestApp(t, tmp)
	mustRun(t, app, 0, "setup", "--client-id", "c", "--client-secret", "s", "--email", "dev@example.com")
	app.Exec = func(argv, env []string) (int, error) { t.Error("rodou o comando"); return 0, nil }
	run := func(dir string) string {
		t.Helper()
		app.Getwd = func() (string, error) { return dir, nil }
		out.Reset()
		mustRun(t, app, 1, "run", "--", "node", "app.js")
		return out.String()
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if s := run(home); !strings.Contains(s, "erro: esta é a sua pasta pessoal, não a de um projeto. Entre na pasta do projeto: cd <pasta> && envguard run -- <comando>") {
		t.Fatalf("pasta pessoal: %q", s)
	}
	if s := run(string(filepath.Separator)); !strings.Contains(s, "pasta pessoal, não a de um projeto") {
		t.Fatalf("raiz: %q", s)
	}

	plain := t.TempDir()
	// Unreadable: the message comes from the file existing, never from its
	// contents (G3).
	if err := os.WriteFile(filepath.Join(plain, ".env"), []byte("PORTA=3000\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	if s := run(plain); !strings.Contains(s, "erro: o .env desta pasta ainda não está protegido. Proteja com envguard init (abre a home em Proteger) e rode de novo.") {
		t.Fatalf(".env: %q", s)
	}

	tpl := t.TempDir()
	if err := os.WriteFile(filepath.Join(tpl, ".env.example"), []byte("PORTA=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := run(tpl); !strings.Contains(s, "só tem o modelo .env.example") || !strings.Contains(s, "envguard init") {
		t.Fatalf("modelo: %q", s)
	}

	if s := run(t.TempDir()); !strings.Contains(s, ".env.enc não existe; crie com: envguard init") {
		t.Fatalf("resto: %q", s)
	}
}
