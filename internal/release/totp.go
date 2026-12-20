package release

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

// MaxCodeAttempts is how many wrong codes a single request tolerates before it is denied.
const MaxCodeAttempts = 3

// TOTP approves a request with a code from an authenticator app, typed on the local
// page. A browser-automation agent cannot read the phone, which closes residual X5.
type TOTP struct {
	Config      keystore.Config
	OpenBrowser func(url string) error
	Out         io.Writer
	Now         func() time.Time
	// LastStep returns the last time step already used to approve (read from the
	// audit log), so each code works once. Nil means none used.
	LastStep func() int64
	Continue Continuation
	// Notify shows the approval notice (doc 06 §19).
	Notify func(ctx context.Context, approvalURL string)
	// Localhost serves the page on localhost, so that the continuation can
	// register a passkey (doc 06 §21.2).
	Localhost bool
	// Back: see OIDC.Back.
	Back func(approvalURL string) string
}

func (o *TOTP) Release(ctx context.Context, req *request.Request) (*Grant, error) {
	if o.Config.TOTPSecret == "" {
		return nil, fmt.Errorf("app autenticador não configurado; rode envguard num terminal fora do agente de IA")
	}
	host := ""
	if o.Localhost {
		host = "localhost"
	}
	la := &localApproval{
		host:        host,
		TimeoutSec:  o.Config.TimeoutSec,
		OpenBrowser: o.OpenBrowser,
		Out:         o.Out,
		Now:         o.Now,
		Continue:    o.Continue,
		Notify:      o.Notify,
		Back:        o.Back,
		decorate:    func(d *approveData) { d.TOTP = true },
		verify: func(r *http.Request, now time.Time) (*Grant, *retry) {
			return checkCode(o.Config.TOTPSecret, r.PostFormValue("code"), now, o.LastStep)
		},
		maxAttempts: MaxCodeAttempts,
		retryMsg:    wrongCodeMsg,
		denyReason:  "código do app autenticador incorreto (3 tentativas)",
	}
	return la.run(ctx, req)
}

// Texts of a code that does not approve (doc 06 §29.6).
const (
	wrongCodeMsg = "Código incorreto. Confira o app e tente de novo."
	nowCodeMsg   = "Digite o código que aparece agora no app."
)

// checkCode checks an authenticator code typed on the page. The match of the
// code is apart from the control of use (doc 06 §29.6, doc 01 §10.6): a code
// of a later step than the last used approves; the code of the last step used
// answers "already used", spends no attempt and never approves, however many
// times it is sent; a code of an older step counts as a wrong code, as does
// one that matches nothing.
func checkCode(secret, typed string, now time.Time, lastStep func() int64) (*Grant, *retry) {
	code := strings.ReplaceAll(strings.TrimSpace(typed), " ", "")
	var last int64
	if lastStep != nil {
		last = lastStep()
	}
	step, ok := totp.Match(secret, code, now)
	switch {
	case !ok:
		return nil, nil
	case step > last:
		return &Grant{Method: keystore.MethodTOTP, TOTPStep: step, AuthTime: now}, nil
	case step == last:
		return nil, usedCode(last, now)
	}
	return nil, &retry{msg: nowCodeMsg}
}

// usedCode is the answer to the code of the last step used: how long until
// the next code, counted from the end of that step; if it is already there,
// to type it.
func usedCode(last int64, now time.Time) *retry {
	wait := int((last+1)*totp.Period - now.Unix())
	if wait <= 0 {
		return &retry{free: true, msg: "Este código já foi usado. " + nowCodeMsg}
	}
	return &retry{free: true, wait: wait, msg: fmt.Sprintf("Este código já foi usado. Aguarde o próximo código (%d s).", wait)}
}
