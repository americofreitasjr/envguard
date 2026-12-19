package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/testinv"
)

// Invariantes que valem para todo teste que cria um App com newTestApp: ao fim
// do teste, (1) a cadeia de hashes da auditoria confere e (2) nenhum valor
// canário de segredo aparece no que a CLI escreveu (stdout/stderr), na
// auditoria ou nos arquivos que sobraram nas pastas temporárias do teste
// (CLAUDE.md: nenhum segredo em saída, log, auditoria ou arquivo temporário).
//
// As respostas HTTP (página de aprovação, editor, home) são conferidas pelo
// testinv.Main no TestMain.
//
// Valores canário seguem os padrões de testinv.Canary; os testes usam só
// valores fictícios que casam com eles.
var canaryRe = testinv.Canary

// invariantOpts são as exceções declaradas por um teste, sempre com o motivo.
type invariantOpts struct {
	brokenAudit bool            // o teste corrompe a auditoria de propósito
	plainFiles  map[string]bool // arquivos que o próprio teste escreveu com valores
	plainOut    bool            // o teste pede a saída em texto puro (ex.: o filho do run)
}

var (
	invMu   sync.Mutex
	invOpts = map[testing.TB]*invariantOpts{}
)

func optsFor(t testing.TB) *invariantOpts {
	invMu.Lock()
	defer invMu.Unlock()
	o := invOpts[t]
	if o == nil {
		o = &invariantOpts{plainFiles: map[string]bool{}}
		invOpts[t] = o
		t.Cleanup(func() {
			invMu.Lock()
			delete(invOpts, t)
			invMu.Unlock()
		})
	}
	return o
}

// allowBrokenAudit dispensa a verificação da cadeia para um teste que
// adultera a auditoria de propósito.
func allowBrokenAudit(t testing.TB) { optsFor(t).brokenAudit = true }

// allowPlainOutput dispensa a busca de canários na saída da CLI (só para
// testes em que a saída em texto puro é o comportamento pedido).
func allowPlainOutput(t testing.TB) { optsFor(t).plainOut = true }

// registerInvariants roda as verificações no fim do teste. Registrado depois
// do primeiro t.TempDir, roda antes da remoção das pastas temporárias.
func registerInvariants(t *testing.T, app *App, out *bytes.Buffer, roots ...string) {
	t.Helper()
	o := optsFor(t)
	t.Cleanup(func() {
		if t.Skipped() {
			return
		}
		for _, e := range invariantErrors(app.AuditPath, out, o, roots...) {
			t.Errorf("invariante: %s", e)
		}
	})
}

// invariantErrors devolve as violações encontradas, uma por linha.
func invariantErrors(auditPath string, out *bytes.Buffer, o *invariantOpts, roots ...string) []string {
	var errs []string
	if auditPath != "" && !o.brokenAudit {
		if _, err := audit.Verify(auditPath); err != nil {
			errs = append(errs, fmt.Sprintf("cadeia da auditoria quebrada: %v", err))
		}
	}
	if !o.plainOut && out != nil {
		if m := canaryRe.FindString(out.String()); m != "" {
			errs = append(errs, fmt.Sprintf("valor canário %q apareceu na saída da CLI", m))
		}
	}
	if auditPath != "" {
		if data, err := os.ReadFile(auditPath); err == nil {
			if m := canaryRe.Find(data); m != nil {
				errs = append(errs, fmt.Sprintf("valor canário %q apareceu na auditoria", m))
			}
		}
	}
	seen := map[string]bool{}
	for _, r := range roots {
		if r == "" || seen[r] {
			continue
		}
		seen[r] = true
		errs = append(errs, testinv.ScanFiles(r, o.plainFiles)...)
	}
	return errs
}

// Os próprios invariantes pegam o que prometem: cadeia adulterada, canário
// na saída, na auditoria e num arquivo que sobrou.
func TestInvariantsDetectViolations(t *testing.T) {
	dir := t.TempDir()
	auditPath := filepath.Join(dir, "audit.jsonl")
	log := audit.Open(auditPath)
	if err := log.Append("requested", "r1", map[string]any{"op": "run"}); err != nil {
		t.Fatal(err)
	}
	o := &invariantOpts{plainFiles: map[string]bool{}}
	if errs := invariantErrors(auditPath, &bytes.Buffer{}, o, dir); len(errs) != 0 {
		t.Fatalf("cenário limpo acusou: %v", errs)
	}

	data, _ := os.ReadFile(auditPath)
	_ = os.WriteFile(auditPath, bytes.Replace(data, []byte(`"run"`), []byte(`"edit"`), 1), 0o600)
	var out bytes.Buffer
	out.WriteString("valor: ENVGUARD_CANARY_inv_1\n")
	_ = os.WriteFile(filepath.Join(dir, "rascunho.tmp"), []byte("X=FICTICIO_canario_inv\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("X=ENVGUARD_CANARY_entrada\n"), 0o600)
	errs := strings.Join(invariantErrors(auditPath, &out, o, dir), "\n")
	for _, want := range []string{"cadeia da auditoria quebrada", "saída da CLI", "rascunho.tmp"} {
		if !strings.Contains(errs, want) {
			t.Errorf("violação %q não detectada: %s", want, errs)
		}
	}
	if strings.Contains(errs, "entrada") {
		t.Errorf(".env de entrada do teste não deveria contar: %s", errs)
	}

	_ = log.Append("x", "", map[string]any{"v": "EGCAN-inv-2"})
	if !strings.Contains(strings.Join(invariantErrors(auditPath, nil, o), "\n"), "na auditoria") {
		t.Error("canário na auditoria não detectado")
	}
}

func TestCanaryPatterns(t *testing.T) {
	for _, s := range []string{"ENVGUARD_CANARY_123", "EGCAN-abc-1", "FICTICIO_canario_x"} {
		if !canaryRe.MatchString(s) {
			t.Errorf("%q deveria ser reconhecido como canário", s)
		}
	}
	for _, s := range []string{"envguard:v1:abc", "SECRET", "canary"} {
		if canaryRe.MatchString(s) {
			t.Errorf("%q não é canário", s)
		}
	}
	for name, want := range map[string]bool{".env": true, ".env.local": true, ".env.enc": false, ".env.prod.enc": false, "env": false} {
		if testinv.IsPlainEnvName(name) != want {
			t.Errorf("isPlainEnvName(%q) = %v", name, !want)
		}
	}
}
