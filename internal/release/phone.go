package release

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/request"
)

// phoneQuestion is the question on the phone (doc 06 §39.5): what the
// request does, in a few words, with the project apart in large letters.
func phoneQuestion(req *request.Request) (op, project string) {
	switch req.Op {
	case "run":
		return "Liberar os segredos?", projectName(req)
	case "edit":
		return "Abrir os segredos no editor?", projectName(req)
	case "export", "export_all":
		return "Exportar os segredos?", projectName(req)
	}
	if s := req.SSH; s != nil && s.Server != "" {
		switch req.Op {
		case "ssh":
			if s.Command == "" {
				return "Conectar por SSH, sessão aberta?", s.Server + " como " + s.User
			}
			return "Rodar por SSH: " + shortCommand(s.Command) + "?", s.Server + " como " + s.User
		case "ssh-test":
			return "Testar a conexão SSH?", s.Server
		case "ssh-install":
			return "Instalar a chave SSH " + s.Key + "?", s.Server
		case "ssh-remove-old":
			return "Tirar a chave SSH " + s.OldKey + "?", s.Server
		case "ssh-host":
			return "Aceitar a nova identificação?", s.Server
		}
	}
	s := subject(req)
	return strings.TrimSuffix(s, ".") + "?", ""
}

// PhoneAsk is the PhoneAsker of cfg: the notice goes to every paired phone
// and the answer comes back by the relay of cfg. send and client are for the
// tests (nil: Web Push and the default client).
func PhoneAsk(cfg keystore.Config, send phone.Sender, client *http.Client, poll time.Duration) PhoneAsker {
	if poll <= 0 {
		poll = 2 * time.Second
	}
	return func(ctx context.Context, req *request.Request, expires time.Time) (*Grant, error) {
		challenge, err := hex.DecodeString(req.Hash())
		if err != nil {
			return nil, err
		}
		op, project := phoneQuestion(req)
		pctx, cancel := context.WithDeadline(ctx, expires)
		defer cancel()
		again, _ := ctx.Value(resendKey{}).(<-chan struct{})
		d, err := phone.Ask(pctx, cfg, phone.Request{
			Op: op, Project: project, Env: req.Tag, Computer: Machine(),
			Challenge: challenge, Expires: expires,
		}, send, phone.RelayOf(cfg, client), poll, again)
		if err != nil {
			return nil, err
		}
		if !d.Approved {
			return nil, nil
		}
		return &Grant{Method: keystore.MethodPasskey, PasskeyKind: keystore.PasskeyPhoneApp, PasskeyName: d.Phone.Name, AuthTime: time.Now()}, nil
	}
}

// resendKey carries, in the context of the phone's question, the channel of
// "Mandar de novo" of the approval page (doc 06 §40.3).
type resendKey struct{}

// shortCommand is a command as the phone shows it; the computer's page has
// it whole. What is cut says so: never a harmless beginning alone.
func shortCommand(c string) string {
	c = visible(c)
	if r := []rune(c); len(r) > 120 {
		return string(r[:120]) + "… (corte: veja inteiro no computador)"
	}
	return c
}
