package logpage

import (
	"testing"

	"github.com/americofreitasjr/envguard/internal/audit"
)

// B7 do manual e achado 12 da quarta rodada de QA: o intervalo lê bem com
// qualquer valor, listas e objetos não aparecem em JSON e o lugar no cofre
// sai pelo projeto.
func TestQA4Summaries(t *testing.T) {
	s := &Server{Summary: func(audit.Event) string { return "reautenticar depois de a cada pedido" }}
	if rw := s.row(audit.Event{Type: "config", Fields: map[string]any{"reauth_window_sec": float64(0)}}); rw.Summary != "novo código a cada pedido" {
		t.Errorf("0: %q", rw.Summary)
	}
	if rw := s.row(audit.Event{Type: "config", Fields: map[string]any{"reauth_window_sec": float64(300)}}); rw.Summary != "sem novo código por 5 minutos" {
		t.Errorf("300: %q", rw.Summary)
	}
	s.Summary = func(audit.Event) string { return "editar · local/loja-api/.env.enc" }
	if rw := s.row(audit.Event{Type: "requested"}); rw.Summary != "editar · loja-api · .env.enc" {
		t.Errorf("lugar no cofre: %q", rw.Summary)
	}
	for in, want := range map[string]any{
		"a, b":            []any{"a", "b"},
		"x, y":            []string{"x", "y"},
		"3":               float64(3),
		"pasta: /p; x: 1": map[string]any{"folder": "/p", "x": float64(1)},
	} {
		if got := fieldValue(want); got != in {
			t.Errorf("fieldValue(%v) = %q, quero %q", want, got, in)
		}
	}
}
