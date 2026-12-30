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
		by := ""
		if len(s.Via) > 0 {
			by = ", por " + strings.Join(s.ViaNames(), " e ")
		}
		switch req.Op {
		case "ssh":
			switch {
			case s.Tunnel:
				return "Abrir túnel por SSH?", s.Server + " como " + s.User + by
			case s.Command == "":
				return "Conectar por SSH, sessão aberta?", s.Server + " como " + s.User + by
			}
			return "Rodar um comando por SSH?", s.Server + " como " + s.User + by
		case "ssh-read":
			return "Ler a identificação do servidor?", s.Server + by
		case "ssh-test":
			return "Testar a conexão SSH?", s.Server + by
		case "ssh-host":
			return "Aceitar a nova identificação?", s.Server
		}
	}
	if s := req.SSH; s != nil && len(s.Targets) > 0 {
		names, _ := phoneTargets(s)
		return strings.TrimSuffix(sshSubject(req.Op, s), ".") + "?", names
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
		if req.SSH.Opens() {
			command = phonePorts(req.SSH)
		}
	}
	command, cut := shortCommand(command)
	return command, cut || needsPage(req)
}

// phonePorts says which ports open, in the place of the command: a
// connection that opens ports runs none (doc 06 §63.4).
func phonePorts(s *request.SSH) string {
	var out []string
	for _, p := range s.Ports {
		out = append(out, fmt.Sprintf("porta %d → %s", p.Local, p.Dest))
	}
	if s.Socks != 0 {
		out = append(out, fmt.Sprintf("porta %d → proxy pelo servidor", s.Socks))
	}
	return "Abre neste computador: " + strings.Join(out, "; ")
}

// phoneTargets are the servers of a request for several, as they fit on the
// phone; cut says that some did not (doc 06 §69.2).
func phoneTargets(s *request.SSH) (names string, cut bool) {
	const most, long = 6, 160
	list := s.TargetNames()
	n := min(len(list), most)
	for n > 1 && len(strings.Join(list[:n], ", ")) > long {
		n--
	}
	if n == len(list) {
		return listText(list), false
	}
	return listText(append(list[:n:n], fmt.Sprintf("mais %d", len(list)-n))), true
}

// sshNeedsPage: something of the servers is only on the page.
func sshNeedsPage(s *request.SSH) bool {
	if s.From != "" || s.NewHostKey != "" {
		return true
	}
	for _, t := range s.Targets {
		if t.From != "" {
			return true
		}
	}
	_, cut := phoneTargets(s)
	return cut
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
		req.SSH != nil && sshNeedsPage(req.SSH)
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
