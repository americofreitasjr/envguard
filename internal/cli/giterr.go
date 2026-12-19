package cli

import (
	"errors"
	"strings"

	"github.com/americofreitasjr/envguard/internal/vault"
)

// plainGitError turns a failure of git talking to the vault's repository
// into a sentence for people, in Portuguese and without git's own text
// (achado 83 da bateria de QA). Errors it does not know pass unchanged.
func plainGitError(err error) error {
	if err == nil || errors.Is(err, vault.ErrNoGit) {
		return err
	}
	var ce *vault.ConflictError
	if errors.As(err, &ce) {
		return err
	}
	m := strings.ToLower(err.Error())
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(m, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("transport '") && has("not allowed"):
		return errors.New("esse tipo de endereço não é aceito; use o do repositório privado, ex.: git@github.com:voce/envguard-cofre.git ou https://…")
	case has("permission denied (publickey)", "authentication failed", "could not read username", "could not read password", "terminal prompts disabled", "returned error: 403", "access denied"):
		return errors.New("o git não conseguiu entrar no repositório: confira a sua chave SSH ou as credenciais do git e se a sua conta tem acesso a ele")
	case has("does not appear to be a git repository", "repository not found", "returned error: 404", "not a git repository"):
		return errors.New("esse endereço não é de um repositório git, ou a sua conta não tem acesso a ele")
	case has("could not resolve host", "network is unreachable", "no route to host", "connection timed out", "timed out", "connection refused", "temporary failure in name resolution", "name or service not known", "deadline exceeded", "failed to connect", "couldn't connect"):
		return errors.New("sem conexão com o repositório (a internet ou o servidor está fora do ar); tente mais tarde")
	}
	return err
}
