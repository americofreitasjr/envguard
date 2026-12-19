package release

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
)

// MethodConfirm marks a release approved by the click alone, inside the
// reauthentication window (keystore.Config.ReauthWindowSec). The click is still
// one gesture per operation (G1, G2); only the identity check is skipped.
const MethodConfirm = "confirm"

// Confirm approves a request with the click on the local page, without login
// or code, because the last full authentication (LastAuth) is inside Window.
type Confirm struct {
	Config      keystore.Config
	LastAuth    time.Time
	Window      time.Duration
	OpenBrowser func(url string) error
	Out         io.Writer
	Now         func() time.Time
	Continue    Continuation
	// Notify shows the approval notice (doc 06 §19).
	Notify func(ctx context.Context, approvalURL string)
	// Back: see OIDC.Back.
	Back func(approvalURL string) string
}

func (o *Confirm) Release(ctx context.Context, req *request.Request) (*Grant, error) {
	until := o.LastAuth.Add(o.Window)
	la := &localApproval{
		TimeoutSec:  o.Config.TimeoutSec,
		OpenBrowser: o.OpenBrowser,
		Out:         o.Out,
		Now:         o.Now,
		Continue:    o.Continue,
		Notify:      o.Notify,
		Back:        o.Back,
		decorate: func(d *approveData) {
			d.Confirm = true
			d.WindowUntil = until.Local().Format("15:04")
			d.ConfirmWords = MethodWords(o.Config)
		},
		verify: func(_ *http.Request, now time.Time) (*Grant, bool) {
			if now.Before(o.LastAuth) || !now.Before(until) {
				return nil, false
			}
			return &Grant{Method: MethodConfirm, AuthTime: o.LastAuth}, true
		},
		maxAttempts: 1,
		denyReason:  "a janela sem reautenticação terminou; rode o comando de novo",
	}
	return la.run(ctx, req)
}
