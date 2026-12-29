package release

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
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
	case "rotate":
		return "Abrir o roteiro para trocar as chaves?", ""
	case "export", "export_all":
		return "Baixar uma cópia dos segredos?", projectName(req)
	case "safe-download":
		return "Baixar o arquivo seguro?", safeName(req)
	case "safe-replace":
		return "Substituir o arquivo seguro?", safeName(req)
	case "safe-delete":
		return "Excluir o arquivo seguro?", safeName(req)
	}
	if s := req.SSH; s != nil && s.Server != "" {
		switch req.Op {
		case "ssh":
			if s.Command == "" {
				return "Conectar por SSH, sessão aberta?", s.Server + " como " + s.User
			}
			return "Rodar um comando por SSH?", s.Server + " como " + s.User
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
	if x := req.Access; x != nil && len(x.Add)+len(x.Leave) > 0 {
		who := x.Add
		if len(who) == 0 {
			who = x.Leave
		}
		return strings.TrimSuffix(subject(req), ".") + "?", holderNames(who)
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
		project += phoneInherits(req)
		command, partial := phoneCommand(req)
		pctx, cancel := context.WithDeadline(ctx, expires)
		defer cancel()
		again, _ := ctx.Value(resendKey{}).(<-chan struct{})
		noNotice, _ := ctx.Value(noNoticeKey{}).(func())
		down, _ := ctx.Value(relayDownKey{}).(func(error))
		d, err := phone.Ask(pctx, cfg, phone.Request{
			Op: op, Project: project, Env: req.Tag, Computer: Machine(),
			Command: command, Folder: req.Cwd, Partial: partial, NoNotice: noNotice, RelayDown: down,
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

// noNoticeKey carries what to do when no phone was sent the notice.
type noNoticeKey struct{}

// relayDownKey carries what to do when the relay is not working (doc 06
// §49.3): the answer of the phone has no way back.
type relayDownKey struct{}

// phoneCommand is the command the phone shows (doc 06 §43): the person may
// approve without the page of the computer. partial says there is more to see
// there.
func phoneCommand(req *request.Request) (command string, partial bool) {
	switch {
	case req.Op == "run":
		command = strings.Join(req.Argv, " ")
	case req.Op == "ssh" && req.SSH != nil:
		command = req.SSH.Command
	}
	command, cut := shortCommand(command)
	return command, cut || needsPage(req)
}

// phoneInherits says, next to the project, which others are opened too (doc
// 06 §54): the person may approve without the page of the computer.
func phoneInherits(req *request.Request) string {
	var names []string
	for _, f := range req.Inherits {
		names = append(names, f.Label)
	}
	if len(names) == 0 {
		return ""
	}
	const most = 3
	if n := len(names); n > most {
		names = append(names[:most:most], fmt.Sprintf("mais %d", n-most))
	}
	return " (herda de " + listText(names) + ")"
}

// needsPage tells whether the page of the computer has a warning the phone
// does not show: that request is out of the happy path.
func needsPage(req *request.Request) bool {
	return req.Access != nil || len(req.SystemVars) > 0 || len(req.ChangedVars) > 0 || req.DefaultWas != "" || req.EncUncommitted || req.Twin != "" ||
		len(req.InheritNew) > 0 || len(req.InheritLost) > 0 || len(changedInherits(req)) > 0 ||
		req.SSH != nil && (req.SSH.From != "" || req.SSH.NewHostKey != "")
}

// quiet tells whether req may be asked only on the phone: a command of the
// terminal with nothing else to show on the computer.
func quiet(req *request.Request) bool {
	return (req.Op == "run" || req.Op == "ssh") && !needsPage(req)
}

// phoneCommandMax is the size of the command in the notice, as JSON: the
// services take at most about 4 KB in all.
const phoneCommandMax = 1200

// shortCommand is a command as the phone shows it. What is cut says so:
// never a harmless beginning alone.
func shortCommand(c string) (string, bool) {
	c = visible(c)
	size := func(s string) int { b, _ := json.Marshal(s); return len(b) }
	if size(c) <= phoneCommandMax {
		return c, false
	}
	r := []rune(c)
	n := sort.Search(len(r), func(i int) bool { return size(string(r[:i+1])) > phoneCommandMax })
	return string(r[:n]) + "… (corte: veja inteiro no computador)", true
}
