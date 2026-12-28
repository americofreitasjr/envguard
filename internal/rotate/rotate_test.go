package rotate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// T337 (doc 06 §57): the new value keeps the size and the characters of the
// old one when that is strong; only the password of an address changes; what
// EnvGuard cannot make is refused, never guessed.
func TestT337Shape(t *testing.T) {
	hex64 := strings.Repeat("0a1b2c3d", 8)
	for _, c := range []struct{ name, old, want string }{
		{"hex", hex64, `^[0-9a-f]{64}$`},
		{"HEX", strings.ToUpper(hex64), `^[0-9A-F]{64}$`},
		{"uuid", "6f1c1d0e-8a57-4f7e-9b1a-0c2d3e4f5a6b", `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`},
		{"base64", "RUdDQU4tNTctYmFzZTY0LWNhbmFyaW8tMDE=", `^[A-Za-z0-9+/]{35}=$`},
		{"prefixo", "sk_test_EGCAN57abcdefghijklmnop0123", `^[A-Za-z0-9_]{35}$`},
		{"curta", "senha1", `^[A-Za-z0-9]{32}$`},
		{"números", "123456789012", `^[A-Za-z0-9]{32}$`},
		{"vazia", "", `^[A-Za-z0-9]{32}$`},
		{"endereço", "postgres://loja:EGCAN57pw@db.exemplo:5432/loja?sslmode=require", `^postgres://loja:[A-Za-z0-9]{32}@db\.exemplo:5432/loja\?sslmode=require$`},
	} {
		seen := map[string]bool{c.old: true}
		for range 50 {
			v, err := Generate(c.old)
			if err != nil || !regexp.MustCompile(c.want).MatchString(v) {
				t.Fatalf("%s: %q %v", c.name, v, err)
			}
			if seen[v] {
				t.Fatalf("%s: repetiu", c.name)
			}
			seen[v] = true
		}
	}
	for _, old := range []string{"https://api.exemplo/v1", "duas palavras", "-----BEGIN X-----\nEGCAN\n", `{"a":1}`, strings.Repeat("a1B2", 200)} {
		if v, err := Generate(old); err == nil {
			t.Errorf("gerou %q no lugar de %q", v, old)
		}
	}
	for old, want := range map[string]string{
		"EGCAN57-abcdefgh-wxyz": "••••wxyz", "curta": "••••", "": "vazia", "a\nb\nc\nd\ne\nf\ng\nh\ni\nj": "••••",
		"postgres://u:EGCAN57-abcdefgh-9876@h/db": "••••9876", "postgres://u:curta@h/db-bem-comprido": "••••",
	} {
		if got := Tail(old); got != want {
			t.Errorf("Tail(%q) = %q", old, got)
		}
	}
}

// T336 and T339: one line for the same name and value, and what was decided
// survives a new opening, also when a change stopped in the middle.
func TestT336Update(t *testing.T) {
	p := &Plan{}
	p.Update([]Var{{"a", "K", "1"}, {"b", "K", "1"}, {"c", "K", "2"}, {"a", "OUTRA", "1"}})
	if len(p.Items) != 3 || len(p.Items[0].Files) != 2 {
		t.Fatalf("linhas: %+v", p.Items)
	}
	k := p.Items[0]
	k.Choice, k.New = Gerar, "novo"
	// Stopped in the middle: a has the new one, b the old one.
	half := p.Update([]Var{{"a", "K", "novo"}, {"b", "K", "1"}, {"c", "K", "2"}, {"a", "OUTRA", "1"}})
	if len(half) != 1 || half[0] != k || k.Done || k.New != "novo" {
		t.Fatalf("no meio: %+v %+v", half, k)
	}
	// All changed, but the plan was not saved after it.
	if half := p.Update([]Var{{"a", "K", "novo"}, {"b", "K", "novo"}, {"c", "K", "2"}, {"a", "OUTRA", "1"}}); len(half) != 0 || !k.Done {
		t.Fatal("trocada em todos os lugares e não marcada")
	}
	// b changed outside: a line of its own, not decided as done, with the
	// new value kept; a variable that is gone leaves.
	p.Update([]Var{{"a", "K", "novo"}, {"b", "K", "fora"}, {"c", "K", "2"}})
	if len(p.Items) != 3 {
		t.Fatalf("linhas: %d", len(p.Items))
	}
	last := p.Items[2]
	if last.Old != "fora" || last.Done || last.New != "novo" || len(k.Files) != 1 || !k.Done {
		t.Fatalf("mudada fora: %+v / %+v", last, k)
	}
}

type lab struct {
	t        *testing.T
	s        *Session
	u        string
	c        *http.Client
	csrf     string
	applied  []string
	applyErr error
	saveErr  error
	saved    int
	finished string
	done     <-chan error
}

func open(t *testing.T, p *Plan, edit func(*Session)) *lab {
	t.Helper()
	l := &lab{t: t}
	l.s = &Session{Plan: p, Back: "http://127.0.0.1:1/h/x",
		Where: func(f string) (string, string) { a, b, _ := strings.Cut(f, "/"); return a, b },
		Heirs: func(f string) []string {
			if f == "comuns/dev" {
				return []string{"loja-api · dev"}
			}
			return nil
		},
		Save:  func(*Plan) error { l.saved++; return l.saveErr },
		Apply: func(it *Item, to string) error { l.applied = append(l.applied, to); return l.applyErr },
		Finish: func(c Counts, left []string) error {
			l.finished = fmt.Sprint(c.Changed, c.Kept, left)
			return nil
		}}
	if edit != nil {
		edit(l.s)
	}
	mux := http.NewServeMux()
	ctx, cancel := context.WithCancel(context.Background())
	path, done, err := l.s.Continue(ctx, nil, func(pt string, h http.HandlerFunc) { mux.HandleFunc("/r"+pt, h) }, "/r")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(func() { cancel(); srv.Close() })
	l.u, l.c, l.done = srv.URL+path, srv.Client(), done
	l.csrf = regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(l.get(""))[1]
	return l
}

func (l *lab) get(q string) string {
	l.t.Helper()
	r, err := l.c.Get(l.u + q)
	if err != nil {
		l.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

func (l *lab) post(path string, n int, kv ...string) (int, string) {
	l.t.Helper()
	f := url.Values{"csrf": {l.csrf}}
	if n >= 0 {
		f.Set("n", fmt.Sprint(n))
		f.Set("chave", l.s.Plan.Items[n].Key)
	}
	for i := 0; i < len(kv); i += 2 {
		f.Set(kv[i], kv[i+1])
	}
	r, err := l.c.PostForm(l.u+path, f)
	if err != nil {
		l.t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

const (
	oldA = "EGCAN57-antiga-A-aaaaaaaaaaaaaaaaaaaaaaaaaaa1111"
	oldB = "EGCAN57-antiga-B-bbbbbbbbbbbbbbbbbbbbbbbbbbb2222"
)

func plan() *Plan {
	p := &Plan{}
	p.Update([]Var{{"loja-api/dev", "JWT_SECRET", oldA}, {"loja-api/prd", "JWT_SECRET", oldA}, {"comuns/dev", "STRIPE_KEY", oldB}, {"loja-api/dev", "PORT", "48213"}})
	return p
}

// T338, T340 and T341: nothing changes before the box; the box needs a
// decision; values only in the opened line; Concluir needs every box and the
// general one, on the server too.
func TestT338DecideAndMark(t *testing.T) {
	l := open(t, plan(), nil)
	must := func(b string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(b, w) {
				t.Errorf("falta %q", w)
			}
		}
	}
	b := l.get("")
	must(b, "JWT_SECRET", "loja-api, dev e prd", "••••1111", "1 ambiente herda", "0 de 3 conferidas", "PORT")
	if strings.Contains(b, oldA) || strings.Contains(b, "48213") {
		t.Fatal("a lista mostra um valor")
	}
	if b := l.get("?ver=0"); !strings.Contains(b, oldA) || strings.Contains(b, oldB) {
		t.Fatal("Ver mostra só a linha aberta")
	}
	if _, b := l.post("/marcar", 0); !strings.Contains(b, "Escolha Gerar") || len(l.applied) != 0 {
		t.Fatal("marcou sem decisão")
	}
	_, b = l.post("/escolher", 0, "acao", "gerar")
	it := l.s.Plan.Items[0]
	if it.New == "" || len(l.applied) != 0 || it.Done || l.saved != 1 {
		t.Fatal("Gerar guarda e não muda os projetos")
	}
	must(b, it.New, oldA, "Só apague a antiga")
	// Colar without the value does not release the box.
	l.post("/escolher", 1, "acao", "colar")
	if _, b := l.post("/marcar", 1); !strings.Contains(b, "Cole a chave nova e clique em Guardar") {
		t.Error("marcou sem colar")
	}
	if _, b := l.post("/guardar", 1, "valor", oldB); !strings.Contains(b, "igual à antiga") {
		t.Error("aceitou a mesma")
	}
	if _, b := l.post("/guardar", 1, "valor", "  "); !strings.Contains(b, "Cole a chave nova.") {
		t.Error("aceitou vazia")
	}
	l.post("/guardar", 1, "valor", " EGCAN57-nova-do-servico ")
	if l.s.Plan.Items[1].New != "EGCAN57-nova-do-servico" {
		t.Error("não guardou")
	}
	// A failure while writing marks nothing.
	l.applyErr = errors.New("não foi possível gravar; nada mudou")
	if _, b := l.post("/marcar", 0); !strings.Contains(b, "Não foi possível gravar") || it.Done {
		t.Fatal("marcou com a troca que falhou")
	}
	l.applyErr = nil
	l.post("/marcar", 0)
	if !it.Done || l.applied[len(l.applied)-1] != it.New {
		t.Fatal("a caixa não trocou")
	}
	if _, b := l.post("/escolher", 0, "acao", "gerar"); !strings.Contains(b, "já foi marcada") {
		t.Error("mudou a decisão de uma marcada")
	}
	keep := it.New
	if _, b := l.post("/voltar", 0); !strings.Contains(b, "voltou à antiga") || it.Done || it.New != keep || l.applied[len(l.applied)-1] != oldA {
		t.Fatal("Voltar à antiga")
	}
	l.post("/marcar", 0)
	l.post("/marcar", 1)
	if _, b := l.post("/concluir", -1, "geral", "1"); !strings.Contains(b, "Ainda faltam chaves") || l.finished != "" {
		t.Fatal("concluiu com uma sem marcar")
	}
	if b := l.get("?pagina=conferir"); strings.Contains(b, "Confira tudo") {
		t.Error("abriu a conferência antes da hora")
	}
	if b := l.get("?pagina=encerrar"); !strings.Contains(b, "PORT") || strings.Contains(b, "JWT_SECRET") {
		t.Error("Encerrar lista o que falta")
	}
	l.post("/escolher", 2, "acao", "manter")
	_, b = l.post("/marcar", 2)
	must(b, "Confira tudo", "2 trocadas e 1 mantida")
	if strings.Index(b, "PORT") > strings.Index(b, "JWT_SECRET") {
		t.Error("as mantidas vêm primeiro")
	}
	if _, b := l.post("/concluir", -1); !strings.Contains(b, "Marque Conferi todas") || l.finished != "" {
		t.Fatal("concluiu sem a conferência geral")
	}
	_, b = l.post("/concluir", -1, "geral", "1")
	must(b, "Roteiro concluído", "2 chaves trocadas e 1 mantida.", "http://127.0.0.1:1/h/x")
	if err := <-l.done; err != nil || l.finished != "2 1 []" {
		t.Fatalf("%v %q", err, l.finished)
	}
	if b := l.get(""); !strings.Contains(b, "O roteiro fechou") || strings.Contains(b, "JWT_SECRET") {
		t.Error("a página continuou aberta")
	}
}

// T339: a value that could not be kept is never shown, and the page that
// closes by itself keeps the plan.
func TestT339NothingLost(t *testing.T) {
	l := open(t, plan(), nil)
	l.saveErr = errors.New("não foi possível guardar o roteiro")
	_, b := l.post("/escolher", 0, "acao", "gerar")
	if it := l.s.Plan.Items[0]; it.New != "" || it.Choice != "" || !strings.Contains(b, "Não foi possível guardar") {
		t.Fatal("mostrou uma nova que não foi guardada")
	}
	l.saveErr = nil
	if _, b := l.post("/depois", -1); !strings.Contains(b, "Roteiro guardado") {
		t.Error("Continuar depois")
	}
	if err := <-l.done; !errors.Is(err, ErrPaused) || l.finished != "" {
		t.Fatal(err)
	}
	l = open(t, plan(), func(s *Session) { s.Idle = 50 * time.Millisecond })
	if err := <-l.done; !errors.Is(err, ErrPaused) {
		t.Fatal(err)
	}
	if _, b := l.post("/escolher", 0, "acao", "gerar"); !strings.Contains(b, "O roteiro fechou") || l.saved != 0 {
		t.Error("aceitou depois de fechada")
	}
	l = open(t, plan(), nil)
	if _, b := l.post("/encerrar", -1); !strings.Contains(b, "3 ficaram sem conferir") || l.finished != "0 0 [JWT_SECRET STRIPE_KEY PORT]" {
		t.Errorf("Encerrar: %q", l.finished)
	}
}

// T340: requests without the token, of another method or for another line are
// refused.
func TestT340Refused(t *testing.T) {
	l := open(t, plan(), nil)
	csrf := l.csrf
	l.csrf = "errado"
	for _, p := range []string{"/escolher", "/guardar", "/marcar", "/voltar", "/concluir", "/encerrar", "/depois"} {
		if code, _ := l.post(p, 0, "acao", "gerar", "geral", "1"); code != http.StatusForbidden {
			t.Errorf("%s: %d", p, code)
		}
		if r, _ := l.c.Get(l.u + p); r.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d", p, r.StatusCode)
		}
	}
	l.csrf = csrf
	if code, _ := l.post("/escolher", 0, "acao", "gerar", "chave", "OUTRA"); code != http.StatusBadRequest {
		t.Error("outra linha")
	}
	if code, _ := l.post("/escolher", 0, "acao", "gerar", "n", "9"); code != http.StatusBadRequest {
		t.Error("linha que não existe")
	}
	r, _ := l.c.Get(l.u)
	if h := r.Header; h.Get("Content-Security-Policy") != CSP || h.Get("Cache-Control") != "no-store" {
		t.Error("cabeçalhos")
	}
	if l.saved+len(l.applied) != 0 {
		t.Error("algo mudou")
	}
}

// With EG_TELAS, writes the screens for the manual.
func TestScreens(t *testing.T) {
	d := os.Getenv("EG_TELAS")
	if d == "" {
		t.Skip("sem EG_TELAS")
	}
	p := &Plan{}
	p.Update([]Var{
		{"loja-api/dev", "JWT_SECRET", "9f2c4a7be1d05836c7a94e12bd60f3589f2c4a7be1d05836c7a94e12bd60a1c4"}, {"loja-api/prd", "JWT_SECRET", "9f2c4a7be1d05836c7a94e12bd60f3589f2c4a7be1d05836c7a94e12bd60a1c4"},
		{"loja-api/prd", "DATABASE_URL", "postgres://loja:EXEMPLO-senha-antiga-7Qx2@db.exemplo:5432/loja"},
		{"comuns/dev", "STRIPE_KEY", "sk_test_EXEMPLOantiga00000000000009Kd"},
		{"loja-api/dev", "PORT", "3000"}, {"loja-api/dev", "LOG_LEVEL", "debug"},
		{"painel-web/dev", "SMTP_PASSWORD", "EXEMPLO-smtp-antiga-44Zt"},
	})
	l := open(t, p, nil)
	shot := func(name, q string) {
		if err := os.WriteFile(filepath.Join(d, name+".html"), []byte(l.get(q)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l.post("/escolher", 1, "acao", "gerar")
	l.post("/marcar", 1)
	l.post("/escolher", 3, "acao", "manter")
	l.post("/marcar", 3)
	l.post("/escolher", 2, "acao", "colar")
	l.post("/escolher", 0, "acao", "gerar")
	shot("57-roteiro", "?ver=0")
	shot("57-encerrar", "?pagina=encerrar")
	l.post("/marcar", 0)
	l.post("/guardar", 2, "valor", "sk_test_EXEMPLOnova000000000000005Rm")
	l.post("/marcar", 2)
	l.post("/escolher", 4, "acao", "manter")
	l.post("/marcar", 4)
	l.post("/escolher", 5, "acao", "gerar")
	l.post("/marcar", 5)
	shot("57-conferir", "?pagina=conferir")
}
