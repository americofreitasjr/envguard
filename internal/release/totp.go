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
		verify: func(r *http.Request, now time.Time) (*Grant, bool) {
			code := strings.ReplaceAll(strings.TrimSpace(r.PostFormValue("code")), " ", "")
			var last int64
			if o.LastStep != nil {
				last = o.LastStep()
			}
			step, ok := totp.Verify(o.Config.TOTPSecret, code, now, last)
			if !ok {
				return nil, false
			}
			return &Grant{Method: keystore.MethodTOTP, TOTPStep: step, AuthTime: now}, true
		},
		maxAttempts: MaxCodeAttempts,
		retryMsg:    "Código incorreto ou já usado. Confira o app e tente de novo.",
		denyReason:  "código do app autenticador incorreto (3 tentativas)",
	}
	return la.run(ctx, req)
}
