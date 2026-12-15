package release

import (
	"context"
	"errors"
	"time"

	"github.com/americofreitasjr/envguard/internal/request"
)

type Grant struct {
	Method   string
	Issuer   string
	Subject  string
	Email    string
	AuthTime time.Time
	Nonce    string
	// TOTPStep is the authenticator time step used (MethodTOTP only); the next
	// approval must use a later one.
	TOTPStep int64
}

func (g *Grant) AuditFields() map[string]any {
	authTime := ""
	if !g.AuthTime.IsZero() {
		authTime = g.AuthTime.Format(time.RFC3339)
	}
	if g.Method == MethodConfirm {
		return map[string]any{"method": g.Method, "auth_time": authTime, "nonce": g.Nonce}
	}
	if g.Method == "totp" {
		return map[string]any{"method": g.Method, "totp_step": g.TOTPStep, "nonce": g.Nonce}
	}
	return map[string]any{
		"method":    g.Method,
		"issuer":    g.Issuer,
		"subject":   g.Subject,
		"email":     g.Email,
		"auth_time": authTime,
		"nonce":     g.Nonce,
	}
}

type Releaser interface {
	Release(ctx context.Context, req *request.Request) (*Grant, error)
}

var (
	ErrDenied  = errors.New("pedido negado")
	ErrExpired = errors.New("pedido expirou sem resposta")
)

type DenyError struct {
	Reason string
}

func (e *DenyError) Error() string {
	return "pedido negado: " + e.Reason
}

func (e *DenyError) Unwrap() error {
	return ErrDenied
}
