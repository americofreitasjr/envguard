package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// T433 (doc 06 §67): a project without files leaves the list without an
// approval, since no secret goes away; what was attached stays in the vault.
func TestT433RemoveEmptyProject(t *testing.T) {
	l := inheritSetup(t)
	app := l.app
	id, err := app.newProject("Vazio", "")
	if err != nil {
		t.Fatal(err)
	}
	reg, _, _ := app.loadRegistry()
	entry := reg.Projects[id].Entry
	denied := 0
	app.Releaser = func(keystore.Config) release.Releaser {
		return fakeReleaser{fn: func(context.Context, *request.Request) (*release.Grant, error) {
			denied++
			return nil, errors.New("negado")
		}}
	}
	h := app.homeVault()
	if !h.empty(entry) {
		t.Fatal("projeto novo com arquivos")
	}
	before := (&vault.Repo{Dir: app.VaultPath}).Files()
	msg, err := h.removeEmpty(entry)
	if err != nil || !strings.Contains(msg, "Vazio") || strings.Contains(msg, "local/") {
		t.Fatalf("excluir projeto vazio: %q %v", msg, err)
	}
	if denied != 0 {
		t.Fatal("pediu aprovação para um projeto sem segredos")
	}
	reg, _, _ = app.loadRegistry()
	if reg.Projects[id] != nil || len((&vault.Repo{Dir: app.VaultPath}).Files()) != len(before) {
		t.Fatal("o projeto continua na lista, ou um arquivo saiu do cofre")
	}
	// Twice, or a place nobody has: says so by the name, never local/….
	if _, err := h.removeEmpty(entry); err == nil || strings.Contains(err.Error(), "local/") {
		t.Fatalf("excluir de novo: %v", err)
	}
}

// T434: without the approval, a project with files never leaves this way,
// even if the page was drawn while it was empty.
func TestT434RemoveEmptyKeepsFiles(t *testing.T) {
	l, id := panelSetup(t)
	reg, _, _ := l.app.loadRegistry()
	entry := reg.Projects[id].Entry
	h := l.app.homeVault()
	if h.empty(entry) {
		t.Fatal("projeto com arquivos dado como vazio")
	}
	if _, err := h.removeEmpty(entry); err == nil {
		t.Fatal("excluiu sem aprovação um projeto com arquivos")
	}
	if reg, _, _ = l.app.loadRegistry(); reg.Projects[id] == nil || h.empty(entry) {
		t.Fatal("o projeto ou os arquivos saíram")
	}
}
